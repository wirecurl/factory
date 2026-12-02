package images

import (
	"archive/tar"
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
)

// A repository can have an image of its own: the sandbox image with the
// system packages and setup its runs need, and the language versions it
// pins installed system-wide by mise, so a run starts ready instead of
// installing them itself. The server builds it and hands it out like the
// sandbox image; there is one per repository, and a new build replaces
// the old.

// Setup is what a repository's image adds to the sandbox image.
type Setup struct {
	// Packages are Debian packages to install.
	Packages []string `json:"packages,omitempty"`
	// Script runs as root after the packages, without the repository.
	Script string `json:"script,omitempty"`
}

var packageName = regexp.MustCompile(`^[a-z0-9][a-z0-9+.-]*(=[A-Za-z0-9.+:~-]+)?$`)

// Validate checks the packages' names and the script's size.
func (s Setup) Validate() error {
	for _, p := range s.Packages {
		if !packageName.MatchString(p) {
			return fmt.Errorf("%q is not a Debian package name", p)
		}
	}
	if len(s.Script) > 64<<10 {
		return errors.New("the script is longer than 64 KB")
	}
	return nil
}

// Empty says the setup adds nothing of its own.
func (s Setup) Empty() bool { return len(s.Packages) == 0 && strings.TrimSpace(s.Script) == "" }

// RepoPrefix starts the names of repositories' images.
const RepoPrefix = "factory-repo-"

// LabelRepo and LabelSetup mark a repository's image with its repository
// and the SHA-256 of what it was built from, LabelBase with the sandbox
// image it was built on.
const (
	LabelRepo  = "factory.repo"
	LabelSetup = "factory.setup"
	LabelBase  = "factory.base"
)

var notName = regexp.MustCompile(`[^a-z0-9]+`)

// RepoImage is the name of a repository's image, such as
// factory-repo-w11k-shop-1a2b3c4d.
func RepoImage(repo string) string {
	repo = strings.ToLower(repo)
	sum := sha256.Sum256([]byte(repo))
	slug := strings.Trim(notName.ReplaceAllString(repo, "-"), "-")
	if len(slug) > 60 {
		slug = slug[:60]
	}
	return RepoPrefix + slug + "-" + hex.EncodeToString(sum[:4])
}

// ToolFiles are the files in a repository's root that pin language
// versions, which its image installs.
var ToolFiles = []string{"mise.toml", ".mise.toml", ".tool-versions", ".python-version", ".nvmrc", ".node-version"}

// toolsOnly keeps of a mise.toml its [tools] table, each tool with its
// version and nothing else: tasks, hooks, environment and postinstall
// commands would run during the build, and come from the repository.
func toolsOnly(src []byte) []byte {
	var out []string
	in := false
	quoted := regexp.MustCompile(`^"[^"\\]*"$|^'[^'\\]*'$`)
	version := regexp.MustCompile(`\bversion\s*=\s*("[^"\\]*"|'[^'\\]*')`)
	key := regexp.MustCompile(`^("[A-Za-z0-9@:/._+-]+"|[A-Za-z0-9@:/._+-]+)$`)
	sc := bufio.NewScanner(bytes.NewReader(src))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if strings.HasPrefix(line, "[") {
			in = line == "[tools]"
			continue
		}
		if !in || line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		if !ok || !key.MatchString(k) {
			continue
		}
		if i := strings.Index(v, " #"); i >= 0 && !strings.HasPrefix(v, "{") {
			v = strings.TrimSpace(v[:i])
		}
		switch {
		case quoted.MatchString(v):
		case strings.HasPrefix(v, "{"):
			m := version.FindStringSubmatch(v)
			if m == nil {
				continue
			}
			v = m[1]
		default:
			continue
		}
		out = append(out, k+" = "+v)
	}
	if len(out) == 0 {
		return nil
	}
	return []byte("[tools]\n" + strings.Join(out, "\n") + "\n")
}

// versionLines keeps of a plain version file its lines of letters, digits
// and the characters versions use.
func versionLines(src []byte) []byte {
	ok := regexp.MustCompile(`^[A-Za-z0-9@:/._+ -]+$`)
	var out []string
	sc := bufio.NewScanner(bytes.NewReader(src))
	for sc.Scan() {
		if line := strings.TrimSpace(sc.Text()); line != "" && !strings.HasPrefix(line, "#") && ok.MatchString(line) {
			out = append(out, line)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return []byte(strings.Join(out, "\n") + "\n")
}

// cleanTools keeps the version files' versions and drops the rest.
func cleanTools(files map[string][]byte) map[string][]byte {
	out := map[string][]byte{}
	for _, name := range ToolFiles {
		b, ok := files[name]
		if !ok {
			continue
		}
		if name == "mise.toml" || name == ".mise.toml" {
			b = toolsOnly(b)
		} else {
			b = versionLines(b)
		}
		if b != nil {
			out[name] = b
		}
	}
	return out
}

// repoContext is the build context of a repository's image on base, as a
// tar, and the SHA-256 of what it holds.
func repoContext(base string, s Setup, tools map[string][]byte) ([]byte, string) {
	var df strings.Builder
	fmt.Fprintf(&df, "FROM %s\nUSER root\n", base)
	if len(s.Packages) > 0 {
		pkgs := slices.Clone(s.Packages)
		sort.Strings(pkgs)
		fmt.Fprintf(&df, "RUN apt-get update && apt-get install -y --no-install-recommends %s && rm -rf /var/lib/apt/lists/*\n", strings.Join(pkgs, " "))
	}
	if strings.TrimSpace(s.Script) != "" {
		df.WriteString("COPY setup.sh /tmp/factory-setup.sh\nRUN sh -e /tmp/factory-setup.sh && rm -f /tmp/factory-setup.sh\n")
	}
	// The language versions go where every user's mise finds them, built
	// as the image's user, not as root: they come from the repository.
	df.WriteString("RUN install -d -o node -g node /usr/local/share/mise\nUSER node\n")
	if len(tools) > 0 {
		df.WriteString("COPY --chown=node:node tools/ /tmp/factory-tools/\n" +
			"RUN cd /tmp/factory-tools && MISE_TRUSTED_CONFIG_PATHS=/tmp/factory-tools mise install --system " +
			"&& rm -rf /tmp/factory-tools /home/node/.cache/mise /home/node/.local/share/mise/downloads\n")
	}
	df.WriteString("WORKDIR /work\n")

	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	h := sha256.New()
	add := func(name string, b []byte) {
		_ = tw.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: int64(len(b)), ModTime: time.Unix(0, 0)})
		_, _ = tw.Write(b)
		fmt.Fprintf(h, "%s\x00%d\x00", name, len(b))
		h.Write(b)
	}
	add("Dockerfile", []byte(df.String()))
	if strings.TrimSpace(s.Script) != "" {
		add("setup.sh", []byte(s.Script))
	}
	names := make([]string, 0, len(tools))
	for n := range tools {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		add("tools/"+n, tools[n])
	}
	_ = tw.Close()
	return buf.Bytes(), hex.EncodeToString(h.Sum(nil))
}

// RepoState is a repository's image and its last build.
type RepoState struct {
	Name    string `json:"name"`
	Present bool   `json:"present"`
	Image   Image  `json:"image"`
	// Current: built from the setup and tools as they are, on the sandbox
	// image as it is.
	Current bool     `json:"current"`
	Tools   []string `json:"tools,omitempty"` // the version files it installed
	Build   Build    `json:"build"`
}

// Repos builds repositories' images on the sandbox image Base.
type Repos struct {
	Base string

	mu     sync.Mutex
	builds map[string]*repoBuild
}

type repoBuild struct {
	Build
	sum   string
	tools []string
}

// sum is what a build of repo from s and tools on the current sandbox
// image would be labeled with.
func (r *Repos) sum(ctx context.Context, s Setup, tools map[string][]byte) (string, string) {
	base, _ := Inspect(ctx, r.Base)
	_, sum := repoContext(r.Base, s, cleanTools(tools))
	return sum, base.ID
}

// Current says whether repo's image was built from s and tools on the
// current sandbox image.
func (r *Repos) Current(ctx context.Context, repo string, s Setup, tools map[string][]byte) bool {
	name := RepoImage(repo)
	sum, base := r.sum(ctx, s, tools)
	return Label(ctx, name, LabelSetup) == sum && Label(ctx, name, LabelBase) == base && base != ""
}

// State is repo's image and its last build on this server.
func (r *Repos) State(ctx context.Context, repo string, s Setup, tools map[string][]byte) RepoState {
	name := RepoImage(repo)
	img, err := Inspect(ctx, name)
	st := RepoState{Name: name, Present: err == nil, Image: img}
	st.Current = st.Present && r.Current(ctx, repo, s, tools)
	r.mu.Lock()
	defer r.mu.Unlock()
	if b := r.builds[name]; b != nil {
		st.Build = b.Build
		st.Build.Log = slices.Clone(b.Log)
		st.Tools = b.tools
	}
	return st
}

// Start builds repo's image from s and the repository's version files in
// the background. It refuses while one is being built.
func (r *Repos) Start(repo string, s Setup, tools map[string][]byte) error {
	if err := s.Validate(); err != nil {
		return err
	}
	name := RepoImage(repo)
	clean := cleanTools(tools)
	tar, sum := repoContext(r.Base, s, clean)
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.builds == nil {
		r.builds = map[string]*repoBuild{}
	}
	if b := r.builds[name]; b != nil && b.Running {
		return errors.New("its image is being built")
	}
	now := time.Now().UTC()
	b := &repoBuild{Build: Build{Running: true, Started: &now}, sum: sum}
	for n := range clean {
		b.tools = append(b.tools, n)
	}
	sort.Strings(b.tools)
	r.builds[name] = b
	go r.build(repo, name, b, tar)
	return nil
}

func (r *Repos) line(b *repoBuild, l string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	b.Log = append(b.Log, l)
	if len(b.Log) > keepLines {
		b.Log = b.Log[len(b.Log)-keepLines:]
	}
}

func (r *Repos) build(repo, name string, b *repoBuild, buildCtx []byte) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Hour)
	defer cancel()
	base, err := Inspect(ctx, r.Base)
	if err == nil {
		old, _ := Inspect(ctx, name)
		cmd := exec.CommandContext(ctx, "docker", "build", "--progress", "plain",
			"--label", LabelRepo+"="+strings.ToLower(repo), "--label", LabelSetup+"="+b.sum, "--label", LabelBase+"="+base.ID,
			"-t", name, "-")
		cmd.Stdin = bytes.NewReader(buildCtx)
		pr, pw := io.Pipe()
		cmd.Stdout, cmd.Stderr = pw, pw
		done := make(chan struct{})
		go func() {
			sc := bufio.NewScanner(pr)
			sc.Buffer(make([]byte, 64<<10), 1<<20)
			for sc.Scan() {
				r.line(b, sc.Text())
			}
			close(done)
		}()
		err = cmd.Run()
		pw.Close()
		<-done
		// The image it replaces goes, with its layers: one per repository.
		if now, ierr := Inspect(ctx, name); err == nil && ierr == nil && old.ID != "" && old.ID != now.ID {
			_ = exec.CommandContext(ctx, "docker", "image", "rm", old.ID).Run()
		}
	} else {
		err = fmt.Errorf("the sandbox image %s is missing: %w", r.Base, err)
	}
	now := time.Now().UTC()
	r.mu.Lock()
	defer r.mu.Unlock()
	b.Running, b.Finished = false, &now
	if err != nil {
		b.Error = "the build failed: " + err.Error()
	}
}

// Remove deletes repo's image, when its setup goes.
func (r *Repos) Remove(ctx context.Context, repo string) error {
	name := RepoImage(repo)
	if _, err := Inspect(ctx, name); err != nil {
		return nil
	}
	out, err := exec.CommandContext(ctx, "docker", "image", "rm", name).CombinedOutput()
	if err != nil {
		return fmt.Errorf("%v: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

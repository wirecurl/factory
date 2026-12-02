// Package images gets the sandbox image to every host. The server builds
// it from the Dockerfile Factory ships, or uses one built by hand, and
// hands it out over the hosts' own connection; each host checks it has
// the same image and loads it when not. A new host needs no registry and
// no build of its own.
package images

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Path is where hosts fetch the image on their egress connection.
const Path = "/factory/images/sandbox"

// Image is what is known of an image on one machine.
type Image struct {
	Name    string    `json:"name"`
	ID      string    `json:"id,omitempty"`
	Size    int64     `json:"size,omitempty"`
	Created time.Time `json:"created,omitzero"`
}

// Inspect looks an image up in the local Docker.
func Inspect(ctx context.Context, name string) (Image, error) {
	out, err := exec.CommandContext(ctx, "docker", "image", "inspect", "--format", "{{.Id}}|{{.Size}}|{{.Created}}", name).Output()
	if err != nil {
		return Image{Name: name}, fmt.Errorf("no image %s here", name)
	}
	f := strings.Split(strings.TrimSpace(string(out)), "|")
	img := Image{Name: name, ID: f[0]}
	if len(f) == 3 {
		img.Size, _ = strconv.ParseInt(f[1], 10, 64)
		img.Created, _ = time.Parse(time.RFC3339Nano, f[2])
	}
	return img, nil
}

// LabelDockerfile marks an image Factory built with the SHA-256 of the
// Dockerfile it came from, so that a newer Factory knows to build again.
const LabelDockerfile = "factory.dockerfile"

// Label is one label of an image in the local Docker, or "".
func Label(ctx context.Context, name, key string) string {
	out, err := exec.CommandContext(ctx, "docker", "image", "inspect", "--format", "{{json .Config.Labels}}", name).Output()
	if err != nil {
		return ""
	}
	var labels map[string]string
	_ = json.Unmarshal(out, &labels)
	return labels[key]
}

// Server builds the image and hands it out.
type Server struct {
	Name       string
	Dockerfile []byte
	// AfterBuild, when set, is called after a build that worked: the
	// repositories' images are built on the old image until built again.
	AfterBuild func()

	mu       sync.Mutex
	building bool
	log      []string
	err      string
	started  *time.Time
	finished *time.Time
}

// Build is the state of the last build.
type Build struct {
	Running  bool       `json:"running"`
	Log      []string   `json:"log"`
	Error    string     `json:"error,omitempty"`
	Started  *time.Time `json:"started,omitempty"`
	Finished *time.Time `json:"finished,omitempty"`
}

// State is the image on the server and its last build.
type State struct {
	Image      Image  `json:"image"`
	Present    bool   `json:"present"`
	Build      Build  `json:"build"`
	Dockerfile string `json:"dockerfile"`
}

// DockerfileSum is the SHA-256 of the shipped Dockerfile.
func (s *Server) DockerfileSum() string {
	sum := sha256.Sum256(s.Dockerfile)
	return hex.EncodeToString(sum[:])
}

// Stale says why the image should be built again, or "" when it need not:
// it is missing, or Factory built it from another Dockerfile. An image
// without the label was built by hand or by an older Factory; with
// unlabeled, it counts as stale too.
func (s *Server) Stale(ctx context.Context, unlabeled bool) string {
	if _, err := Inspect(ctx, s.Name); err != nil {
		return "it is missing"
	}
	switch l := Label(ctx, s.Name, LabelDockerfile); {
	case l == s.DockerfileSum():
		return ""
	case l != "":
		return "this version of Factory ships another Dockerfile"
	case unlabeled:
		return "it was not built from this version's Dockerfile"
	}
	return ""
}

func (s *Server) State(ctx context.Context) State {
	img, err := Inspect(ctx, s.Name)
	s.mu.Lock()
	defer s.mu.Unlock()
	return State{Image: img, Present: err == nil, Dockerfile: string(s.Dockerfile),
		Build: Build{Running: s.building, Log: append([]string{}, s.log...), Error: s.err, Started: s.started, Finished: s.finished}}
}

const keepLines = 300

// StartBuild builds the image in the background from the shipped
// Dockerfile. Hosts pick the new image up at their next check.
func (s *Server) StartBuild() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.building {
		return errors.New("a build is already running")
	}
	now := time.Now().UTC()
	s.building, s.log, s.err, s.started, s.finished = true, nil, "", &now, nil
	go s.build()
	return nil
}

func (s *Server) line(l string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.log = append(s.log, l)
	if len(s.log) > keepLines {
		s.log = s.log[len(s.log)-keepLines:]
	}
}

func (s *Server) build() {
	ctx, cancel := context.WithTimeout(context.Background(), time.Hour)
	defer cancel()
	cmd := exec.CommandContext(ctx, "docker", "build", "--progress", "plain", "--pull",
		"--label", LabelDockerfile+"="+s.DockerfileSum(), "-t", s.Name, "-")
	cmd.Stdin = bytes.NewReader(s.Dockerfile)
	pr, pw := io.Pipe()
	cmd.Stdout, cmd.Stderr = pw, pw
	done := make(chan struct{})
	go func() {
		sc := bufio.NewScanner(pr)
		sc.Buffer(make([]byte, 64<<10), 1<<20)
		for sc.Scan() {
			s.line(sc.Text())
		}
		close(done)
	}()
	err := cmd.Run()
	pw.Close()
	<-done
	now := time.Now().UTC()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.building, s.finished = false, &now
	if err != nil {
		s.err = "the build failed: " + err.Error()
	} else if s.AfterBuild != nil {
		go s.AfterBuild()
	}
}

// RepoPath is where hosts fetch a repository's image, by its name.
const RepoPath = Path + "/repo/"

var repoName = regexp.MustCompile(`^` + RepoPrefix + `[a-z0-9-]+$`)

// ServeHTTP answers hosts: Path+"/id" says which image is current, Path
// streams it as a gzipped docker save; RepoPath+name and its "/id" do the
// same for a repository's image.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	name, path := s.Name, r.URL.Path
	if rest, ok := strings.CutPrefix(path, RepoPath); ok {
		name, _ = strings.CutSuffix(rest, "/id")
		if !repoName.MatchString(name) {
			http.NotFound(w, r)
			return
		}
		path = strings.Replace(path, RepoPath+name, Path, 1)
	}
	img, err := Inspect(r.Context(), name)
	if err != nil {
		if name != s.Name {
			http.Error(w, "the server has no image "+name, http.StatusNotFound)
			return
		}
		http.Error(w, "the server has no sandbox image yet: build it in Settings, Sandbox image", http.StatusNotFound)
		return
	}
	if path == Path+"/id" {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(img)
		return
	}
	if path != Path {
		http.NotFound(w, r)
		return
	}
	cmd := exec.CommandContext(r.Context(), "docker", "save", name)
	out, err := cmd.StdoutPipe()
	if err == nil {
		err = cmd.Start()
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/gzip")
	w.Header().Set("X-Image-Id", img.ID)
	gz, _ := gzip.NewWriterLevel(w, gzip.BestSpeed)
	_, _ = io.Copy(gz, out)
	_ = gz.Close()
	_ = cmd.Wait()
}

// Sync is a host's view of the image.
type Sync struct {
	Image   string     `json:"image"`
	ID      string     `json:"id,omitempty"`   // the host's
	Want    string     `json:"want,omitempty"` // the server's
	State   string     `json:"state"`          // ok, loading, failed, checking
	Error   string     `json:"error,omitempty"`
	Bytes   int64      `json:"bytes,omitempty"` // loaded so far
	Size    int64      `json:"size,omitempty"`  // of the image, unpacked
	Checked *time.Time `json:"checked,omitempty"`
}

// Syncer keeps a host's image the same as the server's.
type Syncer struct {
	Name  string
	Fetch http.RoundTripper // the host's egress connection

	run   sync.Mutex // one sync at a time
	loads sync.Mutex // one load of a repository's image at a time
	mu    sync.Mutex
	state Sync
	kick  chan struct{}
}

func (y *Syncer) set(f func(*Sync)) {
	y.mu.Lock()
	defer y.mu.Unlock()
	f(&y.state)
}

// State says how the host's image is.
func (y *Syncer) State() Sync {
	y.mu.Lock()
	defer y.mu.Unlock()
	s := y.state
	s.Image = y.Name
	if s.State == "" {
		s.State = "checking"
	}
	return s
}

// Problem is why sandboxes cannot start for want of the image, or "".
func (y *Syncer) Problem() string {
	s := y.State()
	if s.State == "loading" && s.ID == "" {
		return fmt.Sprintf("the sandbox image is still being loaded from the server (%d MB so far)", s.Bytes>>20)
	}
	return ""
}

type counter struct {
	r io.Reader
	y *Syncer
}

func (c counter) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.y.set(func(s *Sync) { s.Bytes += int64(n) })
	return n, err
}

func (y *Syncer) get(ctx context.Context, path string) (*http.Response, error) {
	req, _ := http.NewRequestWithContext(ctx, "GET", "http://factory.internal"+path, nil)
	res, err := y.Fetch.RoundTrip(req)
	if err != nil {
		return nil, err
	}
	if res.StatusCode != 200 {
		b, _ := io.ReadAll(io.LimitReader(res.Body, 1024))
		res.Body.Close()
		return nil, errors.New(strings.TrimSpace(string(b)))
	}
	return res, nil
}

// Once checks the image and loads the server's when it differs.
func (y *Syncer) Once(ctx context.Context) error {
	y.run.Lock()
	defer y.run.Unlock()
	now := time.Now().UTC()
	local, _ := Inspect(ctx, y.Name)
	res, err := y.get(ctx, Path+"/id")
	if err != nil {
		y.set(func(s *Sync) {
			s.ID, s.State, s.Error, s.Checked = local.ID, "failed", "asking the server: "+err.Error(), &now
		})
		return err
	}
	var want Image
	_ = json.NewDecoder(res.Body).Decode(&want)
	res.Body.Close()
	if want.ID == local.ID {
		y.set(func(s *Sync) { *s = Sync{ID: local.ID, Want: want.ID, State: "ok", Size: want.Size, Checked: &now} })
		return nil
	}
	y.set(func(s *Sync) {
		*s = Sync{ID: local.ID, Want: want.ID, State: "loading", Size: want.Size, Checked: &now}
	})
	if res, err = y.get(ctx, Path); err == nil {
		err = dockerLoad(ctx, counter{res.Body, y})
		res.Body.Close()
	}
	local, _ = Inspect(ctx, y.Name)
	if err == nil && local.ID != want.ID {
		err = errors.New("the loaded image is not the server's")
	}
	if err != nil {
		y.set(func(s *Sync) { s.ID, s.State, s.Error = local.ID, "failed", err.Error() })
		return err
	}
	y.set(func(s *Sync) { s.ID, s.State, s.Error = local.ID, "ok", "" })
	return nil
}

// dockerLoad loads a gzipped docker save into the local Docker.
func dockerLoad(ctx context.Context, r io.Reader) error {
	gz, err := gzip.NewReader(r)
	if err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, "docker", "load", "-q")
	cmd.Stdin = gz
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("docker load: %v: %s", err, strings.TrimSpace(out.String()))
	}
	return nil
}

// LoadRepo loads a repository's image from the server unless the host has
// the server's already. Only one load runs at a time.
func (y *Syncer) LoadRepo(ctx context.Context, name string) error {
	if !repoName.MatchString(name) {
		return fmt.Errorf("%q is not a repository's image", name)
	}
	y.loads.Lock()
	defer y.loads.Unlock()
	res, err := y.get(ctx, RepoPath+name+"/id")
	if err != nil {
		return err
	}
	var want Image
	_ = json.NewDecoder(res.Body).Decode(&want)
	res.Body.Close()
	if local, _ := Inspect(ctx, name); local.ID != "" && local.ID == want.ID {
		return nil
	}
	if res, err = y.get(ctx, RepoPath+name); err != nil {
		return err
	}
	defer res.Body.Close()
	if err := dockerLoad(ctx, res.Body); err != nil {
		return err
	}
	if local, _ := Inspect(ctx, name); local.ID != want.ID {
		return errors.New("the loaded image is not the server's")
	}
	return nil
}

// Kick asks for a check now.
func (y *Syncer) Kick() {
	y.mu.Lock()
	if y.kick == nil {
		y.kick = make(chan struct{}, 1)
	}
	k := y.kick
	y.mu.Unlock()
	select {
	case k <- struct{}{}:
	default:
	}
}

// Run checks at once, then every interval, sooner after a failure, and
// whenever kicked.
func (y *Syncer) Run(ctx context.Context, every time.Duration) {
	y.Kick()
	y.mu.Lock()
	k := y.kick
	y.mu.Unlock()
	wait := time.Duration(0)
	for {
		select {
		case <-ctx.Done():
			return
		case <-k:
		case <-time.After(wait):
		}
		wait = every
		if err := y.Once(ctx); err != nil {
			wait = 30 * time.Second
		}
	}
}

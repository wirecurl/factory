package update

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Asset is the name of the server's binary in a release.
const Asset = "factory-linux-amd64"

// Release is one published version of Factory.
type Release struct {
	Version   string    `json:"version"`
	URL       string    `json:"url"` // the release's page
	Published time.Time `json:"published,omitzero"`
	binary    string    // download address of the binary
	sums      string    // download address of SHA256SUMS
}

// ReleaseState is what the interface shows about updates.
type ReleaseState struct {
	Current string     `json:"current"`
	Latest  *Release   `json:"latest,omitempty"`
	Newer   bool       `json:"newer"` // the latest is newer than the running one
	Checked *time.Time `json:"checked,omitempty"`
	Error   string     `json:"error,omitempty"` // of the last check
	// Why the server cannot update itself, or "".
	Manual string `json:"manual,omitempty"`
	// The update in progress or its end: "", loading, restarting, failed.
	Updating    string `json:"updating,omitempty"`
	UpdateError string `json:"updateError,omitempty"`
}

// Releases follows the releases of Factory's GitHub repository and updates
// the server to one of them: it loads the binary, checks it against the
// release's SHA256SUMS, puts it in place of its own and restarts. The
// hosts follow the server by themselves.
type Releases struct {
	Repo    string // owner/name
	Version string // the running one
	// Path is the binary to replace; default the running one.
	Path string
	// API is GitHub's API address; default https://api.github.com.
	API    string
	Client *http.Client
	// Restart ends the process so that its service manager starts the new
	// binary. Without it, updates are left to the install command.
	Restart func()

	mu       sync.Mutex
	latest   *Release
	checked  *time.Time
	err      string
	updating string
	updErr   string
}

func (r *Releases) client() *http.Client {
	if r.Client != nil {
		return r.Client
	}
	return &http.Client{Timeout: 10 * time.Minute}
}

// State says which release is the latest and whether an update runs.
func (r *Releases) State() ReleaseState {
	r.mu.Lock()
	defer r.mu.Unlock()
	st := ReleaseState{Current: r.Version, Latest: r.latest, Checked: r.checked, Error: r.err,
		Updating: r.updating, UpdateError: r.updErr}
	if r.latest != nil {
		st.Newer = newer(r.latest.Version, r.Version)
	}
	if r.Restart == nil {
		st.Manual = "This server does not run as the systemd service factory, so it cannot restart itself. Run the install command again to update it."
	}
	return st
}

// Check asks GitHub for the latest release.
func (r *Releases) Check(ctx context.Context) error {
	api := r.API
	if api == "" {
		api = "https://api.github.com"
	}
	rel, err := r.latestRelease(ctx, api)
	now := time.Now().UTC()
	r.mu.Lock()
	defer r.mu.Unlock()
	r.checked = &now
	if err != nil {
		r.err = err.Error()
		return err
	}
	r.latest, r.err = rel, ""
	return nil
}

func (r *Releases) latestRelease(ctx context.Context, api string) (*Release, error) {
	req, _ := http.NewRequestWithContext(ctx, "GET", api+"/repos/"+r.Repo+"/releases/latest", nil)
	req.Header.Set("Accept", "application/vnd.github+json")
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	res, err := r.client().Do(req.WithContext(ctx))
	if err != nil {
		return nil, fmt.Errorf("asking GitHub: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusNotFound {
		return nil, fmt.Errorf("%s has no release yet, or is not public", r.Repo)
	}
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("asking GitHub: %s", res.Status)
	}
	var gh struct {
		Tag       string    `json:"tag_name"`
		URL       string    `json:"html_url"`
		Published time.Time `json:"published_at"`
		Assets    []struct {
			Name string `json:"name"`
			URL  string `json:"browser_download_url"`
		} `json:"assets"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&gh); err != nil {
		return nil, fmt.Errorf("reading GitHub's answer: %w", err)
	}
	rel := &Release{Version: gh.Tag, URL: gh.URL, Published: gh.Published}
	for _, a := range gh.Assets {
		switch a.Name {
		case Asset:
			rel.binary = a.URL
		case "SHA256SUMS":
			rel.sums = a.URL
		}
	}
	if rel.binary == "" || rel.sums == "" {
		return nil, fmt.Errorf("release %s has no %s with SHA256SUMS", gh.Tag, Asset)
	}
	return rel, nil
}

// Run checks at once and then every interval.
func (r *Releases) Run(ctx context.Context, every time.Duration) {
	for {
		_ = r.Check(ctx)
		select {
		case <-ctx.Done():
			return
		case <-time.After(every):
		}
	}
}

// Update starts updating the server to the latest release, in the
// background: State follows it. It refuses when the server cannot restart
// itself, when there is no release, or when an update runs already.
func (r *Releases) Update() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	switch {
	case r.Restart == nil:
		return errors.New("this server cannot restart itself; run the install command again")
	case r.latest == nil:
		return errors.New("no release is known yet; check for updates first")
	case r.updating == "loading" || r.updating == "restarting":
		return errors.New("an update runs already")
	}
	rel := *r.latest
	r.updating, r.updErr = "loading", ""
	go r.update(rel)
	return nil
}

func (r *Releases) update(rel Release) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	err := r.install(ctx, rel)
	r.mu.Lock()
	if err != nil {
		r.updating, r.updErr = "failed", err.Error()
		r.mu.Unlock()
		return
	}
	r.updating = "restarting"
	r.mu.Unlock()
	// Let the interface hear that it restarts before it goes.
	time.Sleep(time.Second)
	r.Restart()
}

func (r *Releases) install(ctx context.Context, rel Release) error {
	sums, err := r.download(ctx, rel.sums)
	if err != nil {
		return err
	}
	sum, err := sumOf(sums, Asset)
	sums.Close()
	if err != nil {
		return err
	}
	bin, err := r.download(ctx, rel.binary)
	if err != nil {
		return err
	}
	defer bin.Close()
	path := r.Path
	if path == "" {
		path, _ = Self()
	}
	if path == "" {
		return errors.New("the server cannot find its own binary")
	}
	return place(path, bin, sum)
}

func (r *Releases) download(ctx context.Context, url string) (io.ReadCloser, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return nil, err
	}
	res, err := r.client().Do(req)
	if err != nil {
		return nil, fmt.Errorf("downloading: %w", err)
	}
	if res.StatusCode != http.StatusOK {
		res.Body.Close()
		return nil, fmt.Errorf("downloading %s: %s", url, res.Status)
	}
	return res.Body, nil
}

// sumOf finds a file's checksum in the output of sha256sum.
func sumOf(sums io.Reader, name string) (string, error) {
	sc := bufio.NewScanner(io.LimitReader(sums, 1<<16))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) == 2 && strings.TrimPrefix(f[1], "*") == name && len(f[0]) == 64 {
			return strings.ToLower(f[0]), nil
		}
	}
	return "", fmt.Errorf("SHA256SUMS has no checksum for %s", name)
}

// newer says whether version a is newer than b. Versions are vX.Y.Z; a
// development build, which has none, is never newer nor older.
func newer(a, b string) bool {
	va, oka := semver(a)
	vb, okb := semver(b)
	if !oka || !okb {
		return false
	}
	for i := range va {
		if va[i] != vb[i] {
			return va[i] > vb[i]
		}
	}
	return false
}

func semver(v string) ([3]int, bool) {
	var out [3]int
	parts := strings.Split(strings.TrimPrefix(v, "v"), ".")
	if len(parts) != 3 || !strings.HasPrefix(v, "v") {
		return out, false
	}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return out, false
		}
		out[i] = n
	}
	return out, true
}

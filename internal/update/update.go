// Package update keeps every host on the server's version. The server
// hands out its own binary over the hosts' connection, the way it hands
// out the sandbox image; a host that runs another binary fetches it,
// checks it, puts it in place of its own, and restarts once none of its
// sandboxes is in the middle of a turn. Upgrading a fleet is then
// upgrading the server.
package update

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Path is where hosts fetch the server's binary on their egress connection.
const Path = "/factory/binary"

// Binary names one build of Factory.
type Binary struct {
	Version string `json:"version"`
	Sum     string `json:"sum"` // SHA-256, hex
	Size    int64  `json:"size,omitempty"`
}

var (
	selfOnce sync.Once
	self     Binary
	selfPath string
)

// Self is the running binary: its path and checksum, taken once, before
// anything replaces the file.
func Self() (string, Binary) {
	selfOnce.Do(func() {
		p, err := os.Executable()
		if err != nil {
			return
		}
		if r, err := filepath.EvalSymlinks(p); err == nil {
			p = r
		}
		selfPath = p
		self.Sum, self.Size, _ = sumFile(p)
	})
	return selfPath, self
}

func sumFile(path string) (string, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}

// Server answers hosts: Path+"/id" says which binary is current, Path
// streams it.
type Server struct {
	Version string
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	path, b := Self()
	if b.Sum == "" {
		http.Error(w, "the server cannot read its own binary", http.StatusInternalServerError)
		return
	}
	b.Version = s.Version
	switch r.URL.Path {
	case Path + "/id":
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(b)
	case Path:
		f, err := os.Open(path)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		defer f.Close()
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("X-Binary-Sum", b.Sum)
		_, _ = io.Copy(w, f)
	default:
		http.NotFound(w, r)
	}
}

// State is a host's view of its update.
type State struct {
	Version string     `json:"version"`        // the host's
	Want    string     `json:"want,omitempty"` // the server's
	State   string     `json:"state"`          // ok, waiting, loading, restarting, failed, manual, checking
	Error   string     `json:"error,omitempty"`
	Checked *time.Time `json:"checked,omitempty"`
}

// Updater keeps a host's binary the same as the server's.
type Updater struct {
	Version string
	Fetch   http.RoundTripper // the host's egress connection
	// Busy says how many sandboxes are in a turn; the host restarts only
	// when none is.
	Busy func() int
	// Restart ends the process so its service manager starts the new
	// binary. Without one, the updater only reports.
	Restart func()

	mu    sync.Mutex
	state State
}

func (u *Updater) set(f func(*State)) {
	u.mu.Lock()
	defer u.mu.Unlock()
	f(&u.state)
}

// State says whether the host runs the server's version.
func (u *Updater) State() State {
	u.mu.Lock()
	defer u.mu.Unlock()
	s := u.state
	s.Version = u.Version
	if s.State == "" {
		s.State = "checking"
	}
	return s
}

func (u *Updater) get(ctx context.Context, path string) (*http.Response, error) {
	req, _ := http.NewRequestWithContext(ctx, "GET", "http://factory.internal"+path, nil)
	res, err := u.Fetch.RoundTrip(req)
	if err != nil {
		return nil, err
	}
	if res.StatusCode != 200 {
		b, _ := io.ReadAll(io.LimitReader(res.Body, 1024))
		res.Body.Close()
		return nil, fmt.Errorf("%s: %s", res.Status, strings.TrimSpace(string(b)))
	}
	return res, nil
}

// errNotOffered is a server too old to hand out its binary.
var errNotOffered = errors.New("the server does not offer its binary")

// Once checks the binary and, when the server's differs, puts it in
// place. It reports whether a restart is due.
func (u *Updater) Once(ctx context.Context) (bool, error) {
	now := time.Now().UTC()
	path, have := Self()
	res, err := u.get(ctx, Path+"/id")
	if err != nil {
		u.set(func(s *State) { s.State, s.Error, s.Checked = "failed", "asking the server: "+err.Error(), &now })
		return false, err
	}
	var want Binary
	err = json.NewDecoder(res.Body).Decode(&want)
	res.Body.Close()
	if err != nil || want.Sum == "" {
		u.set(func(s *State) { s.State, s.Error, s.Checked = "failed", errNotOffered.Error(), &now })
		return false, errNotOffered
	}
	if want.Sum == have.Sum {
		u.set(func(s *State) { *s = State{Want: want.Version, State: "ok", Checked: &now} })
		return false, nil
	}
	if u.Restart == nil {
		u.set(func(s *State) {
			*s = State{Want: want.Version, State: "manual", Checked: &now,
				Error: "the server runs another version; this host does not run as a service, so replace its binary by hand"}
		})
		return false, nil
	}
	// Already in place, from a check before: only the restart is due.
	if sum, _, _ := sumFile(path); sum == want.Sum {
		u.set(func(s *State) { *s = State{Want: want.Version, State: "waiting", Checked: &now} })
		return true, nil
	}
	u.set(func(s *State) { *s = State{Want: want.Version, State: "loading", Checked: &now} })
	if err := u.fetch(ctx, path, want); err != nil {
		u.set(func(s *State) { s.State, s.Error = "failed", err.Error() })
		return false, err
	}
	u.set(func(s *State) { s.State = "waiting" })
	return true, nil
}

// fetch loads the server's binary next to path, checks it, and renames it
// over path. The running process keeps its own copy until it ends.
func (u *Updater) fetch(ctx context.Context, path string, want Binary) error {
	res, err := u.get(ctx, Path)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	return place(path, res.Body, want.Sum)
}

// place writes body next to path, checks its SHA-256 against sum, and
// renames it over path. On any failure path stays as it was.
func place(path string, body io.Reader, sum string) error {
	tmp := path + ".update"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755)
	if err != nil {
		return fmt.Errorf("cannot write next to %s: %w", path, err)
	}
	defer os.Remove(tmp) // after a successful rename, there is nothing left to remove
	h := sha256.New()
	_, err = io.Copy(io.MultiWriter(f, h), body)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return fmt.Errorf("loading the binary: %w", err)
	}
	if got := hex.EncodeToString(h.Sum(nil)); got != sum {
		return fmt.Errorf("the loaded binary has checksum %s, not %s", got, sum)
	}
	if err := os.Rename(tmp, path); err != nil {
		return fmt.Errorf("replacing %s: %w", path, err)
	}
	return nil
}

// Run checks at once, then every interval, sooner after a failure. When
// the binary is replaced, it waits for the host's sandboxes to finish
// their turns and restarts.
func (u *Updater) Run(ctx context.Context, every time.Duration) {
	wait := time.Duration(0)
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		wait = every
		due, err := u.Once(ctx)
		if errors.Is(err, errNotOffered) {
			wait = time.Hour
		} else if err != nil {
			wait = time.Minute
		}
		if !due {
			continue
		}
		for u.Busy != nil && u.Busy() > 0 {
			select {
			case <-ctx.Done():
				return
			case <-time.After(15 * time.Second):
			}
		}
		u.set(func(s *State) { s.State = "restarting" })
		u.Restart()
		return
	}
}

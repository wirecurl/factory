package host

import (
	"bufio"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"sync"
	"time"

	"factory/internal/event"
)

// Run states.
const (
	StateRunning     = "running"     // a sandbox is working on a turn
	StateWaiting     = "waiting"     // a turn is in progress and the agent waits for a person
	StateIdle        = "idle"        // no sandbox; work state kept on volumes
	StateFailed      = "failed"      // last turn failed; work state kept
	StateInterrupted = "interrupted" // sandbox vanished mid-turn; work state kept
	StateExpired     = "expired"     // work state removed; only the event log remains
)

// Run is the durable record of one run. The run is its work state (two
// volumes) plus its event log; sandboxes come and go underneath it.
type Run struct {
	ID         string `json:"id"`
	Owner      string `json:"owner"`
	Image      string `json:"image"`
	Runtime    string `json:"runtime"`
	State      string `json:"state"`
	SessionID  string `json:"sessionId,omitempty"`
	Title      string `json:"title,omitempty"`
	Turns      int    `json:"turns"`
	Container  string `json:"container,omitempty"`
	WorkVolume string `json:"workVolume"`
	HomeVolume string `json:"homeVolume"`
	// DockerVolume holds the images, containers and their data of the
	// sandbox's own Docker, for runs on DockerRuntime. It is made with the
	// first such sandbox.
	DockerVolume string `json:"dockerVolume,omitempty"`
	// Keep is how long the work state stays after the last turn.
	Keep Duration `json:"keep"`
	// IdleTimeout overrides the host setting for this run when set.
	IdleTimeout *Duration `json:"idleTimeout,omitempty"`
	// Config holds the agent options chosen for this run, by option id.
	Config map[string]string `json:"config,omitempty"`
	// Host is the host the run's work state lives on. Only the central
	// server's copy of the record has it.
	Host string `json:"host,omitempty"`
	// PreviewKey is the secret part of the addresses the sandbox's ports are
	// published at. It stays the same across sandboxes.
	PreviewKey string `json:"previewKey,omitempty"`
	// Credential is the id of the credential the central server lends the
	// run's agent; Env holds what the agent gets instead of it.
	Credential string            `json:"credential,omitempty"`
	Env        map[string]string `json:"env,omitempty"`
	// Profile is the agent profile the run started from.
	Profile string `json:"profile,omitempty"`
	// Roles are the agents beside the worker that take part, as role to
	// profile id, such as an advisor.
	Roles map[string]string `json:"roles,omitempty"`
	// Kit holds the files the agent gets as managed settings, by path.
	Kit map[string]string `json:"kit,omitempty"`
	// Advisor reviews the work after turns; AdvisorSession is its agent
	// session, continued in every sandbox; Nits are its smaller notes,
	// waiting for the next message from a person.
	Advisor *event.Advisor `json:"advisor,omitempty"`
	// Source is where the run came from, such as a ticket, when the caller
	// said so.
	Source *Source `json:"source,omitempty"`
	// Repo is the GitHub repository the work directory is a clone of.
	Repo *Repo `json:"repo,omitempty"`
	// Services are how to start the servers whose ports the run publishes,
	// so a woken sandbox can serve its preview again.
	Services []Service `json:"services,omitempty"`
	// WakeOnVisit overrides the host setting for this run when set: opening
	// a preview of the sleeping sandbox wakes it and starts its services.
	WakeOnVisit    *bool      `json:"wakeOnVisit,omitempty"`
	AdvisorSession string     `json:"advisorSession,omitempty"`
	Nits           []string   `json:"nits,omitempty"`
	Created        time.Time  `json:"created"`
	Updated        time.Time  `json:"updated"`
	ExpiresAt      *time.Time `json:"expiresAt,omitempty"`
	ExpiredWhy     string     `json:"expiredWhy,omitempty"`

	// AdvisorSaid are the advisor's latest notes, so that a fresh advisor
	// session knows what was said already. AdvisorTokens estimates what its
	// current session was sent, for agents that do not report their context.
	AdvisorSaid   []string `json:"advisorSaid,omitempty"`
	AdvisorTokens int      `json:"advisorTokens,omitempty"`
}

// copy returns the record with its own Config, so a caller can read it while
// the sandbox goes on changing the original.
// Source is the system and item a run was started from.
type Source struct {
	Name string `json:"name"`          // the system, e.g. a ticket tracker
	Ref  string `json:"ref,omitempty"` // its item, e.g. OP-037
	URL  string `json:"url,omitempty"`
}

// Repo is a run's repository and branch.
type Repo struct {
	Name string `json:"name"` // owner/name on GitHub
	// Base is the branch the work starts from; empty means the
	// repository's default branch until the clone tells which it is.
	Base   string `json:"base,omitempty"`
	Branch string `json:"branch"` // the run's own branch
	// Commit is where the base stood when the run cloned it.
	Commit string `json:"commit,omitempty"`
	// Author is who the run's commits are by.
	Author *Author `json:"author,omitempty"`
	// PullRequest is the one opened from the run's branch.
	PullRequest *PullRequest `json:"pullRequest,omitempty"`
}

// Author is a name and address for commits.
type Author struct {
	Name  string `json:"name"`
	Email string `json:"email"`
}

// PullRequest is a pull request on GitHub.
type PullRequest struct {
	Number int       `json:"number"`
	URL    string    `json:"url"`
	Title  string    `json:"title"`
	State  string    `json:"state"` // open, closed or merged
	Draft  bool      `json:"draft,omitempty"`
	Opened time.Time `json:"opened"`
	By     string    `json:"by,omitempty"`
}

func (r *Repo) clone() *Repo {
	if r == nil {
		return nil
	}
	c := *r
	if r.Author != nil {
		a := *r.Author
		c.Author = &a
	}
	if r.PullRequest != nil {
		p := *r.PullRequest
		c.PullRequest = &p
	}
	return &c
}

// volumes are the run's work state on Docker volumes.
func (r *Run) volumes() []string {
	vs := []string{r.WorkVolume, r.HomeVolume}
	if r.DockerVolume != "" {
		vs = append(vs, r.DockerVolume)
	}
	return vs
}

func (r *Run) copy() Run {
	c := *r
	c.Repo = r.Repo.clone()
	c.Config = maps.Clone(r.Config)
	c.Env = maps.Clone(r.Env)
	c.Roles = maps.Clone(r.Roles)
	c.Kit = maps.Clone(r.Kit)
	c.Nits = slices.Clone(r.Nits)
	c.AdvisorSaid = slices.Clone(r.AdvisorSaid)
	c.Services = slices.Clone(r.Services)
	if r.WakeOnVisit != nil {
		w := *r.WakeOnVisit
		c.WakeOnVisit = &w
	}
	if r.Advisor != nil {
		a := *r.Advisor
		a.Config = maps.Clone(r.Advisor.Config)
		c.Advisor = &a
	}
	return c
}

type Store struct {
	Dir string
	// Changed, when set, is told the id of every run whose record or event
	// log changed. It must not block.
	Changed func(runID string)
}

func (s Store) changed(id string) {
	if s.Changed != nil {
		s.Changed(id)
	}
}

func (s Store) runDir(id string) string     { return filepath.Join(s.Dir, "runs", id) }
func (s Store) EventsPath(id string) string { return filepath.Join(s.runDir(id), "events.jsonl") }
func (s Store) LogPath(id string) string    { return filepath.Join(s.runDir(id), "runner.log") }

// AttachmentPath is where a picture sent to the run is kept. Attachments
// belong to the event log and stay when the work state expires.
func (s Store) AttachmentPath(id, name string) string {
	return filepath.Join(s.runDir(id), "attachments", name)
}

func NewRunID() string {
	b := make([]byte, 3)
	_, _ = rand.Read(b)
	return time.Now().UTC().Format("20060102-150405") + "-" + hex.EncodeToString(b)
}

func (s Store) Load(id string) (*Run, error) {
	b, err := os.ReadFile(filepath.Join(s.runDir(id), "run.json"))
	if err != nil {
		return nil, err
	}
	var r Run
	return &r, json.Unmarshal(b, &r)
}

// Save writes the record atomically and marks it as updated now.
func (s Store) Save(r *Run) error {
	r.Updated = time.Now().UTC()
	return s.Put(r)
}

// Put writes the record as it is, keeping its time of update, as for a copy
// of a record kept elsewhere.
func (s Store) Put(r *Run) error {
	if err := os.MkdirAll(s.runDir(r.ID), 0o700); err != nil {
		return err
	}
	b, _ := json.MarshalIndent(r, "", "  ")
	tmp := filepath.Join(s.runDir(r.ID), "run.json.tmp")
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, filepath.Join(s.runDir(r.ID), "run.json")); err != nil {
		return err
	}
	s.changed(r.ID)
	return nil
}

func (s Store) List() ([]*Run, error) {
	entries, err := os.ReadDir(filepath.Join(s.Dir, "runs"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var runs []*Run
	for _, e := range entries {
		if r, err := s.Load(e.Name()); err == nil {
			runs = append(runs, r)
		}
	}
	sort.Slice(runs, func(i, j int) bool { return runs[i].Created.Before(runs[j].Created) })
	return runs, nil
}

// EventCount is how many events the run's log holds.
func (s Store) EventCount(id string) int64 { return s.eventCount(id) }

// eventCount returns how many events the run's log holds, which is also the
// next sequence number. Counting the file keeps Seq correct after a crash.
// A last line without its end is not an event yet.
func (s Store) eventCount(id string) int64 {
	f, err := os.Open(s.EventsPath(id))
	if err != nil {
		return 0
	}
	defer f.Close()
	n, _ := countLines(f)
	return n
}

// countLines counts the complete lines of a log that hold something, and
// says where the last complete line ends.
func countLines(r io.Reader) (n, end int64) {
	br := bufio.NewReaderSize(r, 1<<20)
	var pos int64
	for {
		line, err := br.ReadBytes('\n')
		pos += int64(len(line))
		if err != nil {
			return n, end
		}
		end = pos
		if len(line) > 1 {
			n++
		}
	}
}

// OpenLog opens a run's event log to add to it and returns the seq of the
// next event. A crash in the middle of a write can leave a last line
// without its end. It is completed when it holds the whole next event and
// cut off otherwise, so the next event starts on a line of its own and the
// seq stays gapless.
func (s Store) OpenLog(id string) (*os.File, int64, error) {
	if err := os.MkdirAll(s.runDir(id), 0o700); err != nil {
		return nil, 0, err
	}
	f, err := os.OpenFile(s.EventsPath(id), os.O_CREATE|os.O_RDWR|os.O_APPEND, 0o600)
	if err != nil {
		return nil, 0, err
	}
	n, err := repairLog(f)
	if err != nil {
		f.Close()
		return nil, 0, fmt.Errorf("event log of run %s: %w", id, err)
	}
	return f, n, nil
}

func repairLog(f *os.File) (int64, error) {
	st, err := f.Stat()
	if err != nil {
		return 0, err
	}
	n, end := countLines(io.NewSectionReader(f, 0, st.Size()))
	if end == st.Size() {
		return n, nil
	}
	tail := make([]byte, st.Size()-end)
	if _, err := f.ReadAt(tail, end); err != nil {
		return 0, err
	}
	var head struct {
		Seq *int64 `json:"seq"`
	}
	if json.Unmarshal(tail, &head) == nil && head.Seq != nil && *head.Seq == n {
		if _, err := f.Write([]byte{'\n'}); err != nil {
			return 0, err
		}
		return n + 1, nil
	}
	log.Printf("event log %s: cut off %d bytes of an event that was not written whole", f.Name(), len(tail))
	return n, f.Truncate(end)
}

// AppendLog adds whole lines to an event log opened with OpenLog and, with
// sync, makes sure they are on disk before it returns. When that fails it
// cuts off whatever part of them was written, so the log never ends in half
// a line, and the caller must not count them.
func AppendLog(f *os.File, lines []byte, sync bool) error {
	st, err := f.Stat()
	if err != nil {
		return err
	}
	_, err = f.Write(lines)
	if err == nil && sync {
		err = f.Sync()
	}
	if err != nil {
		_ = f.Truncate(st.Size())
	}
	return err
}

// Catalog is what this host last learned about its agent: name, the session
// options it offers, its slash commands, and the subscription limits the
// agent last reported. A caller can offer choices and show usage before a
// run exists.
type Catalog struct {
	Agent struct {
		Name    string `json:"name"`
		Version string `json:"version"`
	} `json:"agent"`
	Options  []event.ConfigOption `json:"options"`
	Commands []event.AgentCommand `json:"commands"`
	// Limits is the payload of the last limits event, as the agent sent it.
	Limits   json.RawMessage `json:"limits,omitempty"`
	LimitsAt time.Time       `json:"limitsAt,omitzero"`
	Updated  time.Time       `json:"updated"`
}

func (s Store) catalogPath() string { return filepath.Join(s.Dir, "agent.json") }

var catalogMu sync.Mutex

// UpdateCatalog changes the stored catalog.
func (s Store) UpdateCatalog(change func(*Catalog)) error {
	catalogMu.Lock()
	defer catalogMu.Unlock()
	c := s.LoadCatalog()
	change(&c)
	return s.saveCatalog(c)
}

// CatalogFrom applies what an event tells about the agent to a catalog. It
// reports whether the event was about the agent.
func CatalogFrom(c *Catalog, e event.Event) bool {
	switch e.Type {
	case event.SessionStarted:
		var d struct {
			Agent struct {
				Name    string `json:"name"`
				Version string `json:"version"`
			} `json:"agent"`
		}
		_ = json.Unmarshal(e.Data, &d)
		c.Agent.Name, c.Agent.Version = d.Agent.Name, d.Agent.Version
	case event.ConfigUpdated:
		var d event.Config
		_ = json.Unmarshal(e.Data, &d)
		c.Options = d.Options
	case event.Commands:
		var d struct {
			Commands []event.AgentCommand `json:"commands"`
		}
		_ = json.Unmarshal(e.Data, &d)
		c.Commands = d.Commands
	case event.Limits:
		c.Limits, c.LimitsAt = e.Data, e.Time
	default:
		return false
	}
	return true
}

func (s Store) LoadCatalog() Catalog {
	c := Catalog{Options: []event.ConfigOption{}, Commands: []event.AgentCommand{}}
	if b, err := os.ReadFile(s.catalogPath()); err == nil {
		_ = json.Unmarshal(b, &c)
	}
	return c
}

func (s Store) saveCatalog(c Catalog) error {
	c.Updated = time.Now().UTC()
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return err
	}
	b, _ := json.MarshalIndent(c, "", "  ")
	tmp := s.catalogPath() + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.catalogPath())
}

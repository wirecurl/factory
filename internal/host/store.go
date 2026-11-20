package host

import (
	"bufio"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"sort"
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
	// Keep is how long the work state stays after the last turn.
	Keep Duration `json:"keep"`
	// IdleTimeout overrides the host setting for this run when set.
	IdleTimeout *Duration `json:"idleTimeout,omitempty"`
	// Config holds the agent options chosen for this run, by option id.
	Config map[string]string `json:"config,omitempty"`
	// PreviewKey is the secret part of the addresses the sandbox's ports are
	// published at. It stays the same across sandboxes.
	PreviewKey string     `json:"previewKey,omitempty"`
	Created    time.Time  `json:"created"`
	Updated    time.Time  `json:"updated"`
	ExpiresAt  *time.Time `json:"expiresAt,omitempty"`
	ExpiredWhy string     `json:"expiredWhy,omitempty"`
}

// copy returns the record with its own Config, so a caller can read it while
// the sandbox goes on changing the original.
func (r *Run) copy() Run {
	c := *r
	c.Config = maps.Clone(r.Config)
	return c
}

type Store struct{ Dir string }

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

// Save writes the record atomically.
func (s Store) Save(r *Run) error {
	r.Updated = time.Now().UTC()
	if err := os.MkdirAll(s.runDir(r.ID), 0o700); err != nil {
		return err
	}
	b, _ := json.MarshalIndent(r, "", "  ")
	tmp := filepath.Join(s.runDir(r.ID), "run.json.tmp")
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(s.runDir(r.ID), "run.json"))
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

// eventCount returns how many events the run's log holds, which is also the
// next sequence number. Counting the file keeps Seq correct after a crash.
func (s Store) eventCount(id string) int64 {
	f, err := os.Open(s.EventsPath(id))
	if err != nil {
		return 0
	}
	defer f.Close()
	var n int64
	br := bufio.NewReaderSize(f, 1<<20)
	for {
		line, err := br.ReadBytes('\n')
		if len(line) > 1 {
			n++
		}
		if err != nil {
			return n
		}
	}
}

// Catalog is what this host last learned about its agent: name, the session
// options it offers, and its slash commands. A caller can offer choices
// before a run exists.
type Catalog struct {
	Agent struct {
		Name    string `json:"name"`
		Version string `json:"version"`
	} `json:"agent"`
	Options  []event.ConfigOption `json:"options"`
	Commands []event.AgentCommand `json:"commands"`
	Updated  time.Time            `json:"updated"`
}

func (s Store) catalogPath() string { return filepath.Join(s.Dir, "agent.json") }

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

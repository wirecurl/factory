// Package fleet is the central server's view of its hosts: which hosts may
// connect, how they join, what their connections look like right now, and
// which host each run lives on. It keeps a copy of every run record and the
// full event log of every run, mirrored from the hosts, and passes each
// action on to the host the run lives on.
package fleet

import (
	"context"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"factory/internal/event"
	"factory/internal/host"
	"factory/internal/hostapi"
	"factory/internal/link"
)

// Host is the server's record of one host.
type Host struct {
	ID              string     `json:"id"`
	Name            string     `json:"name"`
	Local           bool       `json:"local,omitempty"` // runs inside the server's own process
	Created         time.Time  `json:"created"`
	CertSerial      string     `json:"certSerial"`
	CertFingerprint string     `json:"certFingerprint"`
	CertExpires     time.Time  `json:"certExpires"`
	Removed         *time.Time `json:"removed,omitempty"`
	RemovedWhy      string     `json:"removedWhy,omitempty"`
	LastSeen        *time.Time `json:"lastSeen,omitempty"`
}

// LinkEvent is one entry in the connection log.
type LinkEvent struct {
	Time   time.Time `json:"time"`
	Host   string    `json:"host,omitempty"`
	Kind   string    `json:"kind,omitempty"`
	What   string    `json:"what"`
	Detail string    `json:"detail,omitempty"`
}

// SyncStatus is how the mirroring of a host's runs stands.
type SyncStatus struct {
	State     string    `json:"state"` // off, starting, live, retrying
	Since     time.Time `json:"since"`
	Runs      int       `json:"runs"`
	Events    int64     `json:"events"` // received in this session
	LastEvent time.Time `json:"lastEvent,omitzero"`
	LastTick  time.Time `json:"lastTick,omitzero"`
	LastError string    `json:"lastError,omitempty"`
}

// Fleet is the server's side of all hosts.
type Fleet struct {
	Store host.Store // the central copy of runs and events
	Dir   string     // hosts, tokens and the authority
	Hub   *link.Hub
	// Ctx bounds background work such as mirroring.
	Ctx context.Context
	// PreviewURL, when set, is the public address of a run's port. Hosts
	// report ports without one; the server knows where it publishes them.
	PreviewURL func(key string, port int) string
	// OnEvent, when set, is told every event as it arrives from a host.
	OnEvent func(event.Event)
	// Advisor makes an advisor profile into what a run's host needs.
	Advisor func(profile string) *event.Advisor
	// Credentials, when set, picks the credential the agent of a run of
	// owner uses: the one with this id, else one the owner may use. It
	// returns the credential's id and the placeholders the agent gets in
	// the sandbox.
	Credentials func(owner, id string) (string, map[string]string, error)
	// Kit, when set, builds the files a run's agent gets as managed
	// settings from its profile (empty: the default worker profile).
	Kit func(profile string) map[string]string
	// Instructions, when set, returns what a run's agent is told besides
	// its profile's instructions, such as its project's.
	Instructions func(runID string) string
	// Project, when set, returns the project a run belongs to ("" for
	// none), whose folder its sandboxes get.
	Project func(runID string) string
	// MCP, when set, returns the MCP servers a run's caller chose for it,
	// without their headers.
	MCP func(runID string) []host.MCPServer

	mu       sync.Mutex
	hosts    map[string]*Host
	tokens   map[string]*Token
	syncs    map[string]*syncer
	infos    map[string]*infoState
	log      []LinkEvent
	nextSeq  map[string]int64 // per run, the next event sequence number expected
	keys     map[string]string
	keysRead bool
	visits   visitGate  // wakes started by visits to previews
	logMu    sync.Mutex // serializes writes to the central event logs

	// Placing sandboxes by memory (room.go) and the queue (queue.go).
	place     placer
	placeMu   sync.Mutex
	placeOnce sync.Once
	mem       *memoryBook
	pending   map[string]map[string]int64 // by host, sandboxes being started
	queue     waitQueue
	// turn, when set, starts a turn in place of the host; for tests.
	turn func(ctx context.Context, hostID, runID string, req hostapi.TurnRequest) (host.Run, error)
}

type syncer struct {
	cancel context.CancelFunc
	status SyncStatus
}

type infoState struct {
	Info  *hostapi.Info
	At    time.Time
	Error string
}

// Open loads the fleet's records and its authority.
func Open(ctx context.Context, store host.Store, dir string) (*Fleet, error) {
	f := &Fleet{Store: store, Dir: dir, Ctx: ctx, hosts: map[string]*Host{}, tokens: map[string]*Token{},
		syncs: map[string]*syncer{}, infos: map[string]*infoState{}, nextSeq: map[string]int64{}}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	ca, err := link.LoadOrCreateCA(filepath.Join(dir, "ca"))
	if err != nil {
		return nil, err
	}
	if b, err := os.ReadFile(f.hostsPath()); err == nil {
		var list []*Host
		if err := json.Unmarshal(b, &list); err != nil {
			return nil, fmt.Errorf("%s: %w", f.hostsPath(), err)
		}
		for _, h := range list {
			f.hosts[h.ID] = h
		}
	}
	f.loadTokens()
	f.Hub = &link.Hub{CA: ca, Registry: f, OnEvent: f.onLinkEvent}
	f.Hub.HTTP = f.JoinHandler()
	go f.runQueue()
	return f, nil
}

func (f *Fleet) hostsPath() string { return filepath.Join(f.Dir, "hosts.json") }

func writeJSON(path string, v any) error {
	b, _ := json.MarshalIndent(v, "", "  ")
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// saveHostsLocked writes the host list. The caller holds f.mu.
func (f *Fleet) saveHostsLocked() error {
	list := make([]*Host, 0, len(f.hosts))
	for _, h := range f.hosts {
		list = append(list, h)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Created.Before(list[j].Created) })
	return writeJSON(f.hostsPath(), list)
}

// Allow lets a host connect if it is known, not removed, and presents the
// certificate it was last given.
func (f *Fleet) Allow(hostID string, cert *x509.Certificate) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	h := f.hosts[hostID]
	switch {
	case h == nil:
		return errors.New("unknown host")
	case h.Removed != nil:
		return fmt.Errorf("this host was removed %s", h.Removed.Format(time.RFC3339))
	case h.CertSerial != cert.SerialNumber.Text(16):
		return errors.New("this certificate was replaced by a newer one")
	}
	return nil
}

// AddLocal registers the host inside the server's own process and returns
// its identity.
func (f *Fleet) AddLocal(name, server, dir string) (*link.Identity, error) {
	id, err := link.IssueLocal(f.Hub.CA, "local", name, server, dir)
	if err != nil {
		return nil, err
	}
	cert, err := id.Leaf()
	if err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	h := f.hosts["local"]
	if h == nil {
		h = &Host{ID: "local", Created: time.Now().UTC()}
		f.hosts["local"] = h
	}
	h.Name, h.Local = name, true
	h.CertSerial, h.CertFingerprint, h.CertExpires = cert.SerialNumber.Text(16), link.Fingerprint(cert), cert.NotAfter.UTC()
	h.Removed, h.RemovedWhy = nil, ""
	return id, f.saveHostsLocked()
}

func (f *Fleet) addLog(e LinkEvent) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.log = append(f.log, e)
	if len(f.log) > 500 {
		f.log = f.log[len(f.log)-500:]
	}
}

func (f *Fleet) onLinkEvent(hostID, kind, what, detail string) {
	now := time.Now().UTC()
	f.addLog(LinkEvent{Time: now, Host: hostID, Kind: kind, What: what, Detail: detail})
	if hostID == "" || kind != link.KindControl {
		return
	}
	f.mu.Lock()
	if h := f.hosts[hostID]; h != nil {
		h.LastSeen = &now
		_ = f.saveHostsLocked()
	}
	f.mu.Unlock()
	switch what {
	case "connected":
		f.startSync(hostID)
	case "closed":
		f.stopSync(hostID)
	}
}

// Client returns a client for a host.
func (f *Fleet) Client(hostID string) *hostapi.Client {
	return &hostapi.Client{Host: hostID, HTTP: &http.Client{Transport: f.Hub.Transport(hostID)}}
}

func (f *Fleet) startSync(hostID string) {
	ctx, cancel := context.WithCancel(f.Ctx)
	f.mu.Lock()
	if old := f.syncs[hostID]; old != nil {
		old.cancel()
	}
	s := &syncer{cancel: cancel, status: SyncStatus{State: "starting", Since: time.Now().UTC()}}
	f.syncs[hostID] = s
	f.mu.Unlock()
	go f.mirror(ctx, hostID, s)
	go f.watchInfo(ctx, hostID)
}

func (f *Fleet) stopSync(hostID string) {
	f.mu.Lock()
	if s := f.syncs[hostID]; s != nil {
		s.cancel()
		s.status.State, s.status.Since = "off", time.Now().UTC()
	}
	f.mu.Unlock()
}

func (f *Fleet) setSync(s *syncer, change func(*SyncStatus)) {
	f.mu.Lock()
	change(&s.status)
	f.mu.Unlock()
}

// mirror follows a host's runs and events until ctx ends, starting over
// after an error.
func (f *Fleet) mirror(ctx context.Context, hostID string, s *syncer) {
	c := f.Client(hostID)
	if err := c.PutSettings(ctx, f.Store.LoadSettings()); err != nil && ctx.Err() == nil {
		f.addLog(LinkEvent{Time: time.Now().UTC(), Host: hostID, What: "settings not delivered", Detail: err.Error()})
	}
	for ctx.Err() == nil {
		have := f.have(hostID)
		f.setSync(s, func(st *SyncStatus) { st.State, st.Since, st.Runs = "live", time.Now().UTC(), len(have) })
		err := c.Sync(ctx, have, func(item hostapi.SyncItem) error { return f.take(hostID, s, item) })
		if ctx.Err() != nil {
			return
		}
		f.setSync(s, func(st *SyncStatus) { st.State, st.Since, st.LastError = "retrying", time.Now().UTC(), err.Error() })
		f.addLog(LinkEvent{Time: time.Now().UTC(), Host: hostID, What: "sync interrupted", Detail: err.Error()})
		select {
		case <-ctx.Done():
			return
		case <-time.After(2 * time.Second):
		}
	}
}

// have lists, for each run of the host, the next event the server needs.
func (f *Fleet) have(hostID string) map[string]int64 {
	have := map[string]int64{}
	runs, _ := f.Store.List()
	for _, r := range runs {
		if r.Host == hostID {
			have[r.ID] = f.Store.NextSeq(r.ID)
		}
	}
	return have
}

// take stores one item of a host's sync stream.
func (f *Fleet) take(hostID string, s *syncer, item hostapi.SyncItem) error {
	switch item.Type {
	case "tick":
		f.setSync(s, func(st *SyncStatus) { st.LastTick = item.Time })
	case "run":
		if item.Run == nil {
			return nil
		}
		r := *item.Run
		if cur, err := f.Store.Load(r.ID); err == nil && cur.Host != "" && cur.Host != hostID {
			return fmt.Errorf("run %s belongs to host %s, not %s", r.ID, cur.Host, hostID)
		}
		r.Host = hostID
		if err := f.Store.Put(&r); err != nil {
			return err
		}
		f.mu.Lock()
		if f.keys != nil && r.PreviewKey != "" {
			f.keys[r.PreviewKey] = r.ID
		}
		f.mu.Unlock()
	case "event":
		e := item.Event
		if e == nil {
			return nil
		}
		if e.Type == event.PreviewPorts {
			f.addURLs(e)
		}
		if err := f.appendEvent(e); err != nil {
			return err
		}
		if f.OnEvent != nil {
			f.OnEvent(*e)
		}
		if e.Type == event.SandboxStopped {
			f.learnFrom(e)
		}
		if queueKicks[e.Type] {
			f.kickQueue()
		}
		f.setSync(s, func(st *SyncStatus) { st.Events++; st.LastEvent = time.Now().UTC() })
		var c host.Catalog
		if host.CatalogFrom(&c, *e) {
			_ = f.Store.UpdateCatalog(func(cat *host.Catalog) { host.CatalogFrom(cat, *e) })
		}
	}
	return nil
}

// addURLs fills in the public addresses of a preview.ports event.
func (f *Fleet) addURLs(e *event.Event) {
	run, err := f.Store.Load(e.Run)
	if err != nil || f.PreviewURL == nil || run.PreviewKey == "" {
		return
	}
	var d struct {
		Ports []event.Port `json:"ports"`
	}
	if json.Unmarshal(e.Data, &d) != nil {
		return
	}
	for i := range d.Ports {
		d.Ports[i].URL = f.PreviewURL(run.PreviewKey, d.Ports[i].Port)
	}
	if d.Ports == nil {
		d.Ports = []event.Port{}
	}
	e.Data, _ = json.Marshal(d)
}

// appendEvent adds an event to the central log if it is the next one.
func (f *Fleet) appendEvent(e *event.Event) error {
	f.logMu.Lock()
	defer f.logMu.Unlock()
	next, ok := f.nextSeq[e.Run]
	if !ok {
		next = f.Store.NextSeq(e.Run)
	}
	switch {
	case e.Seq < next:
		return nil // already here
	case e.Seq > next && !e.Truncated:
		return fmt.Errorf("run %s: event %d arrived, %d expected", e.Run, e.Seq, next)
	}
	if err := os.MkdirAll(filepath.Dir(f.Store.EventsPath(e.Run)), 0o700); err != nil {
		return err
	}
	out, err := os.OpenFile(f.Store.EventsPath(e.Run), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	b, _ := json.Marshal(e)
	_, err = out.Write(append(b, '\n'))
	out.Close()
	if err != nil {
		return err
	}
	f.nextSeq[e.Run] = e.Seq + 1
	return nil
}

// watchInfo asks a connected host how it is doing, every ten seconds.
func (f *Fleet) watchInfo(ctx context.Context, hostID string) {
	c := f.Client(hostID)
	for {
		ictx, cancel := context.WithTimeout(ctx, 8*time.Second)
		in, err := c.Info(ictx)
		cancel()
		if ctx.Err() != nil {
			return
		}
		f.mu.Lock()
		st := f.infos[hostID]
		if st == nil {
			st = &infoState{}
			f.infos[hostID] = st
		}
		if err != nil {
			st.Error = err.Error()
		} else {
			st.Info, st.At, st.Error = &in, time.Now().UTC(), ""
		}
		f.mu.Unlock()
		select {
		case <-ctx.Done():
			return
		case <-time.After(10 * time.Second):
		}
	}
}

// Remove stops a host from connecting and closes its connections. Its runs
// stay in the server's records but can no longer continue.
func (f *Fleet) Remove(hostID, why string) error {
	f.mu.Lock()
	h := f.hosts[hostID]
	if h == nil {
		f.mu.Unlock()
		return errors.New("no such host")
	}
	if h.Local {
		f.mu.Unlock()
		return errors.New("the server's own host cannot be removed")
	}
	now := time.Now().UTC()
	h.Removed, h.RemovedWhy = &now, why
	err := f.saveHostsLocked()
	f.mu.Unlock()
	f.Hub.Disconnect(hostID)
	f.addLog(LinkEvent{Time: now, Host: hostID, What: "removed", Detail: why})
	return err
}

// HostView is everything known about a host at one moment.
type HostView struct {
	Host
	Connected bool              `json:"connected"`
	Conns     []link.ConnStatus `json:"conns"`
	Sync      SyncStatus        `json:"sync"`
	Info      *hostapi.Info     `json:"info,omitempty"`
	InfoAt    time.Time         `json:"infoAt,omitzero"`
	InfoError string            `json:"infoError,omitempty"`
	Runs      int               `json:"runs"`
}

// Hosts returns every host with its live state.
func (f *Fleet) Hosts() []HostView {
	conns := f.Hub.Status()
	runs, _ := f.Store.List()
	perHost := map[string]int{}
	for _, r := range runs {
		perHost[r.Host]++
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]HostView, 0, len(f.hosts))
	for _, h := range f.hosts {
		v := HostView{Host: *h, Conns: conns[h.ID], Runs: perHost[h.ID], Sync: SyncStatus{State: "off"}}
		if v.Conns == nil {
			v.Conns = []link.ConnStatus{}
		}
		for _, c := range v.Conns {
			if c.Kind == link.KindControl {
				v.Connected = true
			}
		}
		if s := f.syncs[h.ID]; s != nil {
			v.Sync = s.status
		}
		if st := f.infos[h.ID]; st != nil {
			v.Info, v.InfoAt, v.InfoError = st.Info, st.At, st.Error
		}
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Local != out[j].Local {
			return out[i].Local
		}
		return out[i].Created.Before(out[j].Created)
	})
	return out
}

// Log returns the connection log, newest last, optionally for one host.
func (f *Fleet) Log(hostID string) []LinkEvent {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := []LinkEvent{}
	for _, e := range f.log {
		if hostID == "" || e.Host == hostID {
			out = append(out, e)
		}
	}
	return out
}

func tokenHash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// logf is for problems that have no caller to report to.
var logf = log.Printf

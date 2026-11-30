// Package hooks tells other systems what happens in runs: a ticket system
// that started a run learns when it waits for someone, ends or fails.
// Each delivery is a signed JSON POST, retried a few times, and recorded.
//
// Deliveries are best effort: those still queued are lost when the server
// restarts, one is dropped when too many wait at once, and they may arrive
// out of order. The run in a payload is described when it is sent, so it
// may be newer than the event. A delivery names the event's seq; the run's
// event log is the truth, and a receiver catches up from it.
package hooks

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"factory/internal/egress"
	"factory/internal/event"
)

// EventInfo is an event a hook can be told about.
type EventInfo struct {
	ID   string `json:"id"`
	Text string `json:"text"`
}

// Events are the events hooks can subscribe to.
var Events = []EventInfo{
	{"run.created", "A run starts"},
	{"run.waiting", "The agent waits for a person: a permission or a question"},
	{"turn.completed", "A turn ends"},
	{"turn.failed", "A turn fails"},
	{"advisor.notes", "The advisor has notes on a turn"},
	{"git.pushed", "The run's branch is pushed to GitHub, by a person or the agent"},
	{"pull_request.opened", "A pull request is opened from the run's branch"},
	{"run.expired", "The run's work state is removed; its record and event log stay"},
}

// kind maps a run event to the hook event it is, or "".
func kind(t string) string {
	switch t {
	case event.RunCreated, event.TurnCompleted, event.TurnFailed:
		return t
	case event.PermissionAsked, event.QuestionAsked:
		return "run.waiting"
	case event.AdvisorNotes, event.GitPushed, event.PullRequestOpened, event.RunExpired:
		return t
	}
	return ""
}

// Hook is a place to tell.
type Hook struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	URL       string    `json:"url"`
	Secret    string    `json:"secret,omitempty"`
	Events    []string  `json:"events"`
	Active    bool      `json:"active"`
	Created   time.Time `json:"created"`
	CreatedBy string    `json:"createdBy,omitempty"`
}

// Delivery is one attempt to tell a hook.
type Delivery struct {
	ID      string    `json:"id"`
	Hook    string    `json:"hook"`
	Event   string    `json:"event"`
	Run     string    `json:"run,omitempty"`
	At      time.Time `json:"at"`
	Attempt int       `json:"attempt"`
	Status  int       `json:"status,omitempty"`
	Error   string    `json:"error,omitempty"`
	Ms      int64     `json:"ms"`
}

// Payload is what a hook receives.
type Payload struct {
	ID    string `json:"id"`
	Event string `json:"event"`
	// Seq and Type are the event's place in the run's log and its own
	// type, such as permission.requested for run.waiting. A ping has
	// neither.
	Seq  *int64          `json:"seq,omitempty"`
	Type string          `json:"type,omitempty"`
	Time time.Time       `json:"time"`
	Run  map[string]any  `json:"run,omitempty"`
	Data json.RawMessage `json:"data,omitempty"`
}

// DeliveryID names the delivery of a run's event to a hook. It is the same
// every time, so a receiver can tell a delivery it has seen.
func DeliveryID(hook, run string, seq int64) string {
	return fmt.Sprintf("d-%s-%s-%d", hook, run, seq)
}

// Store keeps hooks in a file and delivers to them.
type Store struct {
	path string
	// Run describes a run for a payload: id, title, state, owner, its
	// source and the address of its page.
	Run func(id string) map[string]any
	// Dial, when set, replaces the dialer, for tests.
	Dial func(ctx context.Context, network, addr string) (net.Conn, error)

	mu         sync.Mutex
	hooks      []*Hook
	deliveries []Delivery
	once       sync.Once
	queue      chan job
	client     *http.Client
}

type job struct {
	hook    Hook
	payload Payload
	run     string // described when sent, not when queued
}

const keepDeliveries = 300

// Open loads the hooks in path.
func Open(path string) (*Store, error) {
	s := &Store{path: path}
	b, err := os.ReadFile(path)
	if err == nil {
		if err := json.Unmarshal(b, &s.hooks); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	return s, nil
}

func (s *Store) saveLocked() error {
	b, _ := json.MarshalIndent(s.hooks, "", "  ")
	return os.WriteFile(s.path, b, 0o600)
}

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func check(raw string, events []string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return "", errors.New("the address must be an http or https URL")
	}
	if len(events) == 0 {
		return "", errors.New("choose at least one event")
	}
	for _, e := range events {
		if !slices.ContainsFunc(Events, func(x EventInfo) bool { return x.ID == e }) {
			return "", fmt.Errorf("unknown event %q", e)
		}
	}
	return u.String(), nil
}

// List returns the hooks without their secrets.
func (s *Store) List() []Hook {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []Hook{}
	for _, h := range s.hooks {
		c := *h
		c.Secret = ""
		out = append(out, c)
	}
	return out
}

// Add makes a hook and returns it with its signing secret, shown once.
func (s *Store) Add(name, rawURL string, events []string, by string) (Hook, error) {
	u, err := check(rawURL, events)
	if err != nil {
		return Hook{}, err
	}
	name = strings.TrimSpace(name)
	if name == "" {
		name = u
	}
	h := &Hook{ID: "h-" + randomHex(6), Name: name, URL: u, Secret: "whsec_" + randomHex(24), Events: events, Active: true,
		Created: time.Now().UTC(), CreatedBy: by}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.hooks = append(s.hooks, h)
	return *h, s.saveLocked()
}

// ErrNotFound means there is no such hook.
var ErrNotFound = errors.New("no such webhook")

// Update changes a hook's name, address, events or whether it is active.
func (s *Store) Update(id string, name, rawURL *string, events []string, active *bool) (Hook, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := slices.IndexFunc(s.hooks, func(h *Hook) bool { return h.ID == id })
	if i < 0 {
		return Hook{}, ErrNotFound
	}
	h := *s.hooks[i]
	if name != nil && strings.TrimSpace(*name) != "" {
		h.Name = strings.TrimSpace(*name)
	}
	if rawURL != nil {
		h.URL = *rawURL
	}
	if events != nil {
		h.Events = events
	}
	if active != nil {
		h.Active = *active
	}
	u, err := check(h.URL, h.Events)
	if err != nil {
		return Hook{}, err
	}
	h.URL = u
	*s.hooks[i] = h
	h.Secret = ""
	return h, s.saveLocked()
}

// Remove deletes a hook.
func (s *Store) Remove(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := len(s.hooks)
	s.hooks = slices.DeleteFunc(s.hooks, func(h *Hook) bool { return h.ID == id })
	if len(s.hooks) == n {
		return ErrNotFound
	}
	return s.saveLocked()
}

// Deliveries lists recent deliveries, newest first, of one hook or all.
func (s *Store) Deliveries(hook string) []Delivery {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []Delivery{}
	for i := len(s.deliveries) - 1; i >= 0; i-- {
		if hook == "" || s.deliveries[i].Hook == hook {
			out = append(out, s.deliveries[i])
		}
	}
	return out
}

// publicOnly lets deliveries reach only public addresses, so a hook cannot
// be pointed at the server's own network.
func publicOnly(_, address string, _ syscall.RawConn) error {
	ap, err := netip.ParseAddrPort(address)
	if err != nil || !egress.Public(ap.Addr()) {
		return errors.New("the webhook's address is not a public one")
	}
	return nil
}

func (s *Store) start() {
	s.once.Do(func() {
		dial := s.Dial
		if dial == nil {
			dial = (&net.Dialer{Timeout: 10 * time.Second, Control: publicOnly}).DialContext
		}
		s.client = &http.Client{Timeout: 15 * time.Second, Transport: &http.Transport{DialContext: dial, Proxy: nil},
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		s.queue = make(chan job, 1000)
		go s.work()
	})
}

// Event passes a run event on to the hooks that want it, once for each
// time it is called: the caller calls it once per event of the log.
func (s *Store) Event(e event.Event) {
	k := kind(e.Type)
	if k == "" {
		return
	}
	s.mu.Lock()
	var want []Hook
	for _, h := range s.hooks {
		if h.Active && slices.Contains(h.Events, k) {
			want = append(want, *h)
		}
	}
	s.mu.Unlock()
	if len(want) == 0 {
		return
	}
	s.start()
	seq := e.Seq
	p := Payload{Event: k, Seq: &seq, Type: e.Type, Time: e.Time, Data: e.Data}
	for _, h := range want {
		p.ID = DeliveryID(h.ID, e.Run, e.Seq)
		select {
		case s.queue <- job{h, p, e.Run}:
		default: // too much at once; this one is dropped
		}
	}
}

// Test sends a ping to a hook and waits for the answer.
func (s *Store) Test(id string) (Delivery, error) {
	s.mu.Lock()
	i := slices.IndexFunc(s.hooks, func(h *Hook) bool { return h.ID == id })
	var h Hook
	if i >= 0 {
		h = *s.hooks[i]
	}
	s.mu.Unlock()
	if i < 0 {
		return Delivery{}, ErrNotFound
	}
	s.start()
	return s.deliver(h, Payload{ID: "d-" + randomHex(8), Event: "ping", Time: time.Now().UTC()}, 1), nil
}

// Signature is how a receiver checks a delivery: the hex HMAC-SHA256 of
// the body with the hook's secret, sent as X-Factory-Signature:
// sha256=<hex>.
func Signature(secret string, body []byte) string {
	m := hmac.New(sha256.New, []byte(secret))
	m.Write(body)
	return "sha256=" + hex.EncodeToString(m.Sum(nil))
}

func (s *Store) deliver(h Hook, p Payload, attempt int) Delivery {
	body, _ := json.Marshal(p)
	d := Delivery{ID: p.ID, Hook: h.ID, Event: p.Event, At: time.Now().UTC(), Attempt: attempt}
	if p.Run != nil {
		d.Run, _ = p.Run["id"].(string)
	}
	req, err := http.NewRequest("POST", h.URL, bytes.NewReader(body))
	if err == nil {
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("User-Agent", "Factory-Webhook")
		req.Header.Set("X-Factory-Event", p.Event)
		req.Header.Set("X-Factory-Delivery", p.ID)
		if p.Seq != nil {
			req.Header.Set("X-Factory-Seq", strconv.FormatInt(*p.Seq, 10))
		}
		req.Header.Set("X-Factory-Signature", Signature(h.Secret, body))
		var res *http.Response
		start := time.Now()
		res, err = s.client.Do(req)
		d.Ms = time.Since(start).Milliseconds()
		if err == nil {
			_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 1<<16))
			res.Body.Close()
			d.Status = res.StatusCode
			if res.StatusCode >= 300 {
				err = fmt.Errorf("answered %s", res.Status)
			}
		}
	}
	if err != nil {
		d.Error = err.Error()
	}
	s.mu.Lock()
	s.deliveries = append(s.deliveries, d)
	if len(s.deliveries) > keepDeliveries {
		s.deliveries = s.deliveries[len(s.deliveries)-keepDeliveries:]
	}
	s.mu.Unlock()
	return d
}

// Settle is how long a delivery waits for the run's record to catch up.
var Settle = 1500 * time.Millisecond

// Backoff is the wait before each further attempt.
var Backoff = []time.Duration{5 * time.Second, 30 * time.Second, 2 * time.Minute}

func (s *Store) work() {
	for j := range s.queue {
		go func(j job) {
			// The run's record arrives from its host just after the event;
			// describing it a moment later gives its new state.
			if s.Run != nil && j.run != "" {
				time.Sleep(Settle)
				j.payload.Run = s.Run(j.run)
			}
			for attempt := 1; ; attempt++ {
				d := s.deliver(j.hook, j.payload, attempt)
				// Retry only when the receiver may take it later.
				if d.Error == "" || (d.Status >= 400 && d.Status < 500 && d.Status != 429) || attempt > len(Backoff) {
					return
				}
				time.Sleep(Backoff[attempt-1])
			}
		}(j)
	}
}

package hooks

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"factory/internal/event"
)

func TestDeliveriesAreSignedFilteredAndRetried(t *testing.T) {
	var mu sync.Mutex
	var got []*http.Request
	var bodies [][]byte
	fails := 1
	recv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		defer mu.Unlock()
		got, bodies = append(got, r), append(bodies, b)
		if fails > 0 {
			fails--
			w.WriteHeader(503)
		}
	}))
	defer recv.Close()
	Backoff, Settle = []time.Duration{10 * time.Millisecond}, time.Millisecond

	s, _ := Open(filepath.Join(t.TempDir(), "hooks.json"))
	// Deliveries go to public addresses only; the test points the dialer at
	// the local receiver.
	s.Dial = func(ctx context.Context, network, _ string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, network, recv.Listener.Addr().String())
	}
	s.Run = func(id string) map[string]any { return map[string]any{"id": id, "title": "Fix it"} }
	if _, err := s.Add("x", "ftp://nope", []string{"turn.completed"}, ""); err == nil {
		t.Fatal("an ftp address was accepted")
	}
	h, err := s.Add("Tickets", "http://tickets.example/hook", []string{"run.waiting", "turn.completed"}, "ada")
	if err != nil || !strings.HasPrefix(h.Secret, "whsec_") {
		t.Fatalf("add: %+v %v", h, err)
	}
	if strings.Contains(strings.Join(func() []string {
		var x []string
		for _, l := range s.List() {
			x = append(x, l.Secret)
		}
		return x
	}(), ""), "whsec_") {
		t.Fatal("the list shows secrets")
	}

	s.Event(event.Event{Type: event.MessageDelta, Run: "r1"}) // not subscribed
	s.Event(event.Event{Type: event.PermissionAsked, Run: "r1", Time: time.Now(), Data: json.RawMessage(`{"id":"p1"}`)})
	deadline := time.Now().Add(3 * time.Second)
	for {
		mu.Lock()
		n := len(got)
		mu.Unlock()
		if n == 2 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("%d deliveries", n)
		}
		time.Sleep(10 * time.Millisecond)
	}
	r, body := got[1], bodies[1]
	var p Payload
	_ = json.Unmarshal(body, &p)
	if r.Header.Get("X-Factory-Event") != "run.waiting" || r.Header.Get("X-Factory-Signature") != Signature(h.Secret, body) ||
		p.Run["title"] != "Fix it" || string(p.Data) != `{"id":"p1"}` {
		t.Fatalf("delivery: %v %s", r.Header, body)
	}
	if ds := s.Deliveries(h.ID); len(ds) != 2 || ds[0].Status != 200 || ds[1].Status != 503 || ds[0].Attempt != 2 {
		t.Fatalf("deliveries = %+v", ds)
	}
	if d, err := s.Test(h.ID); err != nil || d.Status != 200 || d.Event != "ping" {
		t.Fatalf("test: %+v %v", d, err)
	}
	if err := publicOnly("tcp", "127.0.0.1:80", nil); err == nil {
		t.Fatal("a delivery may reach the server itself")
	}
}

func TestTroubleWithARunsTokenReachesHooksButItsRenewalDoesNot(t *testing.T) {
	for typ, want := range map[string]string{
		event.GitHubTokenExpired: "github.token_expired",
		event.GitHubTokenRefused: "github.token_refused",
		event.GitHubTokenRenewed: "",
	} {
		if got := kind(typ); got != want {
			t.Errorf("%s: %q", typ, got)
		}
		if want != "" && !slices.ContainsFunc(Events, func(x EventInfo) bool { return x.ID == want }) {
			t.Errorf("%s cannot be subscribed to", want)
		}
	}
}

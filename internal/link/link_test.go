package link

import (
	"context"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"
)

type registry struct {
	mu      sync.Mutex
	removed map[string]bool
}

func (r *registry) Allow(hostID string, _ *x509.Certificate) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.removed[hostID] {
		return errors.New("this host was removed")
	}
	return nil
}

// testHub serves a hub on a local port. Its join endpoint accepts the token
// "good" and names the host "h1".
func testHub(t *testing.T) (*Hub, *registry, string) {
	t.Helper()
	ca, err := LoadOrCreateCA(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	reg := &registry{removed: map[string]bool{}}
	h := &Hub{CA: ca, Registry: reg, PingEvery: 50 * time.Millisecond, Egress: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "egress from "+HostID(r.Context()))
	})}
	h.HTTP = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req JoinRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		if req.Token != "good" {
			w.WriteHeader(http.StatusForbidden)
			io.WriteString(w, `{"error":"unknown token"}`)
			return
		}
		csr, _ := base64.StdEncoding.DecodeString(req.CSR)
		_, certPEM, err := ca.SignHost(csr, "h1")
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		_ = json.NewEncoder(w).Encode(JoinResponse{HostID: "h1", Cert: string(certPEM), CA: string(ca.PEM)})
	})
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go h.Serve(ln)
	t.Cleanup(func() { ln.Close() })
	return h, reg, ln.Addr().String()
}

func waitUntil(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting until %s", what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestHostJoinsConnectsAndServesRequests(t *testing.T) {
	h, reg, addr := testHub(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	if _, err := Join(ctx, addr, "00", "good", "box", t.TempDir()); err == nil || !strings.Contains(err.Error(), "fingerprint") {
		t.Fatalf("join with a wrong fingerprint: %v", err)
	}
	if _, err := Join(ctx, addr, Fingerprint(h.CA.Cert), "bad", "box", t.TempDir()); err == nil || !strings.Contains(err.Error(), "unknown token") {
		t.Fatalf("join with a wrong token: %v", err)
	}
	dir := t.TempDir()
	id, err := Join(ctx, addr, Fingerprint(h.CA.Cert), "good", "box", dir)
	if err != nil {
		t.Fatal(err)
	}
	if id.HostID != "h1" {
		t.Fatalf("host id = %q", id.HostID)
	}
	if again, err := LoadIdentity(dir); err != nil || again.Server != addr {
		t.Fatalf("stored identity: %v %+v", err, again)
	}

	d := &Dialer{ID: id, Version: "test", Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/echo" {
			b, _ := io.ReadAll(r.Body)
			w.Write(b)
			return
		}
		io.WriteString(w, "hello "+r.URL.Path)
	})}
	go d.Run(ctx)
	waitUntil(t, "all connections are up", func() bool { return len(h.Status()["h1"]) == 3 })

	client := &http.Client{Transport: h.Transport("h1")}
	res, err := client.Post("http://h1/v1/echo", "text/plain", strings.NewReader("ping"))
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if string(b) != "ping" {
		t.Fatalf("echo = %q", b)
	}
	waitUntil(t, "a ping was measured", func() bool {
		for _, c := range h.Status()["h1"] {
			if c.Kind != KindEgress && c.LastPing.IsZero() || c.BytesIn == 0 || c.TLSVersion != "TLS 1.3" || c.HostVersion != "test" {
				return false
			}
		}
		return true
	})
	// On the egress connection the host asks, and the server knows who.
	res, err = (&http.Client{Transport: d.Egress()}).Get("https://server/anything")
	if err != nil {
		t.Fatal(err)
	}
	b, _ = io.ReadAll(res.Body)
	res.Body.Close()
	if string(b) != "egress from h1" {
		t.Fatalf("egress = %q", b)
	}
	waitUntil(t, "the host measured its egress connection", func() bool {
		for _, s := range d.State() {
			if s.Kind == KindEgress && s.RTTMillis > 0 {
				return true
			}
		}
		return false
	})
	if _, err := (&http.Client{Transport: h.Transport("other")}).Get("http://other/v1/x"); !errors.Is(err, ErrOffline) {
		t.Fatalf("request to an unknown host: %v", err)
	}

	// A removed host is disconnected and refused from then on.
	reg.mu.Lock()
	reg.removed["h1"] = true
	reg.mu.Unlock()
	h.Disconnect("h1")
	waitUntil(t, "the host is refused", func() bool {
		for _, s := range d.State() {
			if !strings.Contains(s.LastError, "removed") {
				return false
			}
		}
		return len(d.State()) == 3 && !h.Connected("h1")
	})

	// Turned away, it asks again only after a long wait.
	for _, s := range d.State() {
		if s.State != "waiting" || time.Until(s.NextAttempt) < 5*time.Minute {
			t.Fatalf("a refused host retries soon: %+v", s)
		}
	}
}

func TestConnectionWithoutHostCertificateIsRefused(t *testing.T) {
	h, _, addr := testHub(t)
	other, err := LoadOrCreateCA(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	// A certificate from another authority does not pass the handshake.
	id, err := IssueLocal(other, "intruder", "x", addr, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	id.cas = x509.NewCertPool()
	id.cas.AddCert(h.CA.Cert)
	d := &Dialer{ID: id, Handler: http.NotFoundHandler()}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := d.serve(ctx, KindControl); err == nil {
		t.Fatal("a host with a foreign certificate was let in")
	}
	if len(h.Status()) != 0 {
		t.Fatalf("connections = %v", h.Status())
	}
}

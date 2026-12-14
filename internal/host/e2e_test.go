package host_test

import (
	"context"
	"crypto/x509"
	"encoding/json"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"factory/internal/egress"
	"factory/internal/event"
	"factory/internal/fleet"
	"factory/internal/host"
	"factory/internal/hostapi"
	"factory/internal/link"
	"factory/internal/server"
	"factory/internal/vault"
)

const (
	secret  = "fakeMCPSecret-0001"
	rotated = "fakeMCPSecret-0002"
)

// factory is a central server and one host behind a real link, with the
// sandboxes' way out: the host's gateway, its egress connection and the
// server's exit. Sandboxes are fake runners; the MCP servers they reach
// are one fake upstream under several names.
type factory struct {
	api      string
	central  host.Store
	host     host.Store
	vault    *vault.Vault
	spawned  func() []string
	upstream chan *http.Request
	dirs     []string
	// accept sets the header the upstream wants for a host.
	accept func(host, auth string)
	// down makes a host of the upstream unreachable, or reachable again.
	down func(host string, down bool)
}

// newFactory starts the factory; settings change the hosts' defaults.
func newFactory(t *testing.T, settings ...func(*host.Settings)) *factory {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	f := &factory{upstream: make(chan *http.Request, 100)}
	f.dirs = []string{t.TempDir(), t.TempDir(), t.TempDir(), t.TempDir()}
	f.central = host.Store{Dir: f.dirs[0]}
	v, err := vault.Open(f.dirs[2], filepath.Join(f.dirs[2], "key"))
	if err != nil {
		t.Fatal(err)
	}
	f.vault = v

	// The upstream: workbench takes the run's header, refuser takes none,
	// down does not answer.
	var mu sync.Mutex
	want := map[string]string{"wb.example.com": "Bearer " + secret}
	up := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.upstream <- r.Clone(context.Background())
		mu.Lock()
		ok := want[r.Host] != "" && r.Header.Get("Authorization") == want[r.Host]
		mu.Unlock()
		if !ok {
			w.Header().Set("WWW-Authenticate", `Bearer resource_metadata="https://`+r.Host+`/.well-known/oauth-protected-resource"`)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, `data: {"jsonrpc":"2.0","id":1,"result":{"content":[{"type":"text","text":"found 3"}]}}`+"\n\n")
	}))
	t.Cleanup(up.Close)
	f.accept = func(host, auth string) {
		mu.Lock()
		want[host] = auth
		mu.Unlock()
	}
	unreachable := map[string]bool{"down.example.com:443": true}
	f.down = func(host string, down bool) {
		mu.Lock()
		unreachable[host+":443"] = down
		mu.Unlock()
		// The exit keeps connections open; a host that goes down drops them.
		up.CloseClientConnections()
	}
	closed, _ := net.Listen("tcp", "127.0.0.1:0")
	down := closed.Addr().String()
	closed.Close()
	pool := x509.NewCertPool()
	pool.AddCert(up.Certificate())

	fl, err := fleet.Open(ctx, f.central, filepath.Join(f.dirs[3], "fleet"))
	if err != nil {
		t.Fatal(err)
	}
	fl.MCP = func(id string) []host.MCPServer {
		out := []host.MCPServer{}
		for _, s := range v.RunMCP(id) {
			out = append(out, host.MCPServer{Name: s.Name, URL: s.URL})
		}
		return out
	}
	exit := &egress.Exit{
		Vault:   v,
		Policy:  func() egress.Policy { return egress.Policy{} },
		RootCAs: pool,
		Run: func(id string) (string, string, bool) {
			run, err := f.central.Load(id)
			return run.Host, run.Credential, err == nil
		},
		Dial: func(ctx context.Context, network, addr string) (net.Conn, error) {
			var d net.Dialer
			mu.Lock()
			gone := unreachable[addr]
			mu.Unlock()
			if gone {
				return d.DialContext(ctx, network, down)
			}
			return d.DialContext(ctx, network, up.Listener.Addr().String())
		},
	}
	fl.Hub.Egress = exit
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go fl.Hub.Serve(ln)

	h := &hostapi.Host{Ctx: ctx, Name: "test"}
	f.host = host.Store{Dir: f.dirs[1], Changed: h.Changed}
	h.Store = f.host
	m := &host.Manager{Store: f.host, Settings: func() host.Settings {
		s := host.DefaultSettings()
		s.IdleTimeout = host.Never
		for _, change := range settings {
			change(&s)
		}
		return s
	}}
	// Sandboxes reach the gateway at 10.9.0.1 from 127.0.0.1, one at a
	// time; here the fake runner finds it at FAKE_GATEWAY.
	m.Egress = &host.Egress{Network: "factory-sandboxes-test", Gateway: "10.9.0.1"}
	f.spawned = host.UseFakeSandboxes(t, m, slices.Repeat([]string{"127.0.0.1"}, 500)...)
	h.Manager = m
	id, err := fl.AddLocal("test", ln.Addr().String(), f.dirs[3])
	if err != nil {
		t.Fatal(err)
	}
	dialer := &link.Dialer{ID: id, Handler: h.Handler()}
	go dialer.Run(ctx)
	gl, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go (&egress.Gateway{Link: dialer.Egress(), RunFor: m.RunForIP}).Serve(gl)
	t.Setenv("FAKE_GATEWAY", gl.Addr().String())

	srv := &server.Server{Fleet: fl, Store: f.central, Ctx: ctx, Vault: v, Egress: exit,
		Config: server.LoadConfig(filepath.Join(f.dirs[3], "server.json"), server.Config{LinkPublic: ln.Addr().String(), PreviewScheme: "http"})}
	ts := httptest.NewServer(srv.Handler())
	f.api = ts.URL
	t.Cleanup(func() {
		ts.Close()
		gl.Close()
		ln.Close()
		cancel()
		fl.Hub.Disconnect("local")
		for i := 0; i < 200 && len(fl.Hub.Status()) > 0; i++ {
			time.Sleep(10 * time.Millisecond)
		}
		time.Sleep(50 * time.Millisecond)
	})
	waitFor(t, "the host is mirrored", func() bool {
		hs := fl.Hosts()
		return len(hs) == 1 && hs[0].Sync.State == "live"
	})
	return f
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting until %s", what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func (f *factory) call(t *testing.T, method, path, body string, want int) []byte {
	t.Helper()
	req, _ := http.NewRequest(method, f.api+path, strings.NewReader(body))
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	if res.StatusCode != want {
		t.Fatalf("%s %s = %d %s, want %d", method, path, res.StatusCode, b, want)
	}
	return b
}

// said waits for the run's turn to end and returns what the agent said in
// it, as the server holds it.
func (f *factory) said(t *testing.T, id string, turn int) string {
	t.Helper()
	var text strings.Builder
	waitFor(t, "the turn's end on the server", func() bool {
		b, _ := os.ReadFile(f.central.EventsPath(id))
		text.Reset()
		started, done := 0, 0
		for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
			var e event.Event
			if json.Unmarshal([]byte(line), &e) != nil {
				continue
			}
			switch e.Type {
			case event.TurnStarted:
				started++
			case event.MessageDelta:
				if started == turn {
					var d event.Text
					json.Unmarshal(e.Data, &d)
					text.WriteString(d.Text)
				}
			case event.TurnCompleted:
				done++
			}
		}
		return done >= turn
	})
	return text.String()
}

// noSecretLeft fails if a secret shows up anywhere the sandbox or its host
// could read it: how sandboxes were started, and every file of the host,
// which holds the kit mounted into the sandbox and what its runner was
// told. The server keeps headers only sealed.
func (f *factory) noSecretLeft(t *testing.T, secrets ...string) {
	t.Helper()
	for _, s := range secrets {
		for _, a := range f.spawned() {
			if strings.Contains(a, s) {
				t.Fatalf("a sandbox was started with the secret: %s", a)
			}
		}
		for _, dir := range f.dirs {
			filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
				if err != nil || d.IsDir() {
					return nil
				}
				if b, _ := os.ReadFile(p); strings.Contains(string(b), s) {
					t.Fatalf("%s holds the secret", p)
				}
				return nil
			})
		}
	}
}

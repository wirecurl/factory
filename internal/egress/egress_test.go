package egress

import (
	"bufio"
	"context"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"factory/internal/link"
	"factory/internal/meter"
	"factory/internal/vault"
)

type allowAll struct{}

func (allowAll) Allow(string, *x509.Certificate) error { return nil }

const secret = "sk-ant-oat01-realrealrealrealrealrealrealrealreal-9999"

// chain is a server with an exit, a host connected to it, and a gateway on
// the host that takes requests from 127.0.0.1 as run 1234-abcd.
type chain struct {
	exit    *Exit
	gateway string // address of the gateway
	link    http.RoundTripper
	seen    chan *http.Request
	vault   *vault.Vault
	meter   *meter.Ledger
}

func newChain(t *testing.T, policy Policy) *chain {
	t.Helper()
	ch := &chain{seen: make(chan *http.Request, 10)}

	// The provider: answers like the model API, with rate limit headers,
	// and remembers what reached it.
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ch.seen <- r.Clone(context.Background())
		w.Header().Set("Anthropic-Ratelimit-Unified-5h-Utilization", "0.25")
		if r.URL.Path == "/v1/limited" {
			// A refusal names the window that ran out, not the use of each.
			w.Header().Del("Anthropic-Ratelimit-Unified-5h-Utilization")
			w.Header().Set("Anthropic-Ratelimit-Unified-Status", "rejected")
			w.Header().Set("Anthropic-Ratelimit-Unified-Representative-Claim", "five_hour")
			w.WriteHeader(429)
			io.WriteString(w, `{"type":"error","error":{"type":"rate_limit_error","message":"limit reached"}}`)
			return
		}
		if r.URL.Path == "/v1/fail" {
			w.WriteHeader(401)
			io.WriteString(w, `{"type":"error","error":{"type":"authentication_error","message":"token expired"}}`)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintf(w, "data: hello %s\n\n", r.URL.Path)
		if r.URL.Path == "/v1/messages" {
			io.WriteString(w, `data: {"type":"message_start","message":{"model":"claude-opus-5-5","usage":{"input_tokens":1000,"cache_read_input_tokens":20000,"output_tokens":1}}}`+"\n\n")
			io.WriteString(w, `data: {"type":"message_delta","usage":{"output_tokens":500}}`+"\n\n")
		}
	}))
	t.Cleanup(provider.Close)
	// A destination for tunnels and plain HTTP.
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "web says hi to "+r.Host)
	}))
	t.Cleanup(web.Close)

	var err error
	ch.meter, err = meter.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ch.vault, err = vault.Open(t.TempDir(), filepath.Join(t.TempDir(), "k"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ch.vault.Add("", vault.ClaudeSubscription, "", secret); err != nil {
		t.Fatal(err)
	}
	webAddr := web.Listener.Addr().String()
	ch.exit = &Exit{
		Vault:     ch.vault,
		Meter:     ch.meter,
		Run:       func(id string) (string, string, bool) { return "h1", "", id == "1234-abcd" },
		Policy:    func() Policy { return policy },
		Upstreams: map[string]string{"anthropic": provider.URL},
		// Destinations are named, but all lead to the local web server.
		Dial: func(ctx context.Context, network, addr string) (net.Conn, error) {
			if strings.HasPrefix(addr, "private.example:") {
				return nil, ErrPrivate
			}
			var d net.Dialer
			if addr == provider.Listener.Addr().String() {
				return d.DialContext(ctx, network, addr)
			}
			return d.DialContext(ctx, network, webAddr)
		},
	}

	ca, err := link.LoadOrCreateCA(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	hub := &link.Hub{CA: ca, Registry: allowAll{}, Egress: ch.exit, PingEvery: time.Second}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go hub.Serve(ln)
	t.Cleanup(func() { ln.Close() })
	id, err := link.IssueLocal(ca, "h1", "box", ln.Addr().String(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	d := &link.Dialer{ID: id, Handler: http.NotFoundHandler()}
	go d.Run(ctx)

	g := &Gateway{Link: d.Egress(), RunFor: func(_ context.Context, ip string) (string, bool) { return "1234-abcd", ip == "127.0.0.1" }}
	gln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go g.Serve(gln)
	t.Cleanup(func() { gln.Close() })
	ch.gateway = gln.Addr().String()
	ch.link = d.Egress()

	deadline := time.Now().Add(5 * time.Second)
	for {
		var egress *link.DialState
		for _, s := range d.State() {
			if s.Kind == link.KindEgress {
				egress = &s
			}
		}
		if egress != nil && egress.State == "connected" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the egress connection did not come up: %+v", d.State())
		}
		time.Sleep(10 * time.Millisecond)
	}
	return ch
}

func TestModelRequestsGetTheRealCredential(t *testing.T) {
	ch := newChain(t, Policy{})
	req, _ := http.NewRequest("POST", "http://"+ch.gateway+"/anthropic/v1/messages?beta=true", strings.NewReader(`{"model":"x"}`))
	req.Header.Set("Authorization", "Bearer "+vault.Placeholder)
	req.Header.Set("Anthropic-Beta", "oauth-2025-04-20")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 200 || !strings.HasPrefix(string(body), "data: hello /v1/messages\n\n") || !strings.Contains(string(body), `"output_tokens":500`) {
		t.Fatalf("answer %d %q", res.StatusCode, body)
	}
	got := <-ch.seen
	if got.Header.Get("Authorization") != "Bearer "+secret || got.URL.RawQuery != "beta=true" || got.Header.Get(HeaderRun) != "" {
		t.Fatalf("the provider saw %v %v", got.Header, got.URL)
	}
	c, _ := ch.vault.Resolve("anthropic", "")
	if c.Requests != 1 || c.Limits["anthropic-ratelimit-unified-5h-utilization"] != "0.25" {
		t.Fatalf("use of the credential = %+v", c)
	}
	// The answer's tokens count for the run and the credential, at Opus 5.5
	// prices: 1000 × $4 + 20000 × $0.20 + 500 × $20 per million.
	if u, ok := ch.meter.Run("1234-abcd"); !ok || u.Requests != 1 || u.Tokens.CacheRead != 20000 || u.Tokens.Output != 500 || math.Abs(u.Cost-0.018) > 1e-9 {
		t.Fatalf("use of the run = %+v", u)
	}
	if u := ch.meter.Since(c.ID, time.Now().Add(-time.Hour)); u.Requests != 1 {
		t.Fatalf("use of the credential's window = %+v", u)
	}

	// The provider's refusal reaches the agent and is kept with the credential.
	res, err = http.Post("http://"+ch.gateway+"/anthropic/v1/fail", "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	io.ReadAll(res.Body)
	res.Body.Close()
	<-ch.seen
	if c, _ := ch.vault.Resolve("anthropic", ""); res.StatusCode != 401 || c.LastError != "token expired" {
		t.Fatalf("refusal: %d %+v", res.StatusCode, c)
	}

	// Once the provider refuses for the 5-hour window, it shows as used up,
	// though the last figure for it was a quarter.
	res, err = http.Post("http://"+ch.gateway+"/anthropic/v1/limited", "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	io.ReadAll(res.Body)
	res.Body.Close()
	<-ch.seen
	c, _ = ch.vault.Resolve("anthropic", "")
	if u := vault.UsageOf(c.Limits, time.Now()); res.StatusCode != 429 || u == nil || u.Five == nil || !u.Five.Full || u.Five.Used != 100 {
		t.Fatalf("refused for the limit: %d %+v", res.StatusCode, c.Limits)
	}

	entries, totals := ch.exit.Log.Recent(10, "1234-abcd")
	if len(entries) != 3 || entries[2].Target != "anthropic /v1/messages" || entries[2].Down == 0 || totals.Requests != 3 {
		t.Fatalf("log = %+v %+v", entries, totals)
	}
}

// TestARunGetsNoCredentialItMayNotUse has the exit refuse the only
// credential there is to a run, as it does to a run whose person it is
// not: the request does not reach the provider.
func TestARunGetsNoCredentialItMayNotUse(t *testing.T) {
	ch := newChain(t, Policy{})
	var asked string
	ch.exit.May = func(runID string, c vault.Credential) error {
		asked = runID
		return errors.New(c.Name + " is not this run's to use")
	}
	res, err := http.Post("http://"+ch.gateway+"/anthropic/v1/messages", "application/json", strings.NewReader(`{"model":"x"}`))
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 401 || !strings.Contains(string(body), "Claude subscription is not this run's to use") || asked != "1234-abcd" {
		t.Fatalf("answer %d %s, asked about %q", res.StatusCode, body, asked)
	}
	select {
	case r := <-ch.seen:
		t.Fatalf("the provider got %s", r.URL)
	default:
	}
	if entries, _ := ch.exit.Log.Recent(10, "1234-abcd"); len(entries) != 1 || entries[0].Decision != Denied {
		t.Fatalf("log = %+v", entries)
	}
}

func proxyClient(gateway string) *http.Client {
	u, _ := url.Parse("http://" + gateway)
	return &http.Client{Transport: &http.Transport{Proxy: http.ProxyURL(u)}}
}

func TestOtherTrafficGoesOnlyWhereAllowed(t *testing.T) {
	ch := newChain(t, Policy{Allow: []string{"allowed.example", "*.pkg.example:8443"}})

	// Plain HTTP through the proxy.
	res, err := proxyClient(ch.gateway).Get("http://allowed.example/x")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 200 || string(b) != "web says hi to allowed.example" {
		t.Fatalf("plain HTTP: %d %q", res.StatusCode, b)
	}
	res, err = proxyClient(ch.gateway).Get("http://other.example/")
	if err != nil {
		t.Fatal(err)
	}
	b, _ = io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 403 || !strings.Contains(string(b), "not on the server's allowlist") {
		t.Fatalf("not allowed: %d %q", res.StatusCode, b)
	}

	// CONNECT, as HTTPS clients do. Bytes pass both ways untouched.
	connect := func(target string) (string, *bufio.Reader, net.Conn) {
		c, err := net.Dial("tcp", ch.gateway)
		if err != nil {
			t.Fatal(err)
		}
		fmt.Fprintf(c, "CONNECT %s HTTP/1.1\r\nHost: %s\r\n\r\n", target, target)
		br := bufio.NewReader(c)
		line, _ := br.ReadString('\n')
		return line, br, c
	}
	line, br, c := connect("api.pkg.example:8443")
	if !strings.Contains(line, "200") {
		t.Fatalf("connect: %q", line)
	}
	for l, _ := br.ReadString('\n'); l != "\r\n"; l, _ = br.ReadString('\n') {
	}
	fmt.Fprintf(c, "GET / HTTP/1.1\r\nHost: tunnel.example\r\nConnection: close\r\n\r\n")
	rest, _ := io.ReadAll(br)
	c.Close()
	if !strings.Contains(string(rest), "web says hi to tunnel.example") {
		t.Fatalf("through the tunnel: %q", rest)
	}
	for _, target := range []string{"api.pkg.example:443", "allowed.example:22"} {
		line, _, c := connect(target)
		c.Close()
		if !strings.Contains(line, "403") {
			t.Fatalf("connect to %s: %q", target, line)
		}
	}

	// Only sandboxes of the host may use it, and only for its own runs.
	ch.exit.Run = func(string) (string, string, bool) { return "another-host", "", true }
	res, err = proxyClient(ch.gateway).Get("http://allowed.example/x")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 403 {
		t.Fatalf("a run of another host: %d", res.StatusCode)
	}
}

func TestOpenPolicyStillKeepsPrivateAddressesOut(t *testing.T) {
	ch := newChain(t, Policy{Open: true})
	res, err := proxyClient(ch.gateway).Get("http://anything.example/")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 200 {
		t.Fatalf("open: %d", res.StatusCode)
	}
	res, err = proxyClient(ch.gateway).Get("http://private.example/")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 502 || !strings.Contains(string(b), "not public") {
		t.Fatalf("private: %d %q", res.StatusCode, b)
	}
}

func TestLogCanBeReadBeforeAnyTraffic(t *testing.T) {
	entries, totals := (&Exit{}).Recent(10, "")
	if len(entries) != 0 || totals.Requests != 0 {
		t.Fatalf("fresh log = %v %v", entries, totals)
	}
}

func TestPolicyAndAddresses(t *testing.T) {
	p := Policy{Allow: []string{"github.com", "*.npmjs.org", "db.example:5432"}}
	for _, c := range []struct {
		host string
		port int
		want bool
	}{
		{"github.com", 443, true}, {"GitHub.com.", 80, true}, {"api.github.com", 443, false},
		{"registry.npmjs.org", 443, true}, {"npmjs.org", 443, false}, {"evilnpmjs.org", 443, false},
		{"github.com", 22, false}, {"db.example", 5432, true}, {"db.example", 443, false},
	} {
		if got := p.Permits(c.host, c.port); got != c.want {
			t.Errorf("%s:%d = %v", c.host, c.port, got)
		}
	}
	if (Policy{Open: true}).Permits("x.example", 22) {
		t.Error("open policy lets other ports through")
	}
	for _, bad := range []string{"*", "localhost", "a b.com", "x.com:99999"} {
		if (Policy{Allow: []string{bad}}).Validate() == nil {
			t.Errorf("%q is accepted", bad)
		}
	}
	for a, want := range map[string]bool{
		"1.1.1.1": true, "127.0.0.1": false, "10.1.2.3": false, "172.18.0.1": false, "192.168.1.1": false,
		"169.254.169.254": false, "100.64.1.1": false, "::1": false, "fd00::1": false, "2a01:4f8::1": true,
		"::ffff:127.0.0.1": false, "0.0.0.0": false,
	} {
		if got := Public(netip.MustParseAddr(a)); got != want {
			t.Errorf("Public(%s) = %v", a, got)
		}
	}
}

// The check keeps the provider's rate limit headers, so a new credential
// shows its use before an agent sends anything with it.
func TestCheckKeepsTheLimits(t *testing.T) {
	ch := newChain(t, Policy{})
	c, _ := ch.vault.Resolve("anthropic", "")
	if ok, msg := ch.exit.Check(context.Background(), c.ID); !ok {
		t.Fatalf("check: %s", msg)
	}
	if got := <-ch.seen; got.URL.Path != "/v1/models" || got.Header.Get("Authorization") != "Bearer "+secret {
		t.Fatalf("the check asked %s with %v", got.URL, got.Header)
	}
	c, _ = ch.vault.Resolve("anthropic", "")
	if c.Requests != 0 || c.Check == nil || !c.Check.OK || c.Limits["anthropic-ratelimit-unified-5h-utilization"] != "0.25" {
		t.Fatalf("after the check: %+v", c)
	}
}

// gatewayFor starts another gateway on the chain's host that takes
// requests from 127.0.0.1 as the given run.
func (ch *chain) gatewayFor(t *testing.T, run string) string {
	t.Helper()
	g := &Gateway{Link: ch.link, RunFor: func(_ context.Context, ip string) (string, bool) { return run, ip == "127.0.0.1" }}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go g.Serve(ln)
	t.Cleanup(func() { ln.Close() })
	return ln.Addr().String()
}

func TestRefusedDestinationsAreAskedForAndAllowedPerRun(t *testing.T) {
	ch := newChain(t, Policy{})
	var mu sync.Mutex
	var asked []string
	reach := map[string]RunReach{}
	ch.exit.Run = func(id string) (string, string, bool) { return "h1", "", id == "1234-abcd" || id == "5678-abcd" }
	ch.exit.OnRefused = func(run, pattern string, port int) {
		mu.Lock()
		defer mu.Unlock()
		asked = append(asked, fmt.Sprintf("%s %s %d", run, pattern, port))
	}
	ch.exit.Reach = func(run string) RunReach {
		mu.Lock()
		defer mu.Unlock()
		return reach[run]
	}
	set := func(run string, r RunReach) {
		mu.Lock()
		defer mu.Unlock()
		reach[run] = r
	}
	takeAsked := func() []string {
		mu.Lock()
		defer mu.Unlock()
		a := asked
		asked = nil
		return a
	}
	get := func(gateway, u string) (int, string) {
		t.Helper()
		req, _ := http.NewRequest("GET", u, nil)
		req.Header.Set("Authorization", "Bearer secret-header")
		res, err := proxyClient(gateway).Do(req)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(res.Body)
		res.Body.Close()
		return res.StatusCode, string(b)
	}
	other := ch.gatewayFor(t, "5678-abcd")

	if status, body := get(ch.gateway, "http://dl-cdn.example/secret/path?token=secret-query"); status != 403 || !strings.Contains(body, "asks people whether it may reach it") {
		t.Fatalf("refused: %d %q", status, body)
	}
	if status, _ := get(ch.gateway, "http://db.example:5432/"); status != 403 {
		t.Fatalf("refused on another port: %d", status)
	}
	if got := takeAsked(); !slices.Equal(got, []string{"1234-abcd dl-cdn.example 80", "1234-abcd db.example:5432 5432"}) {
		t.Fatalf("asked %v", got)
	}

	// What people allowed for the run passes at the next try, on its own
	// port only, and for no other run.
	set("1234-abcd", RunReach{Allow: []string{"dl-cdn.example", "*.pkg.example"}})
	for _, u := range []string{"http://dl-cdn.example/x", "http://api.pkg.example/x"} {
		if status, body := get(ch.gateway, u); status != 200 || !strings.HasPrefix(body, "web says hi to") {
			t.Fatalf("allowed for the run: %s: %d %q", u, status, body)
		}
	}
	if status, _ := get(ch.gateway, "http://dl-cdn.example:8080/"); status != 403 {
		t.Fatalf("another port of an allowed destination: %d", status)
	}
	if status, _ := get(other, "http://dl-cdn.example/x"); status != 403 {
		t.Fatalf("another run reached what one run may: %d", status)
	}
	if got := takeAsked(); !slices.Equal(got, []string{"1234-abcd dl-cdn.example:8080 8080", "5678-abcd dl-cdn.example 80"}) {
		t.Fatalf("asked %v", got)
	}

	// Taken away again: refused at once.
	set("1234-abcd", RunReach{Refused: []string{"dl-cdn.example"}})
	if status, body := get(ch.gateway, "http://dl-cdn.example/x"); status != 403 || !strings.Contains(body, "declined for this run") {
		t.Fatalf("declined: %d %q", status, body)
	}

	// A run that waits on many decisions asks about nothing more, but what
	// it asks about already it still asks about.
	var many []string
	for i := range MaxAsked {
		many = append(many, fmt.Sprintf("h%d.example", i))
	}
	set("1234-abcd", RunReach{Asked: many})
	if status, body := get(ch.gateway, "http://more.example/"); status != 403 || !strings.Contains(body, "already waits on decisions") {
		t.Fatalf("one too many: %d %q", status, body)
	}
	if status, body := get(ch.gateway, "http://h3.example/"); status != 403 || !strings.Contains(body, "asks people") {
		t.Fatalf("asked already: %d %q", status, body)
	}

	// Addresses that are not public are no question, and a public name
	// allowed for the run still may not lead to one.
	if status, body := get(ch.gateway, "http://10.0.0.1/"); status != 403 || !strings.Contains(body, "not a public address") {
		t.Fatalf("a private address: %d %q", status, body)
	}
	set("1234-abcd", RunReach{Allow: []string{"private.example"}})
	if status, body := get(ch.gateway, "http://private.example/"); status != 502 || !strings.Contains(body, "not public") {
		t.Fatalf("a name allowed for the run that leads to a private address: %d %q", status, body)
	}
	if got := takeAsked(); !slices.Equal(got, []string{"1234-abcd h3.example 80"}) {
		t.Fatalf("asked %v", got)
	}

	// Nothing but host and port reaches the question or the log.
	entries, _ := ch.exit.Recent(100, "")
	b, _ := json.Marshal(entries)
	if strings.Contains(string(b), "secret") {
		t.Fatalf("the log holds more than host and port: %s", b)
	}
}

func TestPatternNamesExactlyOneDestination(t *testing.T) {
	for _, c := range []struct {
		host string
		port int
		want string
	}{
		{"Dl-Cdn.AlpineLinux.org.", 443, "dl-cdn.alpinelinux.org"},
		{"deb.debian.org", 80, "deb.debian.org"},
		{"db.example", 5432, "db.example:5432"},
		{"203.0.113.9", 443, "203.0.113.9"},
		{"::1", 443, ""},
		{"10.0.0.1", 443, ""},
		{"169.254.169.254", 80, ""},
		{"localhost", 443, ""},
		{"*.example.com", 443, ""},
	} {
		if got := Pattern(c.host, c.port); got != c.want {
			t.Errorf("Pattern(%q, %d) = %q, want %q", c.host, c.port, got, c.want)
		}
	}
}

func TestEntriesPeopleEnterArePublic(t *testing.T) {
	for _, bad := range []string{"10.0.0.1", "127.0.0.1:8080", "169.254.169.254", "*.1.2.3.4", "100.64.0.1"} {
		if (Policy{Allow: []string{bad}}).Check() == nil {
			t.Errorf("the policy takes %q", bad)
		}
		if _, err := RunPattern(bad); err == nil {
			t.Errorf("a run takes %q", bad)
		}
	}
	// A policy kept from before is only validated, so it still loads.
	if err := (Policy{Allow: []string{"10.0.0.1"}}).Validate(); err != nil {
		t.Errorf("an old policy no longer loads: %v", err)
	}
	if err := (Policy{Allow: DefaultAllow}).Check(); err != nil {
		t.Errorf("the default: %v", err)
	}
	for in, want := range map[string]string{
		"UI.Shadcn.com.":      "ui.shadcn.com",
		" *.example.com ":     "*.example.com",
		"db.example.com:5432": "db.example.com:5432",
		"*.pkg.example:8443":  "*.pkg.example:8443",
		"203.0.113.9":         "203.0.113.9",
	} {
		if got, err := RunPattern(in); err != nil || got != want {
			t.Errorf("RunPattern(%q) = %q, %v", in, got, err)
		}
	}
	// A run may not open a whole public suffix, as the policy may.
	for _, broad := range []string{"*.com", "*.co.uk", "*.com:8443", "*.github.io"} {
		if _, err := RunPattern(broad); err == nil {
			t.Errorf("a run takes %q", broad)
		}
	}
	for _, bad := range []string{"", "*", "localhost", "a b.com", "x.com:99999", "http://x.com", "x.com/path"} {
		if _, err := RunPattern(bad); err == nil {
			t.Errorf("a run takes %q", bad)
		}
	}
}

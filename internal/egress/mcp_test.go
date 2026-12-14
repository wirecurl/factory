package egress

import (
	"bufio"
	"context"
	"crypto/x509"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"factory/internal/vault"
)

const (
	mcpToken  = "Bearer fakeMCPToken0001"
	mcpToken2 = "Bearer fakeMCPToken0002"
)

// mcpChain is a chain whose run 1234-abcd has the MCP servers "workbench"
// at mcp.example.com and "gone" at down.example.com, which does not answer.
// The fake MCP server passes on every request it gets and answers by path:
// /mcp/refuse refuses as a server refuses a token, /mcp/events streams two
// events with a pause between them, anything else echoes.
func mcpChain(t *testing.T) (*chain, chan *http.Request, chan struct{}) {
	ch := newChain(t, Policy{})
	seen := make(chan *http.Request, 10)
	more := make(chan struct{})
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen <- r.Clone(context.Background())
		switch r.URL.Path {
		case "/mcp/refuse":
			w.Header().Set("WWW-Authenticate", `Bearer resource_metadata="https://mcp.example.com/.well-known/oauth-protected-resource"`)
			w.WriteHeader(http.StatusUnauthorized)
			io.WriteString(w, "invalid token "+r.Header.Get("Authorization"))
		case "/mcp/events":
			w.Header().Set("Content-Type", "text/event-stream")
			io.WriteString(w, "data: first\n\n")
			w.(http.Flusher).Flush()
			<-more
			io.WriteString(w, "data: second\n\n")
		default:
			w.Header().Set("Mcp-Session-Id", "s-1")
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"jsonrpc":"2.0","id":1,"result":{}}`)
		}
	}))
	t.Cleanup(srv.Close)
	t.Cleanup(func() {
		select {
		case <-more:
		default:
			close(more)
		}
	})
	closed, _ := net.Listen("tcp", "127.0.0.1:0")
	downAddr := closed.Addr().String()
	closed.Close()

	pool := x509.NewCertPool()
	pool.AddCert(srv.Certificate())
	ch.exit.RootCAs = pool
	dial := ch.exit.Dial
	ch.exit.Dial = func(ctx context.Context, network, addr string) (net.Conn, error) {
		var d net.Dialer
		switch addr {
		case "mcp.example.com:443":
			return d.DialContext(ctx, network, srv.Listener.Addr().String())
		case "down.example.com:443":
			return d.DialContext(ctx, network, downAddr)
		}
		return dial(ctx, network, addr)
	}
	if err := ch.vault.SetRunMCP("1234-abcd", []vault.MCPServer{
		{Name: "workbench", URL: "https://mcp.example.com/mcp?tenant=7", Headers: map[string]string{"Authorization": mcpToken, "X-Workbench-Step": "build"}},
		{Name: "gone", URL: "https://down.example.com/mcp"},
	}); err != nil {
		t.Fatal(err)
	}
	return ch, seen, more
}

func (ch *chain) mcpRequest(t *testing.T, method, path, body string, header ...string) (*http.Response, string) {
	t.Helper()
	req, _ := http.NewRequest(method, "http://"+ch.gateway+path, strings.NewReader(body))
	for i := 0; i+1 < len(header); i += 2 {
		req.Header.Set(header[i], header[i+1])
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res, string(b)
}

func TestMCPRequestsGetTheCallersHeaders(t *testing.T) {
	ch, seen, _ := mcpChain(t)
	res, body := ch.mcpRequest(t, "POST", "/mcp/workbench?cursor=2", `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`,
		"Authorization", "Bearer from-the-sandbox", "Cookie", "a=b", "Mcp-Session-Id", "s-1", "Content-Type", "application/json")
	if res.StatusCode != 200 || !strings.Contains(body, `"result"`) || res.Header.Get("Mcp-Session-Id") != "s-1" {
		t.Fatalf("answer = %d %q %v", res.StatusCode, body, res.Header)
	}
	r := <-seen
	switch {
	case r.Header.Get("Authorization") != mcpToken || r.Header.Get("X-Workbench-Step") != "build":
		t.Fatalf("the caller's headers did not arrive: %v", r.Header)
	case r.Header.Get("Cookie") != "" || r.Header.Get(HeaderRun) != "":
		t.Fatalf("the sandbox's own headers went on: %v", r.Header)
	case r.Header.Get("Mcp-Session-Id") != "s-1" || r.Header.Get("Content-Type") != "application/json":
		t.Fatalf("the MCP client's headers were lost: %v", r.Header)
	case r.Host != "mcp.example.com" || r.URL.Path != "/mcp" || r.URL.RawQuery != "tenant=7&cursor=2":
		t.Fatalf("went to %s %s?%s", r.Host, r.URL.Path, r.URL.RawQuery)
	}

	// The log says where it went and how it ended, and holds no secret.
	entries, _ := ch.exit.Recent(10, "1234-abcd")
	e := entries[0]
	if e.Kind != "mcp" || e.Target != "workbench mcp.example.com" || e.Decision != Allowed || e.Status != 200 || e.Up == 0 || e.Down == 0 {
		t.Fatalf("log = %+v", e)
	}

	// A new header is used from the next request on.
	if err := ch.vault.SetRunMCP("1234-abcd", []vault.MCPServer{{Name: "workbench", URL: "https://mcp.example.com/mcp", Headers: map[string]string{"Authorization": mcpToken2}}}); err != nil {
		t.Fatal(err)
	}
	ch.mcpRequest(t, "POST", "/mcp/workbench", `{}`)
	if r := <-seen; r.Header.Get("Authorization") != mcpToken2 || r.Header.Get("X-Workbench-Step") != "" {
		t.Fatalf("after the change: %v", r.Header)
	}
}

func TestMCPEventsStreamAsTheyCome(t *testing.T) {
	ch, seen, more := mcpChain(t)
	req, _ := http.NewRequest("GET", "http://"+ch.gateway+"/mcp/workbench/events", nil)
	req.Header.Set("Accept", "text/event-stream")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if r := <-seen; r.URL.Path != "/mcp/events" {
		t.Fatalf("went to %s", r.URL.Path)
	}
	lines := make(chan string, 4)
	go func() {
		sc := bufio.NewScanner(res.Body)
		for sc.Scan() {
			if sc.Text() != "" {
				lines <- sc.Text()
			}
		}
		close(lines)
	}()
	select {
	case l := <-lines:
		if l != "data: first" {
			t.Fatalf("first = %q", l)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the first event waited for the end of the answer")
	}
	close(more)
	if l := <-lines; l != "data: second" {
		t.Fatalf("second = %q", l)
	}
}

func TestMCPRefusalsAndFailuresAreClear(t *testing.T) {
	ch, seen, _ := mcpChain(t)

	// A refused token: no OAuth sign-in for the agent to start, and not
	// the server's own words, which may echo the token.
	res, body := ch.mcpRequest(t, "POST", "/mcp/workbench/refuse", `{}`)
	<-seen
	if res.StatusCode != http.StatusForbidden || res.Header.Get("WWW-Authenticate") != "" ||
		!strings.Contains(body, "MCP server workbench refused this run's credentials (HTTP 401)") || strings.Contains(body, "fakeMCP") {
		t.Fatalf("refused = %d %v %q", res.StatusCode, res.Header, body)
	}
	entries, _ := ch.exit.Recent(1, "")
	// The log keeps the server's own status.
	if e := entries[0]; e.Decision != Denied || e.Status != http.StatusUnauthorized || strings.Contains(e.Note, "fakeMCP") {
		t.Fatalf("log = %+v", e)
	}

	// A server that does not answer.
	res, body = ch.mcpRequest(t, "POST", "/mcp/gone", `{}`)
	if res.StatusCode != http.StatusBadGateway || !strings.Contains(body, "the MCP server gone cannot be reached") {
		t.Fatalf("down = %d %q", res.StatusCode, body)
	}
	entries, _ = ch.exit.Recent(1, "")
	if e := entries[0]; e.Decision != Failed || e.Status != http.StatusBadGateway || e.Target != "gone down.example.com" {
		t.Fatalf("log = %+v", e)
	}

	// A server the run does not have, and paths that are not a server's.
	for _, p := range []string{"/mcp/other", "/mcp/Workbench", "/mcp/workbench/../x"} {
		res, body = ch.mcpRequest(t, "POST", p, `{}`)
		if res.StatusCode != http.StatusNotFound || !strings.HasPrefix(body, "Factory: ") {
			t.Fatalf("%s = %d %q", p, res.StatusCode, body)
		}
	}
	// Another run reaches none of this run's servers.
	other := ch.gatewayFor(t, "5678-ef01")
	ch.exit.Run = func(id string) (string, string, bool) { return "h1", "", true }
	req, _ := http.NewRequest("POST", "http://"+other+"/mcp/workbench", strings.NewReader(`{}`))
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != http.StatusNotFound || !strings.Contains(string(b), "this run has no MCP server workbench") {
		t.Fatalf("another run = %d %q", res.StatusCode, b)
	}
	select {
	case r := <-seen:
		t.Fatalf("reached the server: %s", r.URL)
	default:
	}
}

func TestMCPServersAreChecked(t *testing.T) {
	long := strings.Repeat("x", maxMCPHeaderBytes+1)
	for _, c := range []struct {
		in   vault.MCPServer
		want string // part of the error, "" for none
	}{
		{vault.MCPServer{Name: " WorkBench ", URL: "https://wb.example.com/mcp", Headers: map[string]string{"authorization": "Bearer x"}}, ""},
		{vault.MCPServer{Name: "a", URL: "https://203.0.113.9:8443/mcp"}, ""},
		{vault.MCPServer{Name: "", URL: "https://wb.example.com"}, "not a name"},
		{vault.MCPServer{Name: "a__b", URL: "https://wb.example.com"}, "not a name"},
		{vault.MCPServer{Name: "-a", URL: "https://wb.example.com"}, "not a name"},
		{vault.MCPServer{Name: strings.Repeat("a", 33), URL: "https://wb.example.com"}, "not a name"},
		{vault.MCPServer{Name: "a", URL: "http://wb.example.com/mcp"}, "https://"},
		{vault.MCPServer{Name: "a", URL: ""}, "missing"},
		{vault.MCPServer{Name: "a", URL: "https://user:pw@wb.example.com"}, "user or password"},
		{vault.MCPServer{Name: "a", URL: "https://wb.example.com/#x"}, "fragment"},
		{vault.MCPServer{Name: "a", URL: "https://127.0.0.1/mcp"}, "not a public address"},
		{vault.MCPServer{Name: "a", URL: "https://[::1]/mcp"}, "not a public address"},
		{vault.MCPServer{Name: "a", URL: "https://10.0.0.8/mcp"}, "not a public address"},
		{vault.MCPServer{Name: "a", URL: "https://localhost/mcp"}, "not a public host name"},
		{vault.MCPServer{Name: "a", URL: "https://app.localhost/mcp"}, "not a public host name"},
		{vault.MCPServer{Name: "a", URL: "https://wb.example.com", Headers: map[string]string{"Bad Name": "x"}}, "not a header name"},
		{vault.MCPServer{Name: "a", URL: "https://wb.example.com", Headers: map[string]string{"X-Token": "a\r\nInjected: 1"}}, "line breaks"},
		{vault.MCPServer{Name: "a", URL: "https://wb.example.com", Headers: map[string]string{"Host": "evil.example"}}, "set by Factory or the agent"},
		{vault.MCPServer{Name: "a", URL: "https://wb.example.com", Headers: map[string]string{"mcp-session-id": "x"}}, "set by Factory or the agent"},
		{vault.MCPServer{Name: "a", URL: "https://wb.example.com", Headers: map[string]string{"Factory-Run": "x"}}, "set by Factory or the agent"},
		{vault.MCPServer{Name: "a", URL: "https://wb.example.com", Headers: map[string]string{"X-Token": long}}, "longer than"},
		{vault.MCPServer{Name: "a", URL: "https://wb.example.com", Headers: map[string]string{"x-token": "1", "X-Token": "2"}}, "named twice"},
	} {
		got, err := CheckMCPServers([]vault.MCPServer{c.in})
		switch {
		case c.want == "" && err != nil:
			t.Errorf("%+v: %v", c.in, err)
		case c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)):
			t.Errorf("%+v: %v, want %q", c.in.Name, err, c.want)
		}
		if c.want == "" && err == nil && got[0].Name != strings.ToLower(strings.TrimSpace(c.in.Name)) {
			t.Errorf("name kept as %q", got[0].Name)
		}
	}
	got, _ := CheckMCPServers([]vault.MCPServer{{Name: "wb", URL: "https://wb.example.com", Headers: map[string]string{"authorization": "Bearer x"}}})
	if got[0].Headers["Authorization"] != "Bearer x" {
		t.Fatalf("headers = %v", got[0].Headers)
	}
	if _, err := CheckMCPServers([]vault.MCPServer{{Name: "a", URL: "https://a.example.com"}, {Name: "A", URL: "https://b.example.com"}}); err == nil || !strings.Contains(err.Error(), "named twice") {
		t.Fatalf("twice: %v", err)
	}
	many := make([]vault.MCPServer, MaxMCPServers+1)
	for i := range many {
		many[i] = vault.MCPServer{Name: string(rune('a' + i)), URL: "https://a.example.com"}
	}
	if _, err := CheckMCPServers(many); err == nil {
		t.Fatal("too many servers were taken")
	}
	headers := map[string]string{}
	for i := range MaxMCPHeaders + 1 {
		headers["X-H"+string(rune('a'+i))] = "1"
	}
	if _, err := CheckMCPServers([]vault.MCPServer{{Name: "a", URL: "https://a.example.com", Headers: headers}}); err == nil {
		t.Fatal("too many headers were taken")
	}
}

package egress

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httputil"
	"net/netip"
	"net/textproto"
	"net/url"
	"regexp"
	"strings"
	"sync/atomic"

	"golang.org/x/net/http/httpguts"

	"factory/internal/vault"
)

// A run's MCP servers are reached through the egress, so their secrets stay
// on the server: the agent's MCP client talks plain HTTP to the gateway at
// /mcp/<name>/, the gateway passes the request on to the server, and there
// the exit adds the headers the run's caller gave and sends it on over
// HTTPS. The servers need no allowlist entry; their caller chose them.

// PathMCP carries requests to a run's MCP servers: /egress/mcp/<name>/<rest>.
const PathMCP = "/egress/mcp/"

// Limits on a run's MCP servers.
const (
	MaxMCPServers     = 10
	MaxMCPHeaders     = 20
	maxMCPHeaderBytes = 8 << 10
	maxMCPURL         = 2000
)

// mcpName is a server's name: it is part of the agent's tool names
// (mcp__<name>__<tool>) and of the gateway's path.
var mcpName = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,30}[a-z0-9])?$`)

// mcpReserved are headers the agent's MCP client or the transport set; a
// caller cannot replace them.
var mcpReserved = map[string]bool{
	"Accept": true, "Connection": true, "Content-Length": true, "Content-Type": true, "Host": true,
	"Keep-Alive": true, "Last-Event-Id": true, "Mcp-Protocol-Version": true, "Mcp-Session-Id": true,
	"Proxy-Authenticate": true, "Proxy-Authorization": true, "Proxy-Connection": true, "Te": true,
	"Trailer": true, "Transfer-Encoding": true, "Upgrade": true, HeaderRun: true,
}

// CheckMCPServers checks the MCP servers a caller gives a run and returns
// them as they are kept: names in lower case, addresses as parsed, header
// names in canonical form.
func CheckMCPServers(in []vault.MCPServer) ([]vault.MCPServer, error) {
	if len(in) > MaxMCPServers {
		return nil, fmt.Errorf("a run may have at most %d MCP servers", MaxMCPServers)
	}
	out := make([]vault.MCPServer, 0, len(in))
	seen := map[string]bool{}
	for _, s := range in {
		name := strings.ToLower(strings.TrimSpace(s.Name))
		if !mcpName.MatchString(name) {
			return nil, fmt.Errorf("%q is not a name for an MCP server: use 1 to 32 lower-case letters, digits and inner hyphens", s.Name)
		}
		if seen[name] {
			return nil, fmt.Errorf("the MCP server %s is named twice", name)
		}
		seen[name] = true
		u, err := CheckMCPURL(s.URL)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		headers, err := checkMCPHeaders(s.Headers)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		out = append(out, vault.MCPServer{Name: name, URL: u, Headers: headers})
	}
	return out, nil
}

// CheckMCPURL checks the address of an MCP server: HTTPS to a public host,
// as for a run's destinations and webhooks. The dialer checks again where
// the name leads when it connects.
func CheckMCPURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	u, err := url.Parse(raw)
	switch {
	case raw == "":
		return "", errors.New("the url is missing")
	case len(raw) > maxMCPURL:
		return "", errors.New("the url is too long")
	case err != nil:
		return "", fmt.Errorf("%q is not a URL", raw)
	case u.Scheme != "https":
		return "", errors.New("the url must start with https://")
	case u.User != nil:
		return "", errors.New("the url cannot hold a user or password; send them as a header")
	case u.Fragment != "" || strings.Contains(raw, "#"):
		return "", errors.New("the url cannot hold a fragment")
	case u.Hostname() == "":
		return "", errors.New("the url has no host")
	}
	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	if ip, err := netip.ParseAddr(host); err == nil {
		if !Public(ip) {
			return "", fmt.Errorf("%s is not a public address", host)
		}
	} else if !strings.Contains(host, ".") || strings.HasSuffix(host, ".localhost") {
		return "", fmt.Errorf("%s is not a public host name", host)
	}
	return u.String(), nil
}

func checkMCPHeaders(in map[string]string) (map[string]string, error) {
	if len(in) > MaxMCPHeaders {
		return nil, fmt.Errorf("at most %d headers", MaxMCPHeaders)
	}
	if len(in) == 0 {
		return nil, nil
	}
	out := make(map[string]string, len(in))
	for k, v := range in {
		name := textproto.CanonicalMIMEHeaderKey(strings.TrimSpace(k))
		switch {
		case !httpguts.ValidHeaderFieldName(name):
			return nil, fmt.Errorf("%q is not a header name", k)
		case mcpReserved[name] || strings.HasPrefix(name, "Factory-"):
			return nil, fmt.Errorf("the header %s is set by Factory or the agent", name)
		case !httpguts.ValidHeaderFieldValue(v) || strings.ContainsAny(v, "\r\n"):
			return nil, fmt.Errorf("the value of %s cannot hold line breaks or control characters", name)
		case len(v) > maxMCPHeaderBytes:
			return nil, fmt.Errorf("the value of %s is longer than %d bytes", name, maxMCPHeaderBytes)
		}
		if _, dup := out[name]; dup {
			return nil, fmt.Errorf("the header %s is named twice", name)
		}
		out[name] = v
	}
	return out, nil
}

// mcp passes a request of the agent's MCP client on to the run's MCP server
// of that name, with the headers its caller gave. Answers stream through
// as they come, for the server's events.
func (e *Exit) mcp(w http.ResponseWriter, r *http.Request, hostID, runID string) {
	name, rest, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, PathMCP), "/")
	ent := e.Log.start(Entry{Host: hostID, Run: runID, Kind: "mcp", Target: name})
	deny := func(status int, msg string) {
		e.Log.finish(ent, func(x *Entry) { x.Decision, x.Status, x.Note = Denied, status, msg })
		plain(w, status, "Factory: "+msg)
	}
	if !mcpName.MatchString(name) || strings.Contains(rest, "..") {
		deny(http.StatusNotFound, "no such MCP path; use /mcp/<server>/")
		return
	}
	srv, err := e.Vault.MCPServerFor(runID, name)
	if errors.Is(err, vault.ErrNoMCPServer) {
		deny(http.StatusNotFound, "this run has no MCP server "+name)
		return
	}
	if err != nil {
		deny(http.StatusInternalServerError, "the headers of the MCP server "+name+" cannot be read: "+err.Error())
		return
	}
	target, err := url.Parse(srv.URL)
	if err != nil {
		deny(http.StatusInternalServerError, "the address of the MCP server "+name+" cannot be read")
		return
	}
	ent.Target = name + " " + target.Host
	in := &countingBody{ReadCloser: r.Body}
	r.Body = in
	out := &countingWriter{ResponseWriter: w}
	var status atomic.Int64
	rp := &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			u := *target
			if rest != "" {
				u.Path = strings.TrimSuffix(u.Path, "/") + "/" + rest
				u.RawPath = ""
			}
			if q := pr.In.URL.RawQuery; q != "" {
				if u.RawQuery != "" {
					u.RawQuery += "&"
				}
				u.RawQuery += q
			}
			pr.Out.URL, pr.Out.Host = &u, u.Host
			// What the sandbox sends cannot stand in for the caller's
			// headers, nor carry a credential of its own.
			for _, h := range []string{HeaderRun, "Cookie", "Authorization", "Proxy-Authorization"} {
				pr.Out.Header.Del(h)
			}
			for k, v := range srv.Headers {
				pr.Out.Header.Set(k, v)
			}
		},
		Transport:     e.tr,
		FlushInterval: -1,
		ModifyResponse: func(res *http.Response) error {
			status.Store(int64(res.StatusCode))
			if res.StatusCode != http.StatusUnauthorized && res.StatusCode != http.StatusForbidden {
				return nil
			}
			// A 401 would start an OAuth sign-in in the agent that nobody
			// can complete, and the server's own words may echo a secret.
			msg := fmt.Sprintf("Factory: the MCP server %s refused this run's credentials (HTTP %d). Whoever started the run must give it new ones; until then its tools cannot be used.\n", name, res.StatusCode)
			res.Body.Close()
			res.StatusCode, res.Status = http.StatusForbidden, "403 Forbidden"
			res.Header = http.Header{"Content-Type": {"text/plain; charset=utf-8"}}
			res.Body = io.NopCloser(strings.NewReader(msg))
			res.ContentLength = int64(len(msg))
			return nil
		},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			if r.Context().Err() != nil {
				return
			}
			status.Store(http.StatusBadGateway)
			msg := err.Error()
			if errors.Is(err, ErrPrivate) {
				msg = target.Hostname() + " resolves to an address that is not public"
			}
			plain(w, http.StatusBadGateway, "Factory: the MCP server "+name+" cannot be reached: "+msg)
		},
	}
	rp.ServeHTTP(out, r)
	e.Log.finish(ent, func(x *Entry) {
		x.Status, x.Up, x.Down = int(status.Load()), in.n.Load(), out.n.Load()
		switch {
		case x.Status == 0 || x.Status >= 500:
			x.Decision = Failed
		case x.Status == http.StatusUnauthorized || x.Status == http.StatusForbidden:
			x.Decision, x.Note = Denied, "the MCP server refused the run's credentials"
		default:
			x.Decision = Allowed
		}
	})
}

// mcpGateway passes a request of the agent's MCP client on to the server.
// The path starts with the server's name: /mcp/<name>/...
func (g *Gateway) mcp(w http.ResponseWriter, r *http.Request, run string) {
	target, _ := url.Parse(serverURL)
	rp := &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(target)
			pr.Out.URL.Path = PathMCP + strings.TrimPrefix(pr.In.URL.Path, "/mcp/")
			pr.Out.URL.RawPath = ""
			pr.Out.Header.Set(HeaderRun, run)
		},
		Transport:     g.Link,
		FlushInterval: -1,
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			if r.Context().Err() != nil {
				return
			}
			g.failed.Add(1)
			plain(w, http.StatusBadGateway, "Factory: the server cannot be reached from this host: "+err.Error())
		},
	}
	rp.ServeHTTP(w, r)
}

// MCPPath is where the gateway serves a run's MCP server of that name.
func MCPPath(name string) string { return "/mcp/" + name }

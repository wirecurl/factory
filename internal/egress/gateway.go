package egress

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"sync/atomic"
	"time"

	"factory/internal/link"
)

// serverURL addresses the central server on the egress connection; the
// connection itself decides where requests go.
const serverURL = "https://factory-server"

// Gateway runs on a host and listens on the sandboxes' network. Sandboxes
// use it as their HTTP proxy, for everything else, as the base address of
// the model APIs (/<provider>/...), and as the address of their run's MCP
// servers (/mcp/<name>/...). It knows which run a request is from
// by the address it comes from, and sends it on over the egress connection.
type Gateway struct {
	// Link carries requests to the server: the host's egress connection.
	Link http.RoundTripper
	// RunFor returns the run whose sandbox has this network address.
	RunFor func(ctx context.Context, ip string) (string, bool)

	requests, denied, failed, active atomic.Int64
	plain                            *http.Transport
}

// Stats are the gateway's counts since the host started.
type Stats struct {
	Requests int64 `json:"requests"`
	Denied   int64 `json:"denied"`
	Failed   int64 `json:"failed"`
	Active   int64 `json:"active"`
}

func (g *Gateway) Stats() Stats {
	return Stats{Requests: g.requests.Load(), Denied: g.denied.Load(), Failed: g.failed.Load(), Active: g.active.Load()}
}

type runKey struct{}

// Serve answers on ln until it is closed.
func (g *Gateway) Serve(ln net.Listener) error {
	g.plain = &http.Transport{
		// Each request dials through the server for its own run; a pool
		// keyed by address alone would mix runs.
		DisableKeepAlives: true,
		DialContext: func(ctx context.Context, _, addr string) (net.Conn, error) {
			run, _ := ctx.Value(runKey{}).(string)
			return g.dial(ctx, run, addr)
		},
	}
	srv := &http.Server{Handler: g, ReadHeaderTimeout: 30 * time.Second}
	return srv.Serve(ln)
}

func (g *Gateway) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	g.requests.Add(1)
	g.active.Add(1)
	defer g.active.Add(-1)
	ip, _, _ := net.SplitHostPort(r.RemoteAddr)
	run, ok := g.RunFor(r.Context(), ip)
	if !ok {
		g.denied.Add(1)
		plain(w, http.StatusForbidden, "Factory: "+ip+" is not a sandbox of this host")
		return
	}
	r = r.WithContext(context.WithValue(r.Context(), runKey{}, run))
	switch {
	case r.Method == http.MethodConnect:
		g.tunnel(w, r, run)
	case r.URL.IsAbs() && !self(r):
		g.forward(w, r)
	case strings.HasPrefix(r.URL.Path, "/git/"):
		g.git(w, r, run)
	case strings.HasPrefix(r.URL.Path, "/mcp/"):
		g.mcp(w, r, run)
	default:
		g.api(w, r, run)
	}
}

// git passes Git's requests on to the server, which adds the token for the
// run's repository. The path starts with the Git host: /git/github.com/...
func (g *Gateway) git(w http.ResponseWriter, r *http.Request, run string) {
	target, _ := url.Parse(serverURL)
	rp := &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(target)
			pr.Out.URL.Path = PathGit + strings.TrimPrefix(pr.In.URL.Path, "/git/")
			pr.Out.URL.RawPath = ""
			pr.Out.Header.Del("Authorization")
			pr.Out.Header.Set(HeaderRun, run)
		},
		Transport:     g.Link,
		FlushInterval: -1,
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			g.failed.Add(1)
			plain(w, http.StatusBadGateway, "Factory: the server cannot be reached from this host: "+err.Error())
		},
	}
	rp.ServeHTTP(w, r)
}

// self reports whether a proxy request is addressed to the gateway itself,
// as when a client sends its model API requests through its proxy setting.
func self(r *http.Request) bool {
	la, ok := r.Context().Value(http.LocalAddrContextKey).(net.Addr)
	return ok && r.URL.Host == la.String()
}

// DeniedError is the server's refusal of a destination.
type DeniedError struct {
	Status int
	Msg    string
}

func (e *DeniedError) Error() string { return e.Msg }

// dial connects to addr through the server.
func (g *Gateway) dial(ctx context.Context, run, addr string) (net.Conn, error) {
	c, res, err := link.DialStream(ctx, g.Link, serverURL+PathConnect+"?addr="+url.QueryEscape(addr), http.Header{HeaderRun: {run}})
	if err != nil {
		return nil, fmt.Errorf("the server cannot be reached: %w", err)
	}
	if res != nil {
		defer res.Body.Close()
		b, _ := io.ReadAll(io.LimitReader(res.Body, 2048))
		return nil, &DeniedError{Status: res.StatusCode, Msg: strings.TrimSpace(string(b))}
	}
	return c, nil
}

func (g *Gateway) refuse(w http.ResponseWriter, err error) {
	var de *DeniedError
	if errors.As(err, &de) {
		g.denied.Add(1)
		plain(w, de.Status, de.Msg)
		return
	}
	g.failed.Add(1)
	plain(w, http.StatusBadGateway, "Factory: "+err.Error())
}

// tunnel serves CONNECT: the sandbox's TLS goes through untouched.
func (g *Gateway) tunnel(w http.ResponseWriter, r *http.Request, run string) {
	addr := r.Host
	if _, _, err := net.SplitHostPort(addr); err != nil {
		addr = net.JoinHostPort(addr, "443")
	}
	up, err := g.dial(r.Context(), run, addr)
	if err != nil {
		g.refuse(w, err)
		return
	}
	defer up.Close()
	hj, ok := w.(http.Hijacker)
	if !ok {
		plain(w, http.StatusInternalServerError, "Factory: cannot take over the connection")
		return
	}
	down, brw, err := hj.Hijack()
	if err != nil {
		return
	}
	defer down.Close()
	if _, err := io.WriteString(down, "HTTP/1.1 200 Connection established\r\n\r\n"); err != nil {
		return
	}
	done := make(chan struct{})
	go func() {
		// Read through brw, which may hold bytes sent right after the
		// CONNECT line.
		_, _ = io.Copy(up, brw.Reader)
		if cw, ok := up.(interface{ CloseWrite() error }); ok {
			_ = cw.CloseWrite()
		}
		close(done)
	}()
	_, _ = io.Copy(down, up)
	if tc, ok := down.(*net.TCPConn); ok {
		_ = tc.CloseWrite()
	}
	select {
	case <-done:
	case <-time.After(5 * time.Second):
	}
}

// forward serves plain HTTP proxy requests (http:// addresses).
func (g *Gateway) forward(w http.ResponseWriter, r *http.Request) {
	rp := &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.Out.URL = pr.In.URL
			pr.Out.Host = pr.In.Host
			pr.Out.Header.Del("Proxy-Authorization")
		},
		Transport:     g.plain,
		FlushInterval: -1,
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			g.refuse(w, err)
		},
	}
	rp.ServeHTTP(w, r)
}

// api passes requests for a model API on to the server, which adds the
// credential. The path starts with the provider: /anthropic/v1/messages.
func (g *Gateway) api(w http.ResponseWriter, r *http.Request, run string) {
	provider, _, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"), "/")
	if _, ok := Upstreams[provider]; !ok {
		plain(w, http.StatusNotFound, "Factory: this is the sandbox's proxy; use it as HTTP proxy or under /<provider>/")
		return
	}
	target, _ := url.Parse(serverURL)
	rp := &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(target)
			pr.Out.URL.Path = strings.TrimSuffix(PathAPI, "/") + pr.In.URL.Path
			pr.Out.URL.RawPath = ""
			pr.Out.Header.Del("Authorization")
			pr.Out.Header.Del("X-Api-Key")
			pr.Out.Header.Set(HeaderRun, run)
		},
		Transport:     g.Link,
		FlushInterval: -1,
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			g.failed.Add(1)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadGateway)
			_ = json.NewEncoder(w).Encode(map[string]any{"type": "error", "error": map[string]string{
				"type": "api_error", "message": "Factory: the server cannot be reached from this host: " + err.Error()}})
		},
	}
	rp.ServeHTTP(w, r)
}

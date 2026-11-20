package server

import (
	"context"
	"errors"
	"fmt"
	"html"
	"net"
	"net/http"
	"net/http/httputil"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"factory/internal/host"
)

// Preview serves the ports of sandboxes at <port>-<key>.<Domain>, the
// addresses host.Manager.PreviewURL hands out. It belongs on a listener of
// its own that may be public: it answers nothing but those addresses, never
// the API, and the run's key in the address is the only access check.
type Preview struct {
	Domain string // with or without a port
	// DomainFunc, when set, is asked for the domain on every request, so it
	// can change while the server runs.
	DomainFunc func() string
	Dial       func(ctx context.Context, key string, port int) (net.Conn, error)

	once  sync.Once
	proxy *httputil.ReverseProxy
}

var previewLabel = regexp.MustCompile(`^([0-9]{1,5})-([a-z2-7]{16})$`)

// The transport pools connections by URL host, so each run and port gets a
// host name of its own and connections never cross between sandboxes.
const upstreamSuffix = ".sandbox.factory"

func stripPort(h string) string {
	if hh, _, err := net.SplitHostPort(h); err == nil {
		return hh
	}
	return h
}

// target reads the port and the run's key from a request's host.
func (p *Preview) target(hostport string) (port int, key string, ok bool) {
	h := strings.ToLower(strings.TrimSuffix(stripPort(hostport), "."))
	domain := p.Domain
	if p.DomainFunc != nil {
		domain = p.DomainFunc()
	}
	if domain == "" {
		return 0, "", false
	}
	suffix := "." + strings.ToLower(stripPort(domain))
	if !strings.HasSuffix(h, suffix) {
		return 0, "", false
	}
	m := previewLabel.FindStringSubmatch(strings.TrimSuffix(h, suffix))
	if m == nil {
		return 0, "", false
	}
	port, err := strconv.Atoi(m[1])
	if err != nil || port < 1 || port > 65535 {
		return 0, "", false
	}
	return port, m[2], true
}

func (p *Preview) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if _, _, ok := p.target(r.Host); !ok {
		previewPage(w, http.StatusNotFound, "Unknown address", "This address does not belong to any run.", false)
		return
	}
	p.once.Do(p.build)
	p.proxy.ServeHTTP(w, r)
}

func requestOrigin(r *http.Request) string {
	if r.TLS != nil {
		return "https://" + r.Host
	}
	return "http://" + r.Host
}

func (p *Preview) build() {
	p.proxy = &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			port, key, _ := p.target(pr.In.Host)
			local := "localhost:" + strconv.Itoa(port)
			pr.Out.URL.Scheme = "http"
			pr.Out.URL.Host = fmt.Sprintf("%s-%d%s", key, port, upstreamSuffix)
			pr.SetXForwarded()
			// The app sees itself on localhost, as its developer runs it. Dev
			// servers check the host (Vite) and the origin (Next.js) and would
			// refuse a foreign one.
			pr.Out.Host = local
			if pr.Out.Header.Get("Origin") == requestOrigin(pr.In) {
				pr.Out.Header.Set("Origin", "http://"+local)
			}
		},
		Transport: &http.Transport{
			DialContext: func(ctx context.Context, _, addr string) (net.Conn, error) {
				name := strings.TrimSuffix(stripPort(addr), upstreamSuffix)
				i := strings.LastIndexByte(name, '-')
				if i < 0 {
					return nil, host.ErrNoPreview
				}
				port, err := strconv.Atoi(name[i+1:])
				if err != nil {
					return nil, host.ErrNoPreview
				}
				return p.Dial(ctx, name[:i], port)
			},
			MaxIdleConnsPerHost: 16,
			IdleConnTimeout:     30 * time.Second,
		},
		ModifyResponse: func(res *http.Response) error {
			// Redirects to the app's own localhost address lead back here.
			if loc := res.Header.Get("Location"); loc != "" {
				port := strings.TrimPrefix(res.Request.Host, "localhost:")
				for _, own := range []string{"http://localhost:" + port, "http://127.0.0.1:" + port} {
					if loc == own || strings.HasPrefix(loc, own+"/") {
						origin := res.Request.Header.Get("X-Forwarded-Proto") + "://" + res.Request.Header.Get("X-Forwarded-Host")
						res.Header.Set("Location", origin+strings.TrimPrefix(loc, own))
						break
					}
				}
			}
			return nil
		},
		// The error handler gets the outgoing request, addressed to localhost.
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			port := strings.TrimPrefix(r.Host, "localhost:")
			var pe *host.PortError
			switch {
			case errors.Is(err, context.Canceled):
				return
			case errors.Is(err, host.ErrNoPreview):
				previewPage(w, http.StatusNotFound, "Unknown address", "No run is published at this address.", false)
			case errors.Is(err, host.ErrAsleep):
				previewPage(w, http.StatusServiceUnavailable, "The sandbox is asleep",
					"Its processes ended when it went to sleep. Wake the run in Factory and start the server again.", false)
			case errors.As(err, &pe):
				previewPage(w, http.StatusBadGateway, "Nothing is listening on port "+port,
					"The server in the sandbox is not running (yet). This page tries again every few seconds.", true)
			default:
				previewPage(w, http.StatusBadGateway, "The preview is not available", err.Error(), true)
			}
		},
	}
}

func previewPage(w http.ResponseWriter, status int, title, text string, retry bool) {
	refresh := ""
	if retry {
		refresh = `<meta http-equiv="refresh" content="4">`
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	fmt.Fprintf(w, `<!doctype html><html><head><meta charset="utf-8"><meta name="viewport" content="width=device-width">%s<title>%s</title>
<style>body{font:15px/1.5 system-ui,sans-serif;max-width:36rem;margin:15vh auto;padding:0 1.5rem;color:#333}h1{font-size:1.2rem}p{color:#666}@media(prefers-color-scheme:dark){body{background:#111;color:#ddd}p{color:#999}}</style>
</head><body><h1>%s</h1><p>%s</p><p><small>Factory preview</small></p></body></html>`,
		refresh, html.EscapeString(title), html.EscapeString(title), html.EscapeString(text))
}

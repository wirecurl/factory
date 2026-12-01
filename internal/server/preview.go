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
	// WakeLink, when set, is the address in Factory's interface where a
	// signed-in person wakes a sleeping run and starts its services; "" when
	// there is none.
	WakeLink func(key string, port int) string
	// Framer, when set, returns the origin of Factory's interface, which
	// shows previews in a frame; "" when it has none. Apps often forbid
	// being framed; that origin may frame them all the same, no other.
	Framer func() string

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
		previewPage(w, http.StatusNotFound, "Unknown address", "This address does not belong to any run.", false, "")
		return
	}
	p.once.Do(p.build)
	// Redirects to the app's localhost address go back to where it was
	// asked, which the app is not told.
	p.proxy.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), publicOrigin{}, requestOrigin(r))))
}

type publicOrigin struct{}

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
			// The app sees itself on localhost, as its developer runs it. Dev
			// servers check the host (Vite) and the origin (Next.js) and would
			// refuse a foreign one. It is not told the public address either:
			// Next.js takes X-Forwarded-Host over the host and then refuses
			// a form whose origin is localhost.
			pr.SetXForwarded()
			pr.Out.Header.Del("X-Forwarded-Host")
			pr.Out.Header.Del("X-Forwarded-Proto")
			pr.Out.Host = local
			if pr.Out.Header.Get("Origin") == requestOrigin(pr.In) {
				pr.Out.Header.Set("Origin", "http://"+local)
			}
		},
		Transport: &http.Transport{
			DialContext: func(ctx context.Context, _, addr string) (net.Conn, error) {
				key, port, ok := upstreamTarget(addr)
				if !ok {
					return nil, host.ErrNoPreview
				}
				return p.Dial(ctx, key, port)
			},
			MaxIdleConnsPerHost: 16,
			IdleConnTimeout:     30 * time.Second,
		},
		ModifyResponse: func(res *http.Response) error {
			// Redirects to the app's own localhost address lead back here.
			if loc := res.Header.Get("Location"); loc != "" {
				port := strings.TrimPrefix(res.Request.Host, "localhost:")
				origin, _ := res.Request.Context().Value(publicOrigin{}).(string)
				for _, own := range []string{"http://localhost:" + port, "http://127.0.0.1:" + port} {
					if origin != "" && (loc == own || strings.HasPrefix(loc, own+"/")) {
						res.Header.Set("Location", origin+strings.TrimPrefix(loc, own))
						break
					}
				}
			}
			if p.Framer != nil {
				if f := p.Framer(); f != "" {
					allowFramer(res.Header, f)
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
				previewPage(w, http.StatusNotFound, "Unknown address", "No run is published at this address.", false, "")
			case errors.Is(err, host.ErrWaking):
				previewPage(w, http.StatusServiceUnavailable, "Waking the sandbox",
					"The sandbox was asleep. It is starting again with its server, which takes a few seconds. This page reloads by itself.", true, "")
			case errors.Is(err, host.ErrStarting):
				previewPage(w, http.StatusServiceUnavailable, "The sandbox is starting",
					"It takes a few seconds until its server answers. This page reloads by itself.", true, "")
			case errors.Is(err, host.ErrWakeFailed):
				previewPage(w, http.StatusBadGateway, "The sandbox could not be woken",
					strings.TrimPrefix(err.Error(), host.ErrWakeFailed.Error()+": ")+". Try again in a minute.", false, "")
			case errors.Is(err, host.ErrAsleep):
				link := ""
				if key, n, ok := upstreamTarget(r.URL.Host); ok && p.WakeLink != nil {
					link = p.WakeLink(key, n)
				}
				text := "Its processes ended when it went to sleep. Whoever works on the run can wake it in Factory."
				if link != "" {
					text = "Its processes ended when it went to sleep. If you work on the run in Factory, you can wake it and start its server again."
				}
				previewPage(w, http.StatusServiceUnavailable, "The sandbox is asleep", text, false, link)
			case errors.As(err, &pe):
				previewPage(w, http.StatusBadGateway, "Nothing is listening on port "+port,
					"The server in the sandbox is not running (yet). This page tries again every few seconds.", true, "")
			default:
				previewPage(w, http.StatusBadGateway, "The preview is not available", err.Error(), true, "")
			}
		},
	}
}

// allowFramer lets framer show the response in a frame where the app
// forbids being framed: X-Frame-Options goes, and frame-ancestors in a
// Content-Security-Policy allow framer and nothing else. An app that said
// nothing about frames is left as it is.
func allowFramer(h http.Header, framer string) {
	forbids := h.Get("X-Frame-Options") != ""
	h.Del("X-Frame-Options")
	policies := h.Values("Content-Security-Policy")
	found := false
	for i, policy := range policies {
		parts := strings.Split(policy, ";")
		for j, d := range parts {
			if f := strings.Fields(d); len(f) > 0 && strings.EqualFold(f[0], "frame-ancestors") {
				parts[j] = " frame-ancestors " + framer
				found = true
			}
		}
		policies[i] = strings.TrimSpace(strings.Join(parts, ";"))
	}
	if found {
		h["Content-Security-Policy"] = policies
	} else if forbids {
		h.Add("Content-Security-Policy", "frame-ancestors "+framer)
	}
}

// upstreamTarget reads the run's key and the port from the host name the
// proxy gives an outgoing request.
func upstreamTarget(addr string) (key string, port int, ok bool) {
	name := strings.TrimSuffix(stripPort(addr), upstreamSuffix)
	i := strings.LastIndexByte(name, '-')
	if i < 0 {
		return "", 0, false
	}
	port, err := strconv.Atoi(name[i+1:])
	if err != nil {
		return "", 0, false
	}
	return name[:i], port, true
}

// previewPage answers for a preview that cannot be shown. retry reloads it
// every few seconds; link, when set, adds a button to wake the run.
func previewPage(w http.ResponseWriter, status int, title, text string, retry bool, link string) {
	refresh := ""
	if retry {
		refresh = `<meta http-equiv="refresh" content="4">`
	}
	action := ""
	if link != "" {
		action = fmt.Sprintf(`<p><a class="button" href="%s">Wake and start the server</a></p>`, html.EscapeString(link))
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	fmt.Fprintf(w, `<!doctype html><html><head><meta charset="utf-8"><meta name="viewport" content="width=device-width">%s<title>%s</title>
<style>body{font:15px/1.5 system-ui,sans-serif;max-width:36rem;margin:15vh auto;padding:0 1.5rem;color:#333}h1{font-size:1.2rem}p{color:#666}a.button{display:inline-block;padding:.5rem 1.1rem;border-radius:999px;background:#222;color:#fff;text-decoration:none;font-weight:500}@media(prefers-color-scheme:dark){body{background:#111;color:#ddd}p{color:#999}a.button{background:#eee;color:#111}}</style>
</head><body><h1>%s</h1><p>%s</p>%s<p><small>Factory preview</small></p></body></html>`,
		refresh, html.EscapeString(title), html.EscapeString(title), html.EscapeString(text), action)
}

package server

import (
	"context"
	"crypto/tls"
	"errors"
	"log"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"factory/internal/certs"
	"factory/internal/vault"
)

// Front answers on the public ports. Over HTTPS it serves the interface's
// domain and the previews with Factory's own certificates. Over plain HTTP
// it answers the certificate authority's challenges, sends visitors of
// those addresses on to HTTPS, and serves previews while they have no
// certificate.
type Front struct {
	Web     *Web
	Preview *Preview
	// Site is what the interface's domain serves.
	Site http.Handler
}

func (f *Front) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	c := f.Web.Config.Get()
	host := strings.ToLower(strings.TrimSuffix(stripPort(r.Host), "."))
	secure := r.TLS != nil
	if !secure && f.Web.Certs.HandleHTTPChallenge(w, r) {
		return
	}
	if c.Web.HTTPS && c.Web.Domain != "" && host == c.Web.Domain {
		if !secure {
			toHTTPS(w, r)
			return
		}
		w.Header().Set("Strict-Transport-Security", "max-age=86400")
		f.Site.ServeHTTP(w, r)
		return
	}
	if _, _, ok := f.Preview.target(r.Host); ok {
		if !secure && f.Web.securePreviews() {
			toHTTPS(w, r)
			return
		}
		f.Preview.ServeHTTP(w, r)
		return
	}
	previewPage(w, http.StatusNotFound, "Unknown address", "This address does not belong to anything on this server.", false)
}

func toHTTPS(w http.ResponseWriter, r *http.Request) {
	status := http.StatusPermanentRedirect
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		status = http.StatusMovedPermanently
	}
	http.Redirect(w, r, "https://"+stripPort(r.Host)+r.URL.RequestURI(), status)
}

// SiteHandler is what the interface's own domain serves while there is no
// sign-in: the documentation, and a page that says how to reach the rest.
func SiteHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /docs/", serveDocs)
	mux.Handle("GET /docs", http.RedirectHandler("/docs/", http.StatusMovedPermanently))
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		fail(w, http.StatusForbidden, "the API is not open on this address until sign-in exists; use it on the server's local address")
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		if r.URL.Path != "/" {
			w.WriteHeader(http.StatusNotFound)
		}
		_, _ = w.Write([]byte(`<!doctype html><html><head><meta charset="utf-8"><meta name="viewport" content="width=device-width"><title>Factory</title>
<style>body{font:15px/1.55 system-ui,sans-serif;max-width:36rem;margin:15vh auto;padding:0 1.5rem;color:#333}h1{font-size:1.25rem}p{color:#555}a{color:inherit}@media(prefers-color-scheme:dark){body{background:#111;color:#ddd}p{color:#aaa}}</style>
</head><body><h1>Factory</h1>
<p>The interface opens on this address once sign-in is set up. Until then, reach it through an SSH tunnel to the server.</p>
<p><a href="/docs/">Documentation</a></p></body></html>`))
	})
	return mux
}

// PortStatus says whether a public port is open.
type PortStatus struct {
	Addr  string `json:"addr"`
	For   string `json:"for"`
	Open  bool   `json:"open"`
	Error string `json:"error,omitempty"`
}

type port struct {
	addr, purpose string
	tls           *tls.Config
	srv           *http.Server
	err           error
}

// Ports opens the HTTPS port, and port 80 for challenges and redirects,
// while Factory's HTTPS is on.
type Ports struct {
	Handler http.Handler
	TLS     *tls.Config
	// HTTPSAddr and HTTPAddr default to :443 and :80. HTTPAddr is "-" when
	// another listener already serves port 80 with the front.
	HTTPSAddr, HTTPAddr string

	mu    sync.Mutex
	ports []*port
}

func (p *Ports) init() {
	if p.ports != nil {
		return
	}
	if p.HTTPSAddr == "" {
		p.HTTPSAddr = ":443"
	}
	if p.HTTPAddr == "" {
		p.HTTPAddr = ":80"
	}
	p.ports = []*port{{addr: p.HTTPSAddr, purpose: "HTTPS", tls: p.TLS}}
	if p.HTTPAddr != "-" {
		p.ports = append(p.ports, &port{addr: p.HTTPAddr, purpose: "Certificate challenges and redirects to HTTPS"})
	}
}

// Apply opens or closes the ports.
func (p *Ports) Apply(on bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.init()
	for _, pt := range p.ports {
		switch {
		case on && pt.srv == nil:
			ln, err := net.Listen("tcp", pt.addr)
			pt.err = err
			if err != nil {
				log.Printf("web: cannot open %s: %v", pt.addr, err)
				continue
			}
			srv := &http.Server{Handler: p.Handler, ReadHeaderTimeout: 10 * time.Second, TLSConfig: pt.tls}
			pt.srv = srv
			go func() {
				var err error
				if srv.TLSConfig != nil {
					err = srv.ServeTLS(ln, "", "")
				} else {
					err = srv.Serve(ln)
				}
				if !errors.Is(err, http.ErrServerClosed) {
					log.Printf("web: %s: %v", ln.Addr(), err)
				}
			}()
		case !on && pt.srv != nil:
			_ = pt.srv.Close()
			pt.srv, pt.err = nil, nil
		case !on:
			pt.err = nil
		}
	}
}

// Status describes the ports.
func (p *Ports) Status() []PortStatus {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.init()
	out := []PortStatus{}
	for _, pt := range p.ports {
		s := PortStatus{Addr: pt.addr, For: pt.purpose, Open: pt.srv != nil}
		if pt.err != nil {
			s.Error = pt.err.Error()
		}
		out = append(out, s)
	}
	return out
}

// Close closes every port.
func (p *Ports) Close() { p.Apply(false) }

// Web runs Factory's own HTTPS from the settings: which certificates to
// get and which ports to open.
type Web struct {
	Ctx    context.Context
	Config *ConfigStore
	Vault  *vault.Vault
	Certs  *certs.Manager
	Ports  *Ports
	// PlainPreviews says whether previews are served over plain HTTP, on a
	// listener of their own.
	PlainPreviews bool
	// NewProvider makes the DNS provider; certs.NewProvider by default.
	NewProvider func(id, token string) (certs.Provider, error)
}

func (w *Web) provider(id string) (certs.Provider, vault.Credential, error) {
	if w.Vault == nil {
		return nil, vault.Credential{}, errors.New("this server keeps no credentials")
	}
	c, ok := w.Vault.Get(id)
	if !ok {
		return nil, c, vault.ErrNotFound
	}
	_, secret, err := w.Vault.For(c.Provider, id)
	if err != nil {
		return nil, c, err
	}
	newProvider := w.NewProvider
	if newProvider == nil {
		newProvider = certs.NewProvider
	}
	p, err := newProvider(c.Provider, secret)
	return p, c, err
}

// Apply brings certificates and ports in line with the settings.
func (w *Web) Apply() {
	c := w.Config.Get()
	s := certs.Settings{Email: c.Web.Email, Staging: c.Web.Staging}
	if c.Web.HTTPS {
		s.Site = c.Web.Domain
		if c.Web.DNSCredential != "" && c.PreviewDomain != "" {
			p, cred, err := w.provider(c.Web.DNSCredential)
			if err != nil {
				log.Printf("web: DNS token: %v", err)
			} else {
				s.Previews, s.DNS, s.DNSKey = c.PreviewDomain, p, cred.ID
			}
		}
	}
	w.Certs.Apply(w.Ctx, s)
	if w.Ports != nil {
		w.Ports.Apply(c.Web.HTTPS)
	}
}

func (w *Web) securePreviews() bool {
	c := w.Config.Get()
	return c.Web.HTTPS && c.Web.DNSCredential != "" && c.PreviewDomain != "" && w.Certs.Valid("*."+c.PreviewDomain)
}

// PreviewBase is the scheme and domain previews are published under, or
// empty strings when nothing serves them.
func (w *Web) PreviewBase() (scheme, domain string) {
	c := w.Config.Get()
	switch {
	case c.PreviewDomain == "":
		return "", ""
	case w.securePreviews():
		return "https", c.PreviewDomain
	case w.PlainPreviews:
		return c.PreviewScheme, c.PreviewDomain
	case c.Web.HTTPS && w.Ports != nil && w.plainOpen():
		return "http", c.PreviewDomain
	}
	return "", ""
}

func (w *Web) plainOpen() bool {
	for _, s := range w.Ports.Status() {
		if s.Open && s.Addr == w.Ports.HTTPAddr {
			return true
		}
	}
	return false
}

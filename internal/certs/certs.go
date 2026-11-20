// Package certs gets and renews Factory's own HTTPS certificates from
// Let's Encrypt: one for the interface's domain, proven over HTTP or TLS on
// this server, and a wildcard for the preview domain, proven with a TXT
// record set through the DNS provider's API.
package certs

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/caddyserver/certmagic"
	"github.com/mholt/acmez/v3"
	"github.com/mholt/acmez/v3/acme"
	"go.uber.org/zap"
)

// Settings say which certificates to have.
type Settings struct {
	// Site is the interface's domain, e.g. factory.example.com.
	Site string
	// Previews is the preview domain; it gets a certificate for *.Previews,
	// which needs DNS.
	Previews string
	DNS      Provider
	// DNSKey names the provider and token, so that a change is noticed.
	DNSKey  string
	Email   string
	Staging bool
}

func (s Settings) key() string {
	return strings.Join([]string{s.Site, s.Previews, s.DNSKey, s.Email, fmt.Sprint(s.Staging)}, "|")
}

// Status is what is known about one certificate.
type Status struct {
	Name string `json:"name"`
	// For is "interface" or "previews"; Proof is how the certificate
	// authority is shown that this server may have it: "http" or "dns".
	For   string `json:"for"`
	Proof string `json:"proof"`
	// State is "valid", "obtaining", "failed" or "waiting".
	State     string     `json:"state"`
	Error     string     `json:"error,omitempty"`
	Issuer    string     `json:"issuer,omitempty"`
	Staging   bool       `json:"staging"`
	NotBefore *time.Time `json:"notBefore,omitempty"`
	NotAfter  *time.Time `json:"notAfter,omitempty"`
	// RenewFrom is when renewal starts, a third of the lifetime before the end.
	RenewFrom *time.Time `json:"renewFrom,omitempty"`
	Attempted *time.Time `json:"attempted,omitempty"`
	Obtained  *time.Time `json:"obtained,omitempty"`
}

type progress struct {
	state     string
	err       string
	attempted *time.Time
	obtained  *time.Time
}

// Manager keeps the certificates. The zero value with Dir set is ready.
type Manager struct {
	Dir    string // where certificates and the account key are stored
	Logger *zap.Logger
	// Logf, when set, is told when a certificate is obtained or not.
	Logf func(format string, args ...any)

	once    sync.Once
	cache   *certmagic.Cache
	storage certmagic.Storage

	mu         sync.Mutex
	cur        Settings
	key        string
	site, wild *certmagic.Config
	siteIssuer *certmagic.ACMEIssuer
	cancel     context.CancelFunc
	progress   map[string]*progress
}

func (m *Manager) init() {
	m.once.Do(func() {
		m.storage = &certmagic.FileStorage{Path: m.Dir}
		m.progress = map[string]*progress{}
		if m.Logger == nil {
			m.Logger = zap.NewNop()
		}
		m.cache = certmagic.NewCache(certmagic.CacheOptions{GetConfigForCert: m.configFor, Logger: m.Logger})
	})
}

func (m *Manager) configFor(c certmagic.Certificate) (*certmagic.Config, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, n := range c.Names {
		if strings.HasPrefix(n, "*.") && m.wild != nil {
			return m.wild, nil
		}
	}
	if m.site != nil {
		return m.site, nil
	}
	if m.wild != nil {
		return m.wild, nil
	}
	return nil, errors.New("no certificates are wanted")
}

func (m *Manager) names() []string {
	var n []string
	if m.cur.Site != "" {
		n = append(n, m.cur.Site)
	}
	if m.cur.Previews != "" && m.cur.DNS != nil {
		n = append(n, "*."+m.cur.Previews)
	}
	return n
}

// Apply makes the certificates match s. Getting them takes a while and
// happens in the background; Status shows how it goes. Applying the same
// settings again does nothing.
func (m *Manager) Apply(ctx context.Context, s Settings) {
	m.init()
	s.Site = strings.ToLower(strings.TrimSuffix(s.Site, "."))
	s.Previews = strings.ToLower(strings.TrimSuffix(s.Previews, "."))
	m.mu.Lock()
	if s.key() == m.key {
		m.mu.Unlock()
		return
	}
	old := m.names()
	if m.cancel != nil {
		m.cancel()
	}
	m.cur, m.key = s, s.key()
	m.site, m.wild, m.siteIssuer = nil, nil, nil
	ca := certmagic.LetsEncryptProductionCA
	if s.Staging {
		ca = certmagic.LetsEncryptStagingCA
	}
	newConfig := func(dns Provider) (*certmagic.Config, *certmagic.ACMEIssuer) {
		cfg := certmagic.New(m.cache, certmagic.Config{Storage: m.storage, OnEvent: m.onEvent, Logger: m.Logger})
		tmpl := certmagic.ACMEIssuer{CA: ca, TestCA: certmagic.LetsEncryptStagingCA, Email: s.Email, Agreed: true, Logger: m.Logger}
		if dns != nil {
			tmpl.DNS01Solver = &certmagic.DNS01Solver{DNSManager: certmagic.DNSManager{DNSProvider: dns, Logger: m.Logger}}
		}
		iss := certmagic.NewACMEIssuer(cfg, tmpl)
		cfg.Issuers = []certmagic.Issuer{iss}
		return cfg, iss
	}
	if s.Site != "" {
		m.site, m.siteIssuer = newConfig(nil)
	}
	if s.Previews != "" && s.DNS != nil {
		m.wild, _ = newConfig(s.DNS)
	}
	wanted := m.names()
	for n := range m.progress {
		delete(m.progress, n)
	}
	for _, n := range wanted {
		m.progress[n] = &progress{state: "waiting"}
	}
	ctx, m.cancel = context.WithCancel(ctx)
	site, wild := m.site, m.wild
	m.mu.Unlock()

	// What was there before goes, even when the same names come back: they
	// may come from another authority now.
	var gone []certmagic.SubjectIssuer
	for _, n := range old {
		gone = append(gone, certmagic.SubjectIssuer{Subject: n})
	}
	m.cache.RemoveManaged(gone)
	if site != nil {
		if err := site.ManageAsync(ctx, []string{s.Site}); err != nil {
			m.failed(s.Site, err)
		}
	}
	if wild != nil {
		if err := wild.ManageAsync(ctx, []string{"*." + s.Previews}); err != nil {
			m.failed("*."+s.Previews, err)
		}
	}
}

func (m *Manager) failed(name string, err error) {
	now := time.Now().UTC()
	m.mu.Lock()
	defer m.mu.Unlock()
	if p := m.progress[name]; p != nil {
		p.state, p.err, p.attempted = "failed", short(err), &now
	}
}

// short is the part of an error a person needs: the authority's own
// explanation when there is one.
func short(err error) string {
	var p acme.Problem
	msg := err.Error()
	if errors.As(err, &p) && p.Detail != "" {
		msg = p.Detail
	}
	if len(msg) > 600 {
		msg = msg[:600] + "…"
	}
	return msg
}

func (m *Manager) onEvent(_ context.Context, event string, data map[string]any) error {
	name, _ := data["identifier"].(string)
	now := time.Now().UTC()
	m.mu.Lock()
	defer m.mu.Unlock()
	p := m.progress[name]
	if p == nil {
		return nil
	}
	switch event {
	case "cert_obtaining":
		p.state, p.attempted = "obtaining", &now
	case "cert_obtained":
		p.state, p.err, p.obtained = "", "", &now
		m.logf("certificate for %s obtained", name)
	case "cert_failed":
		p.state = "failed"
		if err, ok := data["error"].(error); ok {
			p.err = short(err)
		}
		m.logf("certificate for %s not obtained: %s", name, p.err)
	}
	return nil
}

func (m *Manager) logf(format string, args ...any) {
	if m.Logf != nil {
		m.Logf(format, args...)
	}
}

// GetCertificate is for tls.Config. It answers only for the wanted names,
// and solves the TLS challenge for the interface's domain.
func (m *Manager) GetCertificate(hello *tls.ClientHelloInfo) (*tls.Certificate, error) {
	m.init()
	name := strings.ToLower(strings.TrimSuffix(hello.ServerName, "."))
	m.mu.Lock()
	site, wild, s := m.site, m.wild, m.cur
	m.mu.Unlock()
	if site != nil && name == s.Site {
		return site.GetCertificate(hello)
	}
	if wild != nil {
		if label, ok := strings.CutSuffix(name, "."+s.Previews); ok && label != "" && !strings.Contains(label, ".") {
			return wild.GetCertificate(hello)
		}
	}
	return nil, fmt.Errorf("no certificate for %q", name)
}

// TLSConfig is the configuration for the HTTPS listener.
func (m *Manager) TLSConfig() *tls.Config {
	return &tls.Config{
		GetCertificate: m.GetCertificate,
		NextProtos:     []string{"h2", "http/1.1", acmez.ACMETLS1Protocol},
		MinVersion:     tls.VersionTLS12,
	}
}

// HandleHTTPChallenge answers the certificate authority's HTTP challenge
// for the interface's domain, and reports whether the request was one.
func (m *Manager) HandleHTTPChallenge(w http.ResponseWriter, r *http.Request) bool {
	m.mu.Lock()
	iss := m.siteIssuer
	m.mu.Unlock()
	return iss != nil && iss.HandleHTTPChallenge(w, r)
}

// Status describes each wanted certificate.
func (m *Manager) Status() []Status {
	m.init()
	m.mu.Lock()
	s := m.cur
	names := m.names()
	prog := map[string]progress{}
	for n, p := range m.progress {
		prog[n] = *p
	}
	m.mu.Unlock()
	out := []Status{}
	now := time.Now()
	for _, n := range names {
		st := Status{Name: n, For: "interface", Proof: "http", Staging: s.Staging}
		if strings.HasPrefix(n, "*.") {
			st.For, st.Proof = "previews", "dns"
		}
		p := prog[n]
		st.State, st.Error, st.Attempted, st.Obtained = p.state, p.err, p.attempted, p.obtained
		var best *certmagic.Certificate
		for _, c := range m.cache.AllMatchingCertificates(n) {
			if c.Leaf != nil && (best == nil || c.Leaf.NotAfter.After(best.Leaf.NotAfter)) {
				best = &c
			}
		}
		if best != nil {
			nb, na := best.Leaf.NotBefore.UTC(), best.Leaf.NotAfter.UTC()
			renew := na.Add(-na.Sub(nb) / 3)
			st.NotBefore, st.NotAfter, st.RenewFrom = &nb, &na, &renew
			st.Issuer = best.Leaf.Issuer.CommonName
			if len(best.Leaf.Issuer.Organization) > 0 {
				st.Issuer = best.Leaf.Issuer.Organization[0] + " " + st.Issuer
			}
			if now.Before(na) {
				// A failed renewal leaves the error next to a valid certificate.
				st.State = "valid"
			}
		}
		if st.State == "" {
			st.State = "waiting"
		}
		out = append(out, st)
	}
	return out
}

// Valid says whether there is a current certificate for name, such as
// "*.preview.example.net".
func (m *Manager) Valid(name string) bool {
	for _, s := range m.Status() {
		if s.Name == name {
			return s.State == "valid"
		}
	}
	return false
}

// Close stops renewing.
func (m *Manager) Close() {
	m.mu.Lock()
	if m.cancel != nil {
		m.cancel()
	}
	m.mu.Unlock()
	if m.cache != nil {
		m.cache.Stop()
	}
}

package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"factory/internal/certs"
	"factory/internal/vault"
)

// DomainsView is the "Domains and HTTPS" page: the settings, the DNS token
// without its secret, and how the certificates and ports are doing.
type DomainsView struct {
	Web           WebConfig            `json:"web"`
	PreviewDomain string               `json:"previewDomain"`
	PreviewScheme string               `json:"previewScheme"`
	LinkPublic    string               `json:"linkPublic"`
	PlainPreviews bool                 `json:"plainPreviews"` // a preview listener of its own
	Providers     []certs.ProviderInfo `json:"providers"`
	DNS           *vault.Credential    `json:"dns,omitempty"`
	Certificates  []certs.Status       `json:"certificates"`
	Ports         []PortStatus         `json:"ports"`
	// Previews is where previews are published now, "" when nowhere.
	Previews string   `json:"previews"`
	Server   []string `json:"server"` // this server's public addresses
	Warnings []string `json:"warnings"`
}

func (s *Server) domainsView() DomainsView {
	c := s.Config.Get()
	v := DomainsView{Web: c.Web, PreviewDomain: c.PreviewDomain, PreviewScheme: c.PreviewScheme, LinkPublic: c.LinkPublic,
		Providers: certs.Providers, Certificates: []certs.Status{}, Ports: []PortStatus{}, Server: []string{}, Warnings: []string{}}
	if s.Web == nil {
		return v
	}
	v.PlainPreviews = s.Web.PlainPreviews
	if c.Web.DNSCredential != "" && s.Vault != nil {
		if cred, ok := s.Vault.Get(c.Web.DNSCredential); ok {
			v.DNS = &cred
		}
	}
	v.Certificates = s.Web.Certs.Status()
	if s.Web.Ports != nil {
		v.Ports = s.Web.Ports.Status()
	}
	if scheme, domain := s.Web.PreviewBase(); domain != "" {
		v.Previews = scheme + "://<port>-<key>." + domain
	}
	for _, a := range certs.PublicAddrs() {
		v.Server = append(v.Server, a.String())
	}
	if c.Web.Domain != "" && c.PreviewDomain != "" && certs.SameSite(c.Web.Domain, stripPort(c.PreviewDomain)) {
		v.Warnings = append(v.Warnings, "The interface and the previews share a registrable domain, so a preview could set cookies the interface receives. Use a domain of its own for previews.")
	}
	if c.Web.HTTPS && c.PreviewDomain != "" && c.Web.DNSCredential == "" {
		v.Warnings = append(v.Warnings, "Previews stay on plain HTTP: their wildcard certificate needs a DNS provider token.")
	}
	return v
}

func (s *Server) getDomains(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.domainsView())
}

// DomainsRequest changes the settings. A DNS token is sent once, when it
// is new; the server keeps it in the vault.
type DomainsRequest struct {
	HTTPS         bool   `json:"https"`
	Domain        string `json:"domain"`
	PreviewDomain string `json:"previewDomain"`
	PreviewScheme string `json:"previewScheme"`
	Email         string `json:"email"`
	Staging       bool   `json:"staging"`
	// DNSProvider is "" for none. DNSToken replaces the stored token.
	DNSProvider string `json:"dnsProvider"`
	DNSToken    string `json:"dnsToken,omitempty"`
}

func dnsKind(provider string) (vault.Kind, bool) {
	for _, k := range vault.KindsFor(vault.ForDNS) {
		if k.Provider == provider {
			return k.Kind, true
		}
	}
	return "", false
}

func (s *Server) putDomains(w http.ResponseWriter, r *http.Request) {
	var body DomainsRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<14)).Decode(&body); err != nil {
		fail(w, http.StatusBadRequest, "body must be JSON")
		return
	}
	if s.Web == nil {
		fail(w, http.StatusNotFound, "this server does not run HTTPS itself")
		return
	}
	body.DNSToken = strings.TrimSpace(body.DNSToken)
	c := s.Config.Get()
	old := c.Web.DNSCredential
	c.Web.HTTPS, c.Web.Domain, c.Web.Email, c.Web.Staging = body.HTTPS, body.Domain, body.Email, body.Staging
	c.PreviewDomain = body.PreviewDomain
	if body.PreviewScheme != "" {
		c.PreviewScheme = body.PreviewScheme
	}
	if s.Vault == nil {
		if body.DNSProvider != "" {
			fail(w, http.StatusBadRequest, "this server keeps no credentials, so it cannot keep a DNS token")
			return
		}
		old, c.Web.DNSCredential = "", ""
	} else if cur, ok := s.Vault.Get(old); !ok || cur.Provider != body.DNSProvider {
		c.Web.DNSCredential = ""
	}
	var added *vault.Credential
	if body.DNSProvider != "" {
		kind, ok := dnsKind(body.DNSProvider)
		if !ok {
			fail(w, http.StatusBadRequest, "unknown DNS provider "+body.DNSProvider)
			return
		}
		if body.DNSToken != "" {
			// Try the token first, so a wrong paste shows at once and is not kept.
			if stripPort(body.PreviewDomain) == "" {
				fail(w, http.StatusBadRequest, "set the preview domain the token is for")
				return
			}
			newProvider := s.Web.NewProvider
			if newProvider == nil {
				newProvider = certs.NewProvider
			}
			p, err := newProvider(body.DNSProvider, body.DNSToken)
			if err == nil {
				ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
				_, err = p.Check(ctx, stripPort(body.PreviewDomain))
				cancel()
			}
			if err != nil {
				fail(w, http.StatusBadRequest, err.Error())
				return
			}
			cred, err := s.Vault.Add("DNS for "+stripPort(body.PreviewDomain), kind, "", body.DNSToken)
			if err != nil {
				fail(w, http.StatusBadRequest, err.Error())
				return
			}
			added, c.Web.DNSCredential = &cred, cred.ID
		}
		if c.Web.DNSCredential == "" {
			fail(w, http.StatusBadRequest, "paste the DNS provider's API token")
			return
		}
	}
	if err := s.Config.Put(c); err != nil {
		if added != nil {
			_ = s.Vault.Remove(added.ID)
		}
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	if old != "" && old != c.Web.DNSCredential {
		_ = s.Vault.Remove(old)
	}
	s.Web.Apply()
	writeJSON(w, http.StatusOK, s.domainsView())
}

// DomainsCheck is what public DNS and the DNS provider say about the
// settings.
type DomainsCheck struct {
	Lookups []certs.Lookup `json:"lookups"`
	Token   *TokenCheck    `json:"token,omitempty"`
}

// TokenCheck is the DNS provider's answer to the stored token.
type TokenCheck struct {
	OK   bool   `json:"ok"`
	Zone string `json:"zone,omitempty"`
	Text string `json:"text"`
}

// checkDomains looks the names up in public DNS, as the certificate
// authority will, and asks the DNS provider whether the token may change
// the preview domain's zone.
func (s *Server) checkDomains(w http.ResponseWriter, r *http.Request) {
	c := s.Config.Get()
	own := certs.PublicAddrs()
	out := DomainsCheck{Lookups: []certs.Lookup{}}
	if c.Web.Domain != "" {
		out.Lookups = append(out.Lookups, certs.CheckName(r.Context(), c.Web.Domain, "interface", false, own))
	}
	if p := stripPort(c.PreviewDomain); p != "" {
		out.Lookups = append(out.Lookups, certs.CheckName(r.Context(), p, "previews", true, own))
	}
	if c.Web.DNSCredential != "" && s.Web != nil {
		t := &TokenCheck{}
		out.Token = t
		p, _, err := s.Web.provider(c.Web.DNSCredential)
		if err == nil {
			ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
			t.Zone, err = p.Check(ctx, stripPort(c.PreviewDomain))
			cancel()
		}
		switch {
		case err == nil:
			t.OK, t.Text = true, "The token may change the zone "+t.Zone+"."
		case errors.Is(err, certs.ErrToken):
			t.Text = err.Error() + ". Check that it has read and write access."
		default:
			t.Text = err.Error()
		}
	}
	writeJSON(w, http.StatusOK, out)
}

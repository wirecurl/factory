package server

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/libdns/libdns"

	"factory/internal/certs"
	"factory/internal/vault"
)

func TestFrontSendsEachAddressToItsPlace(t *testing.T) {
	cfg := LoadConfig(filepath.Join(t.TempDir(), "server.json"), Config{LinkPublic: "x:1", PreviewScheme: "http",
		PreviewDomain: "preview.example", Web: WebConfig{HTTPS: true, Domain: "factory.example.com"}})
	web := &Web{Config: cfg, Certs: &certs.Manager{Dir: t.TempDir()}}
	t.Cleanup(web.Certs.Close)
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "the app") }))
	t.Cleanup(backend.Close)
	preview := &Preview{DomainFunc: func() string { return cfg.Get().PreviewDomain },
		Dial: func(context.Context, string, int) (net.Conn, error) {
			return net.Dial("tcp", backend.Listener.Addr().String())
		}}
	front := &Front{Web: web, Preview: preview, Site: SiteHandler()}
	plain := httptest.NewServer(front)
	t.Cleanup(plain.Close)
	secure := httptest.NewTLSServer(front)
	t.Cleanup(secure.Close)
	previewHost := "3000-" + testKey + ".preview.example"

	// Plain HTTP: the interface's domain moves to HTTPS; previews without a
	// certificate stay.
	res := get(t, plain, "factory.example.com", "/runs?x=1", nil)
	if res.StatusCode != http.StatusMovedPermanently || res.Header.Get("Location") != "https://factory.example.com/runs?x=1" {
		t.Fatalf("plain interface: %d %q", res.StatusCode, res.Header.Get("Location"))
	}
	res = get(t, plain, previewHost, "/", nil)
	if b, _ := io.ReadAll(res.Body); res.StatusCode != 200 || string(b) != "the app" {
		t.Fatalf("plain preview: %d %q", res.StatusCode, b)
	}
	if res := get(t, plain, "elsewhere.example", "/", nil); res.StatusCode != 404 {
		t.Fatalf("unknown host: %d", res.StatusCode)
	}

	// HTTPS: the interface's domain shows only the public part until there
	// is sign-in.
	getTLS := func(host, path string) (*http.Response, string) {
		req, _ := http.NewRequest("GET", secure.URL+path, nil)
		req.Host = host
		res, err := secure.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res, string(b)
	}
	res, body := getTLS("factory.example.com", "/")
	if res.StatusCode != 200 || !strings.Contains(body, "sign-in") || res.Header.Get("Strict-Transport-Security") == "" {
		t.Fatalf("site: %d %q", res.StatusCode, body)
	}
	if res, _ := getTLS("factory.example.com", "/api/runs"); res.StatusCode != http.StatusForbidden {
		t.Fatalf("API on the public domain: %d", res.StatusCode)
	}
	if res, body := getTLS(previewHost, "/"); res.StatusCode != 200 || body != "the app" {
		t.Fatalf("preview over HTTPS: %d %q", res.StatusCode, body)
	}

	// With HTTPS off, the domain is nothing special.
	c := cfg.Get()
	c.Web.HTTPS = false
	if err := cfg.Put(c); err != nil {
		t.Fatal(err)
	}
	if res := get(t, plain, "factory.example.com", "/", nil); res.StatusCode != 404 {
		t.Fatalf("interface domain with HTTPS off: %d", res.StatusCode)
	}
}

// fakeDNS accepts only the token "good-token", for zone example.net.
type fakeDNS struct{ token string }

func (f fakeDNS) AppendRecords(context.Context, string, []libdns.Record) ([]libdns.Record, error) {
	return nil, nil
}
func (f fakeDNS) DeleteRecords(context.Context, string, []libdns.Record) ([]libdns.Record, error) {
	return nil, nil
}
func (f fakeDNS) Check(_ context.Context, domain string) (string, error) {
	if f.token != "good-token" {
		return "", certs.ErrToken
	}
	return "example.net", nil
}

func TestDomainsKeepTheDNSTokenInTheVault(t *testing.T) {
	v, err := vault.Open(t.TempDir(), filepath.Join(t.TempDir(), "key"))
	if err != nil {
		t.Fatal(err)
	}
	cfg := LoadConfig(filepath.Join(t.TempDir(), "server.json"), Config{LinkPublic: "x:1", PreviewScheme: "http"})
	web := &Web{Ctx: context.Background(), Config: cfg, Vault: v, Certs: &certs.Manager{Dir: t.TempDir()},
		NewProvider: func(id, token string) (certs.Provider, error) { return fakeDNS{token}, nil }}
	t.Cleanup(web.Certs.Close)
	srv := &Server{Config: cfg, Vault: v, Web: web}
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	put := func(body string) (int, DomainsView, string) {
		status, text := do(t, "PUT", ts.URL+"/api/domains", body)
		var view DomainsView
		_ = json.Unmarshal([]byte(text), &view)
		return status, view, text
	}

	if status, _, text := put(`{"previewDomain":"preview.example.net","dnsProvider":"hetzner","dnsToken":"wrong"}`); status != 400 || !strings.Contains(text, "did not accept") || len(v.List()) != 0 {
		t.Fatalf("a wrong token: %d %s, vault %v", status, text, v.List())
	}
	status, view, text := put(`{"domain":"factory.example.com","previewDomain":"preview.example.net","dnsProvider":"hetzner","dnsToken":" good-token "}`)
	if status != 200 || view.DNS == nil || view.DNS.Hint != "oken" || view.Web.DNSCredential == "" || strings.Contains(text, "good-token") {
		t.Fatalf("a good token: %d %s", status, text)
	}
	// It is the server's, not the agents'.
	if _, text := do(t, "GET", ts.URL+"/api/credentials", ""); strings.Contains(text, view.DNS.ID) || strings.Contains(text, "hetzner") {
		t.Fatalf("credentials list shows the DNS token: %s", text)
	}
	if status, text := do(t, "POST", ts.URL+"/api/credentials", `{"kind":"hetzner-dns","secret":"x"}`); status != 400 {
		t.Fatalf("adding a DNS token as a credential: %d %s", status, text)
	}
	// Saving again keeps it; another provider needs its own token.
	if status, view2, _ := put(`{"domain":"factory.example.com","previewDomain":"preview.example.net","dnsProvider":"hetzner"}`); status != 200 || view2.Web.DNSCredential != view.Web.DNSCredential {
		t.Fatalf("saving again: %d %+v", status, view2.Web)
	}
	if status, _, text := put(`{"previewDomain":"preview.example.net","dnsProvider":"cloudflare"}`); status != 400 || !strings.Contains(text, "token") {
		t.Fatalf("another provider without a token: %d %s", status, text)
	}
	// The interface may not live inside the preview domain.
	if status, _, text := put(`{"domain":"x.preview.example.net","previewDomain":"preview.example.net","dnsProvider":"hetzner"}`); status != 400 || !strings.Contains(text, "apart") {
		t.Fatalf("interface under the preview domain: %d %s", status, text)
	}
	// Removing the provider removes the token.
	if status, view, _ := put(`{"previewDomain":"preview.example.net","dnsProvider":""}`); status != 200 || view.DNS != nil || len(v.List()) != 0 {
		t.Fatalf("removing: %d %+v %v", status, view, v.List())
	}
}

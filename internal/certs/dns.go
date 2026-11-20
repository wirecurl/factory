package certs

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/libdns/libdns"
)

// A DNS provider sets the TXT records that prove to the certificate
// authority that we control a domain. Only that proof can get a wildcard
// certificate, which previews need: a certificate per preview would put
// every run's address into the public certificate logs.
type Provider interface {
	libdns.RecordAppender
	libdns.RecordDeleter
	// Check says whether the token is accepted and can change the records
	// of the zone that domain is in, and returns that zone.
	Check(ctx context.Context, domain string) (zone string, err error)
}

// ProviderInfo describes a DNS provider for the interface.
type ProviderInfo struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Help  string `json:"help"`
}

// Providers are the DNS providers Factory can set records with.
var Providers = []ProviderInfo{
	{ID: "hetzner", Label: "Hetzner",
		Help: "In the Hetzner Console, open the project that holds the zone, then Security → API tokens, and create a token with read and write access. Tokens from the old DNS Console no longer work."},
	{ID: "cloudflare", Label: "Cloudflare",
		Help: "In the Cloudflare dashboard, My Profile → API Tokens → Create Token, with the template \"Edit zone DNS\" for the zone."},
}

// NewProvider returns the provider with that id, using token.
func NewProvider(id, token string) (Provider, error) {
	client := &http.Client{Timeout: 30 * time.Second}
	switch id {
	case "hetzner":
		return &Hetzner{Token: token, Base: "https://api.hetzner.cloud/v1", Client: client}, nil
	case "cloudflare":
		return &Cloudflare{Token: token, Base: "https://api.cloudflare.com/client/v4", Client: client}, nil
	}
	return nil, fmt.Errorf("unknown DNS provider %q", id)
}

// ErrToken means the provider did not accept the token.
var ErrToken = errors.New("the DNS provider did not accept the token")

// candidates are domain and its parents, longest first, down to the
// shortest name with a dot: the zones domain may be in.
func candidates(domain string) []string {
	domain = strings.TrimSuffix(strings.ToLower(domain), ".")
	var out []string
	for {
		out = append(out, domain)
		i := strings.IndexByte(domain, '.')
		if i < 0 || !strings.Contains(domain[i+1:], ".") {
			return out
		}
		domain = domain[i+1:]
	}
}

// relative is a record's name inside its zone, "@" for the zone itself.
func relative(name, zone string) string {
	zone = strings.TrimSuffix(zone, ".")
	name = strings.TrimSuffix(name, ".")
	if strings.HasSuffix(name, "."+zone) {
		name = strings.TrimSuffix(name, "."+zone)
	} else if name == zone {
		name = ""
	}
	if name == "" {
		return "@"
	}
	return name
}

// quoted is a TXT value as zone files write it. ACME values are short and
// plain, so one string is enough.
func quoted(s string) string { return `"` + strings.ReplaceAll(s, `"`, `\"`) + `"` }

func txtRecords(recs []libdns.Record) ([]libdns.TXT, error) {
	var out []libdns.TXT
	for _, r := range recs {
		rr := r.RR()
		if rr.Type != "TXT" {
			return nil, fmt.Errorf("only TXT records are supported, not %s", rr.Type)
		}
		out = append(out, libdns.TXT{Name: rr.Name, TTL: rr.TTL, Text: rr.Data})
	}
	return out, nil
}

// call sends a JSON request and decodes a JSON answer into out. A status
// of 400 and above becomes an error with the provider's message.
func call(ctx context.Context, c *http.Client, method, u, token string, body, out any, message func([]byte) string) (int, error) {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return 0, err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, u, rd)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := c.Do(req)
	if err != nil {
		return 0, err
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if res.StatusCode == 401 || res.StatusCode == 403 {
		if m := message(b); m != "" {
			return res.StatusCode, fmt.Errorf("%w: %s", ErrToken, m)
		}
		return res.StatusCode, ErrToken
	}
	if res.StatusCode >= 400 {
		m := message(b)
		if m == "" {
			m = res.Status
		}
		return res.StatusCode, errors.New(m)
	}
	if out != nil && len(b) > 0 {
		if err := json.Unmarshal(b, out); err != nil {
			return res.StatusCode, fmt.Errorf("unexpected answer: %w", err)
		}
	}
	return res.StatusCode, nil
}

// Hetzner uses the DNS part of the Hetzner Cloud API, which replaced the
// separate DNS API in 2026.
type Hetzner struct {
	Token  string
	Base   string
	Client *http.Client
}

func hetznerMessage(b []byte) string {
	var e struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal(b, &e) == nil && e.Error.Message != "" {
		return e.Error.Message
	}
	return ""
}

func (h *Hetzner) do(ctx context.Context, method, path string, body, out any) (int, error) {
	return call(ctx, h.Client, method, h.Base+path, h.Token, body, out, hetznerMessage)
}

func (h *Hetzner) Check(ctx context.Context, domain string) (string, error) {
	for _, z := range candidates(domain) {
		var res struct {
			Zones []struct {
				Name string `json:"name"`
			} `json:"zones"`
		}
		if _, err := h.do(ctx, "GET", "/zones?name="+url.QueryEscape(z), nil, &res); err != nil {
			return "", err
		}
		if len(res.Zones) > 0 {
			return res.Zones[0].Name, nil
		}
	}
	return "", fmt.Errorf("no zone for %s in the Hetzner project of this token", domain)
}

type hetznerRecord struct {
	Value string `json:"value"`
}

func (h *Hetzner) AppendRecords(ctx context.Context, zone string, recs []libdns.Record) ([]libdns.Record, error) {
	txts, err := txtRecords(recs)
	if err != nil {
		return nil, err
	}
	zone = strings.TrimSuffix(zone, ".")
	var done []libdns.Record
	for _, t := range txts {
		ttl := int(t.TTL.Seconds())
		if ttl < 60 {
			ttl = 60
		}
		name := relative(t.Name, zone)
		path := fmt.Sprintf("/zones/%s/rrsets/%s/TXT/actions/add_records", url.PathEscape(zone), url.PathEscape(name))
		status, err := h.do(ctx, "POST", path, map[string]any{"ttl": ttl, "records": []hetznerRecord{{quoted(t.Text)}}}, nil)
		if status == http.StatusNotFound {
			// The set does not exist yet: create it with the value.
			_, err = h.do(ctx, "POST", fmt.Sprintf("/zones/%s/rrsets", url.PathEscape(zone)),
				map[string]any{"name": name, "type": "TXT", "ttl": ttl, "records": []hetznerRecord{{quoted(t.Text)}}}, nil)
		}
		if err != nil {
			return done, fmt.Errorf("adding %s: %w", t.Name, err)
		}
		done = append(done, t)
	}
	return done, nil
}

func (h *Hetzner) DeleteRecords(ctx context.Context, zone string, recs []libdns.Record) ([]libdns.Record, error) {
	txts, err := txtRecords(recs)
	if err != nil {
		return nil, err
	}
	zone = strings.TrimSuffix(zone, ".")
	var done []libdns.Record
	for _, t := range txts {
		path := fmt.Sprintf("/zones/%s/rrsets/%s/TXT/actions/remove_records", url.PathEscape(zone), url.PathEscape(relative(t.Name, zone)))
		status, err := h.do(ctx, "POST", path, map[string]any{"records": []hetznerRecord{{quoted(t.Text)}}}, nil)
		if status == http.StatusNotFound {
			continue
		}
		if err != nil {
			return done, fmt.Errorf("removing %s: %w", t.Name, err)
		}
		done = append(done, t)
	}
	return done, nil
}

// Cloudflare uses the Cloudflare API with an API token.
type Cloudflare struct {
	Token  string
	Base   string
	Client *http.Client
}

func cloudflareMessage(b []byte) string {
	var e struct {
		Errors []struct {
			Message string `json:"message"`
		} `json:"errors"`
	}
	if json.Unmarshal(b, &e) == nil && len(e.Errors) > 0 {
		return e.Errors[0].Message
	}
	return ""
}

func (c *Cloudflare) do(ctx context.Context, method, path string, body, out any) (int, error) {
	return call(ctx, c.Client, method, c.Base+path, c.Token, body, out, cloudflareMessage)
}

type cfZone struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

func (c *Cloudflare) zone(ctx context.Context, name string) (cfZone, bool, error) {
	var res struct {
		Result []cfZone `json:"result"`
	}
	if _, err := c.do(ctx, "GET", "/zones?name="+url.QueryEscape(strings.TrimSuffix(name, ".")), nil, &res); err != nil {
		return cfZone{}, false, err
	}
	if len(res.Result) == 0 {
		return cfZone{}, false, nil
	}
	return res.Result[0], true, nil
}

func (c *Cloudflare) Check(ctx context.Context, domain string) (string, error) {
	for _, z := range candidates(domain) {
		zone, ok, err := c.zone(ctx, z)
		if err != nil {
			return "", err
		}
		if ok {
			return zone.Name, nil
		}
	}
	return "", fmt.Errorf("the token cannot see a Cloudflare zone for %s", domain)
}

func (c *Cloudflare) zoneID(ctx context.Context, zone string) (string, error) {
	z, ok, err := c.zone(ctx, zone)
	if err != nil {
		return "", err
	}
	if !ok {
		return "", fmt.Errorf("no Cloudflare zone %s for this token", zone)
	}
	return z.ID, nil
}

func (c *Cloudflare) AppendRecords(ctx context.Context, zone string, recs []libdns.Record) ([]libdns.Record, error) {
	txts, err := txtRecords(recs)
	if err != nil {
		return nil, err
	}
	id, err := c.zoneID(ctx, zone)
	if err != nil {
		return nil, err
	}
	var done []libdns.Record
	for _, t := range txts {
		ttl := int(t.TTL.Seconds())
		if ttl < 60 {
			ttl = 60
		}
		name := strings.TrimSuffix(libdns.AbsoluteName(t.Name, zone), ".")
		body := map[string]any{"type": "TXT", "name": name, "content": quoted(t.Text), "ttl": ttl}
		if _, err := c.do(ctx, "POST", "/zones/"+id+"/dns_records", body, nil); err != nil {
			return done, fmt.Errorf("adding %s: %w", t.Name, err)
		}
		done = append(done, t)
	}
	return done, nil
}

func (c *Cloudflare) DeleteRecords(ctx context.Context, zone string, recs []libdns.Record) ([]libdns.Record, error) {
	txts, err := txtRecords(recs)
	if err != nil {
		return nil, err
	}
	id, err := c.zoneID(ctx, zone)
	if err != nil {
		return nil, err
	}
	var done []libdns.Record
	for _, t := range txts {
		name := strings.TrimSuffix(libdns.AbsoluteName(t.Name, zone), ".")
		var res struct {
			Result []struct {
				ID      string `json:"id"`
				Content string `json:"content"`
			} `json:"result"`
		}
		if _, err := c.do(ctx, "GET", "/zones/"+id+"/dns_records?type=TXT&name="+url.QueryEscape(name), nil, &res); err != nil {
			return done, err
		}
		for _, r := range res.Result {
			if r.Content != t.Text && r.Content != quoted(t.Text) {
				continue
			}
			if _, err := c.do(ctx, "DELETE", "/zones/"+id+"/dns_records/"+r.ID, nil, nil); err != nil {
				return done, fmt.Errorf("removing %s: %w", t.Name, err)
			}
			done = append(done, t)
		}
	}
	return done, nil
}

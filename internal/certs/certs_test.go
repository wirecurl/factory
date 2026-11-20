package certs

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/libdns/libdns"
)

func TestNamesAndZones(t *testing.T) {
	if got := strings.Join(candidates("_acme-challenge.preview.example.co.uk."), " "); got != "_acme-challenge.preview.example.co.uk preview.example.co.uk example.co.uk co.uk" {
		t.Errorf("candidates = %s", got)
	}
	for _, c := range [][3]string{
		{"_acme-challenge.preview", "example.net.", "_acme-challenge.preview"},
		{"_acme-challenge.preview.example.net.", "example.net", "_acme-challenge.preview"},
		{"example.net", "example.net.", "@"},
		{"", "example.net", "@"},
	} {
		if got := relative(c[0], c[1]); got != c[2] {
			t.Errorf("relative(%q, %q) = %q", c[0], c[1], got)
		}
	}
	if !SameSite("factory.example.com", "preview.example.com") || SameSite("factory.example.com", "example-preview.net") {
		t.Error("SameSite")
	}
	// Different people's names under a public suffix are different sites.
	if SameSite("a.github.io", "b.github.io") {
		t.Error("SameSite across a public suffix")
	}
}

// fakeHetzner answers like the DNS part of the Hetzner Cloud API.
type fakeHetzner struct {
	mu    sync.Mutex
	sets  map[string][]string // "name TXT" → values
	calls []string
}

func (f *fakeHetzner) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, r.Method+" "+r.URL.RequestURI())
	if r.Header.Get("Authorization") != "Bearer good" {
		w.WriteHeader(401)
		io.WriteString(w, `{"error":{"code":"unauthorized","message":"unable to authenticate"}}`)
		return
	}
	var body struct {
		Name    string `json:"name"`
		Type    string `json:"type"`
		TTL     int    `json:"ttl"`
		Records []struct {
			Value string `json:"value"`
		} `json:"records"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	p := r.URL.Path
	switch {
	case r.Method == "GET" && p == "/zones":
		if r.URL.Query().Get("name") == "example.net" {
			io.WriteString(w, `{"zones":[{"id":1,"name":"example.net"}]}`)
		} else {
			io.WriteString(w, `{"zones":[]}`)
		}
	case r.Method == "POST" && p == "/zones/example.net/rrsets":
		for _, rec := range body.Records {
			f.sets[body.Name+" "+body.Type] = append(f.sets[body.Name+" "+body.Type], rec.Value)
		}
		w.WriteHeader(201)
		io.WriteString(w, `{"rrset":{}}`)
	case r.Method == "POST" && strings.HasPrefix(p, "/zones/example.net/rrsets/"):
		parts := strings.Split(strings.TrimPrefix(p, "/zones/example.net/rrsets/"), "/")
		key := parts[0] + " " + parts[1]
		vals, ok := f.sets[key]
		if !ok {
			w.WriteHeader(404)
			io.WriteString(w, `{"error":{"code":"not_found","message":"rrset not found"}}`)
			return
		}
		for _, rec := range body.Records {
			if parts[3] == "add_records" {
				vals = append(vals, rec.Value)
			} else {
				for i, v := range vals {
					if v == rec.Value {
						vals = append(vals[:i], vals[i+1:]...)
						break
					}
				}
			}
		}
		if len(vals) == 0 {
			delete(f.sets, key)
		} else {
			f.sets[key] = vals
		}
		w.WriteHeader(201)
		io.WriteString(w, `{"action":{"id":1,"status":"running"}}`)
	default:
		w.WriteHeader(404)
		io.WriteString(w, `{"error":{"code":"not_found","message":"no route"}}`)
	}
}

func TestHetzner(t *testing.T) {
	f := &fakeHetzner{sets: map[string][]string{}}
	srv := httptest.NewServer(f)
	defer srv.Close()
	h := &Hetzner{Token: "good", Base: srv.URL, Client: srv.Client()}
	ctx := context.Background()
	if zone, err := h.Check(ctx, "preview.example.net"); err != nil || zone != "example.net" {
		t.Fatalf("check = %q %v", zone, err)
	}
	if _, err := (&Hetzner{Token: "bad", Base: srv.URL, Client: srv.Client()}).Check(ctx, "preview.example.net"); !errors.Is(err, ErrToken) || !strings.Contains(err.Error(), "unable to authenticate") {
		t.Fatalf("bad token: %v", err)
	}
	if _, err := h.Check(ctx, "preview.other.org"); err == nil {
		t.Fatal("a zone the token cannot see is accepted")
	}

	rec := func(text string) []libdns.Record {
		return []libdns.Record{libdns.TXT{Name: "_acme-challenge.preview", TTL: 30 * time.Second, Text: text}}
	}
	// The first value creates the set, the second joins it.
	for _, v := range []string{"one", "two"} {
		if _, err := h.AppendRecords(ctx, "example.net.", rec(v)); err != nil {
			t.Fatal(err)
		}
	}
	if got := f.sets["_acme-challenge.preview TXT"]; len(got) != 2 || got[0] != `"one"` || got[1] != `"two"` {
		t.Fatalf("records = %q", got)
	}
	for _, v := range []string{"one", "two", "two"} {
		if _, err := h.DeleteRecords(ctx, "example.net.", rec(v)); err != nil {
			t.Fatal(err)
		}
	}
	if len(f.sets) != 0 {
		t.Fatalf("left over: %v", f.sets)
	}
}

func TestCloudflare(t *testing.T) {
	var mu sync.Mutex
	records := map[string][2]string{} // id → name, content
	next := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if r.Header.Get("Authorization") != "Bearer good" {
			w.WriteHeader(403)
			io.WriteString(w, `{"success":false,"errors":[{"code":9109,"message":"Invalid access token"}]}`)
			return
		}
		switch {
		case r.Method == "GET" && r.URL.Path == "/zones":
			if r.URL.Query().Get("name") == "example.net" {
				io.WriteString(w, `{"success":true,"result":[{"id":"z1","name":"example.net"}]}`)
			} else {
				io.WriteString(w, `{"success":true,"result":[]}`)
			}
		case r.Method == "POST" && r.URL.Path == "/zones/z1/dns_records":
			var b struct{ Type, Name, Content string }
			_ = json.NewDecoder(r.Body).Decode(&b)
			next++
			records[string(rune('a'+next))] = [2]string{b.Name, b.Content}
			io.WriteString(w, `{"success":true,"result":{}}`)
		case r.Method == "GET" && r.URL.Path == "/zones/z1/dns_records":
			var out []map[string]string
			for id, rec := range records {
				if rec[0]+"." == r.URL.Query().Get("name")+"." {
					out = append(out, map[string]string{"id": id, "content": rec[1]})
				}
			}
			json.NewEncoder(w).Encode(map[string]any{"success": true, "result": out})
		case r.Method == "DELETE" && strings.HasPrefix(r.URL.Path, "/zones/z1/dns_records/"):
			delete(records, strings.TrimPrefix(r.URL.Path, "/zones/z1/dns_records/"))
			io.WriteString(w, `{"success":true}`)
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	c := &Cloudflare{Token: "good", Base: srv.URL, Client: srv.Client()}
	ctx := context.Background()
	if zone, err := c.Check(ctx, "preview.example.net"); err != nil || zone != "example.net" {
		t.Fatalf("check = %q %v", zone, err)
	}
	if _, err := (&Cloudflare{Token: "bad", Base: srv.URL, Client: srv.Client()}).Check(ctx, "x.example.net"); !errors.Is(err, ErrToken) || !strings.Contains(err.Error(), "Invalid access token") {
		t.Fatalf("bad token: %v", err)
	}
	recs := []libdns.Record{libdns.TXT{Name: "_acme-challenge.preview", Text: "abc"}}
	if _, err := c.AppendRecords(ctx, "example.net.", recs); err != nil {
		t.Fatal(err)
	}
	for _, rec := range records {
		if rec[0] != "_acme-challenge.preview.example.net" || rec[1] != `"abc"` {
			t.Fatalf("record = %q", rec)
		}
	}
	if _, err := c.DeleteRecords(ctx, "example.net.", recs); err != nil || len(records) != 0 {
		t.Fatalf("delete: %v, left %v", err, records)
	}
}

func TestManagerAnswersOnlyForItsNames(t *testing.T) {
	m := &Manager{Dir: t.TempDir()}
	defer m.Close()
	if _, err := m.GetCertificate(&tls.ClientHelloInfo{ServerName: "anything.example"}); err == nil {
		t.Fatal("a certificate for a name nobody asked for")
	}
	if s := m.Status(); len(s) != 0 {
		t.Fatalf("status without settings = %+v", s)
	}
	if m.Valid("*.preview.example.net") {
		t.Fatal("valid without a certificate")
	}
}

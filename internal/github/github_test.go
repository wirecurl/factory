package github

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestIssues(t *testing.T) {
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.URL.Path+"?"+r.URL.RawQuery)
		switch r.URL.Path {
		case "/repos/kestrel/storefront/issues":
			json.NewEncoder(w).Encode([]map[string]any{
				{"number": 482, "title": "Payment fails on Safari", "state": "open", "html_url": "https://github.com/kestrel/storefront/issues/482"},
				{"number": 31, "title": "Use the Payment Element", "state": "closed", "html_url": "u", "pull_request": map[string]any{"merged_at": "2026-11-30T10:00:00Z"}},
			})
		case "/repos/kestrel/storefront/issues/482":
			json.NewEncoder(w).Encode(map[string]any{"number": 482, "title": "Payment fails on Safari", "state": "open"})
		case "/repos/kestrel/storefront/issues/9":
			w.WriteHeader(http.StatusNotFound)
			w.Write([]byte(`{"message":"Not Found"}`))
		case "/search/issues":
			json.NewEncoder(w).Encode(map[string]any{"items": []map[string]any{{"number": 7, "title": "Safari", "state": "open"}}})
		default:
			t.Errorf("unexpected %s", r.URL)
		}
	}))
	defer srv.Close()
	c := &Client{Token: "t", Base: srv.URL}
	ctx := context.Background()

	all, err := c.Issues(ctx, "kestrel/storefront", "", 30)
	if err != nil || len(all) != 2 || all[0].Pull || !all[1].Pull || all[1].State != "merged" {
		t.Fatalf("all: %+v, %v", all, err)
	}
	one, err := c.Issues(ctx, "kestrel/storefront", "#482", 30)
	if err != nil || len(one) != 1 || one[0].Title != "Payment fails on Safari" {
		t.Fatalf("#482: %+v, %v", one, err)
	}
	none, err := c.Issues(ctx, "kestrel/storefront", "9", 30)
	if err != nil || len(none) != 0 {
		t.Fatalf("#9: %+v, %v", none, err)
	}
	found, err := c.Issues(ctx, "kestrel/storefront", "safari", 20)
	if err != nil || len(found) != 1 || found[0].Number != 7 {
		t.Fatalf("search: %+v, %v", found, err)
	}
	if last := asked[len(asked)-1]; last != "/search/issues?per_page=20&q=safari+repo%3Akestrel%2Fstorefront&sort=updated" {
		t.Fatalf("search asked %s", last)
	}
}

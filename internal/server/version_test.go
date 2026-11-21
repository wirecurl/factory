package server

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/fstest"
)

func TestBuildFollowsTheInterface(t *testing.T) {
	a := buildOf(fstest.MapFS{"index.html": {Data: []byte(`<script src="/assets/index-AAAA.js">`)}})
	b := buildOf(fstest.MapFS{"index.html": {Data: []byte(`<script src="/assets/index-BBBB.js">`)}})
	if a == "" || b == "" || a == b || len(a) != 12 {
		t.Fatalf("builds %q and %q", a, b)
	}
	if again := buildOf(fstest.MapFS{"index.html": {Data: []byte(`<script src="/assets/index-AAAA.js">`)}}); again != a {
		t.Fatalf("the same interface got another build: %q, %q", a, again)
	}
	if none := buildOf(fstest.MapFS{}); none != "" {
		t.Fatalf("without an interface the build is %q", none)
	}
}

func TestAPIAnswersCarryTheBuild(t *testing.T) {
	h := withBuild("abc123", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized) // also answers that are refused
	}))
	for path, want := range map[string]string{"/api/runs": "abc123", "/api/version": "abc123", "/": "", "/docs/": ""} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
		if got := rec.Header().Get(HeaderBuild); got != want {
			t.Errorf("%s: build header %q, want %q", path, got, want)
		}
	}
	if withBuild("", http.NotFoundHandler()) == nil {
		t.Fatal("no handler without a build")
	}
}

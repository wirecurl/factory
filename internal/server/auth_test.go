package server

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"factory/internal/auth"
	"factory/internal/auth/authtest"
)

func TestTheAPINeedsSignIn(t *testing.T) {
	st, err := auth.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ada, _ := st.AddUser(auth.NewHandle(), "Ada", auth.Admin, auth.Passkey{ID: "a"})
	bob, _ := st.AddUser(auth.NewHandle(), "Bob", auth.Member, auth.Passkey{ID: "b"})
	adaSession, _ := st.NewSession(ada.ID, "test")
	_, bobKey, _ := st.NewKey(bob.ID, "script")
	srv := &Server{Config: LoadConfig(filepath.Join(t.TempDir(), "server.json"), Config{LinkPublic: "x:1", PreviewScheme: "http"}),
		Auth: &auth.Passkeys{Store: st}}
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)

	call := func(method, path string, set func(*http.Request)) int {
		req, _ := http.NewRequest(method, ts.URL+path, strings.NewReader(`{}`))
		if set != nil {
			set(req)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.StatusCode
	}
	asAda := func(r *http.Request) { r.AddCookie(&http.Cookie{Name: sessionCookie, Value: adaSession}) }
	asBob := func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+bobKey) }
	// Without a web build, as in CI, there is no page, but it is not locked.
	page := http.StatusOK
	if _, err := fs.Stat(uiFS, "index.html"); err != nil {
		page = http.StatusNotFound
	}

	for _, c := range []struct {
		name, method, path string
		set                func(*http.Request)
		want               int
	}{
		{"nobody", "GET", "/api/server", nil, 401},
		{"a wrong key", "GET", "/api/server", func(r *http.Request) { r.Header.Set("Authorization", "Bearer fx_nope") }, 401},
		{"sign-in itself is open", "GET", "/api/auth/state", nil, 200},
		{"the page is open", "GET", "/", nil, page},
		{"an admin's session", "GET", "/api/server", asAda, 200},
		{"a member's key reads", "GET", "/api/server", asBob, 200},
		{"a member may not change settings", "PUT", "/api/server/config", asBob, 403},
		{"a member may not list people", "GET", "/api/users", asBob, 403},
		{"an admin may", "GET", "/api/users", asAda, 200},
		{"another site, with the cookie", "POST", "/api/users/invites", func(r *http.Request) { asAda(r); r.Header.Set("Origin", "https://evil.example") }, 403},
		{"the same site", "POST", "/api/users/invites", func(r *http.Request) { asAda(r); r.Header.Set("Origin", ts.URL) }, 400},
		{"a key needs no origin", "POST", "/api/me/keys", asBob, 400},
	} {
		if got := call(c.method, c.path, c.set); got != c.want {
			t.Errorf("%s: %s %s = %d, want %d", c.name, c.method, c.path, got, c.want)
		}
	}
}

// TestPasskeysOverHTTP goes through setup, signing out and in, and an
// invitation, as the page does, with cookies.
func TestPasskeysOverHTTP(t *testing.T) {
	st, _ := auth.Open(t.TempDir())
	srv := &Server{Config: LoadConfig(filepath.Join(t.TempDir(), "server.json"), Config{LinkPublic: "x:1", PreviewScheme: "http"}),
		Auth: &auth.Passkeys{Store: st}}
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	_, port, _ := net.SplitHostPort(ts.Listener.Addr().String())
	origin := "http://localhost:" + port
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}
	post := func(c *http.Client, path string, body any) (int, map[string]any) {
		b, _ := json.Marshal(body)
		if raw, ok := body.([]byte); ok {
			b = raw
		}
		req, _ := http.NewRequest("POST", origin+path, bytes.NewReader(b))
		req.Header.Set("Origin", origin)
		res, err := c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var out map[string]any
		_ = json.NewDecoder(res.Body).Decode(&out)
		return res.StatusCode, out
	}
	get := func(c *http.Client, path string) int {
		res, err := c.Get(origin + path)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.StatusCode
	}

	token, _ := st.NewSetupToken()
	phone := authtest.NewDevice()
	_, begin := post(client, "/api/auth/register/begin", map[string]string{"kind": "setup", "token": token, "name": "Ada"})
	status, done := post(client, "/api/auth/register/finish?flow="+begin["flow"].(string), phone.Create(t, begin["options"], origin))
	if status != 200 || done["role"] != "admin" {
		t.Fatalf("setup: %d %v", status, done)
	}
	if get(client, "/api/users") != 200 {
		t.Fatal("not signed in after setup")
	}
	_, inv := post(client, "/api/users/invites", map[string]string{"name": "Grace"})

	post(client, "/api/auth/logout", nil)
	if get(client, "/api/users") != 401 {
		t.Fatal("still signed in after signing out")
	}
	_, begin = post(client, "/api/auth/login/begin", nil)
	if status, done := post(client, "/api/auth/login/finish?flow="+begin["flow"].(string), phone.Get(t, begin["options"], origin)); status != 200 || done["name"] != "Ada" {
		t.Fatalf("sign in: %d %v", status, done)
	}

	// Grace, in her own browser.
	jar2, _ := cookiejar.New(nil)
	grace := &http.Client{Jar: jar2}
	laptop := authtest.NewDevice()
	_, begin = post(grace, "/api/auth/register/begin", map[string]string{"kind": "invite", "token": inv["token"].(string)})
	if status, done := post(grace, "/api/auth/register/finish?flow="+begin["flow"].(string), laptop.Create(t, begin["options"], origin)); status != 200 || done["role"] != "member" {
		t.Fatalf("invite: %d %v", status, done)
	}
	if get(grace, "/api/server") != 200 || get(grace, "/api/users") != 403 {
		t.Fatal("a member's rights")
	}
}

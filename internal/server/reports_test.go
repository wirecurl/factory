package server

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"factory/internal/auth"
	"factory/internal/quota"
	"factory/internal/vault"
)

const adaToken = "sk-ant-oat01-cccccccccccccccccccccccccccccccccccccc-9012"

func TestReportsFromAPersonsOwnSessions(t *testing.T) {
	st, err := auth.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ada, _ := st.AddUser(auth.NewHandle(), "Ada", auth.Admin, auth.Passkey{ID: "a"})
	bob, _ := st.AddUser(auth.NewHandle(), "Bob", auth.Member, auth.Passkey{ID: "b"})
	_, adaKey, _ := st.NewKey(ada.ID, "script")
	_, bobKey, _ := st.NewKey(bob.ID, "script")
	v, err := vault.Open(t.TempDir(), filepath.Join(t.TempDir(), "k"))
	if err != nil {
		t.Fatal(err)
	}
	q, err := quota.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 11, 30, 14, 5, 0, 0, time.UTC)
	q.Now = func() time.Time { return now }
	bobs, _ := v.Add("Bob's Max", vault.ClaudeSubscription, bob.ID, subToken)
	adas, _ := v.Add("Ada's Max", vault.ClaudeSubscription, ada.ID, adaToken)
	apiKey, _ := v.Add("Team key", vault.AnthropicAPIKey, "", keyToken)
	srv := &Server{Config: LoadConfig(filepath.Join(t.TempDir(), "server.json"), Config{LinkPublic: "x:1", PreviewScheme: "http"}),
		Auth: &auth.Passkeys{Store: st}, Vault: v, Quota: q}
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)

	call := func(method, path, bearer, body string) (int, string) {
		t.Helper()
		req, _ := http.NewRequest(method, ts.URL+path, strings.NewReader(body))
		if bearer != "" {
			req.Header.Set("Authorization", "Bearer "+bearer)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, strings.TrimSpace(string(b))
	}
	tokens := func(cred string) string { return "/api/credentials/" + cred + "/report-tokens" }

	// A member makes a token for their own subscription, not for someone
	// else's, and not for an API key.
	code, body := call("POST", tokens(bobs.ID), bobKey, `{"name":"Bob's laptop"}`)
	var made struct {
		Token  reportTokenView `json:"token"`
		Secret string          `json:"secret"`
		URL    string          `json:"url"`
	}
	if code != 201 || json.Unmarshal([]byte(body), &made) != nil || !strings.HasPrefix(made.Secret, "fxr_") ||
		made.Token.Credential != bobs.ID || made.Token.UserName != "Bob" || made.URL != ReportPath || strings.Contains(body, "hash") {
		t.Fatalf("new token = %d %s", code, body)
	}
	if code, body := call("POST", tokens(adas.ID), bobKey, `{}`); code != 403 || !strings.Contains(body, "Ada's subscription") {
		t.Fatalf("for Ada's subscription = %d %s", code, body)
	}
	if code, _ := call("POST", tokens(apiKey.ID), adaKey, `{}`); code != 400 {
		t.Fatalf("for an API key = %d", code)
	}
	_, body = call("POST", tokens(adas.ID), adaKey, `{"name":"Ada's desktop"}`)
	var adasMade struct {
		Token  reportTokenView `json:"token"`
		Secret string          `json:"secret"`
	}
	json.Unmarshal([]byte(body), &adasMade)

	report := `{"five_hour":{"used_percentage":42,"resets_at":1800000000},"seven_day":{"used_percentage":12.5,"resets_at":1800300000},` +
		`"observed_at":` + "1796047470" + `,"device":"Bob's laptop"}`
	// The report goes in with the token alone; it is the subscription's
	// sample from the report.
	if code, body := call("POST", ReportPath, made.Secret, report); code != 204 {
		t.Fatalf("report = %d %s", code, body)
	}
	got := q.Latest(bobs.ID)
	if len(got) != 1 || got[0].Source != quota.FromReport || got[0].Device != "Bob's laptop" || got[0].Five.Used != 42 ||
		got[0].Five.Resets != 1800000000 || got[0].Week.Used != 12.5 || !got[0].At.Equal(time.Unix(1796047470, 0)) {
		t.Fatalf("samples = %+v", got)
	}
	// One a minute.
	if code, _ := call("POST", ReportPath, made.Secret, report); code != 429 {
		t.Fatalf("a second report within the minute = %d", code)
	}
	now = now.Add(time.Minute)
	// Only for the token's credential.
	if code, _ := call("POST", ReportPath, made.Secret, `{"credential":"`+adas.ID+`","five_hour":{"used_percentage":1}}`); code != 403 {
		t.Fatalf("a report for Ada's = %d", code)
	}
	if code, _ := call("POST", ReportPath, made.Secret, `{"device":"x"}`); code != 400 {
		t.Fatalf("a report without windows = %d", code)
	}
	if code, _ := call("POST", ReportPath, made.Secret, `{"five_hour":{"used_percentage":-3}}`); code != 400 {
		t.Fatalf("a report with a negative percentage = %d", code)
	}
	if code, _ := call("POST", ReportPath, made.Secret, `{"credential":"`+bobs.ID+`","five_hour":{"used_percentage":44}}`); code != 204 {
		t.Fatalf("a report naming its own credential = %d", code)
	}
	// Neither an API key nor nothing is a report token.
	for _, bearer := range []string{"", bobKey, "fxr_nope"} {
		if code, _ := call("POST", ReportPath, bearer, report); code != 401 {
			t.Fatalf("a report with %q = %d", bearer, code)
		}
	}
	// A report token is good for nothing else.
	if code, _ := call("GET", "/api/credentials", made.Secret, ""); code != 401 {
		t.Fatalf("the token reads credentials: %d", code)
	}

	// People see their own tokens, admins all of them.
	_, body = call("GET", tokens(bobs.ID), bobKey, "")
	var list []reportTokenView
	if json.Unmarshal([]byte(body), &list) != nil || len(list) != 1 || list[0].LastUsed == nil {
		t.Fatalf("Bob's list = %s", body)
	}
	if _, body := call("GET", tokens(adas.ID), bobKey, ""); body != "[]" {
		t.Fatalf("Bob sees Ada's tokens: %s", body)
	}
	if _, body := call("GET", tokens(bobs.ID), adaKey, ""); !strings.Contains(body, made.Token.ID) {
		t.Fatalf("the admin's list = %s", body)
	}

	// Once the subscription is given to Ada, Bob's token no longer reports.
	v.SetOwner(bobs.ID, ada.ID)
	now = now.Add(time.Minute)
	if code, _ := call("POST", ReportPath, made.Secret, report); code != 403 {
		t.Fatalf("a report for a subscription given away = %d", code)
	}
	v.SetOwner(bobs.ID, bob.ID)

	// A revoked token reports nothing; Bob cannot revoke Ada's.
	if code, _ := call("DELETE", tokens(adas.ID)+"/"+adasMade.Token.ID, bobKey, ""); code != 404 {
		t.Fatalf("Bob revoking Ada's = %d", code)
	}
	if code, _ := call("DELETE", tokens(bobs.ID)+"/"+made.Token.ID, bobKey, ""); code != 204 {
		t.Fatalf("revoke = %d", code)
	}
	now = now.Add(time.Minute)
	if code, _ := call("POST", ReportPath, made.Secret, report); code != 401 {
		t.Fatalf("a report with a revoked token = %d", code)
	}

	// Forgetting a credential takes its tokens along.
	if code, _ := call("DELETE", "/api/credentials/"+adas.ID, adaKey, ""); code != 204 {
		t.Fatalf("remove = %d", code)
	}
	if code, _ := call("POST", ReportPath, adasMade.Secret, report); code != 401 {
		t.Fatalf("a report for a removed credential = %d", code)
	}
}

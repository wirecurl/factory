package server

import (
	"encoding/json"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"factory/internal/auth"
	"factory/internal/host"
	"factory/internal/vault"
)

func TestASubscriptionIsLentOnlyToItsOwnersRuns(t *testing.T) {
	st, err := auth.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ada, _ := st.AddUser(auth.NewHandle(), "Ada", auth.Admin, auth.Passkey{ID: "a"})
	s := &Server{Auth: &auth.Passkeys{Store: st}}

	adas := vault.Credential{Name: "Ada's Max", Kind: vault.ClaudeSubscription, Owner: ada.ID}
	nobodys := vault.Credential{Name: "Old token", Kind: vault.ClaudeSubscription}
	shared := vault.Credential{Name: "Team key", Kind: vault.AnthropicAPIKey}

	for _, c := range []struct {
		cred  vault.Credential
		owner string
		ok    bool
	}{
		{adas, "Ada", true},
		{adas, "ada", true}, // names are compared as people see them
		{adas, "Bob", false},
		{adas, "", false},
		{nobodys, "Bob", true},
		{shared, "Bob", true},
	} {
		err := s.mayLend(c.cred, c.owner)
		if (err == nil) != c.ok {
			t.Errorf("%s for a run of %q: %v, want allowed=%v", c.cred.Name, c.owner, err, c.ok)
		}
		if err != nil && !strings.Contains(err.Error(), "Ada's subscription") {
			t.Errorf("the refusal does not say whose it is: %v", err)
		}
	}
}

// TestARunThatNamesNoCredentialGetsOnlyALendableOne starts runs as a
// ticket system would, naming no credential. The default is someone's
// subscription; it must not reach another person's runs.
func TestARunThatNamesNoCredentialGetsOnlyALendableOne(t *testing.T) {
	e := newEnv(t)
	st, err := auth.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ada, _ := st.AddUser(auth.NewHandle(), "Ada", auth.Admin, auth.Passkey{ID: "a"})
	bob, _ := st.AddUser(auth.NewHandle(), "Bob", auth.Member, auth.Passkey{ID: "b"})
	_, adaKey, _ := st.NewKey(ada.ID, "tickets")
	_, bobKey, _ := st.NewKey(bob.ID, "tickets")
	v, err := vault.Open(t.TempDir(), filepath.Join(t.TempDir(), "k"))
	if err != nil {
		t.Fatal(err)
	}
	// The first one added is the default.
	adas, _ := v.Add("Ada's Max", vault.ClaudeSubscription, ada.ID, "sk-ant-oat01-aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa-1234")
	e.srv.Auth, e.srv.Vault = &auth.Passkeys{Store: st}, v
	// As the server wires it: no id means the default.
	e.fleet.Credentials = func(id string) (string, map[string]string, error) {
		c, err := v.Resolve("anthropic", id)
		return c.ID, nil, err
	}
	start := func(key string) (int, host.Run, string) {
		t.Helper()
		req, _ := http.NewRequest("POST", e.ts.URL+"/api/runs", strings.NewReader(`{"prompt":"hello"}`))
		req.Header.Set("Authorization", "Bearer "+key)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		var run host.Run
		_ = json.Unmarshal(b, &run)
		return res.StatusCode, run, string(b)
	}

	if code, run, body := start(bobKey); code != http.StatusForbidden || !strings.Contains(body, "Ada's subscription") {
		t.Fatalf("Bob's run without a credential = %d, credential %q: %s; want 403, Ada's subscription is not his", code, run.Credential, body)
	}
	if code, run, body := start(adaKey); code != http.StatusAccepted || run.Credential != adas.ID {
		t.Fatalf("Ada's run = %d %s, want 202 with her subscription", code, body)
	}
	// A credential anyone may use is taken instead of the default.
	team, _ := v.Add("Team key", vault.AnthropicAPIKey, "", "sk-ant-api03-bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb-5678")
	if code, run, body := start(bobKey); code != http.StatusAccepted || run.Credential != team.ID {
		t.Fatalf("Bob's run with a team key there = %d %s, want 202 with the team key", code, body)
	}
	if code, run, body := start(adaKey); code != http.StatusAccepted || run.Credential != adas.ID {
		t.Fatalf("Ada's run = %d %s, want 202 with the default, her subscription", code, body)
	}
}

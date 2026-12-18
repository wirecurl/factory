package server

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"factory/internal/auth"
	"factory/internal/host"
	"factory/internal/profile"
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
		{nobodys, "Ada", false}, // given to nobody, it is no one's to use
		{shared, "Bob", true},
	} {
		err := s.mayLend(c.cred, c.owner)
		if (err == nil) != c.ok {
			t.Errorf("%s for a run of %q: %v, want allowed=%v", c.cred.Name, c.owner, err, c.ok)
		}
		if err != nil && !errors.As(err, new(*NotLentError)) {
			t.Errorf("the refusal is no NotLentError: %v", err)
		}
		want := "Ada's subscription"
		if c.cred.Owner == "" {
			want = "given to nobody"
		}
		if err != nil && !strings.Contains(err.Error(), want) {
			t.Errorf("the refusal does not say whose it is: %v", err)
		}
	}
	// Where nobody signs in, there is one person, and everything is theirs.
	if err := (&Server{}).mayLend(nobodys, ""); err != nil {
		t.Errorf("without sign-in: %v", err)
	}
}

// TestARunUsesOnlyCredentialsItsPersonMayUse starts runs and sends them
// messages as a ticket system would, with each person's API key. The
// default is Ada's subscription; Bob's runs must never get it.
func TestARunUsesOnlyCredentialsItsPersonMayUse(t *testing.T) {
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
	profiles, err := profile.Open(filepath.Join(t.TempDir(), "profiles.json"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := profiles.Put(profile.Profile{Name: "Worker", Role: profile.Worker, Agent: "claude-code"}); err != nil {
		t.Fatal(err)
	}
	// The first one added is the default.
	adas, _ := v.Add("Ada's Max", vault.ClaudeSubscription, ada.ID, "sk-ant-oat01-aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa-1234")
	old, _ := v.Add("Old token", vault.ClaudeSubscription, "", "sk-ant-oat01-cccccccccccccccccccccccccccccccccccccc-9012")
	e.srv.Auth, e.srv.Vault, e.srv.Profiles = &auth.Passkeys{Store: st}, v, profiles
	// As the server wires it.
	e.fleet.Credentials = func(owner, id string) (string, map[string]string, error) {
		c, _, err := v.Lend("anthropic", id, func(c vault.Credential) error { return MayLend(st, c, owner) })
		return c.ID, nil, err
	}
	send := func(method, key, path, body string) (int, host.Run, string) {
		t.Helper()
		req, _ := http.NewRequest(method, e.ts.URL+path, strings.NewReader(body))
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
	start := func(key, body string) (int, host.Run, string) {
		t.Helper()
		return send("POST", key, "/api/runs", body)
	}

	if code, _, body := start(bobKey, `{"prompt":"hello"}`); code != http.StatusForbidden || !strings.Contains(body, "Ada's subscription") || !strings.Contains(body, "No other credential") {
		t.Fatalf("Bob's run without a credential = %d %s; want 403, Ada's subscription is not his and the old token nobody's", code, body)
	}
	if code, _, body := start(bobKey, `{"prompt":"hello","credential":"`+adas.ID+`"}`); code != http.StatusForbidden {
		t.Fatalf("Bob naming Ada's = %d %s", code, body)
	}
	if code, _, body := start(adaKey, `{"prompt":"hello","credential":"`+old.ID+`"}`); code != http.StatusForbidden || !strings.Contains(body, "given to nobody") {
		t.Fatalf("Ada naming a subscription given to nobody = %d %s", code, body)
	}
	if code, _, body := start(bobKey, `{"prompt":"hello","credential":"c-000000000000"}`); code != http.StatusBadRequest {
		t.Fatalf("Bob naming none there is = %d %s", code, body)
	}
	if code, run, body := start(adaKey, `{"prompt":"hello"}`); code != http.StatusAccepted || run.Credential != adas.ID {
		t.Fatalf("Ada's run = %d %s, want 202 with her subscription", code, body)
	}

	// With a shared key there, Bob's runs get it, also when the profile
	// names Ada's subscription: a profile's credential is a preference.
	team, _ := v.Add("Team key", vault.AnthropicAPIKey, "", "sk-ant-api03-bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb-5678")
	if code, run, body := start(bobKey, `{"prompt":"hello"}`); code != http.StatusAccepted || run.Credential != team.ID {
		t.Fatalf("Bob's run with a team key there = %d %s, want 202 with the team key", code, body)
	}
	p, err := profiles.Put(profile.Profile{Name: "Ada's worker", Role: profile.Worker, Agent: "claude-code", Credential: adas.ID})
	if err != nil {
		t.Fatal(err)
	}
	if code, run, body := start(bobKey, `{"prompt":"hello","profile":"`+p.ID+`"}`); code != http.StatusAccepted || run.Credential != team.ID {
		t.Fatalf("Bob's run with Ada's profile = %d %s, want the team key", code, body)
	}
	if code, run, body := start(adaKey, `{"prompt":"hello","profile":"`+p.ID+`"}`); code != http.StatusAccepted || run.Credential != adas.ID {
		t.Fatalf("Ada's run with her profile = %d %s, want her subscription", code, body)
	}

	// A run of Bob's that holds Ada's subscription, from before the rule,
	// takes no message on it, whoever sends it.
	const id = "20260101-000000-abcdef"
	if err := e.central.Save(&host.Run{ID: id, Owner: "Bob", Credential: adas.ID, State: host.StateIdle}); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{bobKey, adaKey} {
		if code, _, body := send("POST", key, "/api/runs/"+id+"/turns", `{"prompt":"go on"}`); code != http.StatusForbidden || !strings.Contains(body, "only Ada's runs") {
			t.Fatalf("a message to Bob's run on Ada's subscription = %d %s", code, body)
		}
	}
	if code, _, body := send("PATCH", bobKey, "/api/runs/"+id, `{"credential":"`+adas.ID+`"}`); code != http.StatusForbidden {
		t.Fatalf("switching Bob's run to Ada's = %d %s", code, body)
	}
}

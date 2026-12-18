package server

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"factory/internal/auth"
	"factory/internal/host"
	"factory/internal/profile"
)

func TestTheOwnerGivesARunAnotherProfileOfItsAgent(t *testing.T) {
	old := profile.Agents
	profile.Agents = append(slices.Clone(old), profile.Agent{ID: "other-agent", Name: "Other", Provider: "other"})
	t.Cleanup(func() { profile.Agents = old })

	e := newEnv(t)
	st, err := auth.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	bob, _ := st.AddUser(auth.NewHandle(), "Bob", auth.Member, auth.Passkey{ID: "b"})
	cy, _ := st.AddUser(auth.NewHandle(), "Cy", auth.Member, auth.Passkey{ID: "c"})
	_, bobKey, _ := st.NewKey(bob.ID, "script")
	_, cyKey, _ := st.NewKey(cy.ID, "script")
	profiles, err := profile.Open(filepath.Join(t.TempDir(), "profiles.json"))
	if err != nil {
		t.Fatal(err)
	}
	put := func(p profile.Profile) profile.Profile {
		t.Helper()
		out, err := profiles.Put(p)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	builder := put(profile.Profile{Name: "Builder", Role: profile.Worker, Agent: "claude-code", Config: map[string]string{"model": "opus"}})
	careful := put(profile.Profile{Name: "Careful", Role: profile.Worker, Agent: "claude-code", Config: map[string]string{"model": "sonnet"}})
	other := put(profile.Profile{Name: "Elsewhere", Role: profile.Worker, Agent: "other-agent"})
	advisor := put(profile.Profile{Name: "Second look", Role: profile.Advisor, Agent: "claude-code"})
	e.srv.Auth, e.srv.Profiles = &auth.Passkeys{Store: st}, profiles

	const id = "20260101-000000-eeeeee"
	if err := e.hostStore.Save(&host.Run{ID: id, Owner: "Bob", State: host.StateIdle, Profile: builder.ID, Config: map[string]string{"model": "opus"}}); err != nil {
		t.Fatal(err)
	}
	e.waitFor(t, "the run is mirrored", func() bool { _, err := e.central.Load(id); return err == nil })

	call := func(key, body string) (int, string) {
		t.Helper()
		req, _ := http.NewRequest("PATCH", e.ts.URL+"/api/runs/"+id, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+key)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(b)
	}
	for _, c := range []struct {
		key, body, mention string
		want               int
	}{
		{cyKey, `{"profile":"` + careful.ID + `"}`, "", http.StatusNotFound},
		{bobKey, `{"profile":""}`, "no worker profile", http.StatusBadRequest},
		{bobKey, `{"profile":"p-000000000000"}`, "no worker profile", http.StatusBadRequest},
		{bobKey, `{"profile":"` + advisor.ID + `"}`, "no worker profile", http.StatusBadRequest},
		{bobKey, `{"profile":"` + other.ID + `"}`, "keeps its agent", http.StatusBadRequest},
	} {
		if code, res := call(c.key, c.body); code != c.want || !strings.Contains(res, c.mention) {
			t.Errorf("PATCH %s = %d %s, want %d mentioning %q", c.body, code, res, c.want, c.mention)
		}
	}
	if r, _ := e.hostStore.Load(id); r.Profile != builder.ID {
		t.Fatalf("a refused switch changed the profile to %s", r.Profile)
	}

	if code, res := call(bobKey, `{"profile":"`+careful.ID+`"}`); code != http.StatusOK || !strings.Contains(res, `"profile":"`+careful.ID+`"`) {
		t.Fatalf("the owner: %d %s", code, res)
	}
	r, _ := e.hostStore.Load(id)
	if r.Config["model"] != "sonnet" {
		t.Fatalf("the run kept the options of its old profile: %v", r.Config)
	}
	e.waitFor(t, "the switch in the log", func() bool {
		b, _ := os.ReadFile(e.central.EventsPath(id))
		return strings.Contains(string(b), `"type":"profile.changed","data":{"by":"Bob","from":"Builder","profile":"Careful"}`)
	})
}

func TestANewRunStartsFromItsPersonsDefaults(t *testing.T) {
	st, err := auth.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	e := newEnv(t, func(srv *Server) { srv.Auth = &auth.Passkeys{Store: st} })
	bob, _ := st.AddUser(auth.NewHandle(), "Bob", auth.Member, auth.Passkey{ID: "b"})
	cy, _ := st.AddUser(auth.NewHandle(), "Cy", auth.Member, auth.Passkey{ID: "c"})
	_, bobKey, _ := st.NewKey(bob.ID, "script")
	_, cyKey, _ := st.NewKey(cy.ID, "script")
	profiles, err := profile.Open(filepath.Join(t.TempDir(), "profiles.json"))
	if err != nil {
		t.Fatal(err)
	}
	builder, _ := profiles.Put(profile.Profile{Name: "Builder", Role: profile.Worker, Agent: "claude-code", Default: true, Config: map[string]string{"model": "opus", "effort": "high"}})
	careful, _ := profiles.Put(profile.Profile{Name: "Careful", Role: profile.Worker, Agent: "claude-code", Config: map[string]string{"model": "opus"}})
	advisor, _ := profiles.Put(profile.Profile{Name: "Second look", Role: profile.Advisor, Agent: "claude-code"})
	e.srv.Profiles = profiles

	call := func(key, method, path, body string) (int, string) {
		t.Helper()
		req, _ := http.NewRequest(method, e.ts.URL+path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+key)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(b)
	}
	for _, bad := range []string{`{"profile":"` + advisor.ID + `"}`, `{"profile":"p-000000000000"}`, `nope`} {
		if code, res := call(bobKey, "PUT", "/api/me/defaults", bad); code != http.StatusBadRequest {
			t.Errorf("PUT defaults %s = %d %s", bad, code, res)
		}
	}
	if code, res := call(bobKey, "PUT", "/api/me/defaults", `{"profile":"`+careful.ID+`","config":{"model":"sonnet"}}`); code != http.StatusOK || !strings.Contains(res, `"defaults":{"profile":"`+careful.ID+`","config":{"model":"sonnet"}}`) {
		t.Fatalf("PUT defaults = %d %s", code, res)
	}
	if _, res := call(bobKey, "GET", "/api/me", ""); !strings.Contains(res, `"profile":"`+careful.ID+`"`) {
		t.Fatalf("GET me = %s", res)
	}

	started := func(key, body string) host.Run {
		t.Helper()
		code, res := call(key, "POST", "/api/runs", body)
		if code != http.StatusAccepted {
			t.Fatalf("POST runs %s = %d %s", body, code, res)
		}
		var run host.Run
		if err := json.Unmarshal([]byte(res), &run); err != nil {
			t.Fatal(err)
		}
		return run
	}
	// Bob's run starts from his profile with his model; what the caller
	// picks goes on top.
	if r := started(bobKey, `{"prompt":"x","owner":"Bob"}`); r.Profile != careful.ID || r.Config["model"] != "sonnet" {
		t.Fatalf("Bob's run: %s %v", r.Profile, r.Config)
	}
	if r := started(bobKey, `{"prompt":"x","owner":"Bob","config":{"model":"haiku"}}`); r.Profile != careful.ID || r.Config["model"] != "haiku" {
		t.Fatalf("Bob's run with a model: %s %v", r.Profile, r.Config)
	}
	// Another profile named takes its own options, not his.
	if r := started(bobKey, `{"prompt":"x","owner":"Bob","profile":"`+builder.ID+`"}`); r.Profile != builder.ID || r.Config["model"] != "opus" || r.Config["effort"] != "high" {
		t.Fatalf("Bob's run with the builder: %s %v", r.Profile, r.Config)
	}
	// Cy has none and gets the server's.
	if r := started(cyKey, `{"prompt":"x","owner":"Cy"}`); r.Profile != builder.ID || r.Config["model"] != "opus" {
		t.Fatalf("Cy's run: %s %v", r.Profile, r.Config)
	}
	// A profile removed since gives way to the server's.
	if err := profiles.Remove(careful.ID); err != nil {
		t.Fatal(err)
	}
	if r := started(bobKey, `{"prompt":"x","owner":"Bob"}`); r.Profile != builder.ID || r.Config["model"] != "opus" {
		t.Fatalf("Bob's run after his profile went: %s %v", r.Profile, r.Config)
	}
}

package server

import (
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

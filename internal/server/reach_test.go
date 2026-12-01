package server

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"

	"factory/internal/auth"
	"factory/internal/host"
)

func TestADestinationOffTheAllowlistIsAllowedForTheRunOrAlwaysByAnAdmin(t *testing.T) {
	e := newEnv(t)
	st, err := auth.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ada, _ := st.AddUser(auth.NewHandle(), "Ada", auth.Admin, auth.Passkey{ID: "a"})
	bob, _ := st.AddUser(auth.NewHandle(), "Bob", auth.Member, auth.Passkey{ID: "b"})
	_, adaKey, _ := st.NewKey(ada.ID, "script")
	_, bobKey, _ := st.NewKey(bob.ID, "script")
	e.srv.Auth = &auth.Passkeys{Store: st}

	run := &host.Run{ID: "20260101-000000-abcdef", Owner: "Bob", State: host.StateIdle,
		Reach: &host.Reach{Asked: []string{"quay.io", "mcr.microsoft.com"}}}
	if err := e.hostStore.Save(run); err != nil {
		t.Fatal(err)
	}
	e.waitFor(t, "the run is mirrored", func() bool {
		r, err := e.central.Load(run.ID)
		return err == nil && r.Reach != nil
	})
	c, _ := e.central.Load(run.ID)
	c.Host = e.fleet.Hosts()[0].ID
	e.central.Put(c)

	decide := func(key, target, decision string) (int, host.Run) {
		t.Helper()
		req, _ := http.NewRequest("POST", e.ts.URL+"/api/runs/"+run.ID+"/reach",
			strings.NewReader(`{"target":"`+target+`","decision":"`+decision+`"}`))
		req.Header.Set("Authorization", "Bearer "+key)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var got host.Run
		json.NewDecoder(res.Body).Decode(&got)
		return res.StatusCode, got
	}
	allowlist := func() []string { return e.srv.Config.Get().Egress.Allow }

	// A member may not change the server's allowlist, but may allow the
	// destination for the run.
	if code, _ := decide(bobKey, "quay.io", "always"); code != http.StatusForbidden || slices.Contains(allowlist(), "quay.io") {
		t.Fatalf("a member's always: %d, allowlist %v", code, allowlist())
	}
	code, got := decide(bobKey, "quay.io", "run")
	if code != http.StatusOK || got.Reach == nil || !slices.Equal(got.Reach.Allow, []string{"quay.io"}) {
		t.Fatalf("a member's run: %d %+v", code, got.Reach)
	}
	if slices.Contains(allowlist(), "quay.io") {
		t.Fatal("allowed for the run went on the server's allowlist")
	}

	// An admin may put it on the server's allowlist.
	code, got = decide(adaKey, "mcr.microsoft.com", "always")
	if code != http.StatusOK || !slices.Contains(allowlist(), "mcr.microsoft.com") {
		t.Fatalf("an admin's always: %d, allowlist %v", code, allowlist())
	}
	if len(got.Reach.Asked) != 0 || slices.Contains(got.Reach.Allow, "mcr.microsoft.com") {
		t.Fatalf("after always: %+v", got.Reach)
	}

	// Only what the run asks for can be decided.
	if code, _ := decide(adaKey, "evil.example", "always"); code != http.StatusConflict || slices.Contains(allowlist(), "evil.example") {
		t.Fatalf("a destination the run did not ask for: %d", code)
	}
}

func TestLogsOfASleepingSandboxSayItSleeps(t *testing.T) {
	e := newEnv(t)
	run := &host.Run{ID: "20260101-000000-abcdef", Owner: "Ada", State: host.StateIdle}
	if err := e.hostStore.Save(run); err != nil {
		t.Fatal(err)
	}
	e.waitFor(t, "the run is mirrored", func() bool { _, err := e.central.Load(run.ID); return err == nil })
	c, _ := e.central.Load(run.ID)
	c.Host = e.fleet.Hosts()[0].ID
	e.central.Put(c)
	for _, q := range []string{"", "?source=port:3000"} {
		if code, body := do(t, "GET", e.ts.URL+"/api/runs/"+run.ID+"/logs"+q, ""); code != http.StatusServiceUnavailable || !strings.Contains(body, "asleep") {
			t.Errorf("logs%s: %d %s", q, code, body)
		}
	}
}

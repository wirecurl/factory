package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"factory/internal/auth"
	"factory/internal/egress"
	"factory/internal/host"
)

func TestOnlyTheOwnerAndAdminsDecideWhatARunMayReach(t *testing.T) {
	e := newEnv(t)
	st, err := auth.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ada, _ := st.AddUser(auth.NewHandle(), "Ada", auth.Admin, auth.Passkey{ID: "a"})
	bob, _ := st.AddUser(auth.NewHandle(), "Bob", auth.Member, auth.Passkey{ID: "b"})
	cy, _ := st.AddUser(auth.NewHandle(), "Cy", auth.Member, auth.Passkey{ID: "c"})
	_, adaKey, _ := st.NewKey(ada.ID, "script")
	_, bobKey, _ := st.NewKey(bob.ID, "workbench")
	_, cyKey, _ := st.NewKey(cy.ID, "script")
	e.srv.Auth = &auth.Passkeys{Store: st}

	run := &host.Run{ID: "20260101-000000-abcdef", Owner: "bob", State: host.StateIdle,
		Reach: &host.Reach{Asked: []string{"quay.io", "mcr.microsoft.com"}}}
	other := &host.Run{ID: "20260101-000000-fedcba", Owner: "bob", State: host.StateIdle}
	for _, r := range []*host.Run{run, other} {
		if err := e.hostStore.Save(r); err != nil {
			t.Fatal(err)
		}
		e.waitFor(t, "the run is mirrored", func() bool { _, err := e.central.Load(r.ID); return err == nil })
		c, _ := e.central.Load(r.ID)
		c.Host = e.fleet.Hosts()[0].ID
		e.central.Put(c)
	}

	decide := func(key, target, decision string) (int, host.Run) {
		t.Helper()
		req, _ := http.NewRequest("POST", e.ts.URL+"/api/runs/"+run.ID+"/reach",
			strings.NewReader(fmt.Sprintf(`{"target":%q,"decision":%q}`, target, decision)))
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
	// The egress reads the server's copy of the run, so a decision must be
	// in it when the answer comes.
	mirrored := func() *host.Reach {
		c, _ := e.central.Load(run.ID)
		return c.Reach
	}
	// A sync of the host's older record may land after a decision; the
	// next one brings the decided record.
	mirrors := func(what string, ok func(*host.Reach) bool) {
		t.Helper()
		e.waitFor(t, what, func() bool { r := mirrored(); return r != nil && ok(r) })
	}

	// Another member does not see Bob's run, so may not decide for it.
	for _, d := range []string{"run", "no", "always"} {
		if code, _ := decide(cyKey, "quay.io", d); code != http.StatusNotFound {
			t.Fatalf("another member's %s: %d", d, code)
		}
	}
	// The owner, here by an API key of theirs, may allow it for the run,
	// but not change the server's allowlist.
	if code, _ := decide(bobKey, "quay.io", "always"); code != http.StatusForbidden || slices.Contains(allowlist(), "quay.io") {
		t.Fatalf("the owner's always: %d, allowlist %v", code, allowlist())
	}
	code, got := decide(bobKey, "quay.io", "run")
	if code != http.StatusOK || !slices.Equal(got.Reach.Allow, []string{"quay.io"}) {
		t.Fatalf("the owner's run: %d %+v", code, got.Reach)
	}
	mirrors("the allowed destination is mirrored", func(r *host.Reach) bool { return slices.Equal(r.Allow, []string{"quay.io"}) })
	if slices.Contains(allowlist(), "quay.io") {
		t.Fatal("allowed for the run went on the server's allowlist")
	}
	// Also what the run did not ask for, as the allowlist writes it.
	code, got = decide(bobKey, " UI.shadcn.com ", "run")
	if code != http.StatusOK || !slices.Equal(got.Reach.Allow, []string{"quay.io", "ui.shadcn.com"}) {
		t.Fatalf("not asked for: %d %+v", code, got.Reach)
	}
	// Taken back: the run does not ask for it again.
	code, got = decide(bobKey, "quay.io", "no")
	if code != http.StatusOK || !slices.Equal(got.Reach.Allow, []string{"ui.shadcn.com"}) || !slices.Equal(got.Reach.Refused, []string{"quay.io"}) {
		t.Fatalf("taken back: %d %+v", code, got.Reach)
	}
	mirrors("the refusal is mirrored", func(r *host.Reach) bool { return slices.Equal(r.Refused, []string{"quay.io"}) })

	// An admin may decide for any run, and put a destination on the
	// server's allowlist.
	code, got = decide(adaKey, "mcr.microsoft.com", "always")
	if code != http.StatusOK || !slices.Contains(allowlist(), "mcr.microsoft.com") {
		t.Fatalf("an admin's always: %d, allowlist %v", code, allowlist())
	}
	if len(got.Reach.Asked) != 0 || slices.Contains(got.Reach.Allow, "mcr.microsoft.com") {
		t.Fatalf("after always: %+v", got.Reach)
	}
	if code, got = decide(adaKey, "registry.example.org", "run"); code != http.StatusOK {
		t.Fatalf("an admin's run: %d", code)
	}

	// Only destinations the allowlist could hold, on public addresses.
	for _, bad := range []string{"10.0.0.1", "169.254.169.254", "localhost", "*.com", "", "http://x.example.com/"} {
		if code, _ := decide(bobKey, bad, "run"); code != http.StatusBadRequest {
			t.Errorf("%q: %d", bad, code)
		}
	}
	if code, _ := decide(adaKey, "127.0.0.1", "always"); code != http.StatusBadRequest || slices.Contains(allowlist(), "127.0.0.1") {
		t.Errorf("always a private address: %d", code)
	}
	if code, _ := decide(bobKey, "x.example.com", "maybe"); code != http.StatusBadRequest {
		t.Errorf("an unknown decision: %d", code)
	}

	// So many destinations of its own at most.
	for i := len(got.Reach.Allow); i < egress.MaxRunAllow; i++ {
		if code, _ := decide(bobKey, fmt.Sprintf("h%d.example.com", i), "run"); code != http.StatusOK {
			t.Fatalf("destination %d: %d", i, code)
		}
	}
	if code, _ := decide(bobKey, "one-more.example.com", "run"); code != http.StatusConflict {
		t.Fatalf("one too many: %d", code)
	}

	// The other run of the same owner is not touched.
	if c, _ := e.central.Load(other.ID); c.Reach != nil {
		t.Fatalf("the other run: %+v", c.Reach)
	}
	if h, _ := e.hostStore.Load(other.ID); h.Reach != nil {
		t.Fatalf("the other run on its host: %+v", h.Reach)
	}
}

func TestANewRunsDestinationsAreChecked(t *testing.T) {
	e := newEnv(t)
	for body, mention := range map[string]string{
		`{"prompt":"x","owner":"ada","reach":["10.0.0.1"]}`:        "not a public address",
		`{"prompt":"x","owner":"ada","reach":["*.co.uk"]}`:         "public suffix",
		`{"prompt":"x","owner":"ada","reach":["example.com:0"]}`:   "bad port",
		`{"prompt":"x","owner":"ada","reach":["https://x.com/a"]}`: "not a host name",
	} {
		if code, res := do(t, "POST", e.ts.URL+"/api/runs", body); code != http.StatusBadRequest || !strings.Contains(res, mention) {
			t.Errorf("POST %s = %d %s, want 400 mentioning %q", body, code, res, mention)
		}
	}
	var many []string
	for i := range egress.MaxRunAllow + 1 {
		many = append(many, fmt.Sprintf("%q", fmt.Sprintf("h%d.example.com", i)))
	}
	if code, res := do(t, "POST", e.ts.URL+"/api/runs", `{"prompt":"x","owner":"ada","reach":[`+strings.Join(many, ",")+`]}`); code != http.StatusBadRequest || !strings.Contains(res, "at most") {
		t.Errorf("too many: %d %s", code, res)
	}
	e.stored(t, "20260101-000000-abcdef")
	if code, res := do(t, "POST", e.ts.URL+"/api/runs/20260101-000000-abcdef/turns", `{"prompt":"x","reach":["ui.shadcn.com"]}`); code != http.StatusBadRequest || !strings.Contains(res, "/reach") {
		t.Errorf("reach with a message: %d %s", code, res)
	}
}

package host_test

import (
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"factory/internal/event"
	"factory/internal/host"
)

// A week of hourly turns, each in a new session, to a standing run on a
// pinned host whose sandbox sleeps after every turn. Cleanup runs after each
// turn with a retention and a sandbox lifetime far shorter than the week.
func TestAStandingRunGetsAWeekOfHourlyTurns(t *testing.T) {
	const lifetime = 500 * time.Millisecond
	f := newFactory(t, func(s *host.Settings) {
		s.Keep = host.Duration(time.Millisecond)
		s.MaxLifetime = host.Duration(lifetime)
	})

	// A run that does not stand, to show that cleanup does its work.
	var passing host.Run
	json.Unmarshal(f.call(t, "POST", "/api/runs", `{"prompt":"hello","owner":"ada","idleTimeout":"0s"}`, http.StatusAccepted), &passing)
	f.said(t, passing.ID, 1)
	// Sandboxes share one address here: one at a time.
	waitFor(t, "the passing run sleeps", func() bool {
		r, err := f.central.Load(passing.ID)
		return err == nil && r.Container == ""
	})

	var run host.Run
	json.Unmarshal(f.call(t, "POST", "/api/runs", `{"prompt":"use the MCP servers","owner":"ada","host":"local",
		"standing":true,"idleTimeout":"0s",
		"mcp":[{"name":"workbench","url":"https://wb.example.com/mcp","headers":{"Authorization":"Bearer `+secret+`"}}]}`, http.StatusAccepted), &run)
	// Its retention is the hosts' millisecond; only standing keeps its work.
	if !run.Standing || run.Keep != host.Duration(time.Millisecond) || run.Host != "local" {
		t.Fatalf("the run started as %+v", run)
	}

	key := secret
	asleep := func(what string) {
		t.Helper()
		waitFor(t, what, func() bool {
			r, err := f.central.Load(run.ID)
			return err == nil && r.State == host.StateIdle && r.Container == ""
		})
	}
	cleanup := func() {
		t.Helper()
		var actions []host.Action
		json.Unmarshal(f.call(t, "POST", "/api/gc", "", http.StatusOK), &actions)
		for _, a := range actions {
			if a.Run == run.ID {
				t.Fatalf("cleanup touched the standing run: %+v", a)
			}
		}
	}

	const hours = 7 * 24
	for turn := 1; turn <= hours; turn++ {
		if turn > 1 {
			f.call(t, "POST", "/api/runs/"+run.ID+"/turns", `{"prompt":"use the MCP servers","session":"new"}`, http.StatusAccepted)
		}
		said := f.said(t, run.ID, turn)
		want := `workbench 200 data: {"jsonrpc":"2.0","id":1,"result":{"content":[{"type":"text","text":"found 3"}]}}`
		switch turn {
		case 50:
			want = "workbench 403 Factory: the MCP server workbench refused this run's credentials (HTTP 401)."
		case 60:
			want = "workbench 502 Factory: the MCP server workbench cannot be reached"
		}
		if !strings.Contains(said, want) {
			t.Fatalf("turn %d: the agent did not get %q:\n%s", turn, want, said)
		}
		if turn != 60 {
			r := <-f.upstream
			if got := r.Header.Get("Authorization"); r.Host != "wb.example.com" || got != "Bearer "+key {
				t.Fatalf("turn %d: the upstream got %s with %q", turn, r.Host, got)
			}
		}
		asleep("the sandbox sleeps after the turn")
		cleanup()

		// What changes in the week happens between two turns.
		switch turn {
		case 49:
			f.accept("wb.example.com", "Bearer something else")
		case 50:
			f.accept("wb.example.com", "Bearer "+secret)
		case 59:
			f.down("wb.example.com", true)
		case 60:
			f.down("wb.example.com", false)
		case 96:
			// The secret is rotated; the next request carries the new one.
			key = rotated
			f.accept("wb.example.com", "Bearer "+rotated)
			f.call(t, "PUT", "/api/runs/"+run.ID+"/mcp", `[{"name":"workbench","url":"https://wb.example.com/mcp","headers":{"Authorization":"Bearer `+rotated+`"}}]`, http.StatusOK)
		case 120:
			// A turn that outlasts the sandbox's lifetime is not cut short.
			f.call(t, "POST", "/api/runs/"+run.ID+"/turns", `{"prompt":"hang","session":"new"}`, http.StatusAccepted)
			var working host.Run
			waitFor(t, "the long turn works", func() bool {
				r, err := f.host.Load(run.ID)
				working = *r
				return err == nil && r.State == host.StateRunning && r.Container != ""
			})
			time.Sleep(2 * lifetime)
			if r, _ := f.host.Load(run.ID); r.State != host.StateRunning || r.Container != working.Container {
				t.Fatalf("the long turn ended at its sandbox's lifetime: %+v", r)
			}
			f.call(t, "POST", "/api/runs/"+run.ID+"/cancel", "", http.StatusAccepted)
			f.said(t, run.ID, turn+1)
			asleep("the sandbox ends after the long turn")
			cleanup()
			// The long turn counts; the hours go on from the next one.
			turn++
		}
	}

	r, err := f.central.Load(run.ID)
	if err != nil || r.State != host.StateIdle || !r.Standing || r.ExpiresAt != nil {
		t.Fatalf("after the week the run is %+v, %v", r, err)
	}
	if p, _ := f.central.Load(passing.ID); p.State != host.StateExpired {
		t.Fatalf("cleanup did not remove the passing run's work: %+v", p)
	}
	log, _ := os.ReadFile(f.central.EventsPath(run.ID))
	if n := strings.Count(string(log), `"type":"`+event.SessionNew+`"`); n != hours-1 {
		t.Errorf("%d new sessions in the log, want %d", n, hours-1)
	}
	// The tools ran without asking.
	if strings.Contains(string(log), `"type":"`+event.PermissionAsked+`"`) {
		t.Errorf("the agent was asked for permission")
	}
	f.noSecretLeft(t, secret, rotated)
}

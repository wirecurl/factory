package host

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"factory/internal/event"
)

func awake(set Settings) Settings { set.IdleTimeout = Never; return set }

func newRun(owner string) TurnOptions {
	return TurnOptions{Owner: owner, Image: "img", Runtime: "runc", Memory: "1g", CPUs: "1"}
}

func prompt(t *testing.T, m *Manager, o TurnOptions, text string) (Run, error) {
	t.Helper()
	o.Prompt = text
	run, done, err := m.Prompt(context.Background(), o)
	if err != nil {
		t.Fatalf("prompt %q: %v", text, err)
	}
	return run, awaitTurn(t, done)
}

func TestTurnIsRecordedWithGaplessSequence(t *testing.T) {
	m, _ := newTestManager(t, awake(DefaultSettings()))
	run, err := prompt(t, m, newRun("ada"), "hello")
	if err != nil {
		t.Fatal(err)
	}
	evs := readEvents(t, m.Store, run.ID)
	want := []string{event.RunCreated, event.SandboxStarted, event.TurnStarted, event.UserMessage,
		event.SessionStarted, event.ConfigUpdated, event.Commands, event.MessageDelta, event.TurnCompleted}
	if got := strings.Join(eventTypes(evs), " "); got != strings.Join(want, " ") {
		t.Fatalf("events = %s\nwant     %s", got, strings.Join(want, " "))
	}
	for i, e := range evs {
		if e.Seq != int64(i) || e.Run != run.ID {
			t.Fatalf("event %d has seq %d and run %q", i, e.Seq, e.Run)
		}
	}
	stored, _ := m.Store.Load(run.ID)
	if stored.State != StateIdle || stored.SessionID != "session-1" || stored.Turns != 1 || stored.Container == "" || stored.ExpiresAt == nil {
		t.Fatalf("run after a turn = %+v", stored)
	}
}

func TestAwakeSandboxServesFollowUpTurns(t *testing.T) {
	m, _ := newTestManager(t, awake(DefaultSettings()))
	run, _ := prompt(t, m, newRun("ada"), "one")
	if _, err := prompt(t, m, TurnOptions{RunID: run.ID}, "two"); err != nil {
		t.Fatal(err)
	}
	types := eventTypes(readEvents(t, m.Store, run.ID))
	if count(types, event.SandboxStarted) != 1 || count(types, event.TurnCompleted) != 2 {
		t.Fatalf("expected one sandbox for two turns, got %v", types)
	}
}

func TestSandboxSleepsAfterTheIdleTimeoutAndTheRunContinues(t *testing.T) {
	set := DefaultSettings()
	set.IdleTimeout = Duration(40 * time.Millisecond)
	m, _ := newTestManager(t, set)
	run, _ := prompt(t, m, newRun("ada"), "one")

	m.Wait(run.ID)
	stored, _ := m.Store.Load(run.ID)
	if stored.Container != "" || stored.State != StateIdle {
		t.Fatalf("run after its sandbox slept = %+v", stored)
	}
	evs := readEvents(t, m.Store, run.ID)
	if last := evs[len(evs)-1]; last.Type != event.SandboxStopped || !strings.Contains(string(last.Data), "idle for 40ms") {
		t.Fatalf("last event = %s %s", last.Type, last.Data)
	}

	// The next turn starts a new sandbox and resumes the same session.
	if _, err := prompt(t, m, TurnOptions{RunID: run.ID}, "two"); err != nil {
		t.Fatal(err)
	}
	evs = readEvents(t, m.Store, run.ID)
	if count(eventTypes(evs), event.SandboxStarted) != 2 {
		t.Fatalf("expected a second sandbox, got %v", eventTypes(evs))
	}
	for i, e := range evs {
		if e.Seq != int64(i) {
			t.Fatalf("sequence broke across sandboxes at %d: %d", i, e.Seq)
		}
	}
	resumed := false
	for _, e := range evs {
		if e.Type == event.SessionStarted && strings.Contains(string(e.Data), `"resumed":true`) {
			resumed = true
		}
	}
	if !resumed {
		t.Fatal("the second sandbox did not resume the session")
	}
}

func TestRunCanAskToSleepRightAfterEachTurn(t *testing.T) {
	m, _ := newTestManager(t, awake(DefaultSettings()))
	o := newRun("ticket system for ada")
	sleepNow := Duration(0)
	o.IdleTimeout = &sleepNow
	run, _ := prompt(t, m, o, "do the ticket")

	m.Wait(run.ID)
	stored, _ := m.Store.Load(run.ID)
	if stored.Container != "" || stored.IdleTimeout == nil || *stored.IdleTimeout != 0 {
		t.Fatalf("run = %+v", stored)
	}
}

func TestWokenSandboxWithZeroIdleStaysUntilItsNextTurn(t *testing.T) {
	m, _ := newTestManager(t, awake(DefaultSettings()))
	o := newRun("ada")
	sleepNow := Duration(0)
	o.IdleTimeout = &sleepNow
	run, _ := prompt(t, m, o, "one")
	m.Wait(run.ID)

	woken, err := m.Wake(context.Background(), TurnOptions{RunID: run.ID})
	if err != nil || woken.Container == "" {
		t.Fatalf("wake = %+v, %v", woken, err)
	}
	time.Sleep(50 * time.Millisecond)
	if stored, _ := m.Store.Load(run.ID); stored.Container == "" {
		t.Fatal("the sandbox went back to sleep right after waking")
	}
	if _, err := prompt(t, m, TurnOptions{RunID: run.ID}, "two"); err != nil {
		t.Fatal(err)
	}
	m.Wait(run.ID)
	types := eventTypes(readEvents(t, m.Store, run.ID))
	if count(types, event.SandboxStarted) != 2 || count(types, event.SandboxStopped) != 2 {
		t.Fatalf("events = %v", types)
	}
}

// A message sent while the agent works joins the work in progress instead
// of being refused; each one is its own turn in the log.
func TestMessageWhileATurnRunsJoinsIt(t *testing.T) {
	m, _ := newTestManager(t, awake(DefaultSettings()))
	o := newRun("ada")
	o.Prompt = "hang"
	run, first, err := m.Prompt(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}
	_, second, err := m.Prompt(context.Background(), TurnOptions{RunID: run.ID, Prompt: "and this"})
	if err != nil {
		t.Fatalf("a message during a turn was refused: %v", err)
	}
	if err := awaitTurn(t, second); err != nil {
		t.Fatalf("second turn: %v", err)
	}
	if stored, _ := m.Store.Load(run.ID); stored.State != StateRunning || stored.Turns != 2 {
		t.Fatalf("with the first turn still going: %+v", stored)
	}

	m.Stop(run.ID, "stopped by request")
	if err := awaitTurn(t, first); err == nil || !strings.Contains(err.Error(), "stopped by request") {
		t.Fatalf("stopped turn ended with %v", err)
	}
	stored, _ := m.Store.Load(run.ID)
	if stored.State != StateFailed || stored.Container != "" {
		t.Fatalf("run after a stop mid-turn = %+v", stored)
	}
	evs := readEvents(t, m.Store, run.ID)
	if !strings.Contains(string(evs[len(evs)-2].Data), `"turn":1`) {
		t.Fatalf("the turn left open is not named: %s", evs[len(evs)-2].Data)
	}
}

func TestCancelEndsTheTurnAndKeepsTheSandbox(t *testing.T) {
	m, _ := newTestManager(t, awake(DefaultSettings()))
	if err := m.Cancel("nothing"); err != ErrNotBusy {
		t.Fatalf("cancel without a sandbox = %v", err)
	}
	o := newRun("ada")
	o.Prompt = "hang"
	run, done, err := m.Prompt(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Cancel(run.ID); err != nil {
		t.Fatal(err)
	}
	if err := awaitTurn(t, done); err != nil {
		t.Fatalf("a cancelled turn is not a failure: %v", err)
	}
	stored, _ := m.Store.Load(run.ID)
	if stored.State != StateIdle || stored.Container == "" {
		t.Fatalf("after cancel: %+v", stored)
	}
	if err := m.Cancel(run.ID); err != ErrNotBusy {
		t.Fatalf("cancel with nothing to do = %v", err)
	}
}

// A run that waits for a person says so, and its runtime limit does not run
// down meanwhile.
func TestRunWaitsForAnAnswer(t *testing.T) {
	m, _ := newTestManager(t, awake(DefaultSettings()))
	o := newRun("ada")
	o.Prompt, o.MaxRuntime = "ask", 300*time.Millisecond
	run, done, err := m.Prompt(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the waiting state", func() bool {
		r, _ := m.Store.Load(run.ID)
		return r.State == StateWaiting
	})
	time.Sleep(400 * time.Millisecond) // longer than the turn may run
	if err := m.Answer(run.ID, "r9", event.Answer{OptionID: "yes"}, "ada"); err != ErrNoRequest {
		t.Fatalf("answer to an unknown request = %v", err)
	}
	if err := m.Answer(run.ID, "r1", event.Answer{}, "ada"); err == nil {
		t.Fatal("an answer without an option was accepted")
	}
	if err := m.Answer(run.ID, "r1", event.Answer{OptionID: "yes"}, "grace"); err != nil {
		t.Fatal(err)
	}
	if err := awaitTurn(t, done); err != nil {
		t.Fatalf("turn after the answer: %v (the runtime limit ran while waiting?)", err)
	}
	if stored, _ := m.Store.Load(run.ID); stored.State != StateIdle {
		t.Fatalf("state after the answer = %q", stored.State)
	}
	if err := m.Answer(run.ID, "r1", event.Answer{OptionID: "yes"}, "ada"); err != ErrNoRequest {
		t.Fatalf("a second answer = %v", err)
	}
	evs := readEvents(t, m.Store, run.ID)
	if types := strings.Join(eventTypes(evs), " "); !strings.Contains(types, event.PermissionAsked+" "+event.RequestResolved+" "+event.TurnCompleted) {
		t.Fatalf("events = %s", types)
	}
}

func TestOpenRequestsAreWithdrawnWhenTheSandboxEnds(t *testing.T) {
	m, _ := newTestManager(t, awake(DefaultSettings()))
	o := newRun("ada")
	o.Prompt = "ask"
	run, done, err := m.Prompt(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the waiting state", func() bool { r, _ := m.Store.Load(run.ID); return r.State == StateWaiting })
	m.Stop(run.ID, "stopped by request")
	if err := awaitTurn(t, done); err == nil {
		t.Fatal("the turn did not fail")
	}
	evs := readEvents(t, m.Store, run.ID)
	found := false
	for _, e := range evs {
		found = found || e.Type == event.RequestResolved && strings.Contains(string(e.Data), "withdrawn")
	}
	if !found {
		t.Fatalf("no withdrawal in %s", eventTypes(evs))
	}
}

// Options chosen for a run are stored, follow what the agent reports, and
// go to every new sandbox.
func TestRunOptionsAreKeptAndReapplied(t *testing.T) {
	m, _ := newTestManager(t, DefaultSettings()) // sleeps after the idle timeout; Stop forces it
	o := newRun("ada")
	o.Config = map[string]string{"model": "b"}
	run, err := prompt(t, m, o, "hello")
	if err != nil {
		t.Fatal(err)
	}
	if run.Config["model"] != "b" {
		t.Fatalf("config of the new run = %v", run.Config)
	}
	updated, err := m.SetConfig(run.ID, map[string]string{"model": "c", "mode": "plan"})
	if err != nil || updated.Config["model"] != "c" {
		t.Fatalf("SetConfig = %+v, %v", updated.Config, err)
	}
	m.Stop(run.ID, "sleep")
	if _, err := m.SetConfig(run.ID, map[string]string{"mode": ""}); err != nil {
		t.Fatal(err)
	}
	if _, err := prompt(t, m, TurnOptions{RunID: run.ID}, "again"); err != nil {
		t.Fatal(err)
	}
	stored, _ := m.Store.Load(run.ID)
	if stored.Config["model"] != "c" || stored.Config["mode"] != "" {
		t.Fatalf("config after a new sandbox = %v", stored.Config)
	}
	evs := readEvents(t, m.Store, run.ID)
	last := ""
	for _, e := range evs {
		if e.Type == event.ConfigUpdated {
			last = string(e.Data)
		}
	}
	if !strings.Contains(last, `"currentValue":"c"`) {
		t.Fatalf("the new sandbox did not get the model: %s", last)
	}
	cat := m.Store.LoadCatalog()
	if cat.Agent.Name != "fake" || len(cat.Options) != 2 || len(cat.Commands) != 2 {
		t.Fatalf("catalog = %+v", cat)
	}
}

func TestInspectUsesTheLiveSandboxOrAHelper(t *testing.T) {
	m, f := newTestManager(t, awake(DefaultSettings()))
	run, err := prompt(t, m, newRun("ada"), "hello")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Inspect(context.Background(), run.ID, "tree"); err != nil {
		t.Fatal(err)
	}
	m.Stop(run.ID, "sleep")
	if _, err := m.Inspect(context.Background(), run.ID, "file", "a.txt"); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	calls := append([]string(nil), f.inspected...)
	f.mu.Unlock()
	if len(calls) != 2 || !strings.HasPrefix(calls[0], "exec factory-"+run.ID) {
		t.Fatalf("calls = %q", calls)
	}
	helper := calls[1]
	for _, want := range []string{"run --rm --network none", run.WorkVolume + ":/work:ro", run.HomeVolume + ":/home/node:ro", LabelManaged + "=true", "inspect file a.txt"} {
		if !strings.Contains(helper, want) {
			t.Errorf("helper %q lacks %q", helper, want)
		}
	}
}

func TestTurnIsKilledAtItsMaximumRuntime(t *testing.T) {
	m, _ := newTestManager(t, awake(DefaultSettings()))
	o := newRun("ada")
	o.Prompt, o.MaxRuntime = "hang", 40*time.Millisecond
	run, done, err := m.Prompt(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}
	if err := awaitTurn(t, done); err == nil || !strings.Contains(err.Error(), "maximum runtime") {
		t.Fatalf("turn ended with %v", err)
	}
	m.Wait(run.ID)
	if stored, _ := m.Store.Load(run.ID); stored.State != StateFailed {
		t.Fatalf("state = %q", stored.State)
	}
}

func TestFailedTurnKeepsTheSandboxAndTheRun(t *testing.T) {
	m, _ := newTestManager(t, awake(DefaultSettings()))
	run, err := prompt(t, m, newRun("ada"), "fail")
	if err == nil || !strings.Contains(err.Error(), "agent refused") {
		t.Fatalf("turn ended with %v", err)
	}
	if stored, _ := m.Store.Load(run.ID); stored.State != StateFailed || stored.Container == "" {
		t.Fatalf("run = %+v", stored)
	}
	if _, err := prompt(t, m, TurnOptions{RunID: run.ID}, "try again"); err != nil {
		t.Fatalf("a run could not continue after a failed turn: %v", err)
	}
}

// A turn that failed on the limit keeps when the window resets, on the
// record, until a later turn ends otherwise. The run itself is failed
// like any other.
func TestATurnFailedOnTheLimitKeepsItsReset(t *testing.T) {
	m, _ := newTestManager(t, awake(DefaultSettings()))
	run, err := prompt(t, m, newRun("ada"), "hit the limit")
	if err == nil || !strings.Contains(err.Error(), "5-hour limit") {
		t.Fatalf("turn ended with %v", err)
	}
	stored, _ := m.Store.Load(run.ID)
	l := stored.Limited
	if stored.State != StateFailed || l == nil || l.Turn != 1 || l.Window != "five_hour" || l.ResetsAt == nil ||
		!l.ResetsAt.Equal(time.Unix(1800000000, 0)) || l.At.IsZero() {
		t.Fatalf("run = %+v, limited = %+v", stored, l)
	}
	if _, err := prompt(t, m, TurnOptions{RunID: run.ID}, "fail"); err == nil {
		t.Fatal("the second turn did not fail")
	}
	if stored, _ := m.Store.Load(run.ID); stored.Limited != nil {
		t.Fatalf("a turn failed for another reason left %+v", stored.Limited)
	}
	prompt(t, m, TurnOptions{RunID: run.ID}, "hit the limit")
	prompt(t, m, TurnOptions{RunID: run.ID}, "fine now")
	if stored, _ := m.Store.Load(run.ID); stored.Limited != nil || stored.State == StateFailed {
		t.Fatalf("after a turn that worked: %+v", stored)
	}
}

func TestUpdateChangesIdleTimeoutOfAWaitingSandbox(t *testing.T) {
	m, _ := newTestManager(t, awake(DefaultSettings()))
	run, _ := prompt(t, m, newRun("ada"), "one")

	soon := Duration(30 * time.Millisecond)
	updated, err := m.Update(run.ID, true, &soon, nil)
	if err != nil || updated.IdleTimeout == nil || *updated.IdleTimeout != soon {
		t.Fatalf("update = %+v, %v", updated, err)
	}
	m.Wait(run.ID)
	if stored, _ := m.Store.Load(run.ID); stored.Container != "" {
		t.Fatal("the sandbox ignored its new idle timeout")
	}

	// Clearing the override hands the run back to the host setting.
	cleared, err := m.Update(run.ID, true, nil, nil)
	if err != nil || cleared.IdleTimeout != nil {
		t.Fatalf("clearing the override = %+v, %v", cleared, err)
	}
}

func TestDeleteRemovesWorkStateButKeepsTheLog(t *testing.T) {
	m, f := newTestManager(t, awake(DefaultSettings()))
	run, _ := prompt(t, m, newRun("ada"), "one")

	deleted, err := m.Delete(context.Background(), run.ID)
	if err != nil || deleted.State != StateExpired {
		t.Fatalf("delete = %+v, %v", deleted, err)
	}
	if !f.wasRemoved("volume:"+run.WorkVolume) || !f.wasRemoved("volume:"+run.HomeVolume) {
		t.Error("volumes were not removed")
	}
	if len(readEvents(t, m.Store, run.ID)) == 0 {
		t.Error("the event log is gone")
	}
	if _, _, err := m.Prompt(context.Background(), TurnOptions{RunID: run.ID, Prompt: "more"}); err == nil {
		t.Error("a deleted run accepted another turn")
	}
}

func TestShutdownPutsEverySandboxToSleep(t *testing.T) {
	m, _ := newTestManager(t, awake(DefaultSettings()))
	a, _ := prompt(t, m, newRun("ada"), "one")
	b, _ := prompt(t, m, newRun("bob"), "one")

	m.Shutdown("service stopped")
	for _, id := range []string{a.ID, b.ID} {
		stored, _ := m.Store.Load(id)
		if stored.Container != "" || stored.State != StateIdle {
			t.Errorf("run %s after shutdown = %+v", id, stored)
		}
	}
}

func TestPicturesAreKeptWithTheLog(t *testing.T) {
	m, _ := newTestManager(t, awake(DefaultSettings()))
	o := newRun("ada")
	png := append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 32)...)
	o.Images = []Upload{{MimeType: "image/png", Name: "shot.png", Data: png}}
	run, err := prompt(t, m, o, "")
	if err != nil {
		t.Fatal(err)
	}
	var msg struct {
		Images []event.Attachment `json:"images"`
	}
	for _, e := range readEvents(t, m.Store, run.ID) {
		switch e.Type {
		case event.UserMessage:
			_ = json.Unmarshal(e.Data, &msg)
		case event.MessageDelta:
			if !strings.Contains(string(e.Data), "with 1 pictures") {
				t.Fatalf("the agent got %s", e.Data)
			}
		}
	}
	if len(msg.Images) != 1 || msg.Images[0].Name != "shot.png" || msg.Images[0].Size != len(png) || !strings.HasSuffix(msg.Images[0].ID, ".png") {
		t.Fatalf("user.message images = %+v", msg.Images)
	}
	if b, err := os.ReadFile(m.Store.AttachmentPath(run.ID, msg.Images[0].ID)); err != nil || string(b) != string(png) {
		t.Fatalf("attachment file: %v", err)
	}

	o = TurnOptions{RunID: run.ID, Images: []Upload{{MimeType: "application/pdf", Data: []byte("%PDF")}}}
	if _, _, err := m.Prompt(context.Background(), o); err == nil {
		t.Fatal("a PDF was accepted as a picture")
	}
	if _, _, err := m.Prompt(context.Background(), TurnOptions{RunID: run.ID}); err == nil {
		t.Fatal("a turn without prompt and pictures was accepted")
	}
}

func TestPortsArePublishedUnderTheRunsKey(t *testing.T) {
	m, _ := newTestManager(t, awake(DefaultSettings()))
	m.PreviewDomain = "preview.example"
	run, _ := prompt(t, m, newRun("ada"), "serve")
	stored, _ := m.Store.Load(run.ID)
	if len(stored.PreviewKey) != 16 {
		t.Fatalf("preview key = %q", stored.PreviewKey)
	}
	var ports struct {
		Ports []event.Port `json:"ports"`
	}
	for _, e := range readEvents(t, m.Store, run.ID) {
		if e.Type == event.PreviewPorts {
			_ = json.Unmarshal(e.Data, &ports)
		}
	}
	want := "http://3000-" + stored.PreviewKey + ".preview.example/"
	if len(ports.Ports) != 1 || ports.Ports[0].URL != want {
		t.Fatalf("ports = %+v, want %s", ports.Ports, want)
	}

	// The key stays when the run continues in a new sandbox.
	m.Stop(run.ID, "test")
	if _, err := prompt(t, m, TurnOptions{RunID: run.ID}, "again"); err != nil {
		t.Fatal(err)
	}
	if again, _ := m.Store.Load(run.ID); again.PreviewKey != stored.PreviewKey {
		t.Fatalf("preview key changed from %s to %s", stored.PreviewKey, again.PreviewKey)
	}
	if _, err := m.DialPort(context.Background(), "unknownunknown00", 3000); err != ErrNoPreview {
		t.Fatalf("dial with an unknown key: %v", err)
	}
	m.Stop(run.ID, "test")
	if _, err := m.DialPort(context.Background(), stored.PreviewKey, 3000); err != ErrAsleep {
		t.Fatalf("dial while asleep: %v", err)
	}
}

// An advisor session that fills up is handed over: the next review starts a
// fresh session that gets a briefing of the run so far.
func TestAdvisorStartsAFreshSessionWhenFull(t *testing.T) {
	m, _ := newTestManager(t, awake(DefaultSettings()))
	o := newRun("ada")
	o.Advisor, o.SetAdvisor = &event.Advisor{Profile: "p1", Name: "Advisor"}, true
	run, err := prompt(t, m, o, "please fill up the context")
	if err != nil {
		t.Fatal(err)
	}
	waitForEvents(t, m, run.ID, event.AdvisorNotes, 1)
	stored, _ := m.Store.Load(run.ID)
	if stored.AdvisorSession != "" || stored.AdvisorTokens != 0 {
		t.Fatalf("the full session was kept: %+v", stored)
	}
	if _, err := prompt(t, m, TurnOptions{RunID: run.ID}, "next"); err != nil {
		t.Fatal(err)
	}
	evs := waitForEvents(t, m, run.ID, event.AdvisorNotes, 2)
	var handed, second map[string]any
	for _, e := range evs {
		switch e.Type {
		case event.ContextHandedOver:
			if handed == nil {
				_ = json.Unmarshal(e.Data, &handed)
			}
		case event.AdvisorNotes:
			second = nil
			_ = json.Unmarshal(e.Data, &second)
		}
	}
	if handed["role"] != "advisor" || handed["session"] != "advisor-1" || !strings.Contains(handed["reason"].(string), "60%") {
		t.Fatalf("handover = %v", handed)
	}
	text, _ := second["text"].(string)
	if second["sessionId"] != "advisor-2" || !strings.Contains(text, "You are joining a run that is under way") ||
		!strings.Contains(text, "The task, as the person first wrote it\nplease fill up the context") {
		t.Fatalf("the fresh session got %v", second)
	}
}

func TestAdvisorFull(t *testing.T) {
	for _, c := range []struct {
		usage    string
		estimate int
		full     bool
	}{
		{`{"used":400000,"size":1000000}`, advisorBudget, false}, // the report wins over the estimate
		{`{"used":500000,"size":1000000}`, 0, true},
		{``, advisorBudget - 1, false},
		{`{"used":5}`, advisorBudget, true}, // no window: the estimate decides
	} {
		if full, why := advisorFull(json.RawMessage(c.usage), c.estimate); full != c.full || why == "" {
			t.Errorf("%s with %d estimated: %v (%s)", c.usage, c.estimate, full, why)
		}
	}
}

func TestAdvisorReviewsAndFollowsUpOnce(t *testing.T) {
	m, _ := newTestManager(t, awake(DefaultSettings()))
	o := newRun("ada")
	o.Advisor, o.SetAdvisor = &event.Advisor{Profile: "p1", Name: "Advisor"}, true
	run, err := prompt(t, m, o, "please object")
	if err != nil {
		t.Fatal(err)
	}
	// The concern starts a turn of its own; reviewing that one starts no
	// further turn.
	deadline := time.Now().Add(5 * time.Second)
	for {
		types := eventTypes(readEvents(t, m.Store, run.ID))
		if count(types, event.AdvisorNotes) == 2 && count(types, event.TurnCompleted) == 2 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("events = %v", types)
		}
		time.Sleep(20 * time.Millisecond)
	}
	var follow map[string]any
	for _, e := range readEvents(t, m.Store, run.ID) {
		if e.Type == event.UserMessage && strings.Contains(string(e.Data), `"advisor":true`) {
			_ = json.Unmarshal(e.Data, &follow)
		}
	}
	if follow == nil || follow["owner"] != "Advisor" || !strings.Contains(follow["text"].(string), "CONCERN: the tests are missing") {
		t.Fatalf("follow-up = %v", follow)
	}
	stored, _ := m.Store.Load(run.ID)
	if stored.AdvisorSession != "advisor-1" || len(stored.Nits) != 1 || stored.Turns != 2 {
		t.Fatalf("run = %+v", stored)
	}
	// The nit goes with the person's next message, and only to the agent.
	if _, err := prompt(t, m, TurnOptions{RunID: run.ID}, "next"); err != nil {
		t.Fatal(err)
	}
	var agentSaw, logged string
	for _, e := range readEvents(t, m.Store, run.ID) {
		if e.Type == event.MessageDelta {
			agentSaw = string(e.Data)
		}
		if e.Type == event.UserMessage {
			logged = string(e.Data)
		}
	}
	if !strings.Contains(agentSaw, "name it better") || strings.Contains(logged, "name it better") {
		t.Fatalf("agent saw %s; log has %s", agentSaw, logged)
	}
	if stored, _ := m.Store.Load(run.ID); len(stored.Nits) != 0 {
		t.Fatalf("nits left: %v", stored.Nits)
	}
}

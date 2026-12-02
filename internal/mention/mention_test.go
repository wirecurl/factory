package mention

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

const (
	runA = "0a1b2c3d-1111-2222-3333-444455556666"
	runB = "9f8e7d6c-aaaa-bbbb-cccc-ddddeeeeffff"
)

func TestFind(t *testing.T) {
	text := "Like [the flaky test](/runs/" + runB + ") and https://factory.example/runs/" + runA + ", see #482, kestrel/billing#7 and " +
		"https://github.com/kestrel/api/pull/31. Again #482.\n\n`#333` and\n```css\ncolor: #444;\n```\nnot me#5."
	got := Find(text, "kestrel/storefront", runA)
	want := []Ref{
		{Kind: "run", Run: runB},
		{Kind: "issue", Repo: "kestrel/storefront", Number: 482},
		{Kind: "issue", Repo: "kestrel/billing", Number: 7},
		{Kind: "issue", Repo: "kestrel/api", Number: 31},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Find:\n got %+v\nwant %+v", got, want)
	}
	if got := Find("see #12", "", ""); got != nil {
		t.Fatalf("#12 without a repository names nothing, got %+v", got)
	}
}

func TestKeys(t *testing.T) {
	for _, r := range []Ref{{Kind: "run", Run: runA}, {Kind: "issue", Repo: "kestrel/storefront", Number: 482}} {
		back, ok := ParseKey(r.Key())
		if !ok || back != r {
			t.Fatalf("ParseKey(%q) = %+v, %v", r.Key(), back, ok)
		}
	}
	for _, bad := range []string{"run:x", "issue:kestrel#1", "issue:a/b#0", "pr:a/b#1"} {
		if _, ok := ParseKey(bad); ok {
			t.Fatalf("ParseKey(%q) took it", bad)
		}
	}
}

type fakeSource struct {
	dir  string
	runs []RunInfo
}

func (f *fakeSource) Runs() []RunInfo             { return f.runs }
func (f *fakeSource) EventsPath(id string) string { return filepath.Join(f.dir, id+".jsonl") }

func (f *fakeSource) say(t *testing.T, run string, at time.Time, text string, advisor bool) {
	t.Helper()
	b, _ := json.Marshal(map[string]any{"type": "user.message", "time": at, "run": run, "data": map[string]any{"text": text, "advisor": advisor}})
	out, err := os.OpenFile(f.EventsPath(run), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	out.Write(append(b, '\n'))
}

func TestIndexFollowsTheLogs(t *testing.T) {
	src := &fakeSource{dir: t.TempDir(), runs: []RunInfo{{ID: runA, Repo: "kestrel/storefront"}, {ID: runB, Repo: "kestrel/billing"}}}
	x := NewIndex(src)
	t0 := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	src.say(t, runA, t0, "Fix #482 like /runs/"+runB, false)
	src.say(t, runA, t0.Add(time.Minute), "and #482 again", false)
	src.say(t, runB, t0.Add(2*time.Minute), "kestrel/storefront#482 too", false)
	src.say(t, runB, t0.Add(3*time.Minute), "#9 is the advisor's", true)

	issue := Ref{Kind: "issue", Repo: "kestrel/storefront", Number: 482}
	if got := x.Of(runA); len(got) != 2 || got[0].Ref != issue || got[1].Ref.Run != runB || !got[0].Time.Equal(t0) {
		t.Fatalf("Of(A) = %+v", got)
	}
	to := x.To(issue.Key())
	if len(to) != 2 || to[0].From != runA || to[1].From != runB {
		t.Fatalf("To(#482) = %+v", to)
	}
	if got := x.Of(runB); len(got) != 1 {
		t.Fatalf("the advisor's message counted: %+v", got)
	}

	// What is written later is read from where the index stopped.
	src.say(t, runB, t0.Add(4*time.Minute), "see /runs/"+runA, false)
	if got := x.To(Ref{Kind: "run", Run: runA}.Key()); len(got) != 1 || got[0].From != runB {
		t.Fatalf("To(A) after a new message = %+v", got)
	}

	// A deleted run names nothing.
	src.runs = src.runs[1:]
	if got := x.To(issue.Key()); len(got) != 1 || got[0].From != runB {
		t.Fatalf("To(#482) after A went = %+v", got)
	}
}

func TestIndexWaitsForAWholeLine(t *testing.T) {
	src := &fakeSource{dir: t.TempDir(), runs: []RunInfo{{ID: runA, Repo: "kestrel/storefront"}}}
	x := NewIndex(src)
	half := `{"type":"user.message","time":"2026-12-01T10:00:00Z","data":{"text":"see #1`
	os.WriteFile(src.EventsPath(runA), []byte(half), 0o600)
	if got := x.Of(runA); len(got) != 0 {
		t.Fatalf("a half line was read: %+v", got)
	}
	f, _ := os.OpenFile(src.EventsPath(runA), os.O_APPEND|os.O_WRONLY, 0o600)
	f.WriteString("2 and #3\"}}\n")
	f.Close()
	if got := x.Of(runA); len(got) != 2 || got[0].Ref.Number != 12 || got[1].Ref.Number != 3 {
		t.Fatalf("the whole line = %+v", got)
	}
}

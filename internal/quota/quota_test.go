package quota

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"factory/internal/vault"
)

const cred = "c-0123456789ab"

// clock is a fake clock tests move by hand.
type clock struct{ t time.Time }

func (c *clock) now() time.Time                { return c.t }
func (c *clock) add(d time.Duration) time.Time { c.t = c.t.Add(d); return c.t }

func open(t *testing.T) (*Store, *clock) {
	t.Helper()
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	c := &clock{t: time.Date(2026, 11, 30, 14, 0, 0, 0, time.UTC)}
	s.Now = c.now
	return s, c
}

func five(used float64) *vault.Window { return &vault.Window{Used: used, Resets: 1_800_000_000} }

func all(t *testing.T, s *Store) []Sample {
	t.Helper()
	got, err := s.Samples(cred, time.Time{}, time.Date(2100, 1, 1, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestPassiveSamplesAreThinnedOut(t *testing.T) {
	s, c := open(t)
	steps := []struct {
		after  time.Duration
		sample Sample
		kept   bool
		why    string
	}{
		{0, Sample{Source: FromRequest, Five: five(40)}, true, "the first one"},
		{time.Second, Sample{Source: FromRequest, Five: five(40.2)}, false, "moved by less than half a point"},
		{time.Second, Sample{Source: FromRequest, Five: five(40.5)}, true, "moved by half a point from the last written"},
		{time.Second, Sample{Source: FromRequest, Five: five(40.5), Week: &vault.Window{Used: 10}}, true, "a window it did not have"},
		{time.Second, Sample{Source: FromRequest, Five: five(40.6)}, false, "the week left out is no change"},
		{time.Second, Sample{Source: FromRequest, Five: five(40.6), Status: "allowed_warning"}, true, "the status changed"},
		{time.Second, Sample{Source: FromRequest, Five: &vault.Window{Used: 100, Resets: 1_800_000_000, Full: true}}, true, "the window is full"},
		{time.Second, Sample{Source: FromRequest, Five: &vault.Window{Used: 100, Resets: 1_800_018_000, Full: true}}, true, "a new reset"},
		{4 * time.Minute, Sample{Source: FromRequest, Five: &vault.Window{Used: 100, Resets: 1_800_018_000, Full: true}}, false, "the same within five minutes"},
		{time.Minute, Sample{Source: FromRequest, Five: &vault.Window{Used: 100, Resets: 1_800_018_000, Full: true}}, true, "five minutes after the last written"},
		{time.Second, Sample{Source: FromAgent, Status: "rejected"}, true, "another source is counted on its own"},
		{time.Second, Sample{Source: FromAgent, Status: "rejected"}, false, "the agent said the same again"},
		{time.Second, Sample{Source: FromCheck, Five: five(1)}, true, "a check is always kept"},
		{time.Second, Sample{Source: FromCheck, Five: five(1)}, true, "a check is always kept, also the same again"},
		{time.Second, Sample{Source: FromRequest}, false, "a sample that says nothing"},
	}
	n := 0
	for i, st := range steps {
		st.sample.At = c.add(st.after)
		kept, err := s.Add(cred, st.sample)
		if err != nil {
			t.Fatal(err)
		}
		if kept != st.kept {
			t.Errorf("step %d (%s): kept = %v", i, st.why, kept)
		}
		if kept {
			n++
		}
	}
	if got := all(t, s); len(got) != n {
		t.Fatalf("%d samples written, want %d", len(got), n)
	}
}

func TestAnOlderSampleIsDropped(t *testing.T) {
	s, c := open(t)
	at := c.now()
	if kept, _ := s.Add(cred, Sample{At: at, Source: FromTurn, Five: five(100)}); !kept {
		t.Fatal("first not kept")
	}
	// The same event mirrored again, or one from before.
	for _, when := range []time.Time{at, at.Add(-time.Minute)} {
		if kept, _ := s.Add(cred, Sample{At: when, Source: FromTurn, Five: five(100)}); kept {
			t.Errorf("a sample from %s was kept again", when)
		}
	}
}

func TestTheSeriesIsWrittenPerMonthAndReadBack(t *testing.T) {
	s, c := open(t)
	c.t = time.Date(2026, 10, 31, 23, 58, 0, 0, time.UTC)
	for i := range 4 {
		x := Sample{At: c.add(time.Minute), Source: FromReport, Device: "laptop", Five: five(float64(10 * i)),
			Other: map[string]any{"overage-status": "rejected"}}
		if _, err := s.Add(cred, x); err != nil {
			t.Fatal(err)
		}
	}
	files, _ := filepath.Glob(filepath.Join(s.credDir(cred), "*.jsonl"))
	if len(files) != 2 || !strings.HasSuffix(files[0], "2026-10.jsonl") || !strings.HasSuffix(files[1], "2026-11.jsonl") {
		t.Fatalf("files = %v", files)
	}
	got := all(t, s)
	if len(got) != 4 || got[0].Five.Used != 0 || got[3].Five.Used != 30 || got[2].Device != "laptop" ||
		got[1].Other["overage-status"] != "rejected" {
		t.Fatalf("samples = %+v", got)
	}
	// A range picks the samples in it.
	part, _ := s.Samples(cred, time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 11, 1, 0, 1, 0, 0, time.UTC))
	if len(part) != 2 || part[0].Five.Used != 10 || part[1].Five.Used != 20 {
		t.Fatalf("November's = %+v", part)
	}

	// A store opened again knows the newest sample of each source and
	// thins out from there.
	again, _ := Open(s.dir)
	again.Now = c.now
	if kept, _ := again.Add(cred, Sample{At: c.add(time.Second), Source: FromReport, Five: five(30)}); !kept {
		t.Fatal("a report is always kept")
	}
	if l := again.Latest(cred); len(l) != 1 || l[0].Source != FromReport || l[0].Five.Used != 30 {
		t.Fatalf("latest = %+v", l)
	}
	// Reports come from computers whose clocks differ: one a little older
	// than the newest is kept, but the newest stays the latest.
	if kept, _ := again.Add(cred, Sample{At: c.t.Add(-time.Second), Source: FromReport, Five: five(1)}); !kept {
		t.Fatal("a report from a computer a second behind was dropped")
	}
	if l := again.Latest(cred); len(l) != 1 || l[0].Five.Used != 30 {
		t.Fatalf("latest after an older report = %+v", l)
	}

	// A line cut off by a crash is skipped.
	f, _ := os.OpenFile(files[1], os.O_APPEND|os.O_WRONLY, 0)
	f.WriteString(`{"at":"2026-11-0`)
	f.Close()
	if got := all(t, again); len(got) != 6 {
		t.Fatalf("after a cut-off line: %d samples", len(got))
	}
}

func TestOldMonthsGo(t *testing.T) {
	s, c := open(t)
	c.t = time.Date(2026, 3, 15, 12, 0, 0, 0, time.UTC)
	s.Add(cred, Sample{Source: FromCheck, Five: five(1)})
	c.t = time.Date(2026, 7, 10, 12, 0, 0, 0, time.UTC) // March ended 101 days ago
	s.Add(cred, Sample{Source: FromCheck, Five: five(2)})
	if got := all(t, s); len(got) != 2 {
		t.Fatalf("after 101 days: %d samples", len(got))
	}
	c.t = time.Date(2026, 8, 1, 12, 0, 0, 0, time.UTC) // 123 days
	s.Add(cred, Sample{Source: FromCheck, Five: five(3)})
	got := all(t, s)
	if len(got) != 2 || got[0].Five.Used != 2 {
		t.Fatalf("after 123 days: %+v", got)
	}
	if _, err := os.Stat(filepath.Join(s.credDir(cred), "2026-03.jsonl")); !os.IsNotExist(err) {
		t.Fatalf("March is still there: %v", err)
	}

	if err := s.Forget(cred); err != nil {
		t.Fatal(err)
	}
	if got := all(t, s); len(got) != 0 || len(s.Latest(cred)) != 0 {
		t.Fatalf("after forgetting: %+v", got)
	}
}

func TestHeadersMakeASampleAndTheirNamesAreLoggedOnceADay(t *testing.T) {
	s, c := open(t)
	var logged []string
	s.Logf = func(format string, args ...any) { logged = append(logged, fmt.Sprintf(format, args...)) }
	h := map[string]string{
		vault.Unified + "5h-utilization": "0.42", vault.Unified + "5h-reset": "1800000000",
		vault.Unified + "7d-utilization": "0.1", vault.Unified + "status": "allowed",
		vault.Unified + "7d_opus-utilization": "0.3", vault.Unified + "overage-status": "rejected",
	}
	s.Headers(cred, "20261130-140000-abcdef", FromRequest, h)
	c.add(time.Hour)
	s.Headers(cred, "20261130-140000-abcdef", FromRequest, h)
	if len(logged) != 1 || !strings.Contains(logged[0], vault.Unified+"7d_opus-utilization") || !strings.Contains(logged[0], cred) {
		t.Fatalf("logged = %q", logged)
	}
	c.add(24 * time.Hour)
	s.Headers(cred, "", FromCheck, h)
	if len(logged) != 2 {
		t.Fatalf("the next day: %q", logged)
	}

	got := all(t, s)
	if len(got) != 3 {
		t.Fatalf("samples = %+v", got)
	}
	x := got[0]
	if x.Source != FromRequest || x.Run != "20261130-140000-abcdef" || x.Five.Used != 42 || x.Five.Resets != 1_800_000_000 ||
		x.Week.Used != 10 || x.Status != "allowed" || x.Other["7d_opus-utilization"] != "0.3" || x.Other["overage-status"] != "rejected" {
		t.Fatalf("sample = %+v", x)
	}
	if _, ok := x.Other["5h-utilization"]; ok {
		t.Fatal("a header read into a window is kept twice")
	}

	// An API key's headers say nothing about windows.
	s.Headers("c-ffffffffffff", "", FromRequest, map[string]string{"anthropic-ratelimit-requests-limit": "50"})
	if l := s.Latest("c-ffffffffffff"); len(l) != 0 {
		t.Fatalf("an API key got samples: %+v", l)
	}
}

func TestOnlyCredentialIDsMakePaths(t *testing.T) {
	s, _ := open(t)
	for _, id := range []string{"", "../x", "c-../../etc", "c-ABC"} {
		if _, err := s.Add(id, Sample{Source: FromCheck, Five: five(1)}); err == nil {
			t.Errorf("%q was taken", id)
		}
	}
}

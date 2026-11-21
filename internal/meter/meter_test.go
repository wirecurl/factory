package meter

import (
	"io"
	"math"
	"strings"
	"testing"
	"time"
)

func near(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

func TestPrices(t *testing.T) {
	for _, c := range []struct {
		name string
		a    Answer
		usd  float64
	}{
		{"input and output", Answer{Model: "claude-opus-5-5", Tokens: Tokens{Input: 1_000_000, Output: 1_000_000}}, 24},
		{"cache reads and writes", Answer{Model: "claude-opus-5-5", Tokens: Tokens{CacheRead: 1_000_000, CacheWrite: 1_000_000, CacheHour: 1_000_000}}, 0.20 + 5 + 8},
		{"a dated id finds its model", Answer{Model: "claude-haiku-4-5-20251001", Tokens: Tokens{Input: 1_000_000}}, 1},
		{"the longest start wins", Answer{Model: "claude-opus-4-8", Tokens: Tokens{Input: 1_000_000}}, 5},
		{"an older Opus 4", Answer{Model: "claude-opus-4-20250514", Tokens: Tokens{Input: 1_000_000}}, 15},
		{"fast mode doubles", Answer{Model: "claude-opus-5-5", Fast: true, Tokens: Tokens{Input: 1_000_000, Output: 1_000_000}}, 48},
		{"fast mode where there is none", Answer{Model: "claude-sonnet-5-5", Fast: true, Tokens: Tokens{Input: 1_000_000}}, 2},
		{"inference kept in the US", Answer{Model: "claude-sonnet-5-5", Geo: "us", Tokens: Tokens{Input: 1_000_000}}, 2.2},
		{"Haiku 5.5 up to 100K", Answer{Model: "claude-haiku-5-5", Tokens: Tokens{Input: 100_000}}, 0.01},
		{"Haiku 5.5 above 100K, cache reads count", Answer{Model: "claude-haiku-5-5", Tokens: Tokens{Input: 50_000, CacheRead: 60_000}}, (50_000*0.50 + 60_000*0.05) / 1e6},
	} {
		usd, ok := Cost(c.a)
		if !ok || !near(usd, c.usd) {
			t.Errorf("%s: %v %v, want %v", c.name, usd, ok, c.usd)
		}
	}
	if _, ok := Cost(Answer{Model: "gpt-9"}); ok {
		t.Error("a model without a price was priced")
	}
}

func read(t *testing.T, contentType, text string, chunk int) (Answer, bool) {
	t.Helper()
	var got *Answer
	b := Body(io.NopCloser(strings.NewReader(text)), contentType, func(a Answer) { got = &a })
	buf := make([]byte, chunk)
	var out strings.Builder
	for {
		n, err := b.Read(buf)
		out.Write(buf[:n])
		if err != nil {
			break
		}
	}
	b.Close()
	if out.String() != text {
		t.Fatal("the body changed on its way through")
	}
	if got == nil {
		return Answer{}, false
	}
	return *got, true
}

const stream = "event: message_start\n" +
	`data: {"type":"message_start","message":{"id":"m","model":"claude-opus-5-5","content":[],"usage":{"input_tokens":12,"cache_creation_input_tokens":300,"cache_read_input_tokens":5000,"output_tokens":1,"cache_creation":{"ephemeral_5m_input_tokens":100,"ephemeral_1h_input_tokens":200}}}}` + "\n\n" +
	"event: content_block_delta\n" +
	`data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"message_delta is a word here"}}` + "\r\n\r\n" +
	"event: message_delta\n" +
	`data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":420}}` + "\n\n" +
	"event: message_stop\n" + `data: {"type":"message_stop"}` + "\n\n"

func TestStreamedAnswers(t *testing.T) {
	want := Answer{Model: "claude-opus-5-5", Tokens: Tokens{Input: 12, CacheWrite: 100, CacheHour: 200, CacheRead: 5000, Output: 420}}
	// Lines split across reads in every way still add up.
	for _, chunk := range []int{1, 7, 64, 4096} {
		a, ok := read(t, "text/event-stream; charset=utf-8", stream, chunk)
		if !ok || a != want {
			t.Fatalf("chunks of %d: %+v %v", chunk, a, ok)
		}
	}

	// The last figures win, and a write without its split is a 5-minute one.
	s := `data: {"type":"message_start","message":{"model":"claude-sonnet-5-5","usage":{"input_tokens":1,"cache_creation_input_tokens":40,"output_tokens":1}}}` + "\n" +
		`data: {"type":"message_delta","usage":{"input_tokens":9,"output_tokens":3,"speed":"fast"}}` + "\n"
	a, _ := read(t, "text/event-stream", s, 4096)
	if a.Tokens != (Tokens{Input: 9, CacheWrite: 40, Output: 3}) || !a.Fast {
		t.Fatalf("merged = %+v", a)
	}

	// A huge line is passed over without being kept.
	huge := "data: " + strings.Repeat("x", 3*maxLine) + "\n"
	if a, ok := read(t, "text/event-stream", huge+stream, 4096); !ok || a != want {
		t.Fatalf("after a huge line: %+v %v", a, ok)
	}
	if _, ok := read(t, "text/event-stream", "data: {\"type\":\"ping\"}\n\n", 4096); ok {
		t.Fatal("use from a stream without any")
	}
}

func TestPlainAnswers(t *testing.T) {
	a, ok := read(t, "application/json", `{"model":"claude-haiku-5-5","usage":{"input_tokens":30,"output_tokens":5,"inference_geo":"us"}}`, 3)
	if !ok || a != (Answer{Model: "claude-haiku-5-5", Tokens: Tokens{Input: 30, Output: 5}, Geo: "us"}) {
		t.Fatalf("plain = %+v %v", a, ok)
	}
	if _, ok := read(t, "application/json", `{"usage":`+strings.Repeat(" ", maxBody)+`{"input_tokens":1}}`, 1<<16); ok {
		t.Fatal("an answer too large to keep was read")
	}
}

func TestLedger(t *testing.T) {
	dir := t.TempDir()
	l, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 11, 21, 12, 30, 0, 0, time.UTC)
	l.now = func() time.Time { return now }
	opus := Answer{Model: "claude-opus-5-5", Tokens: Tokens{Input: 1000, Output: 1000}} // $0.024
	l.Record("run1", "cred", opus)
	l.Record("run1", "cred", Answer{Model: "mystery", Tokens: Tokens{Input: 7}})
	now = now.Add(2 * time.Hour)
	l.Record("run2", "cred", opus)
	now = now.Add(9 * 24 * time.Hour)
	l.Record("run2", "cred", opus)

	r, ok := l.Run("run1")
	if !ok || r.Requests != 2 || r.Unpriced != 1 || !near(r.Cost, 0.024) || r.Tokens.Input != 1007 || r.Models["mystery"].Requests != 1 {
		t.Fatalf("run1 = %+v", r)
	}
	if _, ok := l.Run("nothing"); ok {
		t.Fatal("use for a run that made no request")
	}
	// Hours older than a week and a day are gone; the window is counted in
	// whole hours.
	if u := l.Since("cred", now.Add(-30*time.Minute)); u.Requests != 1 || !near(u.Cost, 0.024) {
		t.Fatalf("last hour = %+v", u)
	}
	if u := l.Since("cred", now.Add(-30*24*time.Hour)); u.Requests != 1 {
		t.Fatalf("old hours were kept: %+v", u)
	}

	if err := l.Flush(); err != nil {
		t.Fatal(err)
	}
	again, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if r, _ := again.Run("run2"); r.Requests != 2 || r.Models["claude-opus-5-5"].Requests != 2 {
		t.Fatalf("after reopening: %+v", r)
	}
	again.Forget("cred")
	if u := again.Since("cred", time.Time{}); u.Requests != 0 {
		t.Fatalf("a forgotten credential: %+v", u)
	}
}

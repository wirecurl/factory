package server

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"factory/internal/quota"
)

// statusLine is the shipped status line script, run as Claude Code runs it.
type statusLine struct {
	t      *testing.T
	home   string
	script string
}

func newStatusLine(t *testing.T, url, token string) *statusLine {
	t.Helper()
	for _, tool := range []string{"sh", "jq", "curl"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("the status line script needs %s", tool)
		}
	}
	script, _ := filepath.Abs("../../scripts/factory-statusline.sh")
	sl := &statusLine{t: t, home: t.TempDir(), script: script}
	conf := filepath.Join(sl.home, ".config", "factory", "report")
	os.MkdirAll(filepath.Dir(conf), 0o700)
	os.WriteFile(conf, []byte("url="+url+"\ntoken="+token+"\ndevice=test-box\n"), 0o600)
	return sl
}

// run gives the script Claude Code's status line input, with a status line
// of the person's own after it, and returns what it printed, its exit
// status and how long it took.
func (sl *statusLine) run(input string, own ...string) (string, int, time.Duration) {
	sl.t.Helper()
	cmd := exec.Command(sl.script, own...)
	cmd.Env = []string{"HOME=" + sl.home, "PATH=" + os.Getenv("PATH")}
	cmd.Stdin = bytes.NewBufferString(input)
	var out bytes.Buffer
	cmd.Stdout = &out
	start := time.Now()
	err := cmd.Run()
	took := time.Since(start)
	code := 0
	if ee, ok := err.(*exec.ExitError); ok {
		code = ee.ExitCode()
	} else if err != nil {
		sl.t.Fatal(err)
	}
	return out.String(), code, took
}

// backdate makes the last report look a minute older.
func (sl *statusLine) backdate() {
	state := filepath.Join(sl.home, ".local", "state", "factory", "statusline-report")
	b, err := os.ReadFile(state)
	if err != nil {
		sl.t.Fatal(err)
	}
	i := bytes.IndexByte(b, '\n')
	at, _ := strconv.ParseInt(string(b[:i]), 10, 64)
	os.WriteFile(state, append([]byte(strconv.FormatInt(at-61, 10)), b[i:]...), 0o600)
}

func statusInput(five float64) string {
	return fmt.Sprintf(`{"model":{"display_name":"Opus"},"rate_limits":{"five_hour":{"used_percentage":%g,"resets_at":1800000000},`+
		`"seven_day":{"used_percentage":12,"resets_at":1800300000}}}`, five)
}

func TestTheStatusLineScriptReportsChangesOnly(t *testing.T) {
	s, sub, _ := quotaServer(t)
	ts := httptest.NewServer(s.Handler())
	t.Cleanup(ts.Close)
	_, secret, err := s.Quota.NewToken(sub.ID, "", "laptop")
	if err != nil {
		t.Fatal(err)
	}
	sl := newStatusLine(t, ts.URL, secret)
	// The server's clock moves on with the script's.
	var offset atomic.Int64
	s.Quota.Now = func() time.Time { return time.Now().Add(time.Duration(offset.Load())) }
	later := func() { sl.backdate(); offset.Add(int64(61 * time.Second)) }
	reports := func() int {
		got, _ := s.Quota.Samples(sub.ID, time.Now().Add(-time.Hour), time.Now().Add(time.Hour+time.Duration(offset.Load())))
		return len(got)
	}
	waitReports := func(n int) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for reports() != n && time.Now().Before(deadline) {
			time.Sleep(20 * time.Millisecond)
		}
		// And a little longer, to see that no more come.
		time.Sleep(200 * time.Millisecond)
		if got := reports(); got != n {
			t.Fatalf("%d reports, want %d", got, n)
		}
	}

	// The person's own status line is shown unchanged, with its exit status.
	out, code, _ := sl.run(statusInput(42), "sh", "-c", `cat >/dev/null; echo "my line"; exit 3`)
	if out != "my line\n" || code != 3 {
		t.Fatalf("own status line = %q, %d", out, code)
	}
	waitReports(1)
	x := s.Quota.Latest(sub.ID)[0]
	if x.Source != quota.FromReport || x.Device != "test-box" || x.Five.Used != 42 || x.Five.Resets != 1800000000 || x.Week.Used != 12 {
		t.Fatalf("report = %+v", x)
	}

	// The same figures again: nothing is sent. Others within the minute:
	// nothing either, until the minute is over.
	sl.run(statusInput(42))
	sl.run(statusInput(43))
	waitReports(1)
	later()
	if out, code, _ := sl.run(statusInput(43)); out != "" || code != 0 {
		t.Fatalf("without a status line of one's own: %q, %d", out, code)
	}
	waitReports(2)

	// Without windows, as with an API key, nothing is sent.
	later()
	sl.run(`{"model":{"display_name":"Opus"}}`)
	waitReports(2)
}

func TestTheStatusLineScriptNeverWaitsForTheServer(t *testing.T) {
	release := make(chan struct{})
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { <-release }))
	t.Cleanup(func() { close(release); slow.Close() })
	sl := newStatusLine(t, slow.URL, "fxr_whatever")
	out, _, took := sl.run(statusInput(42), "echo", "fast")
	if out != "fast\n" || took > 2*time.Second {
		t.Fatalf("status line = %q after %s", out, took)
	}
}

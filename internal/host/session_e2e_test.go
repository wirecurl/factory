package host_test

import (
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"

	"factory/internal/event"
	"factory/internal/host"
)

func TestACallerStartsANewSessionWithItsMessage(t *testing.T) {
	f := newFactory(t)
	var run host.Run
	json.Unmarshal(f.call(t, "POST", "/api/runs", `{"prompt":"hello","owner":"ada"}`, http.StatusAccepted), &run)
	f.said(t, run.ID, 1)

	f.call(t, "POST", "/api/runs/"+run.ID+"/turns", `{"prompt":"x","session":"old"}`, http.StatusBadRequest)
	f.call(t, "POST", "/api/runs", `{"prompt":"x","owner":"ada","session":"new"}`, http.StatusBadRequest)

	// Not while the agent works.
	f.call(t, "POST", "/api/runs/"+run.ID+"/turns", `{"prompt":"hang"}`, http.StatusAccepted)
	b := f.call(t, "POST", "/api/runs/"+run.ID+"/turns", `{"prompt":"start over","session":"new"}`, http.StatusConflict)
	if !strings.Contains(string(b), "working") {
		t.Fatalf("refusal = %s", b)
	}
	f.call(t, "POST", "/api/runs/"+run.ID+"/cancel", "", http.StatusAccepted)
	f.said(t, run.ID, 2)

	// Through Factory's MCP server as through the API.
	call := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"send_message","arguments":{"run":"` + run.ID + `","text":"the hourly check","session":"new"}}}`
	if b := f.call(t, "POST", "/mcp", call, http.StatusOK); !strings.Contains(string(b), "Sent.") {
		t.Fatalf("send_message = %s", b)
	}
	if said := f.said(t, run.ID, 3); said != "echo: the hourly check" {
		t.Fatalf("the agent got %q", said)
	}
	log, _ := os.ReadFile(f.central.EventsPath(run.ID))
	if !strings.Contains(string(log), `"type":"`+event.SessionNew+`","data":{"role":"worker","session":"session-1"}`) {
		t.Fatalf("no session.new in the log:\n%s", log)
	}
	waitFor(t, "the new session in the record", func() bool {
		r, err := f.central.Load(run.ID)
		return err == nil && r.SessionID == "fresh-1"
	})
}

package runner

import (
	"encoding/json"
	"testing"

	"factory/internal/event"
)

func update(t *testing.T, body string) []event.Event {
	t.Helper()
	return translate(json.RawMessage(`{"sessionId":"s","update":` + body + `}`))
}

func TestTranslateText(t *testing.T) {
	for kind, want := range map[string]string{"agent_message_chunk": event.MessageDelta, "agent_thought_chunk": event.ThoughtDelta} {
		evs := update(t, `{"sessionUpdate":"`+kind+`","content":{"type":"text","text":"hi"}}`)
		if len(evs) != 1 || evs[0].Type != want || string(evs[0].Data) != `{"text":"hi"}` {
			t.Errorf("%s -> %+v", kind, evs)
		}
	}
	if evs := update(t, `{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":""}}`); len(evs) != 0 {
		t.Errorf("an empty chunk produced %+v", evs)
	}
}

func TestTranslateToolCallWithDiffAndOutput(t *testing.T) {
	evs := update(t, `{"sessionUpdate":"tool_call_update","toolCallId":"t1","status":"completed","content":[
		{"type":"diff","path":"/work/a.txt","oldText":null,"newText":"x\n"},
		{"type":"content","content":{"type":"text","text":"done"}}]}`)
	if len(evs) != 1 || evs[0].Type != event.ToolUpdated {
		t.Fatalf("got %+v", evs)
	}
	var tool event.Tool
	if err := json.Unmarshal(evs[0].Data, &tool); err != nil {
		t.Fatal(err)
	}
	if tool.ID != "t1" || tool.Status != "completed" || len(tool.Diffs) != 1 || len(tool.Output) != 1 {
		t.Fatalf("tool = %+v", tool)
	}
	if d := tool.Diffs[0]; d.Path != "/work/a.txt" || d.OldText != nil || d.NewText != "x\n" {
		t.Fatalf("diff = %+v", d)
	}

	started := update(t, `{"sessionUpdate":"tool_call","toolCallId":"t2","title":"Terminal","kind":"execute","status":"pending"}`)
	if len(started) != 1 || started[0].Type != event.ToolStarted {
		t.Fatalf("tool_call -> %+v", started)
	}
}

func TestTranslateUsageAndLimits(t *testing.T) {
	usage := update(t, `{"sessionUpdate":"usage_update","used":10,"size":100}`)
	if len(usage) != 1 || usage[0].Type != event.Usage || string(usage[0].Data) != `{"size":100,"used":10}` {
		t.Fatalf("usage -> %+v %s", usage, usage[0].Data)
	}
	limits := update(t, `{"sessionUpdate":"usage_update","used":10,"size":100,"_meta":{"_claude/rateLimit":{"status":"allowed"}}}`)
	if len(limits) != 1 || limits[0].Type != event.Limits || string(limits[0].Data) != `{"status":"allowed"}` {
		t.Fatalf("limits -> %+v", limits)
	}
}

func TestTranslateOtherUpdates(t *testing.T) {
	if evs := update(t, `{"sessionUpdate":"session_info_update","title":"Fix login"}`); len(evs) != 1 || evs[0].Type != event.SessionInfo {
		t.Errorf("session info -> %+v", evs)
	}
	if evs := update(t, `{"sessionUpdate":"available_commands_update","availableCommands":[{"name":"review","description":"Review","input":null}]}`); len(evs) != 1 || evs[0].Type != event.Commands || string(evs[0].Data) != `{"commands":[{"name":"review","description":"Review"}]}` {
		t.Errorf("command list -> %+v", evs)
	}
	plan := update(t, `{"sessionUpdate":"plan","entries":[{"content":"Write tests","priority":"high","status":"in_progress"}]}`)
	if len(plan) != 1 || plan[0].Type != event.Plan || string(plan[0].Data) != `{"entries":[{"content":"Write tests","priority":"high","status":"in_progress"}]}` {
		t.Errorf("plan -> %+v", plan)
	}
	for _, kind := range []string{"config_option_update", "current_mode_update", "user_message_chunk"} {
		if evs := update(t, `{"sessionUpdate":"`+kind+`"}`); len(evs) != 0 {
			t.Errorf("%s should be handled elsewhere or dropped, got %+v", kind, evs)
		}
	}
	// Updates this version does not know are passed on, not lost.
	if evs := update(t, `{"sessionUpdate":"something_new","x":1}`); len(evs) != 1 || evs[0].Type != event.Unknown {
		t.Errorf("unknown update -> %+v", evs)
	}
	if evs := translate(json.RawMessage(`not json`)); len(evs) != 0 {
		t.Errorf("garbage produced %+v", evs)
	}
}

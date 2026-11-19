package runner

import (
	"encoding/json"

	"factory/internal/event"
)

// translate turns one ACP session/update notification into Factory events.
func translate(params json.RawMessage) []event.Event {
	var n struct {
		Update json.RawMessage `json:"update"`
	}
	if json.Unmarshal(params, &n) != nil {
		return nil
	}
	var head struct {
		Kind    string          `json:"sessionUpdate"`
		Content json.RawMessage `json:"content"`
	}
	if json.Unmarshal(n.Update, &head) != nil {
		return nil
	}

	switch head.Kind {
	case "agent_message_chunk", "agent_thought_chunk":
		var c struct {
			Text string `json:"text"`
		}
		_ = json.Unmarshal(head.Content, &c)
		if c.Text == "" {
			return nil
		}
		typ := event.MessageDelta
		if head.Kind == "agent_thought_chunk" {
			typ = event.ThoughtDelta
		}
		return []event.Event{event.New(typ, event.Text{Text: c.Text})}

	case "tool_call", "tool_call_update":
		var u struct {
			ID       string          `json:"toolCallId"`
			Title    string          `json:"title"`
			Kind     string          `json:"kind"`
			Status   string          `json:"status"`
			RawInput json.RawMessage `json:"rawInput"`
			Content  []struct {
				Type    string  `json:"type"`
				Path    string  `json:"path"`
				OldText *string `json:"oldText"`
				NewText string  `json:"newText"`
				Content struct {
					Type string `json:"type"`
					Text string `json:"text"`
				} `json:"content"`
			} `json:"content"`
		}
		_ = json.Unmarshal(n.Update, &u)
		t := event.Tool{ID: u.ID, Title: u.Title, Kind: u.Kind, Status: u.Status, Input: u.RawInput}
		for _, c := range u.Content {
			switch {
			case c.Type == "diff":
				t.Diffs = append(t.Diffs, event.Diff{Path: c.Path, OldText: c.OldText, NewText: c.NewText})
			case c.Type == "content" && c.Content.Text != "":
				t.Output = append(t.Output, c.Content.Text)
			}
		}
		typ := event.ToolStarted
		if head.Kind == "tool_call_update" {
			typ = event.ToolUpdated
		}
		return []event.Event{event.New(typ, t)}

	case "plan":
		return []event.Event{event.New(event.Plan, n.Update)}

	case "session_info_update":
		var u struct {
			Title string `json:"title"`
		}
		_ = json.Unmarshal(n.Update, &u)
		return []event.Event{event.New(event.SessionInfo, map[string]string{"title": u.Title})}

	case "usage_update":
		var u struct {
			Used int64                      `json:"used"`
			Size int64                      `json:"size"`
			Cost json.RawMessage            `json:"cost"`
			Meta map[string]json.RawMessage `json:"_meta"`
		}
		_ = json.Unmarshal(n.Update, &u)
		// Subscription limits arrive as their own update; report them
		// separately so a caller can show them without parsing usage.
		if limits, ok := u.Meta["_claude/rateLimit"]; ok {
			return []event.Event{event.New(event.Limits, limits)}
		}
		usage := map[string]any{"used": u.Used, "size": u.Size}
		if len(u.Cost) > 0 {
			usage["cost"] = u.Cost
		}
		return []event.Event{event.New(event.Usage, usage)}

	case "available_commands_update", "user_message_chunk":
		return nil
	}
	return []event.Event{event.New(event.Unknown, n.Update)}
}

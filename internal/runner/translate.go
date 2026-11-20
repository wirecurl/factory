package runner

import (
	"encoding/json"
	"strings"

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
		typ := event.ToolStarted
		if head.Kind == "tool_call_update" {
			typ = event.ToolUpdated
		}
		return []event.Event{event.New(typ, toolFromACP(n.Update))}

	case "plan":
		var u struct {
			Entries []struct {
				Content  string `json:"content"`
				Priority string `json:"priority,omitempty"`
				Status   string `json:"status"`
			} `json:"entries"`
		}
		_ = json.Unmarshal(n.Update, &u)
		return []event.Event{event.New(event.Plan, u)}

	case "available_commands_update":
		var u struct {
			Commands []struct {
				Name        string `json:"name"`
				Description string `json:"description"`
				Input       *struct {
					Hint string `json:"hint"`
				} `json:"input"`
			} `json:"availableCommands"`
		}
		_ = json.Unmarshal(n.Update, &u)
		cmds := []event.AgentCommand{}
		for _, c := range u.Commands {
			ac := event.AgentCommand{Name: c.Name, Description: c.Description}
			if c.Input != nil {
				ac.Hint = c.Input.Hint
			}
			cmds = append(cmds, ac)
		}
		return []event.Event{event.New(event.Commands, map[string]any{"commands": cmds})}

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

	case "user_message_chunk", "current_mode_update", "config_option_update":
		return nil
	}
	return []event.Event{event.New(event.Unknown, n.Update)}
}

// toolFromACP reads an ACP tool call or tool call update.
func toolFromACP(raw json.RawMessage) event.Tool {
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
	_ = json.Unmarshal(raw, &u)
	t := event.Tool{ID: u.ID, Title: u.Title, Kind: u.Kind, Status: u.Status, Input: u.RawInput}
	if string(t.Input) == "{}" || string(t.Input) == "null" {
		t.Input = nil
	}
	for _, c := range u.Content {
		switch {
		case c.Type == "diff":
			t.Diffs = append(t.Diffs, event.Diff{Path: c.Path, OldText: c.OldText, NewText: c.NewText})
		case c.Type == "content" && c.Content.Text != "":
			t.Output = append(t.Output, c.Content.Text)
		}
	}
	return t
}

// parseConfigOptions reads the agent's session options. Choices that come
// in groups are flattened; options of a type Factory does not know keep
// their current value and no choices.
func parseConfigOptions(raw []json.RawMessage) []event.ConfigOption {
	opts := []event.ConfigOption{}
	for _, r := range raw {
		var o struct {
			ID          string          `json:"id"`
			Name        string          `json:"name"`
			Description string          `json:"description"`
			Category    string          `json:"category"`
			Type        string          `json:"type"`
			Current     json.RawMessage `json:"currentValue"`
			Options     []struct {
				Value       string `json:"value"`
				Name        string `json:"name"`
				Description string `json:"description"`
				Group       string `json:"group"`
				Options     []struct {
					Value       string `json:"value"`
					Name        string `json:"name"`
					Description string `json:"description"`
				} `json:"options"`
			} `json:"options"`
		}
		if json.Unmarshal(r, &o) != nil || o.ID == "" {
			continue
		}
		opt := event.ConfigOption{ID: o.ID, Name: o.Name, Description: o.Description, Category: o.Category, Type: o.Type}
		if json.Unmarshal(o.Current, &opt.Value) != nil {
			opt.Value = strings.Trim(string(o.Current), `"`)
		}
		for _, c := range o.Options {
			if c.Value != "" {
				opt.Choices = append(opt.Choices, event.ConfigChoice{Value: c.Value, Name: c.Name, Description: c.Description})
			}
			for _, g := range c.Options {
				opt.Choices = append(opt.Choices, event.ConfigChoice{Value: g.Value, Name: g.Name, Description: g.Description})
			}
		}
		opts = append(opts, opt)
	}
	return opts
}

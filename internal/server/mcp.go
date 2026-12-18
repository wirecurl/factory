package server

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"factory/internal/event"
	"factory/internal/host"
	"factory/internal/mention"
)

// Factory as an MCP server: other agents, such as Claude Code on someone's
// computer, start runs here, follow them, answer their questions and read
// their changes. It speaks MCP's Streamable HTTP transport at /mcp with
// plain JSON answers, and needs an API key.

const mcpVersion = "2025-06-18"

var mcpVersions = []string{"2025-11-25", "2025-06-18", "2025-03-26"}

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type mcpTool struct {
	Name        string         `json:"name"`
	Title       string         `json:"title"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
	Annotations map[string]any `json:"annotations,omitempty"`
}

func obj(props map[string]any, required ...string) map[string]any {
	s := map[string]any{"type": "object", "properties": props}
	if len(required) > 0 {
		s["required"] = required
	}
	return s
}

func str(desc string) map[string]any { return map[string]any{"type": "string", "description": desc} }

var readOnly = map[string]any{"readOnlyHint": true}

var mcpTools = []mcpTool{
	{Name: "start_run", Title: "Start a run",
		Description: "Start a coding agent on a task in a fresh sandbox. Returns the run's id at once; the agent works in the background. Use wait_for_run or get_run to follow it.",
		InputSchema: obj(map[string]any{
			"prompt":  str("The task, with everything the agent needs to know."),
			"profile": str("Agent profile id; the default worker profile when left out. list_profiles shows them."),
			"advisor": map[string]any{"type": "boolean", "description": "Let the default advisor review each turn. Left out: the server's setting."},
			"source":  obj(map[string]any{"name": str("System the task comes from, e.g. a ticket tracker"), "ref": str("Its item, e.g. OP-037"), "url": str("Link to the item")}),
			"repo":    str("GitHub repository to work in, as owner/name. The agent works on a branch of its own; open_pull_request makes a pull request from it."),
			"base":    str("Branch to start from; the repository's default branch when left out."),
			"project": str("Project id to start the run in; it starts from the project's repository, profile and machine unless the arguments name others. list_projects shows them."),
			"app":     map[string]any{"type": "boolean", "description": "Set up and start the repository's app whenever the run's sandbox starts, as its factory.yml says, so the agent can use it, e.g. for screenshots. Left out: the app starts only when asked for."},
			"idempotencyKey": str("A key of your own for this start, up to 200 characters, such as the ticket's id. " +
				"start_run again with the same key and arguments returns the run it started instead of starting another."),
		}, "prompt")},
	{Name: "list_runs", Title: "List runs", Annotations: readOnly,
		Description: "List your recent runs with their state: running, waiting (for a person), idle (done for now), failed.",
		InputSchema: obj(map[string]any{
			"limit": map[string]any{"type": "integer", "description": "How many, newest first (default 20)."},
			"all":   map[string]any{"type": "boolean", "description": "Every run on the server, not only yours. Admins only."},
		})},
	{Name: "get_run", Title: "Get a run", Annotations: readOnly,
		Description: "A run's state, the agent's last message, open requests waiting for an answer, and the advisor's last notes.",
		InputSchema: obj(map[string]any{"run": str("Run id")}, "run")},
	{Name: "wait_for_run", Title: "Wait for a run", Annotations: readOnly,
		Description: "Wait until the run stops working (done, waiting for an answer, or failed), at most timeout seconds, then return what get_run returns.",
		InputSchema: obj(map[string]any{"run": str("Run id"), "timeout": map[string]any{"type": "integer", "description": "Seconds, at most 300 (default 120)."}}, "run")},
	{Name: "send_message", Title: "Send a message",
		Description: "Send the run's agent a message: a follow-up task, a correction or more detail. It joins the work if the agent is busy. With session \"new\" the agent takes it in a new session, without the conversation so far; its files stay. That is refused while the agent or its advisor is working.",
		InputSchema: obj(map[string]any{
			"run": str("Run id"), "text": str("The message"),
			"session": map[string]any{"type": "string", "enum": []string{"new"}, "description": "\"new\" for a new session of the agent"},
		}, "run", "text")},
	{Name: "answer_request", Title: "Answer a request",
		Description: "Answer what the agent asked: a permission (give option, from get_run) or a question (give answers as an object of field to value, or decline).",
		InputSchema: obj(map[string]any{
			"run": str("Run id"), "request": str("Request id from get_run"),
			"option":  str("For a permission: the option id to choose"),
			"answers": map[string]any{"type": "object", "description": "For a question: field name to answer"},
			"decline": map[string]any{"type": "boolean", "description": "For a question: decline to answer"},
		}, "run", "request")},
	{Name: "cancel_run", Title: "Stop the agent",
		Description: "Stop what the run's agent is doing now. The run stays and can continue with the next message.",
		InputSchema: obj(map[string]any{"run": str("Run id")}, "run")},
	{Name: "get_changes", Title: "Get the changes", Annotations: readOnly,
		Description: "The files the run changed, with a unified diff (cut at about 40,000 characters).",
		InputSchema: obj(map[string]any{"run": str("Run id")}, "run")},
	{Name: "open_pull_request", Title: "Open a pull request",
		Description: "Push the run's branch and open a pull request from it on GitHub, or return the one that is open. Commit first: uncommitted changes are not part of it (ask the agent to commit). Title and body default to the run's title and the agent's last summary.",
		InputSchema: obj(map[string]any{
			"run": str("Run id"), "title": str("Title of the pull request"), "body": str("Its description, in Markdown"),
			"draft": map[string]any{"type": "boolean", "description": "Open it as a draft. Left out: the server's setting."},
		}, "run")},
	{Name: "get_links", Title: "Get what runs are linked with", Annotations: readOnly,
		Description: "For a run: the issue or ticket it came from, its pull request, the runs and issues its conversation names, the runs that name it, and other runs of the same issues. For an issue or pull request: the runs that came from it, opened it or name it.",
		InputSchema: obj(map[string]any{
			"run":   str("Run id"),
			"issue": str("An issue or pull request, as owner/name#12 or its GitHub address"),
		})},
	{Name: "list_projects", Title: "List projects", Annotations: readOnly,
		Description: "The projects you are in, with their repository and whether their runs are shared with everyone in them by default.",
		InputSchema: obj(map[string]any{})},
	{Name: "list_profiles", Title: "List agent profiles", Annotations: readOnly,
		Description: "The agent profiles start_run can use: builder, designer, reviewer and others, with what each is for.",
		InputSchema: obj(map[string]any{})},
}

// mcp serves the MCP endpoint.
func (s *Server) mcp(w http.ResponseWriter, r *http.Request) {
	if s.Auth != nil {
		u, cookie, ok := s.who(r)
		if !ok || (cookie && !sameOrigin(r)) {
			w.Header().Set("WWW-Authenticate", `Bearer realm="factory"`)
			fail(w, http.StatusUnauthorized, "send an API key: Authorization: Bearer fx_… (Settings, Your account)")
			return
		}
		r = r.WithContext(context.WithValue(r.Context(), userKey{}, u))
	}
	switch r.Method {
	case http.MethodPost:
	case http.MethodDelete:
		w.WriteHeader(http.StatusOK)
		return
	default:
		w.Header().Set("Allow", "POST, DELETE")
		fail(w, http.StatusMethodNotAllowed, "this server answers POST requests only")
		return
	}
	var req rpcRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil || req.JSONRPC != "2.0" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"jsonrpc": "2.0", "id": nil, "error": rpcError{-32700, "not a JSON-RPC 2.0 request"}})
		return
	}
	if req.ID == nil { // a notification
		w.WriteHeader(http.StatusAccepted)
		return
	}
	result, rerr := s.mcpCall(r, req)
	out := map[string]any{"jsonrpc": "2.0", "id": req.ID}
	if rerr != nil {
		out["error"] = rerr
	} else {
		out["result"] = result
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) mcpCall(r *http.Request, req rpcRequest) (any, *rpcError) {
	switch req.Method {
	case "initialize":
		var p struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		_ = json.Unmarshal(req.Params, &p)
		v := mcpVersion
		for _, x := range mcpVersions {
			if x == p.ProtocolVersion {
				v = x
			}
		}
		return map[string]any{
			"protocolVersion": v,
			"capabilities":    map[string]any{"tools": map[string]any{"listChanged": false}},
			"serverInfo":      map[string]any{"name": "factory", "title": "Factory", "version": s.Info.Version},
			"instructions": "Factory runs coding agents in sandboxes on its own machines. Start a run with a complete task, " +
				"then wait_for_run. When a run is waiting, get_run shows the open request; answer it with answer_request. " +
				"Results stay in the run's sandbox; get_changes shows the diff. A run started with a GitHub repository works on a branch of its own; open_pull_request makes a pull request from it.",
		}, nil
	case "ping":
		return map[string]any{}, nil
	case "tools/list":
		return map[string]any{"tools": mcpTools}, nil
	case "tools/call":
		var p struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if json.Unmarshal(req.Params, &p) != nil {
			return nil, &rpcError{-32602, "bad parameters"}
		}
		text, err := s.mcpTool(r, p.Name, p.Arguments)
		if err != nil {
			return map[string]any{"content": []map[string]string{{"type": "text", "text": err.Error()}}, "isError": true}, nil
		}
		return map[string]any{"content": []map[string]string{{"type": "text", "text": text}}}, nil
	}
	return nil, &rpcError{-32601, "unknown method " + req.Method}
}

// recorder keeps what a handler wrote.
type recorder struct {
	h    http.Header
	code int
	body bytes.Buffer
}

func (rc *recorder) Header() http.Header         { return rc.h }
func (rc *recorder) Write(b []byte) (int, error) { return rc.body.Write(b) }
func (rc *recorder) WriteHeader(c int)           { rc.code = c }

// inner calls the server's own API as the person behind the MCP request,
// so tools follow the same rules as the interface.
func (s *Server) inner(r *http.Request, method, path string, body any) ([]byte, error) {
	b, _, err := s.innerWith(r, method, path, body, nil)
	return b, err
}

// innerWith is inner with headers for the request, and the answer's.
func (s *Server) innerWith(r *http.Request, method, path string, body any, header http.Header) ([]byte, http.Header, error) {
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(r.Context(), method, path, rd)
	if err != nil {
		return nil, nil, err
	}
	for k, v := range header {
		req.Header[k] = v
	}
	req.Header.Set("Content-Type", "application/json")
	rc := &recorder{h: http.Header{}, code: 200}
	s.mux.ServeHTTP(rc, req)
	if rc.code >= 300 {
		var e struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(rc.body.Bytes(), &e) == nil && e.Error != "" {
			return nil, rc.h, fmt.Errorf("%s", e.Error)
		}
		return nil, rc.h, fmt.Errorf("the server answered %d", rc.code)
	}
	return rc.body.Bytes(), rc.h, nil
}

func pretty(v any) string {
	b, _ := json.MarshalIndent(v, "", "  ")
	return string(b)
}

func (s *Server) mcpTool(r *http.Request, name string, args json.RawMessage) (string, error) {
	var a struct {
		Prompt  string            `json:"prompt"`
		Profile string            `json:"profile"`
		Advisor *bool             `json:"advisor"`
		Source  *host.Source      `json:"source"`
		Limit   int               `json:"limit"`
		All     bool              `json:"all"`
		Run     string            `json:"run"`
		Timeout int               `json:"timeout"`
		Text    string            `json:"text"`
		Request string            `json:"request"`
		Option  string            `json:"option"`
		Answers map[string]any    `json:"answers"`
		Decline bool              `json:"decline"`
		Config  map[string]string `json:"config"`
		Repo    string            `json:"repo"`
		Base    string            `json:"base"`
		Title   string            `json:"title"`
		Body    string            `json:"body"`
		Draft   *bool             `json:"draft"`
		Issue   string            `json:"issue"`
		App     bool              `json:"app"`
		Session string            `json:"session"`
		Project string            `json:"project"`
		// IdempotencyKey makes start_run safe to repeat.
		IdempotencyKey string `json:"idempotencyKey"`
	}
	if len(args) > 0 && json.Unmarshal(args, &a) != nil {
		return "", fmt.Errorf("the arguments are not an object")
	}
	run := "/api/runs/" + a.Run
	switch name {
	case "start_run":
		owner := "MCP"
		if u, ok := UserFrom(r.Context()); ok {
			owner = u.Name
		}
		body := map[string]any{"prompt": a.Prompt, "owner": owner, "profile": a.Profile, "source": a.Source, "repo": a.Repo, "base": a.Base, "app": a.App}
		if a.Project != "" {
			body["project"] = a.Project
		}
		if a.Advisor != nil {
			if *a.Advisor {
				id := ""
				if s.Profiles != nil {
					if p, err := s.Profiles.Pick("", "advisor"); err == nil {
						id = p.ID
					}
				}
				body["roles"] = map[string]string{"advisor": id}
			} else {
				body["roles"] = map[string]string{"advisor": ""}
			}
		}
		header := http.Header{}
		if a.IdempotencyKey != "" {
			header.Set("Idempotency-Key", a.IdempotencyKey)
		}
		b, h, err := s.innerWith(r, "POST", "/api/runs", body, header)
		if err != nil {
			return "", err
		}
		var created host.Run
		_ = json.Unmarshal(b, &created)
		if h.Get("Idempotent-Replay") == "true" {
			return fmt.Sprintf("Run %s was started before with this idempotency key; call wait_for_run with this id.", created.ID), nil
		}
		if q := created.Queue; q != nil {
			return fmt.Sprintf("Run %s waits for room on a host (position %d of %d): %s It starts by itself; call wait_for_run with this id.", created.ID, q.Position, q.Of, q.Reason), nil
		}
		return fmt.Sprintf("Started run %s. The agent works in the background; call wait_for_run with this id.", created.ID), nil
	case "list_runs":
		path := "/api/runs"
		if a.All {
			path += "?scope=all"
		}
		b, err := s.inner(r, "GET", path, nil)
		if err != nil {
			return "", err
		}
		var runs []host.Run
		_ = json.Unmarshal(b, &runs)
		if a.Limit <= 0 || a.Limit > 200 {
			a.Limit = 20
		}
		var out []map[string]any
		for i, x := range runs {
			if i == a.Limit {
				break
			}
			out = append(out, map[string]any{"id": x.ID, "title": x.Title, "state": x.State, "owner": x.Owner, "updated": x.Updated, "source": x.Source})
		}
		return pretty(out), nil
	case "get_run":
		return s.runSummary(r, a.Run)
	case "wait_for_run":
		if a.Timeout <= 0 {
			a.Timeout = 120
		}
		deadline := time.Now().Add(time.Duration(min(a.Timeout, 300)) * time.Second)
		for {
			if x, err := s.Store.Load(a.Run); err != nil || !s.sees(r, x) {
				return "", fmt.Errorf("no such run")
			}
			if !s.working(a.Run) || time.Now().After(deadline) {
				return s.runSummary(r, a.Run)
			}
			select {
			case <-r.Context().Done():
				return "", r.Context().Err()
			case <-time.After(2 * time.Second):
			}
		}
	case "send_message":
		msg := map[string]any{"prompt": a.Text}
		if a.Session != "" {
			msg["session"] = a.Session
		}
		b, err := s.inner(r, "POST", run+"/turns", msg)
		if err != nil {
			return "", err
		}
		var sent host.Run
		_ = json.Unmarshal(b, &sent)
		if q := sent.Queue; q != nil {
			return fmt.Sprintf("Queued: the run sleeps and its host has no room to wake it right now (position %d of %d). %s The message goes to the agent by itself once there is room; call wait_for_run to follow it.", q.Position, q.Of, q.Reason), nil
		}
		return "Sent. Call wait_for_run to follow the work.", nil
	case "answer_request":
		answer := map[string]any{}
		switch {
		case a.Option != "":
			answer["optionId"] = a.Option
		case a.Decline:
			answer["action"] = "decline"
		default:
			answer["action"], answer["content"] = "accept", a.Answers
		}
		if _, err := s.inner(r, "POST", run+"/requests/"+a.Request, answer); err != nil {
			return "", err
		}
		return "Answered.", nil
	case "cancel_run":
		if _, err := s.inner(r, "POST", run+"/cancel", nil); err != nil {
			return "", err
		}
		return "Stopped.", nil
	case "open_pull_request":
		b, err := s.inner(r, "POST", run+"/pull-request", map[string]any{"title": a.Title, "body": a.Body, "draft": a.Draft})
		if err != nil {
			return "", err
		}
		var pr host.PullRequest
		_ = json.Unmarshal(b, &pr)
		return fmt.Sprintf("Pull request #%d is %s: %s", pr.Number, pr.State, pr.URL), nil
	case "get_changes":
		b, err := s.inner(r, "GET", run+"/diff", nil)
		if err != nil {
			return "", err
		}
		text := string(b)
		var d map[string]any
		if json.Unmarshal(b, &d) == nil {
			if p, ok := d["patch"].(string); ok {
				files, _ := json.Marshal(d["files"])
				text = "Files: " + string(files) + "\n\n" + p
			}
		}
		if len(text) > 40000 {
			text = text[:40000] + "\n[cut]"
		}
		return text, nil
	case "get_links":
		if a.Run != "" {
			b, err := s.inner(r, "GET", "/api/runs/"+url.PathEscape(a.Run)+"/links", nil)
			if err != nil {
				return "", err
			}
			return string(b), nil
		}
		refs := mention.Find(" "+strings.TrimSpace(a.Issue), "", "")
		if len(refs) != 1 || refs[0].Kind != "issue" {
			return "", fmt.Errorf("give a run id, or an issue as owner/name#12 or its GitHub address")
		}
		b, err := s.inner(r, "GET", "/api/links?ref="+url.QueryEscape(refs[0].Key()), nil)
		if err != nil {
			return "", err
		}
		return string(b), nil
	case "list_projects":
		if s.Projects == nil {
			return pretty([]any{}), nil
		}
		b, err := s.inner(r, "GET", "/api/projects", nil)
		if err != nil {
			return "", err
		}
		var list []ProjectView
		if err := json.Unmarshal(b, &list); err != nil {
			return "", err
		}
		out := []map[string]any{}
		for _, p := range list {
			v := map[string]any{"id": p.ID, "name": p.Name, "runVisibility": p.RunVisibility}
			if p.Repo != nil {
				v["repo"] = p.Repo.Name
			}
			out = append(out, v)
		}
		return pretty(out), nil
	case "list_profiles":
		b, err := s.inner(r, "GET", "/api/profiles", nil)
		if err != nil {
			return "", err
		}
		var v struct {
			Profiles []struct {
				ID, Name, Role, Instructions string
				Default                      bool
			} `json:"profiles"`
		}
		_ = json.Unmarshal(b, &v)
		var out []map[string]any
		for _, p := range v.Profiles {
			about := p.Instructions
			if i := strings.Index(about, "\n\n"); i > 0 {
				about = about[:i]
			}
			out = append(out, map[string]any{"id": p.ID, "name": p.Name, "role": p.Role, "default": p.Default, "about": about})
		}
		return pretty(out), nil
	}
	return "", fmt.Errorf("unknown tool %s", name)
}

// working says whether a turn of the run is still open in its event log,
// which is current before the run's record is.
func (s *Server) working(id string) bool {
	if q := s.Fleet.Queued(id); q != nil && q.Error == "" {
		return true // it starts once there is room
	}
	f, err := os.Open(s.Store.EventsPath(id))
	if err != nil {
		return false
	}
	defer f.Close()
	open, asked := 0, 0
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 16<<20)
	for sc.Scan() {
		var e struct {
			Type string `json:"type"`
		}
		_ = json.Unmarshal(sc.Bytes(), &e)
		switch e.Type {
		case event.TurnStarted:
			open++
		case event.TurnCompleted, event.TurnFailed:
			open = max(open-1, 0)
		case event.PermissionAsked, event.QuestionAsked:
			asked++
		case event.RequestResolved:
			asked = max(asked-1, 0)
		}
	}
	// Waiting for an answer counts as stopped: someone has to act.
	return open > 0 && asked == 0
}

// runSummary is what an agent needs to know about a run, from its record
// and event log, if the person behind r may see it.
func (s *Server) runSummary(r *http.Request, id string) (string, error) {
	if !runIDPattern.MatchString(id) {
		return "", fmt.Errorf("invalid run id")
	}
	x, err := s.Store.Load(id)
	if err != nil || !s.sees(r, x) {
		return "", fmt.Errorf("no such run")
	}
	out := map[string]any{"id": x.ID, "title": x.Title, "state": x.State, "owner": x.Owner, "turns": x.Turns, "source": x.Source}
	if x.Repo != nil {
		out["repo"] = map[string]any{"name": x.Repo.Name, "base": x.Repo.Base, "branch": x.Repo.Branch, "pullRequest": x.Repo.PullRequest}
	}
	// The last sandbox ended without being asked to, as when it ran out of
	// memory: the run goes on with the next message, but the caller should
	// know why it stopped.
	if c := x.Crash; c != nil {
		out["crash"] = map[string]any{"cause": c.Cause, "message": c.Message, "time": c.Time}
	}
	// Its start or its last message waits for room on a host, or failed
	// once it was its turn.
	if q := s.Fleet.Queued(id); q != nil {
		out["queue"] = q
	}
	f, err := os.Open(s.Store.EventsPath(id))
	if err == nil {
		defer f.Close()
		var last strings.Builder
		open := map[string]any{}
		var notes any
		var failure string
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 1<<20), 16<<20)
		for sc.Scan() {
			var e event.Event
			if json.Unmarshal(sc.Bytes(), &e) != nil {
				continue
			}
			switch e.Type {
			case event.UserMessage:
				last.Reset()
			case event.MessageDelta:
				var t event.Text
				_ = json.Unmarshal(e.Data, &t)
				last.WriteString(t.Text)
			case event.PermissionAsked, event.QuestionAsked:
				var d map[string]any
				_ = json.Unmarshal(e.Data, &d)
				d["kind"] = map[string]string{event.PermissionAsked: "permission", event.QuestionAsked: "question"}[e.Type]
				open[fmt.Sprint(d["id"])] = d
			case event.RequestResolved:
				var d event.Resolved
				_ = json.Unmarshal(e.Data, &d)
				delete(open, d.ID)
			case event.AdvisorNotes:
				var n event.Notes
				_ = json.Unmarshal(e.Data, &n)
				notes = n.Notes
			case event.TurnFailed:
				var d struct {
					Message string `json:"message"`
				}
				_ = json.Unmarshal(e.Data, &d)
				failure = d.Message
			case event.TurnCompleted:
				failure = ""
			}
		}
		msg := last.String()
		if len(msg) > 12000 {
			msg = "[…]" + msg[len(msg)-12000:]
		}
		out["lastMessage"] = msg
		if len(open) > 0 {
			var list []any
			for _, v := range open {
				list = append(list, v)
			}
			out["openRequests"] = list
		}
		if notes != nil {
			out["advisorNotes"] = notes
		}
		if failure != "" {
			out["failure"] = failure
		}
	}
	return pretty(out), nil
}

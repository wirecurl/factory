// Package runner is the part of Factory that lives inside a sandbox. It
// starts the agent, speaks ACP with it, and translates in both directions:
// commands from the host on stdin, Factory events to the host on stdout.
package runner

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"factory/internal/acp"
	"factory/internal/event"
	"factory/internal/inspect"
	"factory/internal/repo"
)

type emitter struct {
	mu  sync.Mutex
	enc *json.Encoder
}

func (e *emitter) emit(typ string, data any) {
	e.mu.Lock()
	defer e.mu.Unlock()
	_ = e.enc.Encode(event.New(typ, data))
}

// request is a question from the agent that waits for a person.
type request struct {
	kind   string // permission or question
	answer chan event.Answer
}

type session struct {
	ctx    context.Context
	em     *emitter
	client *acp.Client
	id     string
	cwd    string
	agent  map[string]string // the agent's name and version, as it told
	// steering means the agent accepts a prompt while another is running and
	// folds it into the work in progress. Without it, prompts wait here.
	steering bool
	images   bool // the agent accepts pictures in a prompt
	// httpMCP: the agent takes MCP servers over HTTP, the only kind the
	// run's MCP servers come as.
	httpMCP bool
	errw    io.Writer

	adv    *advisor // reads along when the run has one
	asides *asides  // answers questions about the code on the side

	agents   *pidSet     // agent processes, to tell them from servers
	services *serviceSet // servers started again by the host
	compose  *composer   // the repository's Compose services, nil without

	mu       sync.Mutex
	nextReq  int
	requests map[string]*request
	config   []event.ConfigOption
}

// Run serves one sandbox lifetime: a start command, then any number of
// prompts, until close or end of input.
func Run(ctx context.Context, in io.Reader, out, errw io.Writer) error {
	em := &emitter{enc: json.NewEncoder(out)}

	cmds := make(chan event.Command)
	go func() {
		defer close(cmds)
		br := bufio.NewReaderSize(in, 1<<20)
		for {
			line, err := br.ReadBytes('\n')
			if len(strings.TrimSpace(string(line))) > 0 {
				var c event.Command
				if json.Unmarshal(line, &c) == nil {
					cmds <- c
				}
			}
			if err != nil {
				return
			}
		}
	}()

	start, ok := <-cmds
	if !ok || start.Type != "start" {
		return fmt.Errorf("runner: expected start command first")
	}
	if len(start.Agent) == 0 {
		start.Agent = []string{"claude-agent-acp"}
	}
	if start.Cwd == "" {
		start.Cwd = "/work"
	}
	// With Docker inside, nothing starts before the host has locked the
	// sandbox's network; then the engine starts and root is given up.
	var incoming <-chan event.Command = cmds
	withDocker := dockerWanted()
	if withDocker {
		early, err := awaitNetwork(incoming, time.Minute)
		if err != nil {
			return fmt.Errorf("runner: %w", err)
		}
		if err := setupDocker(errw); err != nil {
			return fmt.Errorf("runner: %w", err)
		}
		incoming = prepend(early, incoming)
	}
	// Package caches shared by the repository's runs, when the host mounts
	// them; set before anything starts that installs packages.
	if dir := os.Getenv("FACTORY_CACHE"); dir != "" && !useCache(dir) {
		fmt.Fprintln(errw, "runner: the package cache at", dir, "cannot be written; going without")
	}
	// A run with a repository works in a clone of it, made before the
	// snapshot so the diff shows only what the run changes. Without the
	// clone there is nothing to work on.
	if start.Repo != nil {
		c, err := repo.Clone(ctx, start.Cwd, *start.Repo, errw)
		if err != nil {
			em.emit(event.GitFailed, map[string]string{"op": "clone", "message": err.Error()})
			return fmt.Errorf("clone %s: %w", start.Repo.URL, err)
		}
		if c.Fresh {
			em.emit(event.GitCloned, c)
		}
	}
	// The snapshot for the run's diff is taken before the agent can change
	// anything. Without it the run still works, only without a diff.
	if home, err := os.UserHomeDir(); err == nil {
		if _, err := inspect.EnsureBaseline(start.Cwd, inspect.Baseline(home)); err != nil {
			fmt.Fprintln(errw, "runner: baseline:", err)
		}
	}

	if home, err := os.UserHomeDir(); err == nil {
		if err := linkKit(kitDir, filepath.Join(home, ".claude")); err != nil {
			fmt.Fprintln(errw, "runner: skills and helpers:", err)
		}
	}

	// The repository's Compose services start beside the agent. Servers the
	// host starts again for the preview wait for them, as they may need them.
	composed := make(chan struct{})
	serviceLogs := filepath.Join(os.TempDir(), "factory-services")
	var comp *composer
	if file := composeFile(start.Cwd); withDocker && file != "" {
		comp = &composer{ctx: ctx, em: em, dir: start.Cwd, file: file, logDir: serviceLogs}
		go func() {
			defer close(composed)
			comp.start()
		}()
	} else {
		close(composed)
	}

	// The agent finds "factory app" beside its other commands.
	if exe, err := os.Executable(); err == nil && filepath.Base(exe) == "factory" {
		os.Setenv("PATH", filepath.Dir(exe)+string(os.PathListSeparator)+os.Getenv("PATH"))
	}
	client, err := acp.Start(ctx, start.Agent, errw)
	if err != nil {
		return err
	}
	defer client.Close()
	// What each server the agent started had in its environment, kept
	// in the home of the user the runner now runs as.
	envs := homeServiceEnv()
	agents := &pidSet{}
	agents.add(client.Pid())
	s := &session{ctx: ctx, em: em, client: client, requests: map[string]*request{}, agents: agents,
		services: &serviceSet{ctx: ctx, em: em, cwd: start.Cwd, logDir: serviceLogs, after: composed, envs: envs,
			stop: &stopper{proc: procFS{root: "/proc"}, agents: agents, self: os.Getpid()}, compose: comp},
		compose: comp}
	if err := s.services.serveControl(controlSocket()); err != nil {
		fmt.Fprintln(errw, "runner: factory app:", err)
	}
	s.adv = &advisor{ctx: ctx, em: em, errw: errw, cwd: start.Cwd, agents: agents}
	defer s.adv.close()
	s.asides = &asides{ctx: ctx, em: em, errw: errw, cwd: start.Cwd, agent: start.Agent, agents: agents}
	defer s.asides.close()

	// While an existing session loads, the agent replays its history. Those
	// events are already in the run's log, so they are dropped here.
	var replaying atomic.Bool
	client.OnNotify = func(method string, params json.RawMessage) {
		if method != "session/update" {
			return
		}
		if s.configUpdate(params) {
			return
		}
		for _, ev := range translate(params) {
			// Commands describe the session as it is now, not its history.
			if replaying.Load() && ev.Type != event.Commands {
				continue
			}
			em.emit(ev.Type, ev.Data)
		}
	}
	client.OnRequest = s.onRequest

	var init struct {
		AgentCapabilities struct {
			PromptCapabilities struct {
				Image bool `json:"image"`
			} `json:"promptCapabilities"`
			MCPCapabilities struct {
				HTTP bool `json:"http"`
			} `json:"mcpCapabilities"`
			Meta struct {
				ClaudeCode struct {
					PromptQueueing bool `json:"promptQueueing"`
				} `json:"claudeCode"`
			} `json:"_meta"`
		} `json:"agentCapabilities"`
		AgentInfo struct {
			Name    string `json:"name"`
			Version string `json:"version"`
		} `json:"agentInfo"`
		Meta struct {
			Steering struct {
				Supported bool `json:"supported"`
			} `json:"steering"`
		} `json:"_meta"`
	}
	if err := client.Call(ctx, "initialize", map[string]any{
		"protocolVersion": 1,
		"clientCapabilities": map[string]any{
			"fs":          map[string]bool{"readTextFile": false, "writeTextFile": false},
			"terminal":    false,
			"elicitation": map[string]any{"form": map[string]any{}},
		},
	}, &init); err != nil {
		return fmt.Errorf("initialize: %w", err)
	}
	s.steering = init.AgentCapabilities.Meta.ClaudeCode.PromptQueueing || init.Meta.Steering.Supported
	s.images = init.AgentCapabilities.PromptCapabilities.Image
	s.httpMCP, s.errw = init.AgentCapabilities.MCPCapabilities.HTTP, errw

	var opened struct {
		SessionID     string            `json:"sessionId"`
		ConfigOptions []json.RawMessage `json:"configOptions"`
	}
	s.id = start.SessionID
	resumed := s.id != ""
	if resumed {
		replaying.Store(true)
		err = client.Call(ctx, "session/load", map[string]any{"sessionId": s.id, "cwd": start.Cwd, "mcpServers": s.mcpServers(start.MCP)}, &opened)
		replaying.Store(false)
		if err != nil {
			return fmt.Errorf("session/load: %w", err)
		}
	} else {
		if err := client.Call(ctx, "session/new", map[string]any{"cwd": start.Cwd, "mcpServers": s.mcpServers(start.MCP)}, &opened); err != nil {
			return fmt.Errorf("session/new: %w", err)
		}
		s.id = opened.SessionID
	}
	s.cwd = start.Cwd
	s.agent = map[string]string{"name": init.AgentInfo.Name, "version": init.AgentInfo.Version}
	em.emit(event.SessionStarted, map[string]any{
		"sessionId": s.id, "resumed": resumed, "steering": s.steering, "agent": s.agent,
	})
	if opened.ConfigOptions != nil {
		s.setConfig(parseConfigOptions(opened.ConfigOptions))
	}
	// The run's chosen settings apply again in every new sandbox, before the
	// first prompt.
	for _, id := range configOrder(start.Config) {
		s.applyConfig(id, start.Config[id])
	}
	if start.ForwardKey != "" {
		ln, err := net.Listen("tcp", fmt.Sprintf(":%d", event.ForwardPort))
		if err != nil {
			fmt.Fprintln(errw, "runner: ports cannot be published:", err)
		} else {
			go forward(ctx, ln, start.ForwardKey, newLogBook(serviceLogs))
			go watchPorts(ctx, em, 2*time.Second, procFS{root: "/proc"}, agents, envs)
		}
	}

	return s.serve(incoming)
}

type outcome struct {
	turn   int
	result json.RawMessage
	err    error
}

// serve handles commands until close or end of input. Prompts run
// concurrently with it, so cancel and answers reach a busy agent.
func (s *session) serve(cmds <-chan event.Command) error {
	results := make(chan outcome)
	inflight := 0
	var queue []event.Command // prompts waiting for an agent without steering

	send := func(c event.Command) {
		if len(c.Images) > 0 && !s.images {
			s.em.emit(event.TurnFailed, map[string]any{"turn": c.Turn, "message": "this agent does not accept pictures"})
			return
		}
		pending, err := s.client.Begin("session/prompt", map[string]any{
			"sessionId": s.id,
			"prompt":    promptBlocks(c),
		})
		if err != nil {
			s.em.emit(event.TurnFailed, map[string]any{"turn": c.Turn, "message": err.Error()})
			return
		}
		inflight++
		go func() {
			var res json.RawMessage
			err := pending.Wait(s.ctx, &res)
			results <- outcome{c.Turn, res, err}
		}()
	}
	settle := func(o outcome) {
		inflight--
		if o.err != nil {
			failed := map[string]any{"turn": o.turn, "message": o.err.Error()}
			if kind := errorKind(o.err); kind != "" {
				failed["errorKind"] = kind
			}
			s.em.emit(event.TurnFailed, failed)
		} else {
			s.em.emit(event.TurnCompleted, withTurn(o.result, o.turn))
		}
		if inflight == 0 && len(queue) > 0 {
			next := queue[0]
			queue = queue[1:]
			send(next)
		}
	}
	// stop cancels everything and waits until the agent has settled the
	// prompts it was given, so their outcome is in the log.
	stop := func() {
		if inflight > 0 {
			s.cancel(&queue)
		}
		deadline := time.After(10 * time.Second)
		for inflight > 0 {
			select {
			case o := <-results:
				settle(o)
			case <-deadline:
				return
			}
		}
	}

	for {
		select {
		case o := <-results:
			settle(o)
		case c, open := <-cmds:
			if !open {
				stop()
				return nil
			}
			switch c.Type {
			case "close":
				stop()
				return nil
			case "prompt":
				if inflight > 0 && !s.steering {
					queue = append(queue, c)
				} else {
					send(c)
				}
			case "cancel":
				s.cancel(&queue)
			case "answer":
				s.answer(c)
			case "advise":
				go s.adv.review(c)
			case "aside":
				go s.asides.ask(c)
			case "service":
				s.services.start(c)
			case "app":
				s.services.app(c)
			case "app-stop":
				s.services.stopApp(c.Text)
			case "app-tidy":
				s.services.tidy(c.Text)
			case "session":
				// The host hands the worker's context over: the run goes on
				// in a fresh session of the same agent. Without one the
				// sandbox ends, and the next starts a fresh session anyway.
				if inflight > 0 {
					stop()
				}
				if err := s.fresh(c.Config, c.MCP); err != nil {
					return fmt.Errorf("a fresh session: %w", err)
				}
			case "compose":
				if s.compose != nil {
					go s.compose.retry()
				}
			case "config":
				go func() {
					for _, id := range configOrder(c.Config) {
						s.applyConfig(id, c.Config[id])
					}
				}()
			}
		}
	}
}

// fresh opens a new session of the agent in place of the current one, with
// the run's MCP servers as they are now, and sets the run's options in it
// again.
func (s *session) fresh(config map[string]string, mcp []event.MCPServer) error {
	var opened struct {
		SessionID     string            `json:"sessionId"`
		ConfigOptions []json.RawMessage `json:"configOptions"`
	}
	if err := s.client.Call(s.ctx, "session/new", map[string]any{"cwd": s.cwd, "mcpServers": s.mcpServers(mcp)}, &opened); err != nil {
		return err
	}
	s.mu.Lock()
	s.id = opened.SessionID
	s.config = nil
	s.mu.Unlock()
	s.em.emit(event.SessionStarted, map[string]any{
		"sessionId": opened.SessionID, "resumed": false, "fresh": true, "steering": s.steering, "agent": s.agent,
	})
	if opened.ConfigOptions != nil {
		s.setConfig(parseConfigOptions(opened.ConfigOptions))
	}
	for _, id := range configOrder(config) {
		s.applyConfig(id, config[id])
	}
	return nil
}

// mcpServers are the run's MCP servers as ACP passes them to the agent. They
// are the host's gateway, which adds what they need on the way out, so they
// carry no headers here.
func (s *session) mcpServers(list []event.MCPServer) []any {
	out := []any{}
	if len(list) > 0 && !s.httpMCP {
		fmt.Fprintf(s.errw, "runner: the agent takes no MCP servers over HTTP, so it goes without the run's %d\n", len(list))
		return out
	}
	for _, m := range list {
		out = append(out, map[string]any{"type": "http", "name": m.Name, "url": m.URL, "headers": []any{}})
	}
	return out
}

// cancel stops the agent's work, drops prompts that never reached it, and
// settles open requests as cancelled, as ACP requires.
func (s *session) cancel(queue *[]event.Command) {
	for _, c := range *queue {
		s.em.emit(event.TurnCompleted, map[string]any{"turn": c.Turn, "stopReason": "cancelled"})
	}
	*queue = nil
	s.mu.Lock()
	ids := make([]string, 0, len(s.requests))
	for id := range s.requests {
		ids = append(ids, id)
	}
	s.mu.Unlock()
	sort.Strings(ids)
	for _, id := range ids {
		s.resolve(id, event.Resolved{ID: id, Outcome: "cancelled"}, event.Answer{Action: "cancel"})
	}
	_ = s.client.Notify("session/cancel", map[string]string{"sessionId": s.id})
}

func (s *session) answer(c event.Command) {
	if c.Answer == nil {
		return
	}
	s.resolve(c.RequestID, event.Resolved{ID: c.RequestID, Outcome: "answered", By: c.By, Answer: c.Answer}, *c.Answer)
}

// resolve hands an answer to a waiting request and reports it. It does
// nothing for a request that is already settled.
func (s *session) resolve(id string, r event.Resolved, a event.Answer) {
	s.mu.Lock()
	req := s.requests[id]
	delete(s.requests, id)
	s.mu.Unlock()
	if req == nil {
		return
	}
	s.em.emit(event.RequestResolved, r)
	req.answer <- a
}

func (s *session) open(kind string) (string, *request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.nextReq++
	id := fmt.Sprintf("r%d", s.nextReq)
	req := &request{kind: kind, answer: make(chan event.Answer, 1)}
	s.requests[id] = req
	return id, req
}

// wait blocks until a person answers, the turn is cancelled, or the agent
// withdraws the request.
func (s *session) wait(ctx context.Context, id string, req *request) (event.Answer, bool) {
	select {
	case a := <-req.answer:
		return a, true
	case <-ctx.Done():
	case <-s.ctx.Done():
	}
	s.resolve(id, event.Resolved{ID: id, Outcome: "withdrawn"}, event.Answer{})
	select {
	case a := <-req.answer: // an answer that came in at the same moment
		return a, a.OptionID != "" || a.Action != ""
	default:
		return event.Answer{}, false
	}
}

// onRequest serves requests from the agent. Permission requests and forms
// go to a person through the host; the sandbox is still the security
// boundary, and a run that must not wait for anyone uses a mode that does
// not ask.
func (s *session) onRequest(ctx context.Context, method string, params json.RawMessage) (any, *acp.RPCError) {
	switch method {
	case "session/request_permission":
		var req struct {
			Options []struct {
				OptionID string `json:"optionId"`
				Kind     string `json:"kind"`
				Name     string `json:"name"`
			} `json:"options"`
			ToolCall json.RawMessage `json:"toolCall"`
		}
		_ = json.Unmarshal(params, &req)
		id, r := s.open("permission")
		p := event.Permission{ID: id, Tool: toolFromACP(req.ToolCall), Options: []event.PermissionOption{}}
		for _, o := range req.Options {
			p.Options = append(p.Options, event.PermissionOption{ID: o.OptionID, Name: o.Name, Kind: o.Kind})
		}
		s.em.emit(event.PermissionAsked, p)
		a, ok := s.wait(ctx, id, r)
		if !ok || a.OptionID == "" {
			return map[string]any{"outcome": map[string]any{"outcome": "cancelled"}}, nil
		}
		return map[string]any{"outcome": map[string]any{"outcome": "selected", "optionId": a.OptionID}}, nil

	case "elicitation/create":
		var req struct {
			Mode       string          `json:"mode"`
			ToolCallID string          `json:"toolCallId"`
			Message    string          `json:"message"`
			Schema     json.RawMessage `json:"requestedSchema"`
		}
		_ = json.Unmarshal(params, &req)
		if req.Mode != "" && req.Mode != "form" {
			return nil, &acp.RPCError{Code: -32602, Message: "only form elicitation is supported"}
		}
		id, r := s.open("question")
		s.em.emit(event.QuestionAsked, event.Question{ID: id, ToolID: req.ToolCallID, Message: req.Message, Schema: req.Schema})
		a, ok := s.wait(ctx, id, r)
		if !ok || a.Action == "" {
			return map[string]any{"action": "cancel"}, nil
		}
		res := map[string]any{"action": a.Action}
		if a.Action == "accept" {
			content := a.Content
			if len(content) == 0 {
				content = json.RawMessage(`{}`)
			}
			res["content"] = content
		}
		return res, nil
	}
	return nil, &acp.RPCError{Code: -32601, Message: "not supported by factory runner"}
}

// applyConfig sets one session option and reports the agent's new options,
// or why it refused.
func (s *session) applyConfig(id, value string) {
	cur, ok := s.current(id)
	if ok && cur == value {
		return
	}
	// An option the agent does not offer, such as one of another model
	// that was kept for the run, is not set: there is nothing to set.
	if !ok && s.offersConfig() {
		return
	}
	var res struct {
		ConfigOptions []json.RawMessage `json:"configOptions"`
	}
	err := s.client.Call(s.ctx, "session/set_config_option", map[string]any{"sessionId": s.id, "configId": id, "value": value}, &res)
	if err != nil {
		s.em.emit(event.ConfigFailed, map[string]string{"id": id, "value": value, "message": err.Error()})
		return
	}
	if res.ConfigOptions != nil {
		s.setConfig(parseConfigOptions(res.ConfigOptions))
	}
}

// offersConfig says whether the agent told which options it has.
func (s *session) offersConfig() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.config) > 0
}

func (s *session) current(id string) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, o := range s.config {
		if o.ID == id {
			return o.Value, true
		}
	}
	return "", false
}

// setConfig records the agent's options and reports them when they changed.
func (s *session) setConfig(opts []event.ConfigOption) {
	s.mu.Lock()
	old, _ := json.Marshal(s.config)
	s.config = opts
	now, _ := json.Marshal(opts)
	s.mu.Unlock()
	if string(old) != string(now) {
		s.em.emit(event.ConfigUpdated, event.Config{Options: opts})
	}
}

// configUpdate handles the session updates that change options. It reports
// whether params was one.
func (s *session) configUpdate(params json.RawMessage) bool {
	var n struct {
		Update struct {
			Kind    string            `json:"sessionUpdate"`
			Options []json.RawMessage `json:"configOptions"`
			ModeID  string            `json:"currentModeId"`
		} `json:"update"`
	}
	if json.Unmarshal(params, &n) != nil {
		return false
	}
	switch n.Update.Kind {
	case "config_option_update":
		s.setConfig(parseConfigOptions(n.Update.Options))
		return true
	case "current_mode_update":
		s.mu.Lock()
		opts := append([]event.ConfigOption(nil), s.config...)
		s.mu.Unlock()
		for i := range opts {
			if opts[i].Category == "mode" {
				opts[i].Value = n.Update.ModeID
			}
		}
		s.setConfig(opts)
		return true
	}
	return false
}

// configOrder applies the model first: the effort levels on offer depend on
// it.
func configOrder(c map[string]string) []string {
	ids := make([]string, 0, len(c))
	for id := range c {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool {
		if (ids[i] == "model") != (ids[j] == "model") {
			return ids[i] == "model"
		}
		return ids[i] < ids[j]
	})
	return ids
}

// promptBlocks builds the ACP content of a prompt: the pictures first, then
// the text.
func promptBlocks(c event.Command) []map[string]string {
	blocks := make([]map[string]string, 0, len(c.Images)+1)
	for _, img := range c.Images {
		blocks = append(blocks, map[string]string{"type": "image", "mimeType": img.MimeType, "data": img.Data})
	}
	if c.Text != "" || len(blocks) == 0 {
		blocks = append(blocks, map[string]string{"type": "text", "text": c.Text})
	}
	return blocks
}

// withTurn adds the turn number to the agent's prompt result.
func withTurn(result json.RawMessage, turn int) json.RawMessage {
	m := map[string]json.RawMessage{}
	_ = json.Unmarshal(result, &m)
	m["turn"], _ = json.Marshal(turn)
	b, _ := json.Marshal(m)
	return b
}

// errorKind is the agent's own word for why a prompt failed, such as
// "rate_limit" when a subscription's window is used up.
func errorKind(err error) string {
	var rpc *acp.RPCError
	if !errors.As(err, &rpc) || len(rpc.Data) == 0 {
		return ""
	}
	var d struct {
		ErrorKind string `json:"errorKind"`
	}
	_ = json.Unmarshal(rpc.Data, &d)
	return d.ErrorKind
}

// Package event defines Factory's own event schema. Callers program against
// these events, never against the agent protocol behind them.
package event

import (
	"encoding/json"
	"time"

	"factory/internal/repo"
)

// Event types. The runner produces the agent, tool and turn events;
// the host produces the run events and assigns Seq.
const (
	RunCreated     = "run.created"
	SandboxStarted = "sandbox.started"
	SandboxStopped = "sandbox.stopped"
	// The sandbox runs short of memory, or no longer does.
	SandboxMemory   = "sandbox.memory"
	TurnStarted     = "turn.started"
	UserMessage     = "user.message"
	SessionStarted  = "session.started"
	MessageDelta    = "agent.message.delta"
	ThoughtDelta    = "agent.thought.delta"
	ToolStarted     = "tool.started"
	ToolUpdated     = "tool.updated"
	Plan            = "agent.plan"
	SessionInfo     = "session.info"
	Usage           = "usage"
	Limits          = "limits"
	PermissionAsked = "permission.requested"
	QuestionAsked   = "question.requested"
	RequestResolved = "request.resolved"
	ConfigUpdated   = "session.config"
	ConfigFailed    = "config.failed"
	Commands        = "agent.commands"
	PreviewPorts    = "preview.ports"
	// The run's credential was switched.
	CredentialChanged = "credential.changed"
	// The run's worker was given another profile.
	ProfileChanged = "profile.changed"
	// A person opened a shell in the run's sandbox; what they type is not
	// recorded.
	TerminalOpened = "terminal.opened"
	// Servers the host starts again in a woken sandbox.
	ServiceStarted = "service.started"
	ServiceExited  = "service.exited"
	// The repository's Compose services, in a sandbox with Docker inside.
	ComposeStarted = "compose.started"
	ComposeFailed  = "compose.failed"
	// The repository's app, as its factory.yml says: set up and started,
	// a failure of either, a start command that ended, and a start asked
	// for in a repository without the file nor known servers.
	AppStarted = "app.started"
	AppFailed  = "app.failed"
	AppExited  = "app.exited"
	AppMissing = "app.missing"
	// The app did not start with the sandbox, because the last one ran
	// out of memory.
	AppHeld = "app.held"
	// The app was stopped on request: its servers ended and its Compose
	// services stopped, while the sandbox goes on.
	AppStopped = "app.stopped"
	// The agent asked for the app with "factory app start"; the host
	// starts it as for anyone else.
	AppWanted = "app.wanted"
	// A person answered what to do about a missing factory.yml.
	AppDecided    = "app.decided"
	TurnCompleted = "turn.completed"
	TurnFailed    = "turn.failed"
	Unknown       = "agent.unknown"
	// The advisor: a second, read-only session that reviews the work.
	AdvisorStarted = "advisor.started"
	AdvisorNotes   = "advisor.notes"
	AdvisorFailed  = "advisor.failed"
	// An aside: a person's question about lines of the code, answered on
	// the side by a session that only reads, while the worker goes on.
	AsideAsked    = "aside.asked"
	AsideAnswered = "aside.answered"
	AsideFailed   = "aside.failed"
	// A session's context was handed over to a fresh session with a
	// briefing, so it does not grow without end.
	ContextHandedOver = "context.handed_over"
	// A message asked for a new session of the worker: it starts without
	// what was said before, and without a briefing.
	SessionNew = "session.new"
	// The host had the agent compact its context, before the sandbox
	// sleeps.
	ContextCompacted = "context.compacted"
	// The run's repository: cloned into the work directory, a commit or
	// push made for a person, a failure of either, and the pull request.
	GitCloned         = "git.cloned"
	GitCommitted      = "git.committed"
	GitPushed         = "git.pushed"
	GitFailed         = "git.failed"
	PullRequestOpened = "pull_request.opened"
	// The run's own GitHub token, which its caller handed over: it expired
	// and nothing new came, GitHub refused it, or the caller renewed it.
	GitHubTokenExpired = "github.token_expired"
	GitHubTokenRefused = "github.token_refused"
	GitHubTokenRenewed = "github.token_renewed"
	// WorkSaved: before the work state went, what was not on GitHub was
	// kept as a bundle and a patch.
	WorkSaved = "work.saved"
	// The sandbox tried to reach a destination off the server's allowlist,
	// and the run asks people whether it may; and their decision.
	ReachAsked   = "reach.asked"
	ReachDecided = "reach.decided"
	// The run's caller replaced its MCP servers.
	MCPChanged = "mcp.changed"
	// Someone made the run standing, or no longer.
	StandingChanged = "standing.changed"
)

// Event is one entry in a run's log. Seq grows by one per event and
// continues across containers, so a client can resume from any position.
// Only a standing run's log loses events: its oldest, whole turns at once.
type Event struct {
	Seq  int64           `json:"seq"`
	Time time.Time       `json:"time"`
	Run  string          `json:"run,omitempty"`
	Type string          `json:"type"`
	Data json.RawMessage `json:"data,omitempty"`
	// Truncated marks the first event a reader gets after events it had
	// not read yet were dropped, as a standing run's oldest are.
	Truncated bool `json:"truncated,omitempty"`
}

// New builds an event without Seq and Run; the host fills those in.
func New(typ string, data any) Event {
	e := Event{Time: time.Now().UTC(), Type: typ}
	if data != nil {
		if raw, ok := data.(json.RawMessage); ok {
			e.Data = raw
		} else if b, err := json.Marshal(data); err == nil {
			e.Data = b
		}
	}
	return e
}

// Text is the payload of message and thought deltas.
type Text struct {
	Text string `json:"text"`
}

// Diff is one file change reported by a tool.
type Diff struct {
	Path    string  `json:"path"`
	OldText *string `json:"oldText"`
	NewText string  `json:"newText"`
}

// Tool is the payload of tool.started and tool.updated. Updates carry only
// the fields that changed.
type Tool struct {
	ID     string          `json:"id"`
	Title  string          `json:"title,omitempty"`
	Kind   string          `json:"kind,omitempty"`
	Status string          `json:"status,omitempty"`
	Diffs  []Diff          `json:"diffs,omitempty"`
	Output []string        `json:"output,omitempty"`
	Input  json.RawMessage `json:"input,omitempty"`
}

// ConfigOption is one setting the agent offers for a session, such as the
// model, the reasoning effort or the permission mode.
type ConfigOption struct {
	ID          string         `json:"id"`
	Name        string         `json:"name"`
	Description string         `json:"description,omitempty"`
	Category    string         `json:"category,omitempty"` // model, thought_level, mode, ...
	Type        string         `json:"type"`
	Value       string         `json:"currentValue"`
	Choices     []ConfigChoice `json:"options,omitempty"`
}

type ConfigChoice struct {
	Value       string `json:"value"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

// Config is the payload of session.config: every option with its current
// value.
type Config struct {
	Options []ConfigOption `json:"options"`
}

// AgentCommand is a slash command the agent accepts at the start of a
// prompt, such as /review.
type AgentCommand struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Hint        string `json:"hint,omitempty"`
}

// PermissionOption is one possible answer to a permission request.
type PermissionOption struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Kind string `json:"kind"` // allow_once, allow_always, reject_once, reject_always
}

// Permission is the payload of permission.requested: the agent wants to use
// a tool and waits until a person picks one of the options.
type Permission struct {
	ID      string             `json:"id"`
	Tool    Tool               `json:"tool"`
	Options []PermissionOption `json:"options"`
}

// Question is the payload of question.requested: the agent asks a person to
// fill in a form. Schema is a flat JSON Schema object; each property is one
// field.
type Question struct {
	ID      string          `json:"id"`
	ToolID  string          `json:"toolId,omitempty"`
	Message string          `json:"message"`
	Schema  json.RawMessage `json:"schema"`
}

// Answer settles a permission request (OptionID) or a question (Action and
// Content). Action is accept, decline or cancel.
type Answer struct {
	OptionID string          `json:"optionId,omitempty"`
	Action   string          `json:"action,omitempty"`
	Content  json.RawMessage `json:"content,omitempty"`
}

// Resolved is the payload of request.resolved. Outcome is answered,
// cancelled (the turn was cancelled) or withdrawn (the agent no longer needs
// the answer, or the sandbox ended).
type Resolved struct {
	ID      string  `json:"id"`
	Outcome string  `json:"outcome"`
	By      string  `json:"by,omitempty"`
	Answer  *Answer `json:"answer,omitempty"`
}

// Image is a picture sent with a prompt, base64-encoded.
type Image struct {
	MimeType string `json:"mimeType"`
	Data     string `json:"data"`
}

// Attachment describes a picture in user.message. The file itself is kept
// with the run's event log under its ID.
type Attachment struct {
	ID       string `json:"id"`
	MimeType string `json:"mimeType"`
	Name     string `json:"name,omitempty"`
	Size     int    `json:"size"`
}

// Port is a port something listens on inside the sandbox. The payload of
// preview.ports lists all of them; the host adds the URL it is published at.
type Port struct {
	Port int    `json:"port"`
	URL  string `json:"url,omitempty"`
	// Command and Dir are how the server on the port was started, as far as
	// the runner can tell, so it can be started again after sleep.
	Command string `json:"command,omitempty"`
	Dir     string `json:"dir,omitempty"`
	// Docker marks a port the sandbox's Docker publishes. Such a port
	// shows only when it answers HTTP, and comes back with the Compose
	// services after sleep.
	Docker bool `json:"docker,omitempty"`
}

// Service is a server the host starts in the sandbox: in service.started
// and service.exited.
type Service struct {
	Port    int    `json:"port"`
	Command string `json:"command"`
	Dir     string `json:"dir,omitempty"`
	// AlreadyRunning, in service.started, means something listened on the
	// port already, so nothing was started.
	AlreadyRunning bool `json:"alreadyRunning,omitempty"`
	// Code and Output, in service.exited: the exit code, -1 when it could
	// not start, and the end of what it printed.
	Code   int    `json:"code,omitempty"`
	Output string `json:"output,omitempty"`
}

// FromServer reports whether the central server may add an event of this
// type to a run's log on its host: what it alone sees happen.
func FromServer(typ string) bool {
	switch typ {
	case GitHubTokenExpired, GitHubTokenRefused, GitHubTokenRenewed:
		return true
	}
	return false
}

// GitHubToken is the payload of the github.token events. It never holds
// the token.
type GitHubToken struct {
	// Kind is installation, personal, oauth or user.
	Kind      string     `json:"kind,omitempty"`
	ExpiresAt *time.Time `json:"expiresAt,omitempty"`
	// Use is what needed the token: fetch, push, pull_request or api.
	Use  string `json:"use,omitempty"`
	Repo string `json:"repo,omitempty"`
	// Status is GitHub's answer when it refused the token: 401 or 403.
	Status  int    `json:"status,omitempty"`
	Message string `json:"message,omitempty"`
	By      string `json:"by,omitempty"`
}

// Reach is a destination off the server's allowlist, as a pattern of the
// allowlist ("example.com", or "example.com:8443" for another port than 80
// and 443): in reach.asked, and with the decision in reach.decided.
type Reach struct {
	Target string `json:"target"`
	// Host and Port, in reach.asked, are those of the refused connection.
	Host string `json:"host,omitempty"`
	Port int    `json:"port,omitempty"`
	// Decision: "run" allows it for this run, "always" put it on the
	// server's allowlist, "no" declined it or took it back.
	Decision string `json:"decision,omitempty"`
	By       string `json:"by,omitempty"`
}

// Compose is the start of a repository's Compose services: in
// compose.started and compose.failed.
type Compose struct {
	File string `json:"file"`
	// EnvFrom is the template the runner copied to the missing .env
	// before the start, such as ".env.example".
	EnvFrom string `json:"envFrom,omitempty"`
	// Services the runner started, in compose.started, and the services
	// it left to the agent: those built from the repository.
	Services []string `json:"services,omitempty"`
	Left     []string `json:"left,omitempty"`
	// Seconds the start took, in compose.started.
	Seconds int `json:"seconds,omitempty"`
	// Output, in compose.failed: the end of what Compose printed.
	Output string `json:"output,omitempty"`
}

// Memory is a sandbox's memory in sandbox.memory: level "high" when it
// uses most of its limit, "ok" when no longer; used and limit in bytes.
type Memory struct {
	Level   string `json:"level"`
	Used    int64  `json:"used"`
	Limit   int64  `json:"limit"`
	Message string `json:"message,omitempty"`
}

// App is the start of a repository's app: in app.started, app.failed,
// app.exited and app.missing.
type App struct {
	// File is the file that says how the app starts, "factory.yml"; empty
	// when the run's known servers were started instead.
	File string `json:"file,omitempty"`
	// Setup and Start are the commands from the file.
	Setup string   `json:"setup,omitempty"`
	Start []string `json:"start,omitempty"`
	// AlreadyRunning, in app.started, means the app's commands still ran,
	// so nothing was started.
	AlreadyRunning bool `json:"alreadyRunning,omitempty"`
	// Seconds the setup took, in app.started.
	Seconds int `json:"seconds,omitempty"`
	// Stage, in app.failed, is what failed: "file" (reading factory.yml),
	// "setup" or "start"; in app.exited Command is the start command that
	// ended.
	Stage   string `json:"stage,omitempty"`
	Command string `json:"command,omitempty"`
	// Code and Output, in app.failed and app.exited: the exit code, -1
	// when it could not run, and the end of what it printed.
	Code   int    `json:"code,omitempty"`
	Output string `json:"output,omitempty"`
	// Stopped, in app.stopped, are the commands of the servers that were
	// ended; Compose says the Compose services were stopped too.
	Stopped []string `json:"stopped,omitempty"`
	Compose bool     `json:"compose,omitempty"`
	// By is "agent" when the agent started the app (app.started) or the
	// stop concerned what the agent started (app.stopped); Reason, in
	// app.stopped, says why it was stopped.
	By     string `json:"by,omitempty"`
	Reason string `json:"reason,omitempty"`
	// Partial, in app.stopped, means only servers the agent started
	// itself were stopped; the app, when it runs, goes on.
	Partial bool `json:"partial,omitempty"`
	// Quiet, in app.missing, means the repository's runs do not ask what
	// to do about it; Repo is the run's repository.
	Quiet bool   `json:"quiet,omitempty"`
	Repo  string `json:"repo,omitempty"`
}

// ForwardPort is where the runner accepts the host's connections to ports
// inside the sandbox. It is not itself listed as a port.
const ForwardPort = 47100

// Command is what the host sends to the runner on stdin, one JSON per line.
type Command struct {
	Type      string            `json:"type"` // start, prompt, cancel, answer, config, service, app, app-stop, app-tidy, session, aside, close
	SessionID string            `json:"sessionId,omitempty"`
	Cwd       string            `json:"cwd,omitempty"`
	Agent     []string          `json:"agent,omitempty"`
	Text      string            `json:"text,omitempty"`
	Images    []Image           `json:"images,omitempty"`    // prompt
	Turn      int               `json:"turn,omitempty"`      // prompt: echoed back in turn.completed or turn.failed
	Config    map[string]string `json:"config,omitempty"`    // start, config, session: option id to value
	RequestID string            `json:"requestId,omitempty"` // answer
	Answer    *Answer           `json:"answer,omitempty"`    // answer
	By        string            `json:"by,omitempty"`        // answer: the person who answered; app: "agent" when the agent asked
	// ForwardKey, in start, lets the host reach the sandbox's ports through
	// ForwardPort. Only the host knows it.
	ForwardKey string `json:"forwardKey,omitempty"`
	// Advisor, in advise, is who reviews; Text is what they read.
	Advisor *Advisor `json:"advisor,omitempty"`
	// Repo, in start, is the repository the work directory is a clone of.
	Repo *repo.Spec `json:"repo,omitempty"`
	// Port, in service, is the port the server listens on; Text is its
	// command line and Cwd its directory.
	Port int `json:"port,omitempty"`
	// Services, in app, are the servers the run knows, started when the
	// repository has no factory.yml.
	Services []Service `json:"services,omitempty"`
	// Aside, in aside, is the question; Text is what the session reads for
	// it, and Preface what a session new to the thread reads first.
	Aside   *Aside `json:"aside,omitempty"`
	Preface string `json:"preface,omitempty"`
	// MCP, in start and session, are the MCP servers the worker's session
	// gets.
	MCP []MCPServer `json:"mcp,omitempty"`
}

// MCPServer is an MCP server of a run by name and address. In a command it
// is where the agent reaches it, the host's gateway. It holds no secret.
type MCPServer struct {
	Name string `json:"name"`
	URL  string `json:"url"`
}

// MCPChange is the payload of mcp.changed: the run's MCP servers from now
// on, without their headers, and who changed them.
type MCPChange struct {
	Servers []MCPServer `json:"servers"`
	By      string      `json:"by,omitempty"`
}

// Aside is a person's question about lines of the code. Thread is the id
// of the thread's first question; a follow-up goes to the same session.
type Aside struct {
	ID     string `json:"id"`
	Thread string `json:"thread"`
	Path   string `json:"path"`
	From   int    `json:"from"`
	To     int    `json:"to"`
	// Side says whether the lines are of the file as it is ("new") or
	// removed ones ("old").
	Side    string `json:"side,omitempty"`
	Lang    string `json:"lang,omitempty"`
	Snippet string `json:"snippet,omitempty"`
	Text    string `json:"text"`
	By      string `json:"by,omitempty"`
}

// AsideAnswer is how an aside was answered, or why it was not.
type AsideAnswer struct {
	ID      string          `json:"id"`
	Thread  string          `json:"thread"`
	Text    string          `json:"text,omitempty"`
	Message string          `json:"message,omitempty"`
	Usage   json.RawMessage `json:"usage,omitempty"`
}

// Advisor is an advisor profile as a run uses it.
type Advisor struct {
	Profile string            `json:"profile"`
	Name    string            `json:"name"`
	Agent   []string          `json:"agent,omitempty"`
	Config  map[string]string `json:"config,omitempty"`
	// Instructions are the advisor role's standing text with the profile's
	// own; they become the advisor's system prompt.
	Instructions string `json:"instructions"`
	// Cadence is "turn" (after every turn) or "end" (after turns a person
	// started); Strictness is relaxed, normal or strict.
	Cadence    string `json:"cadence,omitempty"`
	Strictness string `json:"strictness,omitempty"`
	// SessionID continues the advisor's earlier session.
	SessionID string `json:"sessionId,omitempty"`
}

// Note is one piece of advice: nit, concern or blocker.
type Note struct {
	Severity string `json:"severity"`
	Text     string `json:"text"`
}

// Notes is what the advisor said about a turn.
type Notes struct {
	Turn      int             `json:"turn"`
	Notes     []Note          `json:"notes"`
	Advisor   string          `json:"advisor"` // the profile's name
	SessionID string          `json:"sessionId,omitempty"`
	Usage     json.RawMessage `json:"usage,omitempty"`
	// Text is the advisor's whole answer, for the record.
	Text string `json:"text,omitempty"`
}

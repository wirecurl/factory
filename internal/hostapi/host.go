// Package hostapi is the interface between the central server and a host.
// The host serves it over its link connections; the server calls it with
// Client. Paths are versioned under /v1.
package hostapi

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"factory/internal/event"
	"factory/internal/host"
	"factory/internal/images"
	"factory/internal/inspect"
	"factory/internal/repo"
	"factory/internal/update"
)

var runIDPattern = regexp.MustCompile(`^[0-9a-f-]{1,64}$`)

// Info describes a host at one moment.
type Info struct {
	Name       string         `json:"name"`
	Version    string         `json:"version"`
	OS         string         `json:"os"`
	Arch       string         `json:"arch"`
	CPUs       int            `json:"cpus"`
	MemTotal   uint64         `json:"memTotal"`
	MemFree    uint64         `json:"memFree"`
	DiskFree   uint64         `json:"diskFree"`
	DiskTotal  uint64         `json:"diskTotal"`
	Load1      float64        `json:"load1"`
	Docker     string         `json:"docker"`
	Runtime    string         `json:"runtime"`
	Image      string         `json:"image"`
	ImageReady bool           `json:"imageReady"`
	Sandboxes  int            `json:"sandboxes"`
	Runs       int            `json:"runs"`
	Started    time.Time      `json:"started"`
	Time       time.Time      `json:"time"`
	Egress     *EgressInfo    `json:"egress,omitempty"`
	ImageSync  *images.Sync   `json:"imageSync,omitempty"`
	Update     *update.State  `json:"update,omitempty"`
	Errors     []string       `json:"errors,omitempty"`
	Extra      map[string]any `json:"extra,omitempty"`
	Memory     *Memory        `json:"memory,omitempty"`
}

// EgressInfo is how the host's sandboxes reach the outside.
type EgressInfo struct {
	Problem  string `json:"problem,omitempty"` // why sandboxes have no way out
	Network  string `json:"network"`
	Gateway  string `json:"gateway"`
	Firewall string `json:"firewall"`
	Requests int64  `json:"requests"`
	Denied   int64  `json:"denied"`
	Failed   int64  `json:"failed"`
	Active   int64  `json:"active"`
}

// Host serves the host side.
type Host struct {
	Manager  *host.Manager
	Store    host.Store
	Defaults host.TurnOptions // image, runtime, credentials and limits of new sandboxes
	GC       host.GCOptions
	Name     string
	Version  string
	// Ctx bounds the turns the host starts; they outlive the request.
	Ctx context.Context
	// Status, when set, adds to the host's info, such as its link state.
	Status func() map[string]any
	// Egress, when set, reports on the sandboxes' way out.
	Egress func() *EgressInfo
	// Image reports on the sandbox image; ImageKick checks it now.
	Image     func() images.Sync
	ImageKick func()
	// LoadRepoImage, when set, loads a repository's image from the server.
	LoadRepoImage func(ctx context.Context, name string) error
	// Update reports whether the host runs the server's binary.
	Update func() update.State
	// MemoryReserve is what the machine keeps for itself, not for
	// sandboxes; zero is DefaultReserve.
	MemoryReserve int64

	started time.Time
	once    sync.Once
	subs    subscribers
}

// Changed must be wired to the host store's Changed hook.
func (h *Host) Changed(runID string) { h.subs.mark(runID) }

type apiError struct {
	Error string `json:"error"`
	Code  string `json:"code"`
}

// Error codes that carry meaning across the link.
const (
	CodeNotBusy   = "not_busy"
	CodeNoRequest = "no_request"
	CodeNoPreview = "no_preview"
	CodeAsleep    = "asleep"
	CodeStarting  = "starting"
	CodePort      = "port"
	CodeNotFound  = "not_found"
	CodeConflict  = "conflict"
	CodeBad       = "bad_request"
	CodeOccupied  = "occupied"
	// Refusals of a raw file read, passed on to the API's callers.
	CodeBadPath  = "bad_path"
	CodeNoFile   = "no_file"
	CodeNotFile  = "not_a_file"
	CodeTooLarge = "file_too_large"
)

func reply(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, status int, code string, err error) {
	reply(w, status, apiError{Error: err.Error(), Code: code})
}

func (h *Host) Handler() http.Handler {
	h.once.Do(func() { h.started = time.Now().UTC() })
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/info", h.info)
	mux.HandleFunc("GET /v1/memory", h.getMemory)
	mux.HandleFunc("PUT /v1/settings", h.putSettings)
	mux.HandleFunc("POST /v1/runs/{id}/turns", h.turn)
	mux.HandleFunc("POST /v1/runs/{id}/cancel", h.cancel)
	mux.HandleFunc("POST /v1/runs/{id}/requests/{req}", h.answer)
	mux.HandleFunc("PUT /v1/runs/{id}/config", h.config)
	mux.HandleFunc("POST /v1/runs/{id}/handover", h.handOver)
	mux.HandleFunc("POST /v1/runs/{id}/asides", h.ask)
	mux.HandleFunc("PATCH /v1/runs/{id}", h.update)
	mux.HandleFunc("DELETE /v1/runs/{id}", h.remove)
	mux.HandleFunc("POST /v1/runs/{id}/sandbox", h.wake)
	mux.HandleFunc("DELETE /v1/runs/{id}/sandbox", h.sleep)
	mux.HandleFunc("POST /v1/runs/{id}/app/stop", h.stopApp)
	mux.HandleFunc("POST /v1/runs/{id}/inspect", h.inspect)
	mux.HandleFunc("GET /v1/runs/{id}/raw", h.raw)
	mux.HandleFunc("POST /v1/runs/{id}/git", h.git)
	mux.HandleFunc("PUT /v1/runs/{id}/pull-request", h.pullRequest)
	mux.HandleFunc("GET /v1/runs/{id}/saved/{name}", h.saved)
	mux.HandleFunc("POST /v1/runs/{id}/pushed", h.pushed)
	mux.HandleFunc("POST /v1/runs/{id}/refused", h.refused)
	mux.HandleFunc("POST /v1/runs/{id}/events", h.note)
	mux.HandleFunc("GET /v1/runs/{id}/logs", h.logs)
	mux.HandleFunc("POST /v1/dial/{key}/{port}", h.dial)
	mux.HandleFunc("POST /v1/runs/{id}/terminal", h.terminal)
	mux.HandleFunc("POST /v1/gc", h.gc)
	mux.HandleFunc("POST /v1/sync", h.sync)
	mux.HandleFunc("POST /v1/image", func(w http.ResponseWriter, r *http.Request) {
		if h.ImageKick == nil {
			fail(w, http.StatusNotFound, CodeNotFound, errors.New("this host does not load images from the server"))
			return
		}
		h.ImageKick()
		w.WriteHeader(http.StatusAccepted)
	})
	return mux
}

func runID(w http.ResponseWriter, r *http.Request) (string, bool) {
	id := r.PathValue("id")
	if !runIDPattern.MatchString(id) {
		fail(w, http.StatusBadRequest, CodeBad, errors.New("invalid run id"))
		return "", false
	}
	return id, true
}

func decode(w http.ResponseWriter, r *http.Request, v any, limit int64) bool {
	if err := json.NewDecoder(io.LimitReader(r.Body, limit)).Decode(v); err != nil {
		fail(w, http.StatusBadRequest, CodeBad, err)
		return false
	}
	return true
}

func (h *Host) info(w http.ResponseWriter, r *http.Request) {
	reply(w, http.StatusOK, h.collectInfo(r.Context()))
}

func (h *Host) putSettings(w http.ResponseWriter, r *http.Request) {
	// A server older than the host leaves out settings it does not know.
	set := host.DefaultSettings()
	if !decode(w, r, &set, 1<<16) {
		return
	}
	if err := h.Store.SaveSettings(set); err != nil {
		fail(w, http.StatusBadRequest, CodeBad, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// TurnRequest starts a run (with NewID) or a turn of an existing one.
type TurnRequest struct {
	NewID       string            `json:"newId,omitempty"`
	Prompt      string            `json:"prompt"`
	Images      []host.Upload     `json:"images,omitempty"`
	Owner       string            `json:"owner,omitempty"`
	Config      map[string]string `json:"config,omitempty"`
	IdleTimeout *host.Duration    `json:"idleTimeout,omitempty"`
	Keep        *host.Duration    `json:"keep,omitempty"`
	// Credential and Env come from the server: which credential the run
	// uses, and the placeholders the agent gets for it.
	Credential string            `json:"credential,omitempty"`
	Env        map[string]string `json:"env,omitempty"`
	Profile    string            `json:"profile,omitempty"`
	Roles      map[string]string `json:"roles,omitempty"`
	// Kit replaces the agent's managed files when not null; an empty one
	// removes them, so it is sent even when empty.
	Kit map[string]string `json:"kit"`
	// Advisor, with AdvisorSet, becomes the run's advisor; nil removes it.
	Advisor    *event.Advisor `json:"advisor,omitempty"`
	AdvisorSet bool           `json:"advisorSet,omitempty"`
	// Source, for a new run, is where it came from.
	Source *host.Source `json:"source,omitempty"`
	// Repo, for a new run, is the repository it works in.
	Repo *host.Repo `json:"repo,omitempty"`
	// Image, for a new run, is its repository's image, which the run gets
	// when the host has it; when not, the host loads it for later runs.
	Image string `json:"image,omitempty"`
	// StartApp, for a new run, starts the repository's app whenever its
	// sandbox starts.
	StartApp bool `json:"startApp,omitempty"`
	// AppQuiet, for a new run, keeps it from asking what to do when the
	// repository has no factory.yml.
	AppQuiet bool `json:"appQuiet,omitempty"`
	// Reach, for a new run, are destinations it may reach beyond the
	// server's allowlist.
	Reach []string `json:"reach,omitempty"`
	// MCP replaces the run's MCP servers when not null; an empty list
	// removes them, so it is sent even when empty.
	MCP []host.MCPServer `json:"mcp"`
	// Folder, when not null, is the project whose folder the run's
	// sandboxes get, "" for none.
	Folder *string `json:"folder,omitempty"`
	// NewSession has the worker take the message in a new session.
	NewSession bool `json:"newSession,omitempty"`
	// Standing, for a new run, keeps its work state until it is deleted.
	Standing bool `json:"standing,omitempty"`
}

func (h *Host) turn(w http.ResponseWriter, r *http.Request) {
	id, ok := runID(w, r)
	if !ok {
		return
	}
	var req TurnRequest
	if !decode(w, r, &req, 128<<20) {
		return
	}
	o := h.Defaults
	if req.NewID != "" {
		if req.NewID != id {
			fail(w, http.StatusBadRequest, CodeBad, errors.New("newId must match the run in the path"))
			return
		}
		o.NewID = id
	} else {
		o.RunID = id
	}
	o.Prompt, o.Images, o.Config, o.IdleTimeout, o.Keep = req.Prompt, req.Images, req.Config, req.IdleTimeout, req.Keep
	o.Credential, o.Env, o.Profile, o.Roles, o.Kit = req.Credential, req.Env, req.Profile, req.Roles, req.Kit
	o.Advisor, o.SetAdvisor, o.Source, o.Repo = req.Advisor, req.AdvisorSet, req.Source, req.Repo
	o.StartApp, o.AppQuiet, o.Reach, o.MCP, o.NewSession = req.StartApp, req.AppQuiet, req.Reach, req.MCP, req.NewSession
	o.Standing, o.Folder = req.Standing, req.Folder
	if o.NewID != "" && strings.HasPrefix(req.Image, images.RepoPrefix) {
		if host.ImageExists(r.Context(), req.Image) {
			o.Image = req.Image
		} else if h.LoadRepoImage != nil {
			go func() {
				ctx, cancel := context.WithTimeout(context.WithoutCancel(h.Ctx), 30*time.Minute)
				defer cancel()
				if err := h.LoadRepoImage(ctx, req.Image); err != nil {
					log.Printf("loading %s: %v", req.Image, err)
				}
			}()
		}
	}
	if req.Owner != "" {
		o.Owner = req.Owner
	}
	run, _, err := h.Manager.Prompt(h.Ctx, o)
	if err != nil {
		fail(w, http.StatusConflict, CodeConflict, err)
		return
	}
	reply(w, http.StatusAccepted, run)
}

func (h *Host) cancel(w http.ResponseWriter, r *http.Request) {
	id, ok := runID(w, r)
	if !ok {
		return
	}
	if err := h.Manager.Cancel(id); err != nil {
		fail(w, http.StatusConflict, CodeNotBusy, err)
		return
	}
	w.WriteHeader(http.StatusAccepted)
}

// AnswerRequest settles a request the agent waits on.
type AnswerRequest struct {
	Answer event.Answer `json:"answer"`
	By     string       `json:"by,omitempty"`
}

func (h *Host) answer(w http.ResponseWriter, r *http.Request) {
	id, ok := runID(w, r)
	if !ok {
		return
	}
	var req AnswerRequest
	if !decode(w, r, &req, 1<<20) {
		return
	}
	err := h.Manager.Answer(id, r.PathValue("req"), req.Answer, req.By)
	switch {
	case errors.Is(err, host.ErrNoRequest):
		fail(w, http.StatusNotFound, CodeNoRequest, err)
	case err != nil:
		fail(w, http.StatusBadRequest, CodeBad, err)
	default:
		w.WriteHeader(http.StatusAccepted)
	}
}

func (h *Host) config(w http.ResponseWriter, r *http.Request) {
	id, ok := runID(w, r)
	if !ok {
		return
	}
	var c map[string]string
	if !decode(w, r, &c, 1<<16) {
		return
	}
	run, err := h.Manager.SetConfig(id, c)
	if err != nil {
		fail(w, http.StatusConflict, CodeConflict, err)
		return
	}
	reply(w, http.StatusOK, run)
}

// UpdateRequest changes a run's idle timeout (when SetIdle) and retention.
type UpdateRequest struct {
	SetIdle     bool           `json:"setIdle"`
	IdleTimeout *host.Duration `json:"idleTimeout,omitempty"`
	Keep        *host.Duration `json:"keep,omitempty"`
	// Roles, when not nil, replace the run's agents beside the worker. An
	// empty map turns them all off, so it is sent even when empty.
	Roles map[string]string `json:"roles"`
	// Services, when not nil, replace the run's services.
	Services *[]host.Service `json:"services,omitempty"`
	// SetWakeOnVisit sets WakeOnVisit; nil goes back to the default, which
	// starts the app on a visit.
	SetWakeOnVisit bool  `json:"setWakeOnVisit,omitempty"`
	WakeOnVisit    *bool `json:"wakeOnVisit,omitempty"`
	// StartApp, when set, says whether the app starts with every sandbox.
	StartApp *bool `json:"startApp,omitempty"`
	// App, when set, records an answer to the question about a missing
	// factory.yml.
	App *host.AppDecision `json:"app,omitempty"`
	// Credential, when set, switches the credential of the run's agent.
	Credential *host.CredentialChange `json:"credential,omitempty"`
	// Profile, when set, gives the run's worker another profile.
	Profile *host.ProfileChange `json:"profile,omitempty"`
	// Reach, when set, settles a destination the run asks for.
	Reach *host.ReachDecision `json:"reach,omitempty"`
	// MCP, when set, replaces the run's MCP servers.
	MCP *event.MCPChange `json:"mcp,omitempty"`
	// Standing, when set, makes the run standing or not. It comes before
	// Keep, which may be "never" only for a standing run.
	Standing *host.StandingChange `json:"standing,omitempty"`
}

func (h *Host) update(w http.ResponseWriter, r *http.Request) {
	id, ok := runID(w, r)
	if !ok {
		return
	}
	var req UpdateRequest
	if !decode(w, r, &req, 1<<16) {
		return
	}
	if req.Roles != nil {
		if _, err := h.Manager.SetRoles(id, req.Roles); err != nil {
			fail(w, http.StatusConflict, CodeConflict, err)
			return
		}
	}
	if req.Credential != nil {
		if _, err := h.Manager.SetCredential(id, *req.Credential); err != nil {
			fail(w, http.StatusConflict, CodeConflict, err)
			return
		}
	}
	if req.Profile != nil {
		if _, err := h.Manager.SetProfile(id, *req.Profile); err != nil {
			fail(w, http.StatusConflict, CodeConflict, err)
			return
		}
	}
	if req.Reach != nil {
		if _, err := h.Manager.DecideReach(id, *req.Reach); err != nil {
			fail(w, http.StatusConflict, CodeConflict, err)
			return
		}
	}
	if req.Standing != nil {
		if _, err := h.Manager.SetStanding(id, *req.Standing); err != nil {
			fail(w, http.StatusConflict, CodeConflict, err)
			return
		}
	}
	if req.MCP != nil {
		if _, err := h.Manager.SetMCP(id, *req.MCP); err != nil {
			fail(w, http.StatusConflict, CodeConflict, err)
			return
		}
	}
	if req.App != nil {
		if _, err := h.Manager.DecideApp(id, *req.App); err != nil {
			fail(w, http.StatusConflict, CodeConflict, err)
			return
		}
	}
	if req.Services != nil || req.SetWakeOnVisit || req.StartApp != nil {
		change := host.PreviewChange{Services: req.Services, SetWake: req.SetWakeOnVisit, WakeOnVisit: req.WakeOnVisit, StartApp: req.StartApp}
		if _, err := h.Manager.SetPreview(id, change); err != nil {
			fail(w, http.StatusConflict, CodeConflict, err)
			return
		}
	}
	run, err := h.Manager.Update(id, req.SetIdle, req.IdleTimeout, req.Keep)
	if err != nil {
		fail(w, http.StatusConflict, CodeConflict, err)
		return
	}
	reply(w, http.StatusOK, run)
}

func (h *Host) remove(w http.ResponseWriter, r *http.Request) {
	id, ok := runID(w, r)
	if !ok {
		return
	}
	run, err := h.Manager.Delete(r.Context(), id)
	if err != nil {
		fail(w, http.StatusConflict, CodeConflict, err)
		return
	}
	reply(w, http.StatusOK, run)
}

// WakeRequest optionally carries the run's credential. Services starts the
// run's services in the woken sandbox.
type WakeRequest struct {
	Credential string            `json:"credential,omitempty"`
	Env        map[string]string `json:"env,omitempty"`
	Kit        map[string]string `json:"kit"`
	MCP        []host.MCPServer  `json:"mcp"`
	Folder     *string           `json:"folder,omitempty"`
	Services   bool              `json:"services,omitempty"`
}

// AskRequest puts a question about lines of the code to a session that
// only reads. Like a wake, it may start the sandbox, so the server brings
// the run's credential and kit.
type AskRequest struct {
	WakeRequest
	Aside event.Aside `json:"aside"`
}

func (h *Host) ask(w http.ResponseWriter, r *http.Request) {
	id, ok := runID(w, r)
	if !ok {
		return
	}
	var req AskRequest
	if !decode(w, r, &req, 1<<20) {
		return
	}
	o := h.Defaults
	o.RunID = id
	o.Credential, o.Env, o.Kit, o.MCP, o.Folder = req.Credential, req.Env, req.Kit, req.MCP, req.Folder
	q, err := h.Manager.Ask(h.Ctx, o, req.Aside)
	if err != nil {
		fail(w, http.StatusConflict, CodeConflict, err)
		return
	}
	reply(w, http.StatusAccepted, q)
}

func (h *Host) wake(w http.ResponseWriter, r *http.Request) {
	id, ok := runID(w, r)
	if !ok {
		return
	}
	o := h.Defaults
	o.RunID = id
	// The server may bring the run's credential, as with a turn.
	var req WakeRequest
	if r.ContentLength != 0 {
		if !decode(w, r, &req, 1<<16) {
			return
		}
	}
	o.Credential, o.Env, o.Kit, o.MCP, o.Folder = req.Credential, req.Env, req.Kit, req.MCP, req.Folder
	run, err := h.Manager.Wake(h.Ctx, o)
	if err != nil {
		fail(w, http.StatusConflict, CodeConflict, err)
		return
	}
	if req.Services {
		if err := h.Manager.StartServices(id); err != nil {
			fail(w, http.StatusConflict, CodeConflict, err)
			return
		}
	}
	reply(w, http.StatusOK, run)
}

// handOver has the run's worker go on in a fresh session; ?by= names who
// asked.
func (h *Host) handOver(w http.ResponseWriter, r *http.Request) {
	id, ok := runID(w, r)
	if !ok {
		return
	}
	run, err := h.Manager.HandOver(id, r.URL.Query().Get("by"))
	if err != nil {
		fail(w, http.StatusConflict, CodeConflict, err)
		return
	}
	reply(w, http.StatusAccepted, run)
}

func (h *Host) sleep(w http.ResponseWriter, r *http.Request) {
	id, ok := runID(w, r)
	if !ok {
		return
	}
	reason := r.URL.Query().Get("reason")
	if reason == "" {
		reason = "stopped by request"
	}
	// ifIdle: only when the sandbox is not doing something for someone,
	// as when it sleeps to make room for another.
	if r.URL.Query().Get("ifIdle") != "" {
		if err := h.Manager.SleepIdle(id, reason); err != nil {
			fail(w, http.StatusConflict, CodeOccupied, err)
			return
		}
	} else {
		h.Manager.Stop(id, reason)
	}
	w.WriteHeader(http.StatusNoContent)
}

// stopApp stops the run's app; its sandbox stays awake.
func (h *Host) stopApp(w http.ResponseWriter, r *http.Request) {
	id, ok := runID(w, r)
	if !ok {
		return
	}
	if err := h.Manager.StopApp(id); err != nil {
		fail(w, http.StatusConflict, CodeConflict, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Host) inspect(w http.ResponseWriter, r *http.Request) {
	id, ok := runID(w, r)
	if !ok {
		return
	}
	var args []string
	if !decode(w, r, &args, 1<<16) {
		return
	}
	out, err := h.Manager.Inspect(r.Context(), id, args...)
	if err != nil {
		fail(w, http.StatusConflict, CodeConflict, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(out)
}

// raw serves one file of the run's work state as it is, ?path= below /work.
func (h *Host) raw(w http.ResponseWriter, r *http.Request) {
	id, ok := runID(w, r)
	if !ok {
		return
	}
	b, err := h.Manager.ReadRaw(r.Context(), id, r.URL.Query().Get("path"))
	switch {
	case errors.Is(err, inspect.ErrBadPath), errors.Is(err, inspect.ErrOutside):
		fail(w, http.StatusBadRequest, CodeBadPath, err)
		return
	case errors.Is(err, inspect.ErrNotFile):
		fail(w, http.StatusBadRequest, CodeNotFile, err)
		return
	case errors.Is(err, inspect.ErrNoFile):
		fail(w, http.StatusNotFound, CodeNoFile, err)
		return
	case errors.Is(err, inspect.ErrTooLarge):
		fail(w, http.StatusRequestEntityTooLarge, CodeTooLarge, err)
		return
	case err != nil:
		fail(w, http.StatusConflict, CodeConflict, err)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	_, _ = w.Write(b)
}

// GitRequest commits (with Message) or pushes in the run's live sandbox.
type GitRequest struct {
	Op      string `json:"op"`
	Message string `json:"message,omitempty"`
	By      string `json:"by,omitempty"`
}

func (h *Host) git(w http.ResponseWriter, r *http.Request) {
	id, ok := runID(w, r)
	if !ok {
		return
	}
	var req GitRequest
	if !decode(w, r, &req, 1<<16) {
		return
	}
	res, err := h.Manager.Git(r.Context(), id, req.Op, req.Message, req.By)
	switch {
	case errors.Is(err, host.ErrAsleep):
		fail(w, http.StatusConflict, CodeAsleep, err)
	case err != nil:
		fail(w, http.StatusConflict, CodeConflict, err)
	default:
		reply(w, http.StatusOK, res)
	}
}

func (h *Host) pullRequest(w http.ResponseWriter, r *http.Request) {
	id, ok := runID(w, r)
	if !ok {
		return
	}
	var pr host.PullRequest
	if !decode(w, r, &pr, 1<<16) {
		return
	}
	run, err := h.Manager.SetPullRequest(id, pr)
	if err != nil {
		fail(w, http.StatusConflict, CodeConflict, err)
		return
	}
	reply(w, http.StatusOK, run)
}

// pushed records that the run's branch was pushed from its sandbox.
func (h *Host) pushed(w http.ResponseWriter, r *http.Request) {
	id, ok := runID(w, r)
	if !ok {
		return
	}
	var refs []string
	if !decode(w, r, &refs, 1<<16) {
		return
	}
	if err := h.Manager.NotePush(id, refs); err != nil {
		fail(w, http.StatusConflict, CodeConflict, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// note adds an event the central server saw happen to the run's log.
func (h *Host) note(w http.ResponseWriter, r *http.Request) {
	id, ok := runID(w, r)
	if !ok {
		return
	}
	var e event.Event
	if !decode(w, r, &e, 1<<16) {
		return
	}
	if !event.FromServer(e.Type) {
		fail(w, http.StatusBadRequest, CodeBad, errors.New("the server cannot add "+e.Type+" events"))
		return
	}
	n := event.New(e.Type, e.Data)
	if !e.Time.IsZero() {
		n.Time = e.Time
	}
	if err := h.Manager.Note(id, n); err != nil {
		fail(w, http.StatusConflict, CodeConflict, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// refused records that the run's sandbox was refused a destination off the
// server's allowlist.
func (h *Host) refused(w http.ResponseWriter, r *http.Request) {
	id, ok := runID(w, r)
	if !ok {
		return
	}
	var body struct {
		Target string `json:"target"`
		Port   int    `json:"port"`
	}
	if !decode(w, r, &body, 1<<12) {
		return
	}
	if body.Target == "" {
		fail(w, http.StatusBadRequest, CodeBad, errors.New("no target"))
		return
	}
	if err := h.Manager.NoteRefused(id, body.Target, body.Port); err != nil {
		fail(w, http.StatusConflict, CodeConflict, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// logs serves what the servers of a run's awake sandbox printed, or the
// list of what there is to read.
func (h *Host) logs(w http.ResponseWriter, r *http.Request) {
	id, ok := runID(w, r)
	if !ok {
		return
	}
	b, err := h.Manager.Logs(r.Context(), id, r.URL.Query().Get("source"))
	var pe *host.PortError
	switch {
	case errors.Is(err, host.ErrAsleep), errors.Is(err, host.ErrStarting):
		fail(w, http.StatusServiceUnavailable, CodeAsleep, err)
		return
	case errors.As(err, &pe):
		fail(w, http.StatusNotFound, CodePort, err)
		return
	case err != nil:
		fail(w, http.StatusBadRequest, CodeBad, err)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	_, _ = w.Write(b)
}

// saved serves what was kept of a run's work when its work state went.
func (h *Host) saved(w http.ResponseWriter, r *http.Request) {
	id, ok := runID(w, r)
	if !ok {
		return
	}
	name := r.PathValue("name")
	if name != repo.BundleName && name != repo.PatchName {
		fail(w, http.StatusNotFound, CodeNotFound, errors.New("no such file"))
		return
	}
	f, err := os.Open(filepath.Join(h.Store.SavedDir(id), name))
	if err != nil {
		fail(w, http.StatusNotFound, CodeNotFound, errors.New("nothing of this run's work was kept"))
		return
	}
	defer f.Close()
	w.Header().Set("Content-Type", "application/octet-stream")
	http.ServeContent(w, r, name, time.Time{}, f)
}

// dial connects the request to a port in a sandbox: the request body flows
// to the port, the port's output is the response body.
func (h *Host) dial(w http.ResponseWriter, r *http.Request) {
	port, err := strconv.Atoi(r.PathValue("port"))
	if err != nil {
		fail(w, http.StatusBadRequest, CodeBad, err)
		return
	}
	c, err := h.Manager.DialPort(r.Context(), r.PathValue("key"), port)
	var pe *host.PortError
	switch {
	case errors.Is(err, host.ErrNoPreview):
		fail(w, http.StatusNotFound, CodeNoPreview, err)
		return
	case errors.Is(err, host.ErrAsleep):
		fail(w, http.StatusServiceUnavailable, CodeAsleep, err)
		return
	case errors.Is(err, host.ErrStarting):
		fail(w, http.StatusServiceUnavailable, CodeStarting, err)
		return
	case errors.As(err, &pe):
		fail(w, http.StatusBadGateway, CodePort, err)
		return
	case err != nil:
		fail(w, http.StatusBadGateway, CodeConflict, err)
		return
	}
	stream(w, r, c)
}

// terminal opens a person's shell in a run's sandbox: the request body
// carries the frames, the response body the shell's output. ?by= names
// the person.
func (h *Host) terminal(w http.ResponseWriter, r *http.Request) {
	id, ok := runID(w, r)
	if !ok {
		return
	}
	c, err := h.Manager.Terminal(id, r.URL.Query().Get("by"))
	switch {
	case errors.Is(err, host.ErrAsleep):
		fail(w, http.StatusServiceUnavailable, CodeAsleep, err)
		return
	case errors.Is(err, host.ErrStarting):
		fail(w, http.StatusServiceUnavailable, CodeStarting, err)
		return
	case errors.Is(err, os.ErrNotExist):
		fail(w, http.StatusNotFound, CodeNotFound, err)
		return
	case err != nil:
		fail(w, http.StatusConflict, CodeConflict, err)
		return
	}
	stream(w, r, c)
}

// stream joins a request to a connection: the request body flows into it,
// what comes out is the response body, until it ends.
func stream(w http.ResponseWriter, r *http.Request, c io.ReadWriteCloser) {
	defer c.Close()
	w.WriteHeader(http.StatusOK)
	flusher, _ := w.(http.Flusher)
	if flusher != nil {
		flusher.Flush()
	}
	go func() {
		_, _ = io.Copy(c, r.Body)
		if cw, ok := c.(interface{ CloseWrite() error }); ok {
			_ = cw.CloseWrite()
		} else {
			_ = c.Close()
		}
	}()
	buf := make([]byte, 32<<10)
	for {
		n, err := c.Read(buf)
		if n > 0 {
			if _, werr := w.Write(buf[:n]); werr != nil {
				return
			}
			if flusher != nil {
				flusher.Flush()
			}
		}
		if err != nil {
			return
		}
	}
}

// GCRequest is what the server knows that cleanup needs.
type GCRequest struct {
	// Projects are the projects that exist; null leaves project folders.
	Projects []string `json:"projects"`
}

func (h *Host) gc(w http.ResponseWriter, r *http.Request) {
	o := h.GC
	o.DryRun = r.URL.Query().Get("dryRun") != ""
	var req GCRequest
	if r.ContentLength != 0 && !decode(w, r, &req, 1<<20) {
		return
	}
	if req.Projects != nil {
		o.Projects = make(map[string]bool, len(req.Projects))
		for _, p := range req.Projects {
			o.Projects[p] = true
		}
	}
	actions, err := host.GC(r.Context(), h.Store, o)
	if err != nil {
		fail(w, http.StatusInternalServerError, CodeConflict, err)
		return
	}
	actions = append(actions, h.Manager.PruneEvents(time.Now(), o.DryRun)...)
	if actions == nil {
		actions = []host.Action{}
	}
	reply(w, http.StatusOK, actions)
}

// SyncRequest names, per run, the next event the server needs: one past the
// last it has.
type SyncRequest struct {
	Have map[string]int64 `json:"have"`
}

// SyncItem is one line of the sync stream: a run record, an event, or a
// heartbeat.
type SyncItem struct {
	Type  string       `json:"type"` // run, event, tick
	Run   *host.Run    `json:"run,omitempty"`
	Event *event.Event `json:"event,omitempty"`
	Time  time.Time    `json:"time,omitzero"`
}

// sync streams every run record and every event the server is missing, then
// follows changes as they happen. The run's own files are the queue: what
// the server has not confirmed is sent again on the next sync.
func (h *Host) sync(w http.ResponseWriter, r *http.Request) {
	var req SyncRequest
	if !decode(w, r, &req, 16<<20) {
		return
	}
	flusher, _ := w.(http.Flusher)
	sub := h.subs.add()
	defer h.subs.remove(sub)

	w.Header().Set("Content-Type", "application/x-ndjson")
	w.WriteHeader(http.StatusOK)
	enc := json.NewEncoder(w)
	cursors := map[string]*cursor{}
	sent := map[string]time.Time{} // record versions already sent

	send := func(id string) error {
		run, err := h.Store.Load(id)
		if err != nil {
			return nil // a run being created has no record yet
		}
		if !run.Updated.Equal(sent[id]) {
			if err := enc.Encode(SyncItem{Type: "run", Run: run}); err != nil {
				return err
			}
			sent[id] = run.Updated
		}
		cur := cursors[id]
		if cur == nil {
			cur = &cursor{path: h.Store.EventsPath(id), next: req.Have[id]}
			cursors[id] = cur
		}
		return cur.each(func(e *event.Event) error { return enc.Encode(SyncItem{Type: "event", Event: e}) })
	}

	runs, err := h.Store.List()
	if err != nil {
		return
	}
	for _, run := range runs {
		if err := send(run.ID); err != nil {
			return
		}
	}
	if flusher != nil {
		flusher.Flush()
	}
	tick := time.NewTicker(10 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-h.Ctx.Done():
			return
		case <-tick.C:
			if err := enc.Encode(SyncItem{Type: "tick", Time: time.Now().UTC()}); err != nil {
				return
			}
		case <-sub.signal:
			for _, id := range sub.take() {
				if err := send(id); err != nil {
					return
				}
			}
		}
		if flusher != nil {
			flusher.Flush()
		}
	}
}

// cursor reads a run's event log from where it stopped. A log whose oldest
// events were dropped is a new file; the cursor then reads it from its
// start and passes over what it sent already.
type cursor struct {
	path   string
	next   int64 // the next event to send
	file   os.FileInfo
	offset int64
}

func (c *cursor) each(fn func(*event.Event) error) error {
	f, err := os.Open(c.path)
	if err != nil {
		return nil
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return err
	}
	if c.file != nil && !os.SameFile(c.file, st) {
		c.offset = 0
	}
	c.file = st
	if _, err := f.Seek(c.offset, io.SeekStart); err != nil {
		return err
	}
	br := bufio.NewReaderSize(f, 1<<20)
	for {
		line, err := br.ReadBytes('\n')
		if err != nil {
			return nil // a line without its end is still being written
		}
		c.offset += int64(len(line))
		// What the server has is passed over without reading it whole.
		var head struct {
			Seq int64 `json:"seq"`
		}
		if len(line) <= 1 || json.Unmarshal(line, &head) != nil || head.Seq < c.next {
			continue
		}
		var e event.Event
		if json.Unmarshal(line, &e) != nil {
			continue
		}
		// What the reader needed next is gone.
		e.Truncated = e.Truncated || e.Seq > c.next
		c.next = e.Seq + 1
		if err := fn(&e); err != nil {
			return err
		}
	}
}

// subscribers collect which runs changed for each open sync stream.
type subscribers struct {
	mu   sync.Mutex
	list map[*subscriber]bool
}

type subscriber struct {
	signal chan struct{}
	mu     sync.Mutex
	dirty  map[string]bool
}

func (s *subscribers) add() *subscriber {
	sub := &subscriber{signal: make(chan struct{}, 1), dirty: map[string]bool{}}
	s.mu.Lock()
	if s.list == nil {
		s.list = map[*subscriber]bool{}
	}
	s.list[sub] = true
	s.mu.Unlock()
	return sub
}

func (s *subscribers) remove(sub *subscriber) {
	s.mu.Lock()
	delete(s.list, sub)
	s.mu.Unlock()
}

func (s *subscribers) mark(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for sub := range s.list {
		sub.mu.Lock()
		sub.dirty[id] = true
		sub.mu.Unlock()
		select {
		case sub.signal <- struct{}{}:
		default:
		}
	}
}

func (sub *subscriber) take() []string {
	sub.mu.Lock()
	defer sub.mu.Unlock()
	ids := make([]string, 0, len(sub.dirty))
	for id := range sub.dirty {
		ids = append(ids, id)
	}
	clear(sub.dirty)
	return ids
}

func (h *Host) collectInfo(ctx context.Context) Info {
	in := Info{
		Name: h.Name, Version: h.Version, OS: runtime.GOOS, Arch: runtime.GOARCH, CPUs: runtime.NumCPU(),
		Runtime: h.Defaults.Runtime, Image: h.Defaults.Image, Started: h.started, Time: time.Now().UTC(),
	}
	if h.Image != nil {
		st := h.Image()
		in.ImageSync = &st
	}
	if h.Update != nil {
		st := h.Update()
		in.Update = &st
		switch st.State {
		case "failed", "manual":
			in.Errors = append(in.Errors, "update: "+st.Error)
		}
	}
	readSystem(&in, h.Store.Dir)
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if v, err := host.DockerVersion(ctx); err == nil {
		in.Docker = v
	} else {
		in.Errors = append(in.Errors, "docker: "+err.Error())
	}
	in.ImageReady = host.ImageExists(ctx, h.Defaults.Image)
	if !in.ImageReady {
		in.Errors = append(in.Errors, "the sandbox image "+h.Defaults.Image+" is not on this host")
	}
	in.Sandboxes = h.Manager.LiveCount()
	mem := h.memory()
	in.Memory = &mem
	if runs, err := h.Store.List(); err == nil {
		in.Runs = len(runs)
	}
	if h.Status != nil {
		in.Extra = h.Status()
	}
	if h.Egress != nil {
		in.Egress = h.Egress()
		if in.Egress != nil && in.Egress.Problem != "" {
			in.Errors = append(in.Errors, "sandboxes cannot start, they have no way out: "+in.Egress.Problem)
		} else if in.Egress != nil && in.Egress.Firewall != "active" {
			in.Errors = append(in.Errors, "firewall for sandboxes "+in.Egress.Firewall)
		}
	}
	return in
}

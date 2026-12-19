// Package server exposes the host over HTTP: a JSON API, an event stream per
// run, and a small page to watch and drive runs. The page uses only this API.
//
// People sign in with passkeys; programs use API keys.
package server

import (
	"bufio"
	"bytes"
	"context"
	"embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"maps"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"factory/internal/auth"
	"factory/internal/egress"
	"factory/internal/event"
	"factory/internal/fleet"
	"factory/internal/hooks"
	"factory/internal/host"
	"factory/internal/hostapi"
	"factory/internal/images"
	"factory/internal/inspect"
	"factory/internal/library"
	"factory/internal/link"
	"factory/internal/meter"
	"factory/internal/profile"
	"factory/internal/project"
	"factory/internal/update"
	"factory/internal/vault"
)

// The web interface is built from web/ into ui/dist (make ui). Without a
// build the server still runs and says how to get one.
//
//go:embed all:ui
var uiFiles embed.FS

var uiFS = func() fs.FS { sub, _ := fs.Sub(uiFiles, "ui/dist"); return sub }()

var runIDPattern = regexp.MustCompile(`^[0-9a-f-]{1,64}$`)

var attachmentPattern = regexp.MustCompile(`^[0-9a-f]{64}\.(png|jpg|gif|webp)$`)

// Limits for pictures sent with a prompt. The agent's API takes up to 5 MB
// per picture; the web interface scales larger ones down before sending.
const (
	maxImages     = 10
	maxImageBytes = 5 << 20
)

type Server struct {
	Fleet *fleet.Fleet
	Store host.Store // the central copy of runs and events
	// Ctx ends the server's streams on shutdown.
	Ctx context.Context
	// Config holds what can change while the server runs.
	Config *ConfigStore
	// Info describes the server for the settings page.
	Info ServerInfo
	// Vault keeps the credentials, Egress lends them out.
	Vault  *vault.Vault
	Egress *egress.Exit
	// Meter counts the tokens runs used through the egress, and what they
	// cost.
	Meter *meter.Ledger
	// Profiles are the agent profiles new runs start from.
	Profiles *profile.Store
	// Library holds skills, helpers and the roles' standing instructions.
	Library *library.Store
	// Projects are the workspaces runs belong to; nil: none, every run
	// stands alone.
	Projects *project.Store
	// Web runs Factory's own HTTPS; nil when it does not.
	Web *Web
	// Auth is who may use the server. Without it, everyone may: only for
	// tests.
	Auth *auth.Passkeys
	// Images builds the sandbox image and hands it out to hosts.
	Images *images.Server
	// Repos builds repositories' images.
	Repos *images.Repos
	// Hooks tells other systems about runs.
	Hooks *hooks.Store
	// Updates follows Factory's releases and updates the server; nil
	// when it does not look for them.
	Updates *update.Releases
	// GitHubAPI overrides GitHub's API address, for tests.
	GitHubAPI string

	mux   *http.ServeMux
	git   gitState
	links linkState
	keys  keyState
}

// ServerInfo is what the settings page shows about the server's setup that
// comes from the command line.
type ServerInfo struct {
	Version       string `json:"version"`
	APIAddr       string `json:"apiAddr"`
	LinkListen    string `json:"linkListen"`
	CAFingerprint string `json:"caFingerprint"`
	PreviewAddr   string `json:"previewAddr,omitempty"`
	DataDir       string `json:"dataDir"`
	BinarySum     string `json:"binarySum"`
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /", serveUI)
	mux.HandleFunc("GET /docs/", serveDocs)
	mux.Handle("GET /docs", http.RedirectHandler("/docs/", http.StatusMovedPermanently))
	mux.HandleFunc("GET /api/", func(w http.ResponseWriter, r *http.Request) { fail(w, http.StatusNotFound, "no such endpoint") })
	mux.HandleFunc("GET /api/agent", s.getAgent)
	mux.HandleFunc("GET /api/runs", s.listRuns)
	mux.HandleFunc("GET /api/projects", s.withProjects(s.listProjects))
	mux.HandleFunc("POST /api/projects", s.withProjects(s.createProject))
	mux.HandleFunc("GET /api/projects/{id}", s.withProjects(s.getProject))
	mux.HandleFunc("PATCH /api/projects/{id}", s.withProjects(s.updateProject))
	mux.HandleFunc("DELETE /api/projects/{id}", s.withProjects(s.deleteProject))
	mux.HandleFunc("GET /api/runs/{id}", s.seen(s.getRun))
	mux.HandleFunc("POST /api/runs/{id}/cancel", s.seen(s.cancelTurn))
	mux.HandleFunc("POST /api/runs/{id}/requests/{req}", s.seen(s.answerRequest))
	mux.HandleFunc("PUT /api/runs/{id}/config", s.seen(s.putConfig))
	mux.HandleFunc("POST /api/runs/{id}/handover", s.seen(s.handOver))
	mux.HandleFunc("POST /api/runs/{id}/asides", s.seen(s.ask))
	mux.HandleFunc("GET /api/runs/{id}/files", s.seen(s.listFiles))
	mux.HandleFunc("GET /api/runs/{id}/files/{path...}", s.seen(s.readFile))
	mux.HandleFunc("GET /api/runs/{id}/diff", s.seen(s.diff))
	mux.HandleFunc("GET /api/runs/{id}/usage", s.seen(s.runUsage))
	mux.HandleFunc("GET /api/runs/{id}/attachments/{name}", s.seen(s.getAttachment))
	mux.HandleFunc("POST /api/runs", s.startTurn)
	mux.HandleFunc("POST /api/runs/{id}/turns", s.seen(s.startTurn))
	mux.HandleFunc("PATCH /api/runs/{id}", s.seen(s.updateRun))
	mux.HandleFunc("POST /api/runs/{id}/reach", s.seen(s.decideReach))
	mux.HandleFunc("POST /api/runs/{id}/app", s.seen(s.decideApp))
	mux.HandleFunc("POST /api/runs/{id}/app/stop", s.seen(s.stopApp))
	mux.HandleFunc("GET /api/runs/{id}/logs", s.seen(s.runLogs))
	mux.HandleFunc("GET /api/runs/{id}/links", s.seen(s.runLinks))
	mux.HandleFunc("GET /api/links", s.getLinks)
	mux.HandleFunc("GET /api/images/repos", s.listSetups)
	mux.HandleFunc("GET /api/images/repos/{owner}/{name}", s.getSetup)
	mux.HandleFunc("PUT /api/images/repos/{owner}/{name}", s.putSetup)
	mux.HandleFunc("POST /api/images/repos/{owner}/{name}/build", s.buildSetup)
	mux.HandleFunc("DELETE /api/images/repos/{owner}/{name}", s.deleteSetup)
	mux.HandleFunc("DELETE /api/runs/{id}", s.seen(s.deleteRun))
	mux.HandleFunc("POST /api/runs/{id}/sandbox", s.seen(s.wakeSandbox))
	mux.HandleFunc("DELETE /api/runs/{id}/sandbox", s.seen(s.stopSandbox))
	mux.HandleFunc("POST /api/previews/{key}/{port}/wake", s.wakePreview)
	mux.HandleFunc("GET /api/settings", s.getSettings)
	mux.HandleFunc("PUT /api/settings", s.putSettings)
	mux.HandleFunc("GET /api/runs/{id}/events", s.seen(s.streamEvents))
	mux.HandleFunc("GET /api/runs/{id}/terminal", s.seen(s.openTerminal))
	mux.HandleFunc("POST /api/gc", s.runGC)
	mux.HandleFunc("GET /api/server", s.getServer)
	mux.HandleFunc("PUT /api/server/config", s.putConfigServer)
	mux.HandleFunc("GET /api/images", s.getImages)
	mux.HandleFunc("POST /api/images/build", s.buildImage)
	mux.HandleFunc("POST /api/hosts/{id}/image", s.syncHostImage)
	mux.HandleFunc("GET /api/domains", s.getDomains)
	mux.HandleFunc("PUT /api/domains", s.putDomains)
	mux.HandleFunc("POST /api/domains/check", s.checkDomains)
	mux.HandleFunc("GET /api/hosts", s.listHosts)
	mux.HandleFunc("GET /api/hosts/stream", s.streamHosts)
	mux.HandleFunc("GET /api/hosts/log", s.hostLog)
	mux.HandleFunc("GET /api/hosts/tokens", s.listTokens)
	mux.HandleFunc("POST /api/hosts/tokens", s.newToken)
	mux.HandleFunc("DELETE /api/hosts/tokens/{hash}", s.revokeToken)
	mux.HandleFunc("DELETE /api/hosts/{id}", s.removeHost)
	mux.HandleFunc("GET /api/credentials", s.listCredentials)
	if s.Vault != nil {
		mux.HandleFunc("POST /api/credentials", s.addCredential)
		mux.HandleFunc("PATCH /api/credentials/{id}", s.updateCredential)
		mux.HandleFunc("DELETE /api/credentials/{id}", s.removeCredential)
		mux.HandleFunc("POST /api/credentials/{id}/check", s.checkCredential)
	}
	mux.HandleFunc("GET /api/profiles", s.listProfiles)
	mux.HandleFunc("POST /api/profiles", s.putProfile)
	mux.HandleFunc("PUT /api/profiles/{id}", s.putProfile)
	mux.HandleFunc("PUT /api/profiles/roles/{role}", s.putRole)
	mux.HandleFunc("DELETE /api/profiles/{id}", s.removeProfile)
	if s.Library != nil {
		mux.HandleFunc("GET /api/library", s.getLibrary)
		mux.HandleFunc("POST /api/library/skills", s.putSkill)
		mux.HandleFunc("PUT /api/library/skills/{id}", s.putSkill)
		mux.HandleFunc("POST /api/library/helpers", s.putHelper)
		mux.HandleFunc("PUT /api/library/helpers/{id}", s.putHelper)
		mux.HandleFunc("POST /api/library/{id}/reset", s.resetLibraryEntry)
		mux.HandleFunc("POST /api/profiles/{id}/reset", s.resetProfile)
		mux.HandleFunc("DELETE /api/library/{id}", s.removeLibraryEntry)
		mux.HandleFunc("PUT /api/library/roles/{role}", s.putRoleText)
	}
	mux.HandleFunc("GET /api/git", s.getGit)
	mux.HandleFunc("PUT /api/git", s.putGit)
	mux.HandleFunc("GET /api/git/repos", s.listRepos)
	mux.HandleFunc("GET /api/git/repos/{owner}/{name}/issues", s.listIssues)
	mux.HandleFunc("GET /api/runs/{id}/git", s.seen(s.runGit))
	mux.HandleFunc("POST /api/runs/{id}/git/commit", s.seen(s.gitOp("commit")))
	mux.HandleFunc("POST /api/runs/{id}/git/push", s.seen(s.gitOp("push")))
	mux.HandleFunc("POST /api/runs/{id}/pull-request", s.seen(s.openPull))
	mux.HandleFunc("PUT /api/runs/{id}/github-token", s.seen(s.putGitHubToken))
	mux.HandleFunc("PUT /api/runs/{id}/mcp", s.seen(s.putMCP))
	mux.HandleFunc("GET /api/runs/{id}/saved/{name}", s.seen(s.getSaved))
	mux.HandleFunc("GET /api/egress", s.getEgress)
	mux.HandleFunc("PUT /api/egress/policy", s.putEgressPolicy)
	mux.HandleFunc("POST /mcp", s.mcp)
	mux.HandleFunc("GET /mcp", s.mcp)
	mux.HandleFunc("DELETE /mcp", s.mcp)
	if s.Hooks != nil {
		mux.HandleFunc("GET /api/webhooks", s.listHooks)
		mux.HandleFunc("POST /api/webhooks", s.addHook)
		mux.HandleFunc("PATCH /api/webhooks/{id}", s.updateHook)
		mux.HandleFunc("DELETE /api/webhooks/{id}", s.removeHook)
		mux.HandleFunc("POST /api/webhooks/{id}/test", s.testHook)
	}
	mux.HandleFunc("GET /api/version", s.getVersion)
	mux.HandleFunc("GET /api/update", s.getUpdate)
	mux.HandleFunc("POST /api/update/check", s.checkUpdate)
	mux.HandleFunc("POST /api/update", s.startUpdate)
	s.authRoutes(mux)
	s.mux = mux
	return withBuild(uiBuild(), s.guard(mux))
}

// status maps an error from the fleet or a host to an HTTP status.
func status(err error) int {
	var full *fleet.FullError
	if errors.As(err, &full) {
		return http.StatusServiceUnavailable
	}
	var off *fleet.OfflineError
	var re *hostapi.RemoteError
	var ue *url.Error
	switch {
	case errors.Is(err, fleet.ErrNoRun), errors.Is(err, host.ErrNoRequest):
		return http.StatusNotFound
	case errors.As(err, &off), errors.Is(err, fleet.ErrNoHost), errors.Is(err, link.ErrOffline):
		return http.StatusServiceUnavailable
	case errors.As(err, &ue):
		// The request did not get through to the host: its connection just
		// went, or is going.
		return http.StatusServiceUnavailable
	case errors.As(err, &re) && re.Status == http.StatusBadRequest:
		return http.StatusBadRequest
	case errors.As(err, new(*NotLentError)):
		return http.StatusForbidden
	}
	return http.StatusConflict
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

// failErr answers with what went wrong. When no host has room, the answer
// says so with the code host_full and when to try again, also in
// Retry-After.
func failErr(w http.ResponseWriter, err error) {
	var full *fleet.FullError
	if errors.As(err, &full) {
		secs := int(full.RetryAfter().Seconds())
		w.Header().Set("Retry-After", strconv.Itoa(secs))
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": err.Error(), "code": "host_full", "retryAfter": secs})
		return
	}
	failCode(w, status(err), err)
}

// failCode answers with err and status, and with err's code when it is a
// TokenError.
func failCode(w http.ResponseWriter, status int, err error) {
	var te *TokenError
	if errors.As(err, &te) {
		writeJSON(w, status, map[string]string{"error": err.Error(), "code": te.Code})
		return
	}
	fail(w, status, err.Error())
}

// listRuns lists the runs of the person asking and those shared with them,
// newest first; with ?scope=all every run on the server, for admins.
func (s *Server) listRuns(w http.ResponseWriter, r *http.Request) {
	var all bool
	switch r.URL.Query().Get("scope") {
	case "", "mine":
	case "all":
		if !s.admin(r) {
			fail(w, http.StatusForbidden, "only admins list every run")
			return
		}
		all = true
	default:
		fail(w, http.StatusBadRequest, `scope must be "mine" or "all"`)
		return
	}
	runs, err := s.Store.List()
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	out := []*host.Run{}
	for _, run := range runs {
		if all || s.listed(r, run) {
			s.decorate(run)
			out = append(out, run)
		}
	}
	slices.Reverse(out) // the store lists them oldest first
	writeJSON(w, http.StatusOK, out)
}

// startTurn starts a new run (POST /api/runs) or the next turn of an
// existing one (POST /api/runs/{id}/turns). It answers as soon as the turn
// has begun; progress comes through the event stream.
func (s *Server) startTurn(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Prompt      string            `json:"prompt"`
		Images      []imageUpload     `json:"images"`
		Owner       string            `json:"owner"`
		Host        string            `json:"host"`
		IdleTimeout *string           `json:"idleTimeout"`
		Keep        *string           `json:"keep"`
		Config      map[string]string `json:"config"`
		// For a new run: the agent profile to start from, and a credential
		// other than the profile's.
		Profile    string `json:"profile"`
		Credential string `json:"credential"`
		// Roles turns the agents beside the worker on (profile id) or off
		// (""); roles not named follow their setting.
		Roles map[string]string `json:"roles"`
		// Source, for a new run, says where it came from, such as a ticket.
		Source *host.Source `json:"source"`
		// Repo, for a new run, is a GitHub repository to work in (owner/name
		// or its address), Base the branch to start from.
		Repo string `json:"repo"`
		Base string `json:"base"`
		// App, for a new run, starts the repository's app whenever the
		// run's sandbox starts, as its factory.yml says.
		App bool `json:"app"`
		// GitHub, for a new run in a repository, is a token of its own for
		// all its GitHub access instead of the server's.
		GitHub *GitHubTokenRequest `json:"github"`
		// Reach, for a new run, are destinations it may reach beyond the
		// server's allowlist.
		Reach []string `json:"reach"`
		// MCP, for a new run, are MCP servers its worker gets, with headers
		// the egress adds to their requests.
		MCP []vault.MCPServer `json:"mcp"`
		// Session "new", for a message, has the worker take it in a new
		// session.
		Session string `json:"session"`
		// Standing, for a new run, keeps its work state until it is deleted.
		Standing bool `json:"standing"`
		// Project, for a new run, is the project it belongs to, whose
		// repository and defaults it starts from unless it names its own;
		// Visibility says who sees it, by default as the project says.
		Project    string             `json:"project"`
		Visibility project.Visibility `json:"visibility"`
	}
	err := json.NewDecoder(http.MaxBytesReader(w, r.Body, (maxImages*maxImageBytes*4/3)+(1<<20))).Decode(&body)
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		fail(w, http.StatusRequestEntityTooLarge, "the message is too large")
		return
	}
	if err != nil || (body.Prompt == "" && len(body.Images) == 0) {
		fail(w, http.StatusBadRequest, "body must be JSON with a prompt or pictures")
		return
	}
	caller := body.Owner
	if u, ok := UserFrom(r.Context()); ok {
		body.Owner = u.Name // a signed-in person triggers the run, whatever the body says
		caller = u.ID
	}
	key := r.Header.Get("Idempotency-Key")
	switch {
	case key != "" && r.PathValue("id") != "":
		fail(w, http.StatusBadRequest, "an Idempotency-Key is for starting a run")
		return
	case len(key) > maxIdempotencyKey:
		fail(w, http.StatusBadRequest, fmt.Sprintf("the Idempotency-Key is longer than %d characters", maxIdempotencyKey))
		return
	}
	req := hostapi.TurnRequest{Prompt: body.Prompt, Config: body.Config, Owner: body.Owner, Credential: body.Credential}
	if r.PathValue("id") == "" {
		req.StartApp = body.App
	}
	if body.Source != nil && body.Source.Name != "" {
		src := *body.Source
		if len(src.Name) > 80 || len(src.Ref) > 120 || len(src.URL) > 2000 {
			fail(w, http.StatusBadRequest, "source: name, ref or url is too long")
			return
		}
		req.Source = &src
	}
	if req.Images, err = decodeImages(body.Images); err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	id := r.PathValue("id")
	if id != "" && !runIDPattern.MatchString(id) {
		fail(w, http.StatusBadRequest, "invalid run id")
		return
	}
	if id == "" && body.Owner == "" {
		fail(w, http.StatusBadRequest, "a new run needs an owner: the person who triggers it")
		return
	}
	// The project's choices fill in what the body leaves out; the body
	// stays as sent, since an Idempotency-Key is checked against it.
	repoName, base, profileID, hostID := body.Repo, body.Base, body.Profile, body.Host
	var place project.RunInfo
	if body.Project != "" || body.Visibility != "" {
		if id != "" {
			fail(w, http.StatusBadRequest, "project and visibility are for a new run; move a run with PATCH /api/runs/{id}")
			return
		}
		var p *project.Project
		if place, p, err = s.placeRun(r, body.Project, body.Visibility); err != nil {
			fail(w, http.StatusBadRequest, err.Error())
			return
		}
		if p != nil {
			if strings.TrimSpace(repoName) == "" && p.Repo != nil {
				repoName = p.Repo.Name
				if base == "" {
					base = p.Repo.Base
				}
			}
			// A default removed since gives way to the server's.
			if profileID == "" && p.Defaults.Profile != "" && s.workerProfile(p.Defaults.Profile) {
				profileID = p.Defaults.Profile
			}
			if hostID == "" && p.Defaults.Host != "" && s.knownHost(p.Defaults.Host) {
				hostID = p.Defaults.Host
			}
		}
	}
	if len(body.Reach) > 0 {
		if id != "" {
			fail(w, http.StatusBadRequest, "reach is for a new run; allow a destination for a run with POST /api/runs/{id}/reach")
			return
		}
		if req.Reach, err = egress.RunPatterns(body.Reach); err != nil {
			fail(w, http.StatusBadRequest, "reach: "+err.Error())
			return
		}
	}
	switch {
	case body.Session == "":
	case body.Session != "new":
		fail(w, http.StatusBadRequest, `session: "new" or nothing`)
		return
	case id == "":
		fail(w, http.StatusBadRequest, "session is for a message to a run; a new run starts with a new session anyway")
		return
	default:
		req.NewSession = true
	}
	if body.MCP != nil {
		if id != "" {
			fail(w, http.StatusBadRequest, "mcp is for a new run; replace a run's MCP servers with PUT /api/runs/{id}/mcp")
			return
		}
		if body.MCP, err = s.checkMCP(body.MCP); err != nil {
			fail(w, http.StatusBadRequest, "mcp: "+err.Error())
			return
		}
	}
	if body.GitHub != nil {
		switch {
		case id != "":
			fail(w, http.StatusBadRequest, "github is for a new run; renew a run's token with PUT /api/runs/{id}/github-token")
			return
		case strings.TrimSpace(repoName) == "":
			fail(w, http.StatusBadRequest, "github needs a repo for the token to work in")
			return
		case s.Vault == nil:
			fail(w, http.StatusBadRequest, "this server keeps no credentials, so it cannot keep a GitHub token")
			return
		}
		if body.GitHub.Author != nil {
			a, err := checkAuthor(*body.GitHub.Author)
			if err != nil {
				fail(w, http.StatusBadRequest, "github: "+err.Error())
				return
			}
			body.GitHub.Author = &a
		}
	}
	if id == "" && strings.TrimSpace(repoName) != "" {
		if req.Repo, err = s.newRepo(r.Context(), repoName, base, body.GitHub); err != nil {
			failCode(w, gitHubStatus(err, http.StatusBadRequest), err)
			return
		}
		req.Image = s.repoImage(r.Context(), req.Repo.Name)
		req.AppQuiet = s.Config.Get().AppQuiet[strings.ToLower(req.Repo.Name)]
	}
	if id == "" && s.Profiles != nil {
		var mine map[string]string
		profileID, mine = s.personalDefaults(r, profileID)
		p, err := s.Profiles.Pick(profileID, profile.Worker)
		if err != nil {
			fail(w, http.StatusBadRequest, err.Error())
			return
		}
		// The profile's options, the person's on top, and what the caller
		// picked on top of those.
		cfg := maps.Clone(p.Config)
		if cfg == nil {
			cfg = map[string]string{}
		}
		maps.Copy(cfg, mine)
		maps.Copy(cfg, body.Config)
		req.Config, req.Profile = cfg, p.ID
		if req.Credential == "" {
			req.Credential = p.Credential
		}
		if req.Roles, err = s.Profiles.Join(body.Roles); err != nil {
			fail(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	if s.Vault != nil {
		owner, had := body.Owner, ""
		if id != "" {
			if run, err := s.Store.Load(id); err == nil {
				owner, had = run.Owner, run.Credential
			}
		}
		if body.Credential != "" {
			if _, err := s.lendable(body.Credential, owner); err != nil {
				fail(w, lendStatus(err), err.Error())
				return
			}
		} else if _, err := s.lendable(req.Credential, owner); err != nil {
			// The profile's credential gives way when it is gone or not
			// the person's to use.
			req.Credential = ""
		}
		want := req.Credential
		if want == "" {
			want = had
		}
		// Refused here, a run does not start or take a message only to
		// fail at the agent's first request.
		if _, err := s.lend(owner, want); errors.As(err, new(*NotLentError)) {
			fail(w, http.StatusForbidden, err.Error())
			return
		}
	}
	if _, req.IdleTimeout, err = optionalDuration(body.IdleTimeout); err != nil {
		fail(w, http.StatusBadRequest, "idleTimeout: "+err.Error())
		return
	}
	if _, req.Keep, err = optionalDuration(body.Keep); err != nil {
		fail(w, http.StatusBadRequest, "keep: "+err.Error())
		return
	}
	if body.Standing && id != "" {
		fail(w, http.StatusBadRequest, "standing is for a new run; change a run with PATCH /api/runs/{id}")
		return
	}
	if req.Keep != nil && *req.Keep == host.Never && !body.Standing && !s.stands(id) {
		fail(w, http.StatusBadRequest, errKeepNever)
		return
	}
	req.Standing = body.Standing
	var claim *keyClaim
	if key != "" {
		if claim = s.claimKey(w, caller, key, requestHash(body)); claim == nil {
			return
		}
		defer claim.unlock()
		req.NewID = claim.runID
	}
	// The run's token, MCP servers and project are kept before it starts:
	// its first sandbox clones with the token, and its first session gets
	// the servers and the project's instructions.
	if req.NewID == "" && (body.GitHub != nil || len(body.MCP) > 0 || place.Project != "") {
		req.NewID = host.NewRunID()
	}
	if place.Project != "" {
		if err := s.Projects.SetRun(req.NewID, place); err != nil {
			claim.drop()
			fail(w, http.StatusInternalServerError, "project: "+err.Error())
			return
		}
	}
	if body.GitHub != nil {
		if _, err := s.Vault.SetRunToken(req.NewID, body.GitHub.Token, body.GitHub.ExpiresAt); err != nil {
			s.forgetRunProject(req.NewID)
			claim.drop()
			fail(w, http.StatusBadRequest, "github: "+err.Error())
			return
		}
	}
	if len(body.MCP) > 0 {
		if err := s.Vault.SetRunMCP(req.NewID, body.MCP); err != nil {
			_ = s.Vault.RemoveRunToken(req.NewID)
			s.forgetRunProject(req.NewID)
			claim.drop()
			fail(w, http.StatusInternalServerError, "mcp: "+err.Error())
			return
		}
	}
	// The turn outlives this request; its outcome is in the event stream.
	var run host.Run
	if id == "" {
		run, err = s.Fleet.Start(r.Context(), hostID, req)
		if err != nil && req.NewID != "" {
			s.forgetRunSecrets(req.NewID)
			s.forgetRunProject(req.NewID)
		}
	} else {
		run, err = s.Fleet.Send(r.Context(), id, req)
	}
	if err != nil {
		failErr(w, err)
		return
	}
	s.decorate(&run)
	writeJSON(w, http.StatusAccepted, run)
}

type imageUpload struct {
	Name     string `json:"name"`
	MimeType string `json:"mimeType"`
	Data     string `json:"data"` // base64, or a data: URL
}

// decodeImages checks pictures sent with a prompt. Their type is taken from
// their content, not from what the client says.
func decodeImages(in []imageUpload) ([]host.Upload, error) {
	if len(in) > maxImages {
		return nil, fmt.Errorf("at most %d pictures per message", maxImages)
	}
	var out []host.Upload
	for i, img := range in {
		data := img.Data
		if strings.HasPrefix(data, "data:") {
			if j := strings.Index(data, ","); j >= 0 {
				data = data[j+1:]
			}
		}
		b, err := base64.StdEncoding.DecodeString(data)
		if err != nil {
			return nil, fmt.Errorf("picture %d is not valid base64", i+1)
		}
		if len(b) > maxImageBytes {
			return nil, fmt.Errorf("picture %d is larger than %d MB", i+1, maxImageBytes>>20)
		}
		typ := http.DetectContentType(b)
		if _, ok := host.ImageTypes[typ]; !ok {
			return nil, fmt.Errorf("picture %d is %s; PNG, JPEG, GIF and WebP are supported", i+1, typ)
		}
		name := ""
		if img.Name != "" {
			name = path.Base(img.Name)
		}
		out = append(out, host.Upload{MimeType: typ, Name: name, Data: b})
	}
	return out, nil
}

// getAttachment serves a picture that was sent to the run.
func (s *Server) getAttachment(w http.ResponseWriter, r *http.Request) {
	id, ok := s.runID(w, r)
	if !ok {
		return
	}
	name := r.PathValue("name")
	if !attachmentPattern.MatchString(name) {
		fail(w, http.StatusNotFound, "no such attachment")
		return
	}
	f, err := os.Open(s.Store.AttachmentPath(id, name))
	if err != nil {
		fail(w, http.StatusNotFound, "no such attachment")
		return
	}
	defer f.Close()
	for typ, ext := range host.ImageTypes {
		if strings.HasSuffix(name, "."+ext) {
			w.Header().Set("Content-Type", typ)
		}
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
	http.ServeContent(w, r, "", time.Time{}, f)
}

// stopSandbox ends a run's warm sandbox now instead of waiting for the idle
// timeout. The run keeps its work state.
func (s *Server) stopSandbox(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !runIDPattern.MatchString(id) {
		fail(w, http.StatusBadRequest, "invalid run id")
		return
	}
	if err := s.Fleet.Sleep(r.Context(), id); err != nil {
		failErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// stopApp stops the run's app: its servers end and its Compose services
// stop, while the sandbox and the agent go on. It answers at once; the
// run's events tell when it is done.
func (s *Server) stopApp(w http.ResponseWriter, r *http.Request) {
	id, ok := s.runID(w, r)
	if !ok {
		return
	}
	if err := s.Fleet.StopApp(r.Context(), id); err != nil {
		failErr(w, err)
		return
	}
	w.WriteHeader(http.StatusAccepted)
}

// streamEvents sends a run's event log as server-sent events and then
// follows it. A client resumes with ?after=<seq> or the Last-Event-ID header
// and receives exactly the events it has not seen.
func (s *Server) streamEvents(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !runIDPattern.MatchString(id) {
		fail(w, http.StatusBadRequest, "invalid run id")
		return
	}
	if _, err := s.Store.Load(id); err != nil {
		fail(w, http.StatusNotFound, "no such run")
		return
	}
	after := int64(-1)
	for _, v := range []string{r.Header.Get("Last-Event-ID"), r.URL.Query().Get("after")} {
		if n, err := strconv.ParseInt(v, 10, 64); err == nil {
			after = n
		}
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		fail(w, http.StatusInternalServerError, "streaming not supported")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusOK)
	flusher.Flush()

	// The log file is the single source of truth, so the stream follows the
	// file. Polling is good enough for one machine; a broadcaster replaces it
	// once the server and hosts are separate processes.
	var f *os.File
	defer func() {
		if f != nil {
			f.Close()
		}
	}()
	var br *bufio.Reader
	var partial []byte
	first := true
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	for {
		if f == nil {
			if opened, err := os.Open(s.Store.EventsPath(id)); err == nil {
				f, br = opened, bufio.NewReaderSize(opened, 1<<20)
			}
		}
		sent := false
		for f != nil {
			chunk, err := br.ReadBytes('\n')
			partial = append(partial, chunk...)
			if err != nil {
				break // incomplete line stays in partial until the rest is written
			}
			line := partial[:len(partial)-1]
			var head struct {
				Seq       int64 `json:"seq"`
				Truncated bool  `json:"truncated"`
			}
			if json.Unmarshal(line, &head) == nil && head.Seq > after {
				// The events the reader asked for start before the oldest
				// kept: it learns so with the first one it gets.
				if first && head.Seq > after+1 && !head.Truncated && line[0] == '{' {
					line = append([]byte(`{"truncated":true,`), line[1:]...)
				}
				_, _ = w.Write([]byte("id: " + strconv.FormatInt(head.Seq, 10) + "\ndata: "))
				_, _ = w.Write(line)
				_, _ = w.Write([]byte("\n\n"))
				after, sent, first = head.Seq, true, false
			}
			partial = partial[:0]
		}
		if sent {
			flusher.Flush()
		} else if f != nil && replaced(f, s.Store.EventsPath(id)) {
			// The oldest events were dropped into a new file; go on in it
			// after the last event sent.
			f.Close()
			f, br, partial = nil, nil, partial[:0]
			continue
		}
		select {
		case <-r.Context().Done():
			return
		case <-s.Ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// stands says whether an existing run stands.
func (s *Server) stands(id string) bool {
	if id == "" {
		return false
	}
	run, err := s.Store.Load(id)
	return err == nil && run.Standing
}

// errKeepNever refuses to keep a run's work state for good unless it stands.
const errKeepNever = `keep: "never" is for standing runs; send "standing": true with it`

// personName is who is behind a request, for the run's log.
func personName(r *http.Request) string {
	if u, ok := UserFrom(r.Context()); ok {
		return u.Name
	}
	return ""
}

// replaced tells whether the file at path is no longer the one open in f.
func replaced(f *os.File, path string) bool {
	open, err := f.Stat()
	if err != nil {
		return false
	}
	now, err := os.Stat(path)
	return err == nil && !os.SameFile(open, now)
}

func (s *Server) runGC(w http.ResponseWriter, r *http.Request) {
	actions, err := s.Fleet.GC(r.Context(), r.URL.Query().Get("dryRun") != "", s.projectIDs())
	if err != nil && len(actions) == 0 {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, actions)
}

// projectIDs are the projects that exist, whose folders cleanup keeps;
// nil, without projects, keeps every folder.
func (s *Server) projectIDs() []string {
	if s.Projects == nil {
		return nil
	}
	ids := []string{}
	for _, p := range s.Projects.List() {
		ids = append(ids, p.ID)
	}
	return ids
}

// RunGCLoop cleans up on every host at start and then at every interval
// until Ctx ends.
func (s *Server) RunGCLoop(interval time.Duration) {
	for {
		actions, err := s.Fleet.GC(s.Ctx, false, s.projectIDs())
		if err != nil {
			log.Printf("gc: %v", err)
		}
		for _, a := range actions {
			log.Printf("gc: %s %s %s: %s %s", a.Do, a.Kind, a.Name, a.Reason, a.Error)
		}
		s.dropRunSecrets()
		select {
		case <-s.Ctx.Done():
			return
		case <-time.After(interval):
		}
	}
}

// optionalDuration reads a duration field of a request. It reports whether
// the field was present; "default" is present with a nil value, which means
// "use the host setting".
func optionalDuration(v *string) (present bool, d *host.Duration, err error) {
	if v == nil {
		return false, nil, nil
	}
	if *v == "default" || *v == "" {
		return true, nil, nil
	}
	parsed, err := host.ParseDuration(*v)
	if err != nil {
		return true, nil, err
	}
	return true, &parsed, nil
}

func (s *Server) runID(w http.ResponseWriter, r *http.Request) (string, bool) {
	id := r.PathValue("id")
	if !runIDPattern.MatchString(id) {
		fail(w, http.StatusBadRequest, "invalid run id")
		return "", false
	}
	return id, true
}

// updateRun changes how long this run's sandbox stays awake after a turn
// ("0s" sleeps right away, "never" stays awake, "default" follows the host
// setting) and how long its work state is kept.
func (s *Server) updateRun(w http.ResponseWriter, r *http.Request) {
	id, ok := s.runID(w, r)
	if !ok {
		return
	}
	var body struct {
		IdleTimeout *string `json:"idleTimeout"`
		Keep        *string `json:"keep"`
		// Roles turns agents beside the worker on (profile id) or off ("");
		// roles not named stay as they are.
		Roles map[string]string `json:"roles"`
		// Services replaces how the run's servers are started again.
		Services *[]host.Service `json:"services"`
		// WakeOnVisit says whether a visit to the preview starts the app:
		// true, false, or "default", which does.
		WakeOnVisit json.RawMessage `json:"wakeOnVisit"`
		// StartApp says whether the app starts with every sandbox.
		StartApp *bool `json:"startApp"`
		// Credential switches the credential the run's agent uses.
		Credential *string `json:"credential"`
		// Profile gives the run's worker another profile of its agent; only
		// its owner and admins may.
		Profile *string `json:"profile"`
		// Standing makes the run standing or not; only its owner and admins
		// may.
		Standing *bool `json:"standing"`
		// Project moves the run into a project ("" for none), which, without
		// Visibility, decides who sees it. Only its owner and admins may.
		Project    *string             `json:"project"`
		Visibility *project.Visibility `json:"visibility"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&body); err != nil {
		fail(w, http.StatusBadRequest, "body must be JSON")
		return
	}
	var place *project.RunInfo
	if body.Project != nil || body.Visibility != nil {
		if code, err := s.ownRun(r, id, "decide where it belongs and who sees it"); err != nil {
			fail(w, code, err.Error())
			return
		}
		cur := project.RunInfo{Visibility: project.Private}
		if s.Projects != nil {
			cur = s.Projects.Run(id)
		}
		target, v := cur.Project, project.Visibility("")
		if body.Project != nil {
			target = *body.Project
		}
		if body.Visibility != nil {
			v = *body.Visibility
		}
		info, _, err := s.placeRun(r, target, v)
		if err != nil {
			fail(w, http.StatusBadRequest, err.Error())
			return
		}
		place = &info
	}
	setIdle, idle, err := optionalDuration(body.IdleTimeout)
	if err != nil {
		fail(w, http.StatusBadRequest, "idleTimeout: "+err.Error())
		return
	}
	_, keep, err := optionalDuration(body.Keep)
	if err != nil {
		fail(w, http.StatusBadRequest, "keep: "+err.Error())
		return
	}
	up := hostapi.UpdateRequest{SetIdle: setIdle, IdleTimeout: idle, Keep: keep, StartApp: body.StartApp}
	if body.Standing != nil || keep != nil && *keep == host.Never {
		run, err := s.Store.Load(id)
		if err != nil {
			fail(w, http.StatusNotFound, "no such run")
			return
		}
		standing := run.Standing
		if body.Standing != nil {
			if !s.ownerOrAdmin(r, run) {
				fail(w, http.StatusForbidden, "only the run's owner and admins decide whether it stands")
				return
			}
			standing = *body.Standing
			up.Standing = &host.StandingChange{Standing: standing, By: personName(r)}
		}
		if keep != nil && *keep == host.Never && !standing {
			fail(w, http.StatusBadRequest, errKeepNever)
			return
		}
	}
	if body.Services != nil {
		services, err := host.ValidateServices(*body.Services)
		if err != nil {
			fail(w, http.StatusBadRequest, "services: "+err.Error())
			return
		}
		up.Services = &services
	}
	if len(body.WakeOnVisit) > 0 {
		switch v := strings.TrimSpace(string(body.WakeOnVisit)); v {
		case "true", "false":
			on := v == "true"
			up.SetWakeOnVisit, up.WakeOnVisit = true, &on
		case `"default"`, "null":
			up.SetWakeOnVisit = true
		default:
			fail(w, http.StatusBadRequest, `wakeOnVisit must be true, false or "default"`)
			return
		}
	}
	if body.Roles != nil {
		if up.Roles, err = s.runRoles(id, body.Roles); err != nil {
			fail(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	if body.Credential != nil {
		if code, err := s.switchCredential(r, id, *body.Credential); err != nil {
			fail(w, code, err.Error())
			return
		}
	}
	if body.Profile != nil {
		if code, err := s.switchProfile(r, id, *body.Profile); err != nil {
			fail(w, code, err.Error())
			return
		}
	}
	var run host.Run
	if onlyPlace := body.IdleTimeout == nil && body.Keep == nil && body.Roles == nil && body.Services == nil &&
		len(body.WakeOnVisit) == 0 && body.StartApp == nil && body.Credential == nil && body.Profile == nil && body.Standing == nil; onlyPlace && place != nil {
		// Where a run belongs is the server's; its host need not be there.
		stored, err := s.Store.Load(id)
		if err != nil {
			fail(w, http.StatusNotFound, "no such run")
			return
		}
		run = *stored
	} else if run, err = s.Fleet.Update(r.Context(), id, up); err != nil {
		failErr(w, err)
		return
	}
	if place != nil && s.Projects != nil {
		if err := s.Projects.SetRun(id, *place); err != nil {
			fail(w, http.StatusInternalServerError, "project: "+err.Error())
			return
		}
	}
	s.decorate(&run)
	writeJSON(w, http.StatusOK, run)
}

// runLogs answers what the servers of a run's awake sandbox printed: with
// ?source=port:3000, compose:postgres or compose the end of that log as
// text, without the list of what there is to read.
func (s *Server) runLogs(w http.ResponseWriter, r *http.Request) {
	id, ok := s.runID(w, r)
	if !ok {
		return
	}
	source := r.URL.Query().Get("source")
	list := source == ""
	if list {
		source = "list"
	}
	b, err := s.Fleet.Logs(r.Context(), id, source)
	var pe *host.PortError
	switch {
	case errors.Is(err, host.ErrAsleep), errors.Is(err, host.ErrStarting):
		fail(w, http.StatusServiceUnavailable, "the sandbox is asleep; its servers' output ended with it")
		return
	case errors.As(err, &pe):
		fail(w, http.StatusNotFound, "nothing to read for "+source)
		return
	case err != nil:
		failErr(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	if list {
		w.Header().Set("Content-Type", "application/json")
	} else {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("X-Content-Type-Options", "nosniff")
	}
	_, _ = w.Write(b)
}

// ownerOrAdmin says whether the person behind a request is the run's owner
// or an admin, who decide what the run may reach and which MCP servers it
// has. A server without sign-in has only admins.
func (s *Server) ownerOrAdmin(r *http.Request, run *host.Run) bool {
	return s.admin(r) || s.mine(r, run)
}

// ownRun refuses, with a status, what only a run's owner and admins may
// do to it.
func (s *Server) ownRun(r *http.Request, id, what string) (int, error) {
	run, err := s.Store.Load(id)
	if err != nil {
		return http.StatusNotFound, errors.New("no such run")
	}
	if !s.ownerOrAdmin(r, run) {
		return http.StatusForbidden, fmt.Errorf("only the run's owner and admins %s", what)
	}
	return 0, nil
}

// allowMu keeps two additions to the server's allowlist from losing one.
var allowMu sync.Mutex

// decideReach settles a destination for a run, asked for or not: "run"
// allows it for this run alone, "always" puts it on the server's
// allowlist, which only admins may, and "no" declines it or takes it back.
// Only the run's owner and admins decide.
func (s *Server) decideReach(w http.ResponseWriter, r *http.Request) {
	id, ok := s.runID(w, r)
	if !ok {
		return
	}
	var d host.ReachDecision
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<12)).Decode(&d); err != nil {
		fail(w, http.StatusBadRequest, "body must be JSON")
		return
	}
	run, err := s.Store.Load(id)
	if err != nil {
		fail(w, http.StatusNotFound, "no run "+id)
		return
	}
	if !s.ownerOrAdmin(r, run) {
		fail(w, http.StatusForbidden, "only the run's owner and admins decide what it may reach")
		return
	}
	switch d.Decision {
	case host.ReachRun, host.ReachNo:
		d.Target, err = egress.RunPattern(d.Target)
	case host.ReachAlways:
		d.Target, err = egress.CheckPattern(d.Target)
	default:
		err = fmt.Errorf("decision %q: want run, always or no", d.Decision)
	}
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	u, signedIn := UserFrom(r.Context())
	d.By = u.Name
	if d.Decision == host.ReachAlways {
		if s.Auth != nil && (!signedIn || u.Role != auth.Admin) {
			fail(w, http.StatusForbidden, "only admins may change the server's allowlist")
			return
		}
		allowMu.Lock()
		c := s.Config.Get()
		if !slices.Contains(c.Egress.Allow, d.Target) {
			c.Egress.Allow = append(slices.Clone(c.Egress.Allow), d.Target)
			if err := s.Config.Put(c); err != nil {
				allowMu.Unlock()
				fail(w, http.StatusBadRequest, err.Error())
				return
			}
		}
		allowMu.Unlock()
	}
	got, err := s.Fleet.DecideReach(r.Context(), id, d)
	if err != nil {
		failErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, got)
}

// switchCredential makes the run's agent use another credential, one its
// owner may use. It answers with a status for a failure.
func (s *Server) switchCredential(r *http.Request, runID, credID string) (int, error) {
	run, err := s.Store.Load(runID)
	if err != nil {
		return http.StatusNotFound, fmt.Errorf("no run %s", runID)
	}
	c, err := s.lendable(credID, run.Owner)
	if err != nil {
		return lendStatus(err), err
	}
	from := ""
	if old, err := s.Vault.Resolve(c.Provider, run.Credential); err == nil {
		if old.ID == c.ID {
			return 0, nil
		}
		from = old.Name
	}
	by := ""
	if u, ok := UserFrom(r.Context()); ok {
		by = u.Name
	}
	if _, err := s.Fleet.SetCredential(r.Context(), runID, c.ID, c.Name, from, by); err != nil {
		return status(err), err
	}
	return 0, nil
}

func (s *Server) deleteRun(w http.ResponseWriter, r *http.Request) {
	id, ok := s.runID(w, r)
	if !ok {
		return
	}
	if code, err := s.ownRun(r, id, "delete it"); err != nil {
		fail(w, code, err.Error())
		return
	}
	run, err := s.Fleet.Delete(r.Context(), id)
	if err != nil {
		failErr(w, err)
		return
	}
	s.forgetRunSecrets(id)
	s.forgetRunProject(id)
	// A key that started the run may start a new one now.
	s.forgetKeys(id)
	writeJSON(w, http.StatusOK, run)
}

// handOver has the run's worker go on in a fresh session: an awake agent
// writes a handover first, and the next message starts the new session
// with it and what Factory knows of the run.
func (s *Server) handOver(w http.ResponseWriter, r *http.Request) {
	id, ok := s.runID(w, r)
	if !ok {
		return
	}
	by := ""
	if u, ok := UserFrom(r.Context()); ok {
		by = u.Name
	}
	run, err := s.Fleet.HandOver(r.Context(), id, by)
	if err != nil {
		failErr(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, run)
}

// ask puts a person's question about lines of the run's code to a session
// that only reads, beside the worker: {"path", "from", "to", "side",
// "lang", "snippet", "text"}, or {"thread", "text"} for a follow-up. The
// answer comes as an event.
func (s *Server) ask(w http.ResponseWriter, r *http.Request) {
	id, ok := s.runID(w, r)
	if !ok {
		return
	}
	var q event.Aside
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&q); err != nil {
		fail(w, http.StatusBadRequest, "body must be JSON")
		return
	}
	q.ID, q.By = "", ""
	if u, ok := UserFrom(r.Context()); ok {
		q.By = u.Name
	}
	q, err := s.Fleet.Ask(r.Context(), id, q)
	if err != nil {
		failErr(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, q)
}

// wakeSandbox starts the run's sandbox without giving it work. With
// {"services": true} it also starts the servers the run remembers.
func (s *Server) wakeSandbox(w http.ResponseWriter, r *http.Request) {
	id, ok := s.runID(w, r)
	if !ok {
		return
	}
	var body struct {
		Services bool `json:"services"`
	}
	if r.ContentLength != 0 {
		if err := json.NewDecoder(io.LimitReader(r.Body, 1<<12)).Decode(&body); err != nil {
			fail(w, http.StatusBadRequest, "body must be JSON")
			return
		}
	}
	run, err := s.Fleet.Wake(r.Context(), id, body.Services)
	if err != nil {
		failErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, run)
}

// wakePreview wakes the run a preview address belongs to and starts its
// services, for the button on the preview's "asleep" page. It answers with
// the run and the address to go back to.
func (s *Server) wakePreview(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	port, err := strconv.Atoi(r.PathValue("port"))
	if err != nil || port < 1 || port > 65535 {
		fail(w, http.StatusBadRequest, "invalid port")
		return
	}
	id, ok := s.Fleet.RunByPreviewKey(key)
	if !ok {
		fail(w, http.StatusNotFound, "no run is published at this address")
		return
	}
	run, err := s.Fleet.Wake(r.Context(), id, true)
	if err != nil {
		failErr(w, err)
		return
	}
	url := ""
	if s.Fleet.PreviewURL != nil {
		url = s.Fleet.PreviewURL(key, port)
	}
	writeJSON(w, http.StatusOK, map[string]any{"run": run, "url": url})
}

func (s *Server) getSettings(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.Store.LoadSettings())
}

// putSettings replaces the host settings. They apply from the next time a
// value is needed: the idle timeout when a turn ends, the limits when a
// sandbox or turn starts, the retention for new runs.
func (s *Server) putSettings(w http.ResponseWriter, r *http.Request) {
	set := s.Store.LoadSettings()
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&set); err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := set.Validate(); err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.Fleet.SaveSettings(r.Context(), set); err != nil {
		// Stored, but not every host has it yet; a host gets the settings
		// again when it connects.
		log.Printf("settings: %v", err)
	}
	writeJSON(w, http.StatusOK, set)
}

func (s *Server) getAgent(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.Store.LoadCatalog())
}

func (s *Server) getRun(w http.ResponseWriter, r *http.Request) {
	id, ok := s.runID(w, r)
	if !ok {
		return
	}
	run, err := s.Store.Load(id)
	if err != nil {
		fail(w, http.StatusNotFound, "no such run")
		return
	}
	s.decorate(run)
	writeJSON(w, http.StatusOK, run)
}

// cancelTurn stops what the agent is doing. The sandbox stays awake.
func (s *Server) cancelTurn(w http.ResponseWriter, r *http.Request) {
	id, ok := s.runID(w, r)
	if !ok {
		return
	}
	if err := s.Fleet.Cancel(r.Context(), id); err != nil {
		failErr(w, err)
		return
	}
	w.WriteHeader(http.StatusAccepted)
}

// answerRequest settles a permission request ({"optionId"}) or a question
// ({"action": "accept"|"decline"|"cancel", "content": {...}}). The outcome
// arrives as request.resolved in the event stream.
func (s *Server) answerRequest(w http.ResponseWriter, r *http.Request) {
	id, ok := s.runID(w, r)
	if !ok {
		return
	}
	var body struct {
		event.Answer
		By string `json:"by"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&body); err != nil {
		fail(w, http.StatusBadRequest, "body must be JSON")
		return
	}
	if u, ok := UserFrom(r.Context()); ok {
		body.By = u.Name
	}
	if err := s.Fleet.Answer(r.Context(), id, r.PathValue("req"), body.Answer, body.By); err != nil {
		failErr(w, err)
		return
	}
	w.WriteHeader(http.StatusAccepted)
}

// putConfig sets agent options of a run, such as {"model": "opus"}. The
// options on offer are in the run's session.config events and in
// GET /api/agent.
func (s *Server) putConfig(w http.ResponseWriter, r *http.Request) {
	id, ok := s.runID(w, r)
	if !ok {
		return
	}
	var body map[string]string
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&body); err != nil || len(body) == 0 {
		fail(w, http.StatusBadRequest, "body must be a JSON object of option ids and values")
		return
	}
	run, err := s.Fleet.SetConfig(r.Context(), id, body)
	if err != nil {
		failErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, run)
}

func (s *Server) inspect(w http.ResponseWriter, r *http.Request, args ...string) {
	id, ok := s.runID(w, r)
	if !ok {
		return
	}
	if _, err := s.Store.Load(id); err != nil {
		fail(w, http.StatusNotFound, "no such run")
		return
	}
	out, err := s.Fleet.Inspect(r.Context(), id, args...)
	if err != nil {
		failInspect(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(out)
}

// failInspect answers with what reading the work state ran into: a raw
// read's refusal with its code, or else the sandbox's own message.
func failInspect(w http.ResponseWriter, err error) {
	var re *hostapi.RemoteError
	if errors.As(err, &re) {
		switch re.Code {
		case hostapi.CodeBadPath, hostapi.CodeNotFile, hostapi.CodeNoFile, hostapi.CodeTooLarge:
			writeJSON(w, re.Status, map[string]string{"error": re.Msg, "code": re.Code})
			return
		}
	}
	msg := err.Error()
	if i := strings.LastIndex(msg, "factory: "); i >= 0 {
		msg = msg[i+len("factory: "):] // the sandbox's own message, without the docker wrapping
	}
	fail(w, status(err), msg)
}

// listFiles returns the run's work tree. It works while the run sleeps.
func (s *Server) listFiles(w http.ResponseWriter, r *http.Request) { s.inspect(w, r, "tree") }

// readFile returns one file of the work tree as JSON, or with ?raw=1 the
// file itself.
func (s *Server) readFile(w http.ResponseWriter, r *http.Request) {
	p := r.PathValue("path")
	if p == "" || strings.HasPrefix(p, "-") {
		fail(w, http.StatusBadRequest, "invalid path")
		return
	}
	q := r.URL.Query()
	switch {
	case !q.Has("raw"):
		s.inspect(w, r, "file", p)
	case q.Get("raw") == "1":
		s.readRaw(w, r, p)
	default:
		fail(w, http.StatusBadRequest, "raw must be 1")
	}
}

func (s *Server) readRaw(w http.ResponseWriter, r *http.Request, p string) {
	id, ok := s.runID(w, r)
	if !ok {
		return
	}
	if err := inspect.CheckPath(p); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error(), "code": hostapi.CodeBadPath})
		return
	}
	b, err := s.Fleet.ReadRaw(r.Context(), id, p)
	if err != nil {
		failInspect(w, err)
		return
	}
	h := w.Header()
	h.Set("Content-Type", rawType(p, b))
	h.Set("Content-Length", strconv.Itoa(len(b)))
	h.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": path.Base(p)}))
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	_, _ = w.Write(b)
}

// rawType is what a raw file is served as. Only pictures and plain text
// keep the type their content shows; anything a browser could run, such as
// HTML or SVG, goes out as bytes without meaning.
func rawType(name string, b []byte) string {
	t := http.DetectContentType(b)
	switch {
	case host.ImageTypes[t] != "":
		return t
	case t == "text/plain; charset=utf-8" && path.Ext(name) == ".json":
		return "application/json"
	case t == "text/plain; charset=utf-8":
		return t
	}
	return "application/octet-stream"
}

// diff returns everything the run changed since its first sandbox started.
func (s *Server) diff(w http.ResponseWriter, r *http.Request) { s.inspect(w, r, "diff") }

// serveUI serves the built web interface. Paths that are not files get the
// app itself, which routes on the client.
func serveUI(w http.ResponseWriter, r *http.Request) {
	ui := uiFS
	name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
	if name == "" {
		name = "index.html"
	}
	if f, err := fs.Stat(ui, name); err != nil || f.IsDir() {
		name = "index.html"
	}
	b, err := fs.ReadFile(ui, name)
	if err != nil {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusNotFound)
		_, _ = io.WriteString(w, "The web interface is not part of this build. Build it with `make ui`, then rebuild factory.\nThe API is under /api/.\n")
		return
	}
	if strings.HasPrefix(name, "assets/") {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		w.Header().Set("Cache-Control", "no-cache")
	}
	http.ServeContent(w, r, name, time.Time{}, bytes.NewReader(b))
}

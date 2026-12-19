package fleet

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"sort"
	"strings"
	"time"

	"factory/internal/event"
	"factory/internal/host"
	"factory/internal/hostapi"
	"factory/internal/repo"
)

// Errors of the routing itself.
var (
	ErrNoRun  = errors.New("no such run")
	ErrNoHost = errors.New("no host is connected")
)

// OfflineError means the host a run lives on is not connected.
type OfflineError struct{ Host string }

func (e *OfflineError) Error() string {
	return fmt.Sprintf("the run's host %s is not connected; its work state is there", e.Host)
}

// hostOf finds the connected host a run lives on.
func (f *Fleet) hostOf(runID string) (*hostapi.Client, *host.Run, error) {
	run, err := f.Store.Load(runID)
	if err != nil {
		return nil, nil, ErrNoRun
	}
	if run.State == host.StateQueued {
		return nil, run, errQueuedRun
	}
	f.mu.Lock()
	h := f.hosts[run.Host]
	f.mu.Unlock()
	switch {
	case run.Host == "" || h == nil:
		return nil, run, fmt.Errorf("run %s has no known host", runID)
	case h.Removed != nil:
		return nil, run, fmt.Errorf("the run's host %s was removed", h.Name)
	case !f.Hub.Connected(run.Host):
		return nil, run, &OfflineError{Host: h.Name}
	}
	return f.Client(run.Host), run, nil
}

// pick chooses the host for a new run: the one asked for, or the connected
// host with the fewest awake sandboxes.
func (f *Fleet) pick(want string) (string, error) {
	views := f.placer().hosts()
	if want != "" {
		for _, v := range views {
			if v.ID == want || v.Name == want {
				if v.Removed != nil {
					return "", fmt.Errorf("host %s was removed", v.Name)
				}
				if !v.Connected {
					return "", fmt.Errorf("host %s is not connected", v.Name)
				}
				return v.ID, nil
			}
		}
		return "", fmt.Errorf("no host %q", want)
	}
	var ok []HostView
	for _, v := range views {
		if v.Connected && v.Removed == nil {
			ok = append(ok, v)
		}
	}
	if len(ok) == 0 {
		return "", ErrNoHost
	}
	load := func(v HostView) int {
		if v.Info == nil {
			return 1 << 20
		}
		return v.Info.Sandboxes
	}
	sort.SliceStable(ok, func(i, j int) bool { return load(ok[i]) < load(ok[j]) })
	return ok[0].ID, nil
}

// lend picks the credential for a run of owner, from the one asked for or
// the one it had, and fills in what the agent gets in its place.
func (f *Fleet) lend(owner, want, had string) (string, map[string]string, error) {
	if f.Credentials == nil {
		return "", nil, nil
	}
	if want == "" {
		want = had
	}
	return f.Credentials(owner, want)
}

// advisor is the run's advisor from its roles, nil for none.
func (f *Fleet) advisor(roles map[string]string) *event.Advisor {
	if f.Advisor == nil || roles["advisor"] == "" {
		return nil
	}
	return f.Advisor(roles["advisor"])
}

// kit builds a run's managed files; nil leaves the host's as they are. A
// run gets its own instructions after its profile's, and with a repository
// is told how to work with it.
func (f *Fleet) kit(runID, profile string, r *host.Repo) map[string]string {
	if f.Kit == nil {
		return nil
	}
	k := f.Kit(profile)
	if k == nil {
		k = map[string]string{}
	}
	var more []string
	if f.Instructions != nil {
		if t := strings.TrimSpace(f.Instructions(runID)); t != "" {
			more = append(more, t)
		}
	}
	if p := f.folder(runID); p != nil && *p != "" {
		more = append(more, folderInstructions)
	}
	if r != nil {
		more = append(more, repoInstructions(r))
	}
	if len(more) > 0 {
		k = maps.Clone(k)
		if t := k["CLAUDE.md"]; t != "" {
			more = append([]string{t}, more...)
		}
		k["CLAUDE.md"] = strings.Join(more, "\n\n")
	}
	return k
}

// folder is the project whose folder the run's sandboxes get; nil leaves
// the host's choice as it is.
func (f *Fleet) folder(runID string) *string {
	if f.Project == nil {
		return nil
	}
	p := f.Project(runID)
	return &p
}

const folderInstructions = `# The project's folder

/project is shared by the runs of your project on this machine and outlives this run. Keep there what later runs should find, such as notes, test data or downloads; the code belongs in /work. Other runs may write there at the same time.`

// mcp is the run's MCP servers as its host keeps them; nil leaves the
// host's as they are.
func (f *Fleet) mcp(runID string) []host.MCPServer {
	if f.MCP == nil {
		return nil
	}
	if list := f.MCP(runID); list != nil {
		return list
	}
	return []host.MCPServer{}
}

// repoInstructions tell the agent about its repository and branch.
func repoInstructions(r *host.Repo) string {
	base := "the repository's default branch"
	if r.Base != "" {
		base = r.Base
	}
	return fmt.Sprintf(`# Repository

/work is a clone of github.com/%s. You work on the branch %s, made from %s.

- Commit your work in small steps with clear messages.
- "git push" publishes the branch on GitHub. Only this branch can be pushed; other branches, tags and other repositories are refused.
- You cannot reach the GitHub API, and you need no token: Factory takes care of access. A person opens the pull request from Factory.
- When you are done, end with a short summary of what changed and how you checked it. It becomes the pull request's description.

# Running the project

When the sandbox has Docker ("docker info" answers), Factory starts the services of the repository's Compose file that run from images, such as databases, caches and mail catchers, whenever the sandbox starts ("docker compose up --detach --wait" with those services). The services built from the repository belong to the app: with a factory.yml, "factory app start" starts it (see below); without one, run the application from its sources as the project's README describes, or start those services with "docker compose up" when that is how the project runs. Before the first start Factory copies a template such as .env.example to .env when .env is missing and ignored by Git. "docker compose ps" shows the services, /tmp/factory-services/compose.log what Compose printed. Their published ports are on localhost, as on a developer's machine. A server listening on a port shows in the preview and starts again after the sandbox slept.

# The app: factory.yml

A factory.yml in the repository's root says how the app is set up and started:

    app:
      setup: mise run setup     # before every start; safe to run again, asks nothing
      start:                    # each runs in the background; Factory finds their ports
        - mise run dev:api
        - mise run dev:web

When you need the app, to test it or to take screenshots, run "factory app start" (give it up to ten minutes: the first setup installs dependencies). Factory then runs the setup in /work once the Compose services are up, starts each start command, waits until the app listens and tells you on which ports; when the app runs already, it says so. Never start the app's servers yourself as well, not even in the background: a second copy only takes memory, and the sandbox has little. "factory app status" says what runs, "factory app stop" stops it. What the commands print goes to /tmp/factory-services/app-setup.log and app-1.log, app-2.log and so on. Fix what makes the setup or a start fail, in the project or in factory.yml.

What you start for your turn stops a few minutes after it ends, unless someone opens the preview: the app you started with "factory app start", and servers you started yourself. Start it again in a later turn when you need it. An app a person started stays.

When you write or change a factory.yml, point its commands at the project's own entry points (a mise task, Makefile target, npm or composer script, bin/setup) and add them there when missing, so they serve developers too. The setup installs dependencies, migrates the database and creates what the app needs to be used, such as a test user, only when it is missing; it never waits for input. Note how to sign in in AGENTS.md.

Package managers keep their caches in /cache (see UV_CACHE_DIR, npm_config_cache and the like), shared with the other runs of this repository on the host, so installing is quick. Leave them where they are.
`, r.Name, r.Branch, base)
}

// Start begins a new run: on the host asked for, or on the one with the
// most room. When no host has room for its sandbox, the run waits in the
// queue and the returned run says so (Queue).
func (f *Fleet) Start(ctx context.Context, hostID string, req hostapi.TurnRequest) (host.Run, error) {
	hid, err := f.pick(hostID)
	if err != nil {
		return host.Run{}, err
	}
	if hostID == "" {
		hid = ""
	}
	if req.Credential, req.Env, err = f.lend(req.Owner, req.Credential, ""); err != nil {
		return host.Run{}, err
	}
	// The caller may have chosen the id, to keep what belongs to the run
	// before it starts.
	id := req.NewID
	if id == "" {
		id = host.NewRunID()
	}
	req.NewID = id
	if req.Repo != nil {
		req.Repo.Branch = strings.ReplaceAll(req.Repo.Branch, "{run}", id)
	}
	req.Kit, req.MCP, req.Folder = f.kit(id, req.Profile, req.Repo), f.mcp(id), f.folder(id)
	req.Advisor, req.AdvisorSet = f.advisor(req.Roles), true
	if _, _, err := f.Store.SaveUploads(id, req.Images); err != nil {
		return host.Run{}, err
	}
	return f.enqueue(&waiting{Run: id, New: true, Host: hid, Prio: forNew, Repo: repoKey(req.Repo), App: req.StartApp, Req: req})
}

// Send starts the next turn of a run. When the run sleeps and its host
// has no room for its sandbox, the turn waits in the queue; a message to
// a run whose turn waits already joins it.
func (f *Fleet) Send(ctx context.Context, runID string, req hostapi.TurnRequest) (host.Run, error) {
	if w := f.waitingFor(runID); w != nil && w.New {
		if run, ok, err := f.sendQueued(runID, req); ok || err != nil {
			return run, err
		}
	}
	c, run, err := f.hostOf(runID)
	if err != nil {
		return host.Run{}, err
	}
	if req.Credential, req.Env, err = f.lend(run.Owner, req.Credential, run.Credential); err != nil {
		return host.Run{}, err
	}
	// Profile changes reach the run with its next sandbox, its MCP servers
	// with its next session.
	req.Kit, req.MCP, req.Folder = f.kit(runID, run.Profile, run.Repo), f.mcp(runID), f.folder(runID)
	req.Advisor, req.AdvisorSet = f.advisor(run.Roles), true
	if _, _, err := f.Store.SaveUploads(runID, req.Images); err != nil {
		return host.Run{}, err
	}
	if run, ok, err := f.sendQueued(runID, req); ok || err != nil {
		return run, err
	}
	if f.awakeOn(ctx, run.Host, runID) {
		return c.Turn(ctx, runID, req)
	}
	return f.enqueue(&waiting{Run: runID, Host: run.Host, Prio: forPerson, Repo: repoKey(run.Repo), App: wantsApp(run, false), Req: req})
}

// awakeOn tells whether the run's sandbox is up on its host; when that
// cannot be told, it is taken as asleep.
func (f *Fleet) awakeOn(ctx context.Context, hostID, runID string) bool {
	mem, err := f.placer().memory(ctx, hostID)
	if err != nil {
		return false
	}
	for _, s := range mem.Sandboxes {
		if s.Run == runID {
			return true
		}
	}
	return false
}

// room makes sure the run's host has room for its sandbox, when it has to
// start one now for someone who waits for the answer; it returns the
// function that gives the reservation back, or a *FullError.
func (f *Fleet) room(ctx context.Context, run *host.Run, services bool, prio priority) (func(), error) {
	_, release, err := f.admit(ctx, ask{run: run.ID, host: run.Host, repo: repoKey(run.Repo), app: wantsApp(run, services), prio: prio,
		ahead: func(h string) int { return f.aheadOf(h, prio) }})
	return release, err
}

func (f *Fleet) Cancel(ctx context.Context, runID string) error {
	if f.unqueue(runID) {
		return nil
	}
	c, _, err := f.hostOf(runID)
	if err != nil {
		return err
	}
	return c.Cancel(ctx, runID)
}

func (f *Fleet) Answer(ctx context.Context, runID, request string, a event.Answer, by string) error {
	c, _, err := f.hostOf(runID)
	if err != nil {
		return err
	}
	return c.Answer(ctx, runID, request, a, by)
}

func (f *Fleet) SetConfig(ctx context.Context, runID string, cfg map[string]string) (host.Run, error) {
	c, _, err := f.hostOf(runID)
	if err != nil {
		return host.Run{}, err
	}
	return c.SetConfig(ctx, runID, cfg)
}

// Ask puts a question about lines of the run's code to a session that only
// reads, waking the sandbox when it sleeps.
func (f *Fleet) Ask(ctx context.Context, runID string, q event.Aside) (event.Aside, error) {
	c, run, err := f.hostOf(runID)
	if err != nil {
		return event.Aside{}, err
	}
	release, err := f.room(ctx, run, false, forPerson)
	if err != nil {
		return event.Aside{}, err
	}
	defer release()
	req := hostapi.AskRequest{Aside: q}
	if req.Credential, req.Env, err = f.lend(run.Owner, "", run.Credential); err != nil {
		return event.Aside{}, err
	}
	req.Kit, req.MCP, req.Folder = f.kit(runID, run.Profile, run.Repo), f.mcp(runID), f.folder(runID)
	return c.Ask(ctx, runID, req)
}

// HandOver has the run's worker go on in a fresh session with a briefing.
func (f *Fleet) HandOver(ctx context.Context, runID, by string) (host.Run, error) {
	c, _, err := f.hostOf(runID)
	if err != nil {
		return host.Run{}, err
	}
	return c.HandOver(ctx, runID, by)
}

func (f *Fleet) Update(ctx context.Context, runID string, req hostapi.UpdateRequest) (host.Run, error) {
	c, _, err := f.hostOf(runID)
	if err != nil {
		return host.Run{}, err
	}
	return c.Update(ctx, runID, req)
}

// SetCredential switches the credential of a run's agent. The caller has
// checked that the run may use it.
func (f *Fleet) SetCredential(ctx context.Context, runID, credID, name, from, by string) (host.Run, error) {
	c, run, err := f.hostOf(runID)
	if err != nil {
		return host.Run{}, err
	}
	id, env, err := f.lend(run.Owner, credID, "")
	if err != nil {
		return host.Run{}, err
	}
	change := host.CredentialChange{Credential: id, Env: env, Name: name, From: from, By: by}
	return c.Update(ctx, runID, hostapi.UpdateRequest{Credential: &change})
}

// SetProfile gives a run's worker another profile, with the files its agent
// gets for it. The caller has checked that the run may have it.
func (f *Fleet) SetProfile(ctx context.Context, runID, profileID, name, from, by string) (host.Run, error) {
	c, run, err := f.hostOf(runID)
	if err != nil {
		return host.Run{}, err
	}
	change := host.ProfileChange{Profile: profileID, Kit: f.kit(runID, profileID, run.Repo), Name: name, From: from, By: by}
	return c.Update(ctx, runID, hostapi.UpdateRequest{Profile: &change})
}

func (f *Fleet) Delete(ctx context.Context, runID string) (host.Run, error) {
	if w := f.waitingFor(runID); w != nil && w.New {
		f.unqueue(runID)
		return host.Run{ID: runID, State: host.StateExpired}, nil
	}
	f.unqueue(runID)
	c, _, err := f.hostOf(runID)
	if err != nil {
		return host.Run{}, err
	}
	return c.Delete(ctx, runID)
}

// Wake starts the run's sandbox without work; with services it also starts
// the servers the run remembers, so its previews work again. It fails with
// a *FullError when the run's host has no room.
func (f *Fleet) Wake(ctx context.Context, runID string, services bool) (host.Run, error) {
	return f.wake(ctx, runID, services, forPerson)
}

func (f *Fleet) wake(ctx context.Context, runID string, services bool, prio priority) (host.Run, error) {
	c, run, err := f.hostOf(runID)
	if err != nil {
		return host.Run{}, err
	}
	release, err := f.room(ctx, run, services, prio)
	if err != nil {
		return host.Run{}, err
	}
	defer release()
	req := hostapi.WakeRequest{Services: services}
	if req.Credential, req.Env, err = f.lend(run.Owner, "", run.Credential); err != nil {
		return host.Run{}, err
	}
	req.Kit, req.MCP, req.Folder = f.kit(runID, run.Profile, run.Repo), f.mcp(runID), f.folder(runID)
	return c.Wake(ctx, runID, req)
}

func (f *Fleet) Sleep(ctx context.Context, runID string) error {
	c, _, err := f.hostOf(runID)
	if err != nil {
		return err
	}
	return c.Sleep(ctx, runID, "stopped by request")
}

// StopApp stops the run's app; the sandbox and the agent go on.
func (f *Fleet) StopApp(ctx context.Context, runID string) error {
	c, _, err := f.hostOf(runID)
	if err != nil {
		return err
	}
	return c.StopApp(ctx, runID)
}

func (f *Fleet) Inspect(ctx context.Context, runID string, args ...string) ([]byte, error) {
	c, err := f.workHost(runID)
	if err != nil {
		return nil, err
	}
	return c.Inspect(ctx, runID, args...)
}

// ReadRaw reads one file of the run's work state as it is.
func (f *Fleet) ReadRaw(ctx context.Context, runID, rel string) ([]byte, error) {
	c, err := f.workHost(runID)
	if err != nil {
		return nil, err
	}
	return c.ReadRaw(ctx, runID, rel)
}

// workHost is the host with the run's work state.
func (f *Fleet) workHost(runID string) (*hostapi.Client, error) {
	c, run, err := f.hostOf(runID)
	if err != nil && run != nil && run.State == host.StateExpired {
		return nil, fmt.Errorf("run %s has expired, its work state is gone", runID)
	}
	return c, err
}

// Git commits or pushes in the run's sandbox, waking it when it sleeps.
func (f *Fleet) Git(ctx context.Context, runID string, req hostapi.GitRequest) (repo.Result, error) {
	c, _, err := f.hostOf(runID)
	if err != nil {
		return repo.Result{}, err
	}
	res, err := c.Git(ctx, runID, req)
	if errors.Is(err, host.ErrAsleep) {
		if _, err := f.Wake(ctx, runID, false); err != nil {
			return repo.Result{}, err
		}
		res, err = c.Git(ctx, runID, req)
	}
	return res, err
}

// NotePush tells a run's host that its branch was pushed from the sandbox.
func (f *Fleet) NotePush(ctx context.Context, runID string, refs []string) error {
	c, _, err := f.hostOf(runID)
	if err != nil {
		return err
	}
	return c.NotePush(ctx, runID, refs)
}

// Note adds an event the server saw happen to a run's log on its host.
func (f *Fleet) Note(ctx context.Context, runID string, e event.Event) error {
	c, _, err := f.hostOf(runID)
	if err != nil {
		return err
	}
	return c.Note(ctx, runID, e)
}

// DecideReach settles a destination for a run on its host and keeps the
// run's new record at once, so the egress, which reads this copy, lets the
// sandbox through without waiting for the host's sync.
func (f *Fleet) DecideReach(ctx context.Context, runID string, d host.ReachDecision) (host.Run, error) {
	c, cur, err := f.hostOf(runID)
	if err != nil {
		return host.Run{}, err
	}
	run, err := c.Update(ctx, runID, hostapi.UpdateRequest{Reach: &d})
	if err != nil {
		return host.Run{}, err
	}
	run.Host = cur.Host
	return run, f.Store.Put(&run)
}

// SetMCP tells a run's host that its MCP servers changed, and keeps the
// run's new record.
func (f *Fleet) SetMCP(ctx context.Context, runID string, c event.MCPChange) error {
	h, cur, err := f.hostOf(runID)
	if err != nil {
		return err
	}
	run, err := h.Update(ctx, runID, hostapi.UpdateRequest{MCP: &c})
	if err != nil {
		return err
	}
	run.Host = cur.Host
	return f.Store.Put(&run)
}

// NoteRefused tells a run's host that its sandbox was refused target on
// port, a destination off the server's allowlist, so the run asks about it.
func (f *Fleet) NoteRefused(ctx context.Context, runID, target string, port int) error {
	c, _, err := f.hostOf(runID)
	if err != nil {
		return err
	}
	return c.NoteRefused(ctx, runID, target, port)
}

// Logs reads what the servers of a run's awake sandbox printed, from its
// host.
func (f *Fleet) Logs(ctx context.Context, runID, source string) ([]byte, error) {
	c, _, err := f.hostOf(runID)
	if err != nil {
		return nil, err
	}
	return c.Logs(ctx, runID, source)
}

// Saved opens a file kept of a run's work on its host.
func (f *Fleet) Saved(ctx context.Context, runID, name string) (io.ReadCloser, error) {
	c, _, err := f.hostOf(runID)
	if err != nil {
		return nil, err
	}
	return c.Saved(ctx, runID, name)
}

// SetPullRequest records the pull request of a run's branch.
func (f *Fleet) SetPullRequest(ctx context.Context, runID string, pr host.PullRequest) (host.Run, error) {
	c, _, err := f.hostOf(runID)
	if err != nil {
		return host.Run{}, err
	}
	return c.SetPullRequest(ctx, runID, pr)
}

// DialPort connects to a port in the sandbox of the run with this preview
// key, on whatever host it lives.
func (f *Fleet) DialPort(ctx context.Context, key string, port int) (net.Conn, error) {
	return f.dialPort(ctx, key, port, false)
}

// StartPreview starts the app of the run with this preview key for a
// visitor who asked for it, waking its sandbox when it sleeps. It returns
// nil when something answers on the port already, and otherwise what the
// visitor should see, as DialPort does.
func (f *Fleet) StartPreview(ctx context.Context, key string, port int) error {
	conn, err := f.dialPort(ctx, key, port, true)
	if conn != nil {
		conn.Close()
	}
	return err
}

func (f *Fleet) dialPort(ctx context.Context, key string, port int, start bool) (net.Conn, error) {
	f.mu.Lock()
	if !f.keysRead {
		f.keys = map[string]string{}
		runs, _ := f.Store.List()
		for _, r := range runs {
			if r.PreviewKey != "" {
				f.keys[r.PreviewKey] = r.ID
			}
		}
		f.keysRead = true
	}
	runID := f.keys[key]
	f.mu.Unlock()
	if runID == "" {
		return nil, host.ErrNoPreview
	}
	c, _, err := f.hostOf(runID)
	if err != nil {
		var off *OfflineError
		if errors.As(err, &off) {
			return nil, err
		}
		return nil, host.ErrAsleep
	}
	conn, err := c.Dial(ctx, key, port)
	if errors.Is(err, host.ErrAsleep) {
		return nil, f.visitWake(runID, start)
	}
	var pe *host.PortError
	if errors.As(err, &pe) {
		return nil, f.visitStart(runID, err, start)
	}
	return conn, err
}

// RunByPreviewKey returns the id of the run whose previews use key.
func (f *Fleet) RunByPreviewKey(key string) (string, bool) {
	runs, _ := f.Store.List()
	for _, r := range runs {
		if r.PreviewKey == key && key != "" {
			return r.ID, true
		}
	}
	return "", false
}

// GC cleans up on every connected host, or shows what it would do.
// projects are the projects that exist; the folders of others go.
func (f *Fleet) GC(ctx context.Context, dryRun bool, projects []string) ([]host.Action, error) {
	all := []host.Action{}
	var errs []error
	for _, v := range f.Hosts() {
		if !v.Connected {
			continue
		}
		actions, err := f.Client(v.ID).GC(ctx, dryRun, hostapi.GCRequest{Projects: projects})
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", v.Name, err))
			continue
		}
		all = append(all, actions...)
	}
	all = append(all, f.pruneEvents(time.Now(), dryRun)...)
	return all, errors.Join(errs...)
}

// pruneEvents drops the old events of standing runs from the server's own
// copies of their logs, as their hosts do. New events wait meanwhile.
func (f *Fleet) pruneEvents(now time.Time, dryRun bool) []host.Action {
	keep := time.Duration(f.Store.LoadSettings().StandingEvents)
	runs, err := f.Store.List()
	if err != nil {
		return []host.Action{{Kind: "events", Do: "drop old events", Error: err.Error()}}
	}
	var actions []host.Action
	for _, r := range runs {
		if !r.Standing {
			continue
		}
		f.logMu.Lock()
		n, err := host.PruneEvents(f.Store.EventsPath(r.ID), now.Add(-keep), dryRun)
		f.logMu.Unlock()
		if n == 0 && err == nil {
			continue
		}
		a := host.Action{Kind: "events", Name: r.ID, Run: r.ID, Do: "drop old events",
			Reason: fmt.Sprintf("%d events of turns older than %s from the server's copy; the run stands", n, host.Duration(keep))}
		if err != nil {
			a.Error = err.Error()
		}
		actions = append(actions, a)
	}
	return actions
}

// SaveSettings stores the host defaults and hands them to every connected
// host.
func (f *Fleet) SaveSettings(ctx context.Context, set host.Settings) error {
	if err := f.Store.SaveSettings(set); err != nil {
		return err
	}
	var errs []error
	for _, v := range f.Hosts() {
		if v.Connected {
			if err := f.Client(v.ID).PutSettings(ctx, set); err != nil {
				errs = append(errs, fmt.Errorf("%s: %w", v.Name, err))
			}
		}
	}
	return errors.Join(errs...)
}

// Terminal opens a person's shell, by name, in the run's awake sandbox.
func (f *Fleet) Terminal(ctx context.Context, runID, by string) (net.Conn, error) {
	c, _, err := f.hostOf(runID)
	if err != nil {
		return nil, err
	}
	return c.Terminal(ctx, runID, by)
}

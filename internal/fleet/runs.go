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
	views := f.Hosts()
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

// lend picks the credential for a run, from the one asked for or the one it
// had, and fills in what the agent gets in its place.
func (f *Fleet) lend(want, had string) (string, map[string]string, error) {
	if f.Credentials == nil {
		return "", nil, nil
	}
	if want == "" {
		want = had
	}
	return f.Credentials(want)
}

// advisor is the run's advisor from its roles, nil for none.
func (f *Fleet) advisor(roles map[string]string) *event.Advisor {
	if f.Advisor == nil || roles["advisor"] == "" {
		return nil
	}
	return f.Advisor(roles["advisor"])
}

// kit builds a run's managed files; nil leaves the host's as they are. A
// run with a repository gets told how to work with it.
func (f *Fleet) kit(profile string, r *host.Repo) map[string]string {
	if f.Kit == nil {
		return nil
	}
	k := f.Kit(profile)
	if k == nil {
		k = map[string]string{}
	}
	if r != nil {
		k = maps.Clone(k)
		text := k["CLAUDE.md"]
		if text != "" {
			text += "\n\n"
		}
		k["CLAUDE.md"] = text + repoInstructions(r)
	}
	return k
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

When the sandbox has Docker ("docker info" answers), Factory starts the services of the repository's Compose file that run from images, such as databases, caches and mail catchers, whenever the sandbox starts ("docker compose up --detach --wait" with those services). It leaves the services built from the repository to you: run the application from its sources as the project's README describes, or start those services with "docker compose up" when that is how the project runs. Before the first start Factory copies a template such as .env.example to .env when .env is missing and ignored by Git. "docker compose ps" shows the services, /tmp/factory-services/compose.log what Compose printed. Their published ports are on localhost, as on a developer's machine. A server listening on a port shows in the preview and starts again after the sandbox slept.

# The app: factory.yml

A factory.yml in the repository's root says how the app is set up and started:

    app:
      setup: mise run setup     # before every start; safe to run again, asks nothing
      start:                    # each runs in the background; Factory finds their ports
        - mise run dev:api
        - mise run dev:web

When people or the run ask for the app, Factory runs the setup in /work once the Compose services are up, then starts each start command. What they print goes to /tmp/factory-services/app-setup.log and app-1.log, app-2.log and so on. When app-setup.log exists, Factory sets up or has started the app: do not start it a second time, wait for its ports (curl localhost:<port>) and read the logs when it does not come up. Fix what makes the setup or a start fail, in the project or in factory.yml.

When you write or change a factory.yml, point its commands at the project's own entry points (a mise task, Makefile target, npm or composer script, bin/setup) and add them there when missing, so they serve developers too. The setup installs dependencies, migrates the database and creates what the app needs to be used, such as a test user, only when it is missing; it never waits for input. Note how to sign in in AGENTS.md.

Package managers keep their caches in /cache (see UV_CACHE_DIR, npm_config_cache and the like), shared with the other runs of this repository on the host, so installing is quick. Leave them where they are.
`, r.Name, r.Branch, base)
}

// Start begins a new run on a host.
func (f *Fleet) Start(ctx context.Context, hostID string, req hostapi.TurnRequest) (host.Run, error) {
	hid, err := f.pick(hostID)
	if err != nil {
		return host.Run{}, err
	}
	if req.Credential, req.Env, err = f.lend(req.Credential, ""); err != nil {
		return host.Run{}, err
	}
	id := host.NewRunID()
	req.NewID = id
	if req.Repo != nil {
		req.Repo.Branch = strings.ReplaceAll(req.Repo.Branch, "{run}", id)
	}
	req.Kit = f.kit(req.Profile, req.Repo)
	req.Advisor, req.AdvisorSet = f.advisor(req.Roles), true
	if _, _, err := f.Store.SaveUploads(id, req.Images); err != nil {
		return host.Run{}, err
	}
	run, err := f.Client(hid).Turn(ctx, id, req)
	if err != nil {
		return host.Run{}, err
	}
	run.Host = hid
	// The host's own report may have arrived first and is newer.
	if _, err := f.Store.Load(id); err != nil {
		_ = f.Store.Put(&run)
	}
	return run, nil
}

// Send starts the next turn of a run.
func (f *Fleet) Send(ctx context.Context, runID string, req hostapi.TurnRequest) (host.Run, error) {
	c, run, err := f.hostOf(runID)
	if err != nil {
		return host.Run{}, err
	}
	if req.Credential, req.Env, err = f.lend(req.Credential, run.Credential); err != nil {
		return host.Run{}, err
	}
	// Profile changes reach the run with its next sandbox.
	req.Kit = f.kit(run.Profile, run.Repo)
	req.Advisor, req.AdvisorSet = f.advisor(run.Roles), true
	if _, _, err := f.Store.SaveUploads(runID, req.Images); err != nil {
		return host.Run{}, err
	}
	return c.Turn(ctx, runID, req)
}

func (f *Fleet) Cancel(ctx context.Context, runID string) error {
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
	req := hostapi.AskRequest{Aside: q}
	if req.Credential, req.Env, err = f.lend("", run.Credential); err != nil {
		return event.Aside{}, err
	}
	req.Kit = f.kit(run.Profile, run.Repo)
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
	c, _, err := f.hostOf(runID)
	if err != nil {
		return host.Run{}, err
	}
	id, env, err := f.lend(credID, "")
	if err != nil {
		return host.Run{}, err
	}
	change := host.CredentialChange{Credential: id, Env: env, Name: name, From: from, By: by}
	return c.Update(ctx, runID, hostapi.UpdateRequest{Credential: &change})
}

func (f *Fleet) Delete(ctx context.Context, runID string) (host.Run, error) {
	c, _, err := f.hostOf(runID)
	if err != nil {
		return host.Run{}, err
	}
	return c.Delete(ctx, runID)
}

// Wake starts the run's sandbox without work; with services it also starts
// the servers the run remembers, so its previews work again.
func (f *Fleet) Wake(ctx context.Context, runID string, services bool) (host.Run, error) {
	c, run, err := f.hostOf(runID)
	if err != nil {
		return host.Run{}, err
	}
	req := hostapi.WakeRequest{Services: services}
	if req.Credential, req.Env, err = f.lend("", run.Credential); err != nil {
		return host.Run{}, err
	}
	req.Kit = f.kit(run.Profile, run.Repo)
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
	c, run, err := f.hostOf(runID)
	if err != nil {
		if run != nil && run.State == host.StateExpired {
			return nil, fmt.Errorf("run %s has expired, its work state is gone", runID)
		}
		return nil, err
	}
	return c.Inspect(ctx, runID, args...)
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

// NoteRefused tells a run's host that its sandbox was refused target, a
// destination off the server's allowlist, so the run asks about it.
func (f *Fleet) NoteRefused(ctx context.Context, runID, target string) error {
	c, _, err := f.hostOf(runID)
	if err != nil {
		return err
	}
	return c.NoteRefused(ctx, runID, target)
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
func (f *Fleet) GC(ctx context.Context, dryRun bool) ([]host.Action, error) {
	all := []host.Action{}
	var errs []error
	for _, v := range f.Hosts() {
		if !v.Connected {
			continue
		}
		actions, err := f.Client(v.ID).GC(ctx, dryRun)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", v.Name, err))
			continue
		}
		all = append(all, actions...)
	}
	return all, errors.Join(errs...)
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

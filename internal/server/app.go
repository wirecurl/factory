package server

import (
	"context"
	"encoding/json"
	"io"
	"log"
	"maps"
	"net/http"
	"strings"
	"time"

	"factory/internal/event"
	"factory/internal/host"
	"factory/internal/hostapi"
)

// When a run's app is to start and its repository has no factory.yml, the
// run asks what to do (see host.AppDecision). The answers act here: a run
// of its own that sets the app up and opens a pull request, a message to
// the agent of this run, or the repository no longer asking.

// setupSource marks the runs that set a repository's app up.
const setupSource = "Factory"
const setupRef = "factory.yml"

// setupPrompt is the task of a run that sets a repository's app up.
const setupPrompt = `Make this repository's app start by itself in Factory: write a factory.yml, as your instructions describe.

1. Find out how the app is set up and started, whatever the stack: the README and other docs, the task runner the project uses (mise, make, just, npm/pnpm/yarn scripts, composer, rake, gradle, ...), Compose files, .env templates. The Compose services that run from images, such as a database, are already up.
2. Use the entry points the project has, or add them in the tool it already uses (a mise task, a Makefile target, an npm script, bin/setup, ...): a setup that installs dependencies, migrates the database and creates what the app needs to be used, such as a test user, only when it is missing, and never waits for input; and the commands that start the app's servers for development.
3. Write factory.yml in the repository's root, pointing at them.
4. Check it as a new run would have it: run the setup twice, start every start command in the background, check that the app answers on its ports, sign in when it has a sign-in, and take a screenshot with Playwright.
5. Note in AGENTS.md, briefly, how to sign in to the running app (create the file when it is missing).
6. Commit in small steps and push the branch.

When you need a decision, such as the test user's name and password, which app is meant in a repository with several, or whether to load seed data, ask me with a form. Change nothing else in the project. End with a short summary: what the setup does, which ports the app answers on, and how to sign in. Factory opens the pull request from it.`

// herePrompt asks a run's agent to start the app for this run only.
const herePrompt = `Set up the app and start it for this run, so it can be used in the preview: install what it needs, prepare the database (migrations, a test user and seed data when the project needs them) and start its servers in the background, with their output in files. Ask me with a form when you need a decision. Do not add a factory.yml in this run. End with the ports the app answers on and how to sign in.`

// decideApp answers the question about a missing factory.yml:
// {"decision": "setup" | "here" | "never" | "ask"}.
func (s *Server) decideApp(w http.ResponseWriter, r *http.Request) {
	id, ok := s.runID(w, r)
	if !ok {
		return
	}
	var d host.AppDecision
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<12)).Decode(&d); err != nil {
		fail(w, http.StatusBadRequest, "body must be JSON")
		return
	}
	run, err := s.Store.Load(id)
	if err != nil {
		fail(w, http.StatusNotFound, "no run "+id)
		return
	}
	d.Run = ""
	d.By = "Factory"
	if u, ok := UserFrom(r.Context()); ok {
		d.By = u.Name
	}
	switch d.Decision {
	case host.AppSetUp:
		if run.Repo == nil {
			fail(w, http.StatusBadRequest, "the run has no repository to set up")
			return
		}
		body := map[string]any{"prompt": setupPrompt, "owner": d.By, "repo": run.Repo.Name, "base": run.Repo.Base,
			"profile": run.Profile, "source": host.Source{Name: setupSource, Ref: setupRef}}
		b, err := s.inner(r, "POST", "/api/runs", body)
		if err != nil {
			fail(w, http.StatusConflict, "the run that sets the app up did not start: "+err.Error())
			return
		}
		var created host.Run
		_ = json.Unmarshal(b, &created)
		d.Run = created.ID
	case host.AppHere:
		if _, err := s.inner(r, "POST", "/api/runs/"+id+"/turns", map[string]any{"prompt": herePrompt, "owner": d.By}); err != nil {
			fail(w, http.StatusConflict, err.Error())
			return
		}
	case host.AppNever, host.AppAsk:
		if run.Repo == nil {
			fail(w, http.StatusBadRequest, "the run has no repository")
			return
		}
		if err := s.setAppQuiet(run.Repo.Name, d.Decision == host.AppNever); err != nil {
			fail(w, http.StatusBadRequest, err.Error())
			return
		}
	default:
		fail(w, http.StatusBadRequest, "decision must be setup, here, never or ask")
		return
	}
	got, err := s.Fleet.Update(r.Context(), id, hostapi.UpdateRequest{App: &d})
	if err != nil {
		fail(w, status(err), err.Error())
		return
	}
	writeJSON(w, http.StatusOK, got)
}

// setAppQuiet says whether runs of repo ask what to do when it has no
// factory.yml.
func (s *Server) setAppQuiet(repo string, quiet bool) error {
	allowMu.Lock()
	defer allowMu.Unlock()
	repo = strings.ToLower(repo)
	c := s.Config.Get()
	if c.AppQuiet[repo] == quiet {
		return nil
	}
	c.AppQuiet = maps.Clone(c.AppQuiet)
	if c.AppQuiet == nil {
		c.AppQuiet = map[string]bool{}
	}
	if quiet {
		c.AppQuiet[repo] = true
	} else {
		delete(c.AppQuiet, repo)
	}
	return s.Config.Put(c)
}

// OnRunEvent is told every event from the hosts. When a run that sets a
// repository's app up ends a turn with commits, it opens the pull request.
func (s *Server) OnRunEvent(e event.Event) {
	if e.Type != event.TurnCompleted || e.Run == "" {
		return
	}
	var d struct {
		StopReason string `json:"stopReason"`
	}
	if json.Unmarshal(e.Data, &d) == nil && d.StopReason == "cancelled" {
		return // stopped by a person: not done
	}
	run, err := s.Store.Load(e.Run)
	if err != nil || run.Repo == nil || run.Repo.PullRequest != nil || run.Source == nil ||
		run.Source.Name != setupSource || run.Source.Ref != setupRef {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(s.ctx(), 2*time.Minute)
		defer cancel()
		_, code, err := s.OpenPullRequest(ctx, run.ID, PullRequestRequest{Title: "Set up and start the app with factory.yml"}, setupSource)
		if err != nil && code != http.StatusConflict { // conflict: nothing committed yet
			log.Printf("run %s: the pull request for factory.yml: %v", run.ID, err)
		}
	}()
}

func (s *Server) ctx() context.Context {
	if s.Ctx != nil {
		return s.Ctx
	}
	return context.Background()
}

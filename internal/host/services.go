package host

import (
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"
	"time"

	"factory/internal/event"
)

// Service is how to start a server whose port the run publishes. When the
// sandbox goes to sleep its processes end; a woken sandbox starts its
// services again, so its previews work without the agent.
type Service struct {
	Port    int    `json:"port"`
	Command string `json:"command"`
	// Dir is the directory the command runs in; empty means the work
	// directory.
	Dir string `json:"dir,omitempty"`
	// Detected services come from the process seen listening on the port.
	// A person's own entry is never replaced by what is detected.
	Detected bool `json:"detected,omitempty"`
}

// Limits for services set through the API.
const (
	maxServices       = 16
	maxServiceCommand = 4096
)

// ValidateServices checks services a person sets and returns them as the
// run keeps them: one per port, sorted, not marked as detected.
func ValidateServices(in []Service) ([]Service, error) {
	if len(in) > maxServices {
		return nil, fmt.Errorf("a run has at most %d services", maxServices)
	}
	out := make([]Service, 0, len(in))
	seen := map[int]bool{}
	for _, s := range in {
		s.Command = strings.TrimSpace(s.Command)
		s.Dir = strings.TrimSpace(s.Dir)
		switch {
		case s.Port < 1 || s.Port > 65535 || s.Port == event.ForwardPort:
			return nil, fmt.Errorf("port %d cannot be published", s.Port)
		case seen[s.Port]:
			return nil, fmt.Errorf("port %d is listed twice", s.Port)
		case s.Command == "":
			return nil, fmt.Errorf("the service on port %d needs a command", s.Port)
		case len(s.Command) > maxServiceCommand:
			return nil, fmt.Errorf("the command for port %d is longer than %d characters", s.Port, maxServiceCommand)
		case strings.ContainsAny(s.Command, "\x00"):
			return nil, errors.New("a command cannot contain NUL")
		case s.Dir != "" && !path.IsAbs(s.Dir):
			return nil, fmt.Errorf("the directory for port %d must be an absolute path", s.Port)
		}
		seen[s.Port] = true
		s.Detected = false
		out = append(out, s)
	}
	slices.SortFunc(out, func(a, b Service) int { return a.Port - b.Port })
	return out, nil
}

// noteServicesLocked keeps the start commands the runner saw for listening
// ports. Ports that stop listening keep their service: remembering it past
// sleep is the point.
func (sb *sandbox) noteServicesLocked(data json.RawMessage) bool {
	var d struct {
		Ports []event.Port `json:"ports"`
	}
	if json.Unmarshal(data, &d) != nil {
		return false
	}
	changed := false
	for _, p := range d.Ports {
		if p.Command == "" {
			continue
		}
		i := slices.IndexFunc(sb.run.Services, func(s Service) bool { return s.Port == p.Port })
		next := Service{Port: p.Port, Command: p.Command, Dir: p.Dir, Detected: true}
		switch {
		case i < 0:
			if len(sb.run.Services) >= maxServices {
				continue
			}
			sb.run.Services = append(sb.run.Services, next)
		case !sb.run.Services[i].Detected || sb.run.Services[i] == next:
			continue
		default:
			sb.run.Services[i] = next
		}
		changed = true
	}
	if changed {
		slices.SortFunc(sb.run.Services, func(a, b Service) int { return a.Port - b.Port })
	}
	return changed
}

// AppState is how the last start of a run's app went.
type AppState struct {
	// State is starting, started, failed (setup or start), exited (a start
	// command ended), missing (no factory.yml and no known servers), or
	// stopped (the sandbox ended while it started).
	State string `json:"state"`
	// File is "factory.yml" when the app started from it.
	File  string   `json:"file,omitempty"`
	Setup string   `json:"setup,omitempty"`
	Start []string `json:"start,omitempty"`
	// Stage, Command, Code and Output tell what failed or ended.
	Stage   string    `json:"stage,omitempty"`
	Command string    `json:"command,omitempty"`
	Code    int       `json:"code,omitempty"`
	Output  string    `json:"output,omitempty"`
	Time    time.Time `json:"time"`
}

// StartServices starts the run's app in its live sandbox: as the
// repository's factory.yml says, or else the servers the run knows.
func (m *Manager) StartServices(runID string) error {
	sb := m.liveSandbox(runID)
	if sb == nil {
		return ErrAsleep
	}
	sb.mu.Lock()
	defer sb.mu.Unlock()
	if sb.stopping {
		return ErrAsleep
	}
	sb.startAppLocked("")
	return m.Store.Save(sb.run)
}

// StopApp stops the run's app in its live sandbox: its servers end, also
// those the agent started, and its Compose services stop, while the
// sandbox and the agent go on. A sleeping run has nothing running.
func (m *Manager) StopApp(runID string) error {
	sb := m.liveSandbox(runID)
	if sb == nil {
		return nil
	}
	sb.mu.Lock()
	defer sb.mu.Unlock()
	if sb.stopping {
		return nil
	}
	sb.send(event.Command{Type: "app-stop"})
	return nil
}

// startAppLocked asks the runner to start the app. Of servers that share
// a command, only the first is passed on, so the command starts once.
// by is "agent" when the agent asked for the app; an app started for
// anyone else is theirs, also when the agent started it before.
func (sb *sandbox) startAppLocked(by string) {
	var known []event.Service
	started := map[[2]string]bool{}
	for _, s := range sb.run.Services {
		key := [2]string{s.Command, s.Dir}
		if started[key] {
			continue
		}
		started[key] = true
		known = append(known, event.Service{Port: s.Port, Command: s.Command, Dir: s.Dir})
	}
	prev := sb.run.App
	next := &AppState{State: "starting", Time: time.Now().UTC()}
	if prev != nil {
		next.File, next.Setup, next.Start = prev.File, prev.Setup, slices.Clone(prev.Start)
	}
	if !sb.app || by != "agent" {
		sb.run.App = next
		sb.appBy = by
	}
	sb.app, sb.appRan = true, true
	sb.send(event.Command{Type: "app", Services: known, By: by})
}

// noteAppLocked keeps what the runner said about the app's start.
func (sb *sandbox) noteAppLocked(e event.Event) bool {
	var d event.App
	if json.Unmarshal(e.Data, &d) != nil {
		return false
	}
	st := &AppState{File: d.File, Setup: d.Setup, Start: d.Start, Stage: d.Stage, Command: d.Command, Code: d.Code, Output: d.Output, Time: e.Time}
	switch e.Type {
	case event.AppStarted:
		st.State = "started"
		sb.app, sb.appRan = true, true
		if d.By == "agent" && !d.AlreadyRunning {
			sb.appBy = "agent"
		}
	case event.AppFailed:
		st.State = "failed"
	case event.AppMissing:
		st.State = "missing"
	case event.AppExited:
		st.State = "exited"
		if prev := sb.run.App; prev != nil {
			st.Setup, st.Start = prev.Setup, prev.Start
		}
	case event.AppStopped:
		if d.Partial {
			return false // only servers the agent started itself; the app goes on
		}
		st.State = "stopped"
		sb.app, sb.appBy = false, ""
		if prev := sb.run.App; prev != nil {
			st.File, st.Setup, st.Start = prev.File, prev.Setup, prev.Start
		}
	}
	sb.run.App = st
	return true
}

// PreviewChange changes how a run's app and previews come back. Nil fields
// stay as they are; SetWake with a nil WakeOnVisit goes back to the
// default, which starts the app on a visit.
type PreviewChange struct {
	Services    *[]Service
	SetWake     bool
	WakeOnVisit *bool
	StartApp    *bool
}

// SetPreview applies a change to the run's services and wake-on-visit.
func (m *Manager) SetPreview(runID string, c PreviewChange) (Run, error) {
	var services []Service
	if c.Services != nil {
		var err error
		if services, err = ValidateServices(*c.Services); err != nil {
			return Run{}, err
		}
	}
	apply := func(r *Run) {
		if c.Services != nil {
			r.Services = services
		}
		if c.SetWake {
			r.WakeOnVisit = c.WakeOnVisit
		}
		if c.StartApp != nil {
			r.StartApp = *c.StartApp
		}
	}
	if sb := m.liveSandbox(runID); sb != nil {
		sb.mu.Lock()
		defer sb.mu.Unlock()
		apply(sb.run)
		return sb.run.copy(), m.Store.Save(sb.run)
	}
	run, err := m.Store.Load(runID)
	if err != nil {
		return Run{}, err
	}
	if run.State == StateExpired {
		return Run{}, fmt.Errorf("run %s has expired", runID)
	}
	apply(run)
	return run.copy(), m.Store.Save(run)
}

// StartsOnVisit tells whether opening a preview of the run should start its
// app, waking the sandbox when it sleeps: unless the run says no, and only
// when there is something to start.
func StartsOnVisit(r *Run) bool {
	if r == nil || r.State == StateExpired || (r.WakeOnVisit != nil && !*r.WakeOnVisit) {
		return false
	}
	return len(r.Services) > 0 || r.StartApp || (r.App != nil && r.App.File != "")
}

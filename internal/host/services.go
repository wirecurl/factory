package host

import (
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"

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

// StartServices starts the run's services in its live sandbox. A command
// that serves several ports is started once.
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
	started := map[[2]string]bool{}
	for _, s := range sb.run.Services {
		key := [2]string{s.Command, s.Dir}
		if started[key] {
			continue
		}
		started[key] = true
		sb.send(event.Command{Type: "service", Port: s.Port, Text: s.Command, Cwd: s.Dir})
	}
	return nil
}

// PreviewChange changes how a run's previews come back after sleep. Nil
// fields stay as they are; SetWake with a nil WakeOnVisit hands the run back
// to the host setting.
type PreviewChange struct {
	Services    *[]Service
	SetWake     bool
	WakeOnVisit *bool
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

// WakesOnVisit tells whether opening a preview of the run while it sleeps
// should wake it: the run's own choice or the host setting, and only when
// there is something to start.
func WakesOnVisit(r *Run, set Settings) bool {
	if r == nil || r.State == StateExpired || len(r.Services) == 0 {
		return false
	}
	if r.WakeOnVisit != nil {
		return *r.WakeOnVisit
	}
	return set.WakeOnVisit
}

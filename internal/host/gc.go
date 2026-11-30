package host

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"sort"
	"strconv"
	"syscall"
	"time"

	"factory/internal/event"
)

// Action is one thing cleanup did, or would do in a dry run, and why.
type Action struct {
	Kind   string `json:"kind"` // container, volume, run
	Name   string `json:"name"`
	Run    string `json:"run,omitempty"`
	Do     string `json:"do"`
	Reason string `json:"reason"`
	Error  string `json:"error,omitempty"`
}

type GCOptions struct {
	DryRun bool
	// Grace protects objects younger than this from the orphan checks, so
	// cleanup cannot race with a run that is just being created.
	Grace time.Duration
	// MinFree, when set, expires idle runs oldest first until the Docker
	// data directory has this many bytes free.
	MinFree    uint64
	DockerRoot string
	// HostID limits cleanup to the objects this host made. With
	// ClaimUnlabeled it also takes objects without a host label, made
	// before hosts had ids.
	HostID         string
	ClaimUnlabeled bool
}

func (o GCOptions) mine(labels map[string]string) bool {
	h := labels[LabelHost]
	return h == o.HostID || (h == "" && o.ClaimUnlabeled)
}

// GC brings what exists on the machine in line with the run records.
// It only touches Docker objects that carry Factory's label.
//
//  1. Containers: remove those past their deadline, without a run record,
//     or left over although their run is not in a turn.
//  2. Runs: mark runs whose sandbox vanished mid-turn as interrupted.
//  3. Runs: expire those whose retention ended, removing their volumes.
//  4. Volumes: remove those without a run record.
//  5. Disk pressure: expire idle runs early, oldest first.
//
// Every change to a run's state goes into its event log first, so a reader
// of the log alone sees it too.
func GC(ctx context.Context, s Store, o GCOptions) ([]Action, error) {
	var actions []Action
	now := time.Now().UTC()
	act := func(a Action, fn func() error) {
		if !o.DryRun && fn != nil {
			if err := fn(); err != nil {
				a.Error = err.Error()
			}
		}
		actions = append(actions, a)
	}

	runs, err := s.List()
	if err != nil {
		return nil, err
	}
	byID := map[string]*Run{}
	for _, r := range runs {
		byID[r.ID] = r
	}

	containers, err := managedContainers(ctx)
	if err != nil {
		return nil, err
	}
	live := map[string]bool{}
	for _, c := range containers {
		if !o.mine(c.Config.Labels) {
			continue
		}
		runID := c.Config.Labels[LabelRun]
		run := byID[runID]
		young := now.Sub(c.Created) < o.Grace
		deadline, _ := strconv.ParseInt(c.Config.Labels[LabelDeadline], 10, 64)
		reason := ""
		switch {
		case deadline > 0 && now.Unix() > deadline:
			reason = "past its maximum runtime"
		case run == nil && !young:
			reason = "no run record"
		case run != nil && !c.State.Running && !young:
			reason = "sandbox exited but was not removed"
		case run != nil && run.State == StateExpired:
			reason = "its run has expired"
		case run != nil && run.Container != c.Name && !young:
			reason = "not the run's current sandbox"
		}
		if reason == "" {
			if c.State.Running {
				live[runID] = true
			}
			continue
		}
		name := c.Name
		act(Action{Kind: "container", Name: name, Run: runID, Do: "remove", Reason: reason}, func() error {
			_, err := docker(ctx, "rm", "-f", name)
			return err
		})
	}

	expire := func(r *Run, reason string, mustSave bool) {
		if r.Repo != nil {
			saveErr := error(nil)
			act(Action{Kind: "run", Name: r.ID, Run: r.ID, Do: "keep unpushed work", Reason: "its work state is about to go"}, func() error {
				saveErr = saveWork(ctx, s, r, o.HostID)
				return saveErr
			})
			// Work that cannot be kept is not thrown away yet; it is tried
			// again next time, for a day.
			if saveErr != nil && mustSave {
				return
			}
		}
		for _, v := range []string{r.WorkVolume, r.HomeVolume} {
			name := v
			act(Action{Kind: "volume", Name: name, Run: r.ID, Do: "remove", Reason: reason}, func() error {
				_, err := docker(ctx, "volume", "rm", "-f", name)
				return err
			})
		}
		act(Action{Kind: "run", Name: r.ID, Run: r.ID, Do: "mark expired", Reason: reason}, func() error {
			if err := s.appendEvent(r.ID, expiredEvent(reason)); err != nil {
				return err
			}
			r.State, r.ExpiredWhy, r.ExpiresAt = StateExpired, reason, nil
			return s.Save(r)
		})
	}

	for _, r := range runs {
		switch {
		case (r.State == StateRunning || r.State == StateWaiting) && !live[r.ID] && now.Sub(r.Updated) > o.Grace:
			reason := "its sandbox is gone although a turn was in progress"
			act(Action{Kind: "run", Name: r.ID, Run: r.ID, Do: "mark interrupted", Reason: reason}, func() error {
				exp := now.Add(time.Duration(r.Keep))
				if err := s.appendEvent(r.ID, interruptedEvents(s.EventsPath(r.ID), reason, exp)...); err != nil {
					return err
				}
				r.State, r.Container, r.ExpiresAt = StateInterrupted, "", &exp
				return s.Save(r)
			})
		case r.State != StateRunning && r.State != StateWaiting && r.State != StateExpired && !live[r.ID] && r.ExpiresAt != nil && now.After(*r.ExpiresAt):
			expire(r, fmt.Sprintf("retention of %s after the last turn ended", r.Keep), now.Before(r.ExpiresAt.Add(24*time.Hour)))
		}
	}

	volumes, err := managedVolumes(ctx)
	if err != nil {
		return actions, err
	}
	for _, v := range volumes {
		if !o.mine(v.Labels) || byID[v.Labels[LabelRun]] != nil || now.Sub(v.CreatedAt) < o.Grace {
			continue
		}
		name := v.Name
		act(Action{Kind: "volume", Name: name, Run: v.Labels[LabelRun], Do: "remove", Reason: "no run record"}, func() error {
			_, err := docker(ctx, "volume", "rm", "-f", name)
			return err
		})
	}

	if o.MinFree > 0 {
		candidates := []*Run{}
		for _, r := range runs {
			if !live[r.ID] && (r.State == StateIdle || r.State == StateFailed || r.State == StateInterrupted) {
				candidates = append(candidates, r)
			}
		}
		sort.Slice(candidates, func(i, j int) bool { return candidates[i].Updated.Before(candidates[j].Updated) })
		for _, r := range candidates {
			free, err := freeBytes(o.DockerRoot)
			if err != nil || free >= o.MinFree {
				break
			}
			expire(r, fmt.Sprintf("disk pressure: %d MB free, %d MB wanted", free>>20, o.MinFree>>20), false)
			if o.DryRun {
				break // free space does not change in a dry run; report the first candidate only
			}
		}
	}
	return actions, nil
}

// Expire removes a run's work state now and keeps its record and event log.
func Expire(ctx context.Context, s Store, r *Run, reason string) error {
	// Removing it by hand still keeps what GitHub lacks, if it can.
	_ = saveWork(ctx, s, r, "")
	for _, v := range []string{r.WorkVolume, r.HomeVolume} {
		if _, err := docker(ctx, "volume", "rm", "-f", v); err != nil {
			return err
		}
	}
	if err := s.appendEvent(r.ID, expiredEvent(reason)); err != nil {
		return err
	}
	r.State, r.ExpiredWhy, r.ExpiresAt, r.Container = StateExpired, reason, nil, ""
	return s.Save(r)
}

func expiredEvent(reason string) event.Event {
	return event.New(event.RunExpired, map[string]string{"reason": reason})
}

// interruptedEvents are what a sandbox writes when it ends in the middle of
// a turn, for a run whose sandbox vanished before it could write them, as
// when its host stopped: requests still open are withdrawn, turns still in
// progress fail, and the sandbox has stopped.
func interruptedEvents(path, reason string, expires time.Time) []event.Event {
	turns, requests := openInLog(path)
	var evs []event.Event
	for _, id := range requests {
		evs = append(evs, event.New(event.RequestResolved, event.Resolved{ID: id, Outcome: "withdrawn"}))
	}
	for _, n := range turns {
		evs = append(evs, event.New(event.TurnFailed, map[string]any{"turn": n, "message": reason, "errorKind": "interrupted"}))
	}
	return append(evs, event.New(event.SandboxStopped, map[string]any{"reason": reason, "state": StateInterrupted, "expiresAt": expires}))
}

// openInLog reads a run's event log for what it left open: turns that
// started and never ended, and requests never settled, each in the order
// they began.
func openInLog(path string) (turns []int, requests []string) {
	f, err := os.Open(path)
	if err != nil {
		return nil, nil
	}
	defer f.Close()
	br := bufio.NewReaderSize(f, 1<<20)
	for {
		line, err := br.ReadBytes('\n')
		var e struct {
			Type string `json:"type"`
			Data struct {
				Turn int    `json:"turn"`
				ID   string `json:"id"`
			} `json:"data"`
		}
		if len(line) > 1 && json.Unmarshal(line, &e) == nil {
			switch e.Type {
			case event.TurnStarted:
				turns = append(turns, e.Data.Turn)
			case event.TurnCompleted, event.TurnFailed:
				turns = slices.DeleteFunc(turns, func(n int) bool { return n == e.Data.Turn })
			case event.PermissionAsked, event.QuestionAsked:
				requests = append(requests, e.Data.ID)
			case event.RequestResolved:
				requests = slices.DeleteFunc(requests, func(id string) bool { return id == e.Data.ID })
			}
		}
		if err != nil {
			return turns, requests
		}
	}
}

func freeBytes(path string) (uint64, error) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(path, &st); err != nil {
		return 0, err
	}
	return st.Bavail * uint64(st.Bsize), nil
}

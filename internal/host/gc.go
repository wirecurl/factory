package host

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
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
	// RepoImages lets cleanup remove repositories' images no run on this
	// host uses; they come from the server again when a run needs one. It
	// is off on the server's own machine, which builds them.
	RepoImages bool
	// Projects, when not nil, are the projects that exist: the folders of
	// others go. Without it, project folders stay.
	Projects map[string]bool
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
//  4. Volumes: remove those without a run record, and the package caches
//     of repositories no run on the host works in any more.
//  5. Disk pressure: expire idle runs early, oldest first.
//
// Standing runs never expire here; only a person deletes their work state.
//  6. Images of repositories no run uses, with RepoImages.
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
		case deadline > 0 && now.Unix() > deadline && !(run != nil && run.Standing && run.working()):
			// A standing run's sandbox ends after its turn; its host does that.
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
		for _, v := range r.volumes() {
			name := v
			act(Action{Kind: "volume", Name: name, Run: r.ID, Do: "remove", Reason: reason}, func() error {
				_, err := docker(ctx, "volume", "rm", "-f", name)
				return err
			})
		}
		act(Action{Kind: "run", Name: r.ID, Run: r.ID, Do: "mark expired", Reason: reason}, func() error {
			r.State, r.ExpiredWhy, r.ExpiresAt = StateExpired, reason, nil
			return s.Save(r)
		})
	}

	for _, r := range runs {
		switch {
		case (r.State == StateRunning || r.State == StateWaiting) && !live[r.ID] && now.Sub(r.Updated) > o.Grace:
			act(Action{Kind: "run", Name: r.ID, Run: r.ID, Do: "mark interrupted", Reason: "its sandbox is gone although a turn was in progress"}, func() error {
				r.State, r.Container, r.ExpiresAt = StateInterrupted, "", r.expiry(now)
				return s.Save(r)
			})
		case !r.Standing && !r.working() && r.State != StateExpired && !live[r.ID] && r.ExpiresAt != nil && now.After(*r.ExpiresAt):
			expire(r, fmt.Sprintf("retention of %s after the last turn ended", r.Keep), now.Before(r.ExpiresAt.Add(24*time.Hour)))
		}
	}

	volumes, err := managedVolumes(ctx)
	if err != nil {
		return actions, err
	}
	// Repositories that runs on this host still work in keep their cache.
	cached := map[string]bool{}
	for _, r := range runs {
		if r.Repo != nil && r.State != StateExpired {
			cached[strings.ToLower(r.Repo.Name)] = true
		}
	}
	for _, v := range volumes {
		if p := v.Labels[LabelProject]; p != "" {
			if o.Projects == nil || o.Projects[p] || !o.mine(v.Labels) || now.Sub(v.CreatedAt) < o.Grace {
				continue
			}
			name := v.Name
			act(Action{Kind: "volume", Name: name, Do: "remove", Reason: "its project is gone"}, func() error {
				_, err := docker(ctx, "volume", "rm", "-f", name)
				return err
			})
			continue
		}
		if repo := v.Labels[LabelCache]; repo != "" {
			if !o.mine(v.Labels) || cached[repo] || now.Sub(v.CreatedAt) < o.Grace {
				continue
			}
			name := v.Name
			act(Action{Kind: "volume", Name: name, Do: "remove", Reason: "no run of " + repo + " is left"}, func() error {
				_, err := docker(ctx, "volume", "rm", "-f", name)
				return err
			})
			continue
		}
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
			if !live[r.ID] && !r.Standing && (r.State == StateIdle || r.State == StateFailed || r.State == StateInterrupted) {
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

	if o.RepoImages {
		used := map[string]bool{}
		for _, r := range runs {
			if r.State != StateExpired {
				used[r.Image] = true
			}
		}
		names, err := docker(ctx, "image", "ls", "--filter", "label=factory.repo", "--format", "{{.Repository}}")
		if err != nil {
			return actions, err
		}
		for _, name := range strings.Fields(names) {
			if used[name] || name == "<none>" {
				continue
			}
			act(Action{Kind: "image", Name: name, Do: "remove", Reason: "no run on this host uses it"}, func() error {
				_, err := docker(ctx, "image", "rm", name)
				return err
			})
		}
	}
	return actions, nil
}

// Expire removes a run's work state now and keeps its record and event log.
func Expire(ctx context.Context, s Store, r *Run, reason string) error {
	// Removing it by hand still keeps what GitHub lacks, if it can.
	_ = saveWork(ctx, s, r, "")
	for _, v := range r.volumes() {
		if _, err := docker(ctx, "volume", "rm", "-f", v); err != nil {
			return err
		}
	}
	r.State, r.ExpiredWhy, r.ExpiresAt, r.Container = StateExpired, reason, nil, ""
	return s.Save(r)
}

func freeBytes(path string) (uint64, error) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(path, &st); err != nil {
		return 0, err
	}
	return st.Bavail * uint64(st.Bsize), nil
}

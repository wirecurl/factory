package project

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func open(t *testing.T) (*Store, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "projects.json")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	return s, path
}

func TestAProjectNeedsOnlyAName(t *testing.T) {
	s, path := open(t)
	p, err := s.Create(Project{Name: "  Shop  ", Owner: "u1", Members: []string{"u2", "u1", "", "u2"}})
	if err != nil {
		t.Fatal(err)
	}
	if p.ID == "" || p.Name != "Shop" || p.RunVisibility != Private || p.Repo != nil {
		t.Fatalf("created %+v", p)
	}
	// The owner is no member besides, and nobody is listed twice.
	if !slices.Equal(p.Members, []string{"u2"}) || !p.Has("u1") || !p.Has("u2") || p.Has("u3") || p.Has("") {
		t.Fatalf("members %v", p.Members)
	}
	again, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := again.Get(p.ID); !ok || got.Name != "Shop" {
		t.Fatalf("after reopening: %+v %v", got, ok)
	}
}

func TestWhatAProjectHoldsIsChecked(t *testing.T) {
	s, _ := open(t)
	for _, c := range []struct {
		p    Project
		want string
	}{
		{Project{Name: " "}, "needs a name"},
		{Project{Name: strings.Repeat("x", MaxName+1)}, "longer than"},
		{Project{Name: "a\nb"}, "one line"},
		{Project{Name: "a", Instructions: strings.Repeat("x", MaxInstructions+1)}, "instructions"},
		{Project{Name: "a", RunVisibility: "public"}, "runVisibility"},
		{Project{Name: "a", Members: people(MaxMembers + 1)}, "at most"},
	} {
		if _, err := s.Create(c.p); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%q: %v, want %q", c.p.Name, err, c.want)
		}
	}
	if len(s.List()) != 0 {
		t.Fatal("a refused project was kept")
	}
}

func people(n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = fmt.Sprintf("u%d", i+2)
	}
	return out
}

func TestMembersCountOncePerPerson(t *testing.T) {
	s, _ := open(t)
	twice := append(people(MaxMembers), people(MaxMembers)...)
	p, err := s.Create(Project{Name: "a", Owner: "u1", Members: append(twice, "u1", "")})
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Members) != MaxMembers {
		t.Fatalf("%d members", len(p.Members))
	}
}

func TestARepositoryIsConnectedChangedAndRemovedLater(t *testing.T) {
	s, _ := open(t)
	p, _ := s.Create(Project{Name: "Research", Owner: "u1"})
	set := func(r *Repo) Project {
		t.Helper()
		got, err := s.Update(p.ID, func(p *Project) error { p.Repo = r; return nil })
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if got := set(&Repo{Name: "acme/shop"}); got.Repo == nil || got.Repo.Name != "acme/shop" {
		t.Fatalf("connected: %+v", got.Repo)
	}
	if got := set(&Repo{Name: "acme/site", Base: "develop"}); got.Repo.Name != "acme/site" || got.Repo.Base != "develop" {
		t.Fatalf("changed: %+v", got.Repo)
	}
	if got := set(nil); got.Repo != nil {
		t.Fatalf("removed: %+v", got.Repo)
	}
}

func TestAnUpdateKeepsIdOwnerAndCreationAndCanBeRefused(t *testing.T) {
	s, _ := open(t)
	p, _ := s.Create(Project{Name: "Shop", Owner: "u1"})
	got, err := s.Update(p.ID, func(q *Project) error { q.ID, q.Owner, q.Name = "x", "u9", "Store"; return nil })
	if err != nil || got.ID != p.ID || got.Owner != "u1" || got.Name != "Store" || !got.Created.Equal(p.Created) {
		t.Fatalf("update: %+v %v", got, err)
	}
	if _, err := s.Update(p.ID, func(q *Project) error { q.Name = ""; return nil }); err == nil {
		t.Fatal("an empty name was kept")
	}
	refused := errors.New("no")
	if _, err := s.Update(p.ID, func(*Project) error { return refused }); !errors.Is(err, refused) {
		t.Fatalf("refused: %v", err)
	}
	if cur, _ := s.Get(p.ID); cur.Name != "Store" {
		t.Fatalf("after refusals: %+v", cur)
	}
	if _, err := s.Update("p_none", func(*Project) error { return nil }); !errors.Is(err, ErrNotFound) {
		t.Fatalf("no such project: %v", err)
	}
}

func TestRunsBelongToAProjectOrNone(t *testing.T) {
	s, path := open(t)
	p, _ := s.Create(Project{Name: "Shop", Owner: "u1"})
	if got := s.Run("r1"); got != (RunInfo{Visibility: Private}) {
		t.Fatalf("an unknown run: %+v", got)
	}
	if err := s.SetRun("r1", RunInfo{Project: p.ID, Visibility: Shared}); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		info RunInfo
		want string
	}{
		{RunInfo{Project: p.ID, Visibility: "public"}, "visibility"},
		{RunInfo{Project: "p_none", Visibility: Private}, ErrNotFound.Error()},
		{RunInfo{Visibility: Shared}, "private"},
	} {
		if err := s.SetRun("r1", c.info); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%+v: %v, want %q", c.info, err, c.want)
		}
	}
	again, _ := Open(path)
	if got := again.Run("r1"); got != (RunInfo{Project: p.ID, Visibility: Shared}) {
		t.Fatalf("after refusals and reopening: %+v", got)
	}
	if err := s.SetRun("r1", RunInfo{Visibility: Private}); err != nil {
		t.Fatal(err)
	}
	if got := s.Run("r1"); got.Project != "" {
		t.Fatalf("taken out: %+v", got)
	}
}

func TestRemovingAProjectLeavesItsRunsWithoutOne(t *testing.T) {
	s, _ := open(t)
	p, _ := s.Create(Project{Name: "Shop", Owner: "u1"})
	q, _ := s.Create(Project{Name: "Site", Owner: "u1"})
	_ = s.SetRun("r1", RunInfo{Project: p.ID, Visibility: Shared})
	_ = s.SetRun("r2", RunInfo{Project: q.ID, Visibility: Shared})
	if err := s.Remove(p.ID); err != nil {
		t.Fatal(err)
	}
	if got := s.Run("r1"); got != (RunInfo{Visibility: Private}) {
		t.Fatalf("the removed project's run: %+v", got)
	}
	if got := s.Run("r2"); got.Project != q.ID {
		t.Fatalf("another project's run: %+v", got)
	}
	if err := s.Remove(p.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("twice: %v", err)
	}
}

func TestEarlierRunsAreSortedIntoProjectsOnce(t *testing.T) {
	s, path := open(t)
	day := func(d int) time.Time { return time.Date(2026, 12, d, 0, 0, 0, 0, time.UTC) }
	runs := []Earlier{
		{ID: "r1", Repo: "acme/shop", Owner: "ada", Created: day(1)},
		{ID: "r2", Repo: "Acme/Shop", Owner: "bob", Created: day(3)},
		// the newest run's person is gone; the newest known one owns it
		{ID: "r3", Repo: "acme/shop", Owner: "", Created: day(4)},
		{ID: "r4", Repo: "acme/site", Owner: "", Created: day(2)},
		{ID: "r5", Repo: "", Owner: "ada", Created: day(2)},
	}
	if err := s.Migrate(runs); err != nil {
		t.Fatal(err)
	}
	list := s.List()
	if len(list) != 1 {
		t.Fatalf("projects: %+v", list)
	}
	p := list[0]
	// named as the newest run with a known owner wrote it
	if p.Name != "Shop" || p.Owner != "bob" || !slices.Equal(p.Members, []string{"ada"}) || p.Repo.Name != "Acme/Shop" || p.RunVisibility != Private {
		t.Fatalf("project: %+v", p)
	}
	for _, id := range []string{"r1", "r2", "r3"} {
		if got := s.Run(id); got != (RunInfo{Project: p.ID, Visibility: Private}) {
			t.Errorf("%s: %+v", id, got)
		}
	}
	for _, id := range []string{"r4", "r5"} {
		if got := s.Run(id); got.Project != "" {
			t.Errorf("%s: %+v", id, got)
		}
	}
	again, _ := Open(path)
	if err := again.Migrate(append(runs, Earlier{ID: "r6", Repo: "acme/new", Owner: "ada"})); err != nil || len(again.List()) != 1 {
		t.Fatalf("a second migration: %v, %d projects", err, len(again.List()))
	}
}

func TestMigratingABusyRepositoryWithALongNameWorks(t *testing.T) {
	s, _ := open(t)
	long := "acme/" + strings.Repeat("x", 100)
	var runs []Earlier
	for i := range 3 * MaxMembers {
		// many runs of the same people, and more people than a project takes
		runs = append(runs, Earlier{ID: fmt.Sprintf("r%d", i), Repo: long, Owner: fmt.Sprintf("u%d", i%(MaxMembers+5)), Created: time.Unix(int64(i), 0)})
	}
	if err := s.Migrate(runs); err != nil {
		t.Fatal(err)
	}
	p := s.List()[0]
	if len([]rune(p.Name)) != MaxName || len(p.Members) != MaxMembers || p.Repo.Name != long {
		t.Fatalf("project %q with %d members", p.Name, len(p.Members))
	}
	if s.Run("r0").Project != p.ID {
		t.Fatal("an early run was left out")
	}
}

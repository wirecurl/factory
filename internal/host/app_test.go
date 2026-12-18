package host

import (
	"encoding/json"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	"factory/internal/event"
)

func TestCacheVolumeNames(t *testing.T) {
	a, b := CacheVolume("Acme/Shop"), CacheVolume("acme/shop")
	if a != b || !strings.HasPrefix(a, "factory-cache-acme-shop-") {
		t.Fatalf("names %q and %q", a, b)
	}
	if CacheVolume("acme/shop-x") == a {
		t.Fatal("two repositories share a cache")
	}
}

func TestARepositorysRunsShareItsCache(t *testing.T) {
	m, f := newTestManager(t, awake(DefaultSettings()))
	var args []string
	spawn := m.spawn
	m.spawn = func(a []string) *exec.Cmd {
		args = a
		return spawn(a)
	}
	o := newRun("ada")
	o.Repo = &Repo{Name: "acme/shop", Branch: "factory/x"}
	if _, err := prompt(t, m, o, "hello"); err != nil {
		t.Fatal(err)
	}
	name := CacheVolume("acme/shop")
	if !strings.Contains(strings.Join(args, " "), "-v "+name+":/cache -e FACTORY_CACHE=/cache") {
		t.Fatalf("the sandbox does not get the cache: %v", args)
	}
	f.mu.Lock()
	_, made := f.volumes[name]
	chowned := slices.ContainsFunc(f.inspected, func(s string) bool { return strings.Contains(s, name+":/shared") && strings.Contains(s, "chown") })
	f.mu.Unlock()
	if !made || !chowned {
		t.Fatalf("volume made %v, handed to the sandbox's user %v", made, chowned)
	}
}

func TestGCRemovesTheCacheOfRepositoriesWithoutRuns(t *testing.T) {
	m, f := newTestManager(t, DefaultSettings())
	old := time.Now().Add(-48 * time.Hour)
	f.volumes[CacheVolume("acme/shop")] = volume{Name: CacheVolume("acme/shop"), CreatedAt: old, Labels: map[string]string{LabelManaged: "true", LabelCache: "acme/shop"}}
	f.volumes[CacheVolume("acme/gone")] = volume{Name: CacheVolume("acme/gone"), CreatedAt: old, Labels: map[string]string{LabelManaged: "true", LabelCache: "acme/gone"}}
	if err := m.Store.Put(&Run{ID: "r1", State: StateIdle, Repo: &Repo{Name: "Acme/Shop"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := GC(t.Context(), m.Store, GCOptions{Grace: time.Hour}); err != nil {
		t.Fatal(err)
	}
	if f.wasRemoved("volume:" + CacheVolume("acme/shop")) {
		t.Error("the cache of a repository with a run was removed")
	}
	if !f.wasRemoved("volume:" + CacheVolume("acme/gone")) {
		t.Error("the cache of a repository without runs stayed")
	}
}

func TestDecideAppRecordsTheAnswer(t *testing.T) {
	m, _ := newTestManager(t, awake(DefaultSettings()))
	run, _ := prompt(t, m, newRun("ada"), "hello")

	if _, err := m.DecideApp(run.ID, AppDecision{Decision: "maybe"}); err == nil {
		t.Fatal("an unknown answer was taken")
	}
	got, err := m.DecideApp(run.ID, AppDecision{Decision: AppNever, By: "ada"})
	if err != nil || !got.AppQuiet {
		t.Fatalf("after never: %+v, %v", got, err)
	}
	m.Stop(run.ID, "test")
	if got, err = m.DecideApp(run.ID, AppDecision{Decision: AppAsk, By: "ada"}); err != nil || got.AppQuiet {
		t.Fatalf("after ask, asleep: %+v, %v", got, err)
	}
	var decided []string
	for _, e := range readEvents(t, m.Store, run.ID) {
		if e.Type == event.AppDecided {
			var d AppDecision
			_ = json.Unmarshal(e.Data, &d)
			decided = append(decided, d.Decision+" by "+d.By)
		}
	}
	if !slices.Equal(decided, []string{"never by ada", "ask by ada"}) {
		t.Fatalf("app.decided = %v", decided)
	}
}

func TestMissingDataTellsTheRepositoryAndWhetherToAsk(t *testing.T) {
	var d event.App
	_ = json.Unmarshal(missingData(nil, &Run{Repo: &Repo{Name: "acme/shop"}, AppQuiet: true}), &d)
	if !d.Quiet || d.Repo != "acme/shop" {
		t.Fatalf("app.missing = %+v", d)
	}
	var bare event.App
	_ = json.Unmarshal(missingData([]byte(`{}`), &Run{}), &bare)
	if bare.Quiet || bare.Repo != "" {
		t.Fatalf("app.missing without repository = %+v", bare)
	}
}

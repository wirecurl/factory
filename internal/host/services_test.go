package host

import (
	"slices"
	"strings"
	"testing"

	"factory/internal/event"
)

func servicesOf(t *testing.T, m *Manager, id string) []Service {
	t.Helper()
	run, err := m.Store.Load(id)
	if err != nil {
		t.Fatal(err)
	}
	return run.Services
}

func TestDetectedStartCommandsAreRemembered(t *testing.T) {
	m, _ := newTestManager(t, awake(DefaultSettings()))
	run, _ := prompt(t, m, newRun("ada"), "serve with commands")

	want := []Service{
		{Port: 3000, Command: "npm run dev", Dir: "/work/app", Detected: true},
		{Port: 3001, Command: "npm run dev", Dir: "/work/app", Detected: true},
		{Port: 8080, Command: "python3 -m http.server 8080", Dir: "/work", Detected: true},
	}
	if got := servicesOf(t, m, run.ID); !slices.Equal(got, want) {
		t.Fatalf("services = %+v\nwant       %+v", got, want)
	}

	// They outlive the sandbox: that is what they are for.
	m.Stop(run.ID, "test")
	if got := servicesOf(t, m, run.ID); len(got) != 3 {
		t.Fatalf("services after sleep = %+v", got)
	}
}

func TestAPersonsServiceIsNotReplacedByDetection(t *testing.T) {
	m, _ := newTestManager(t, awake(DefaultSettings()))
	run, _ := prompt(t, m, newRun("ada"), "hello")
	mine := []Service{{Port: 3000, Command: "PORT=3000 npm start", Detected: true}}
	if _, err := m.SetPreview(run.ID, PreviewChange{Services: &mine}); err != nil {
		t.Fatal(err)
	}
	if _, err := prompt(t, m, TurnOptions{RunID: run.ID}, "serve with commands"); err != nil {
		t.Fatal(err)
	}
	got := servicesOf(t, m, run.ID)
	if len(got) != 3 || got[0] != (Service{Port: 3000, Command: "PORT=3000 npm start"}) {
		t.Fatalf("services = %+v; the person's entry for 3000 must stay", got)
	}
}

func TestStartServicesStartsEachCommandOnce(t *testing.T) {
	m, _ := newTestManager(t, awake(DefaultSettings()))
	run, _ := prompt(t, m, newRun("ada"), "serve with commands")
	m.Stop(run.ID, "test")

	if err := m.StartServices(run.ID); err != ErrAsleep {
		t.Fatalf("starting services of a sleeping run = %v, want ErrAsleep", err)
	}
	if _, err := m.Wake(t.Context(), TurnOptions{RunID: run.ID}); err != nil {
		t.Fatal(err)
	}
	if err := m.StartServices(run.ID); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "two services started", func() bool {
		return count(eventTypes(readEvents(t, m.Store, run.ID)), event.ServiceStarted) >= 2
	})
	var started []string
	for _, e := range readEvents(t, m.Store, run.ID) {
		if e.Type == event.ServiceStarted {
			started = append(started, string(e.Data))
		}
	}
	if len(started) != 2 || !strings.Contains(strings.Join(started, " "), `"command":"npm run dev","dir":"/work/app"`) {
		t.Fatalf("started %v; npm run dev serves two ports and must start once", started)
	}
}

func TestValidateServices(t *testing.T) {
	ok, err := ValidateServices([]Service{
		{Port: 8080, Command: " make serve ", Dir: "/work/site", Detected: true},
		{Port: 3000, Command: "npm run dev"},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []Service{{Port: 3000, Command: "npm run dev"}, {Port: 8080, Command: "make serve", Dir: "/work/site"}}
	if !slices.Equal(ok, want) {
		t.Fatalf("validated = %+v, want %+v", ok, want)
	}
	if none, err := ValidateServices(nil); err != nil || len(none) != 0 {
		t.Fatalf("no services = %+v, %v", none, err)
	}

	many := make([]Service, maxServices+1)
	for i := range many {
		many[i] = Service{Port: 3000 + i, Command: "x"}
	}
	for name, bad := range map[string][]Service{
		"port 0":            {{Port: 0, Command: "x"}},
		"port too high":     {{Port: 65536, Command: "x"}},
		"forward port":      {{Port: event.ForwardPort, Command: "x"}},
		"twice":             {{Port: 3000, Command: "a"}, {Port: 3000, Command: "b"}},
		"empty command":     {{Port: 3000, Command: "  "}},
		"long command":      {{Port: 3000, Command: strings.Repeat("x", maxServiceCommand+1)}},
		"relative dir":      {{Port: 3000, Command: "x", Dir: "app"}},
		"too many services": many,
	} {
		if _, err := ValidateServices(bad); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}

func TestSetPreviewChangesOnlyWhatItNames(t *testing.T) {
	m, _ := newTestManager(t, awake(DefaultSettings()))
	run, _ := prompt(t, m, newRun("ada"), "serve with commands")

	on := true
	got, err := m.SetPreview(run.ID, PreviewChange{SetWake: true, WakeOnVisit: &on})
	if err != nil || got.WakeOnVisit == nil || !*got.WakeOnVisit || len(got.Services) != 3 {
		t.Fatalf("after turning wake-on-visit on: %+v, %v", got, err)
	}
	none := []Service{}
	if got, err = m.SetPreview(run.ID, PreviewChange{Services: &none}); err != nil || len(got.Services) != 0 || got.WakeOnVisit == nil {
		t.Fatalf("after clearing services: %+v, %v", got, err)
	}
	if got, err = m.SetPreview(run.ID, PreviewChange{SetWake: true}); err != nil || got.WakeOnVisit != nil {
		t.Fatalf("after handing back to the host setting: %+v, %v", got, err)
	}
	bad := []Service{{Port: 0, Command: "x"}}
	if _, err := m.SetPreview(run.ID, PreviewChange{Services: &bad}); err == nil {
		t.Fatal("an invalid service was stored")
	}

	// A sleeping run is changed in its record.
	m.Stop(run.ID, "test")
	if got, err = m.SetPreview(run.ID, PreviewChange{SetWake: true, WakeOnVisit: &on}); err != nil || got.WakeOnVisit == nil {
		t.Fatalf("changing a sleeping run: %+v, %v", got, err)
	}
	if stored, _ := m.Store.Load(run.ID); stored.WakeOnVisit == nil || !*stored.WakeOnVisit {
		t.Fatal("the change to a sleeping run was not stored")
	}
}

func TestWakesOnVisit(t *testing.T) {
	on, off := true, false
	svc := []Service{{Port: 3000, Command: "npm run dev"}}
	hostOn, hostOff := Settings{WakeOnVisit: true}, Settings{}
	cases := []struct {
		name string
		run  *Run
		set  Settings
		want bool
	}{
		{"host setting on", &Run{Services: svc}, hostOn, true},
		{"host setting off", &Run{Services: svc}, hostOff, false},
		{"run says yes", &Run{Services: svc, WakeOnVisit: &on}, hostOff, true},
		{"run says no", &Run{Services: svc, WakeOnVisit: &off}, hostOn, false},
		{"nothing to start", &Run{WakeOnVisit: &on}, hostOn, false},
		{"expired", &Run{Services: svc, WakeOnVisit: &on, State: StateExpired}, hostOn, false},
		{"no run", nil, hostOn, false},
	}
	for _, c := range cases {
		if got := WakesOnVisit(c.run, c.set); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

// Right after a sandbox starts Docker may print "invalid IP" for it. The
// preview must wait for the real address instead of keeping that one.
func TestSandboxAddressIsNotTakenBeforeItIsValid(t *testing.T) {
	m, f := newTestManager(t, awake(DefaultSettings()))
	run, _ := prompt(t, m, newRun("ada"), "hello")
	sb := m.liveSandbox(run.ID)

	if _, err := sb.address(t.Context()); err != ErrNoAddress {
		t.Fatalf("address before the network is attached: %v, want ErrNoAddress", err)
	}
	f.mu.Lock()
	f.ips = []string{"172.18.0.9 ", "10.0.0.1"}
	f.mu.Unlock()
	for range 2 {
		if ip, err := sb.address(t.Context()); err != nil || ip != "172.18.0.9" {
			t.Fatalf("address = %q, %v", ip, err)
		}
	}
}

// A woken sandbox cannot forward to its ports before the runner's session
// has started; the preview says so instead of failing.
func TestDialingASandboxThatIsStillStarting(t *testing.T) {
	m, _ := newTestManager(t, awake(DefaultSettings()))
	m.PreviewDomain = "preview.example"
	run, _ := prompt(t, m, newRun("ada"), "serve")
	stored, _ := m.Store.Load(run.ID)
	sb := m.liveSandbox(run.ID)
	sb.mu.Lock()
	sb.ready = false
	sb.mu.Unlock()
	if _, err := m.DialPort(t.Context(), stored.PreviewKey, 3000); err != ErrStarting {
		t.Fatalf("dial before the session started: %v, want ErrStarting", err)
	}
	sb.mu.Lock()
	sb.ready = true
	sb.mu.Unlock()
	if _, err := m.DialPort(t.Context(), stored.PreviewKey, 3000); err != ErrStarting {
		t.Fatalf("dial before the sandbox has an address: %v, want ErrStarting", err)
	}
}

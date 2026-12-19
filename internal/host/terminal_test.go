package host

import (
	"errors"
	"io"
	"os/exec"
	"slices"
	"testing"

	"factory/internal/event"
)

func TestAPersonsShellRunsInTheAwakeSandboxAndIsNoted(t *testing.T) {
	m, _ := newTestManager(t, awake(DefaultSettings()))
	var args []string
	m.attach = func(a []string) *exec.Cmd {
		args = a
		return exec.Command("cat")
	}
	run, _ := prompt(t, m, newRun("ada"), "hello")

	sh, err := m.Terminal(run.ID, "Ada")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(args[:2], []string{"exec", "-i"}) || !slices.Equal(args[3:], []string{"/factory/factory", "terminal"}) {
		t.Fatalf("docker %v", args)
	}
	if _, err := sh.Write([]byte("hi")); err != nil {
		t.Fatal(err)
	}
	got := make([]byte, 2)
	if _, err := io.ReadFull(sh, got); err != nil || string(got) != "hi" {
		t.Fatalf("read %q, %v", got, err)
	}
	if d := lastOf(t, m, run.ID, event.TerminalOpened); d["by"] != "Ada" {
		t.Fatalf("terminal.opened = %v", d)
	}
	// Closing ends the shell, and its output with it.
	sh.Close()
	if _, err := io.ReadAll(sh); err != nil {
		t.Fatalf("after closing: %v", err)
	}
}

func TestNoShellWithoutAnAwakeSandbox(t *testing.T) {
	m, _ := newTestManager(t, awake(DefaultSettings()))
	m.attach = func([]string) *exec.Cmd { return exec.Command("cat") }
	run, _ := prompt(t, m, newRun("ada"), "hello")
	m.Stop(run.ID, "test")
	m.Wait(run.ID)

	if _, err := m.Terminal(run.ID, "Ada"); !errors.Is(err, ErrAsleep) {
		t.Fatalf("a sleeping run: %v", err)
	}
	if _, err := m.Terminal("no-such-run", "Ada"); err == nil || errors.Is(err, ErrAsleep) {
		t.Fatalf("an unknown run: %v", err)
	}
	for _, e := range readEvents(t, m.Store, run.ID) {
		if e.Type == event.TerminalOpened {
			t.Fatal("a terminal that did not open was noted")
		}
	}
}

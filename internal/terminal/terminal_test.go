package terminal

import (
	"bytes"
	"context"
	"io"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestFramesCarryInputAndSizes(t *testing.T) {
	var wire bytes.Buffer
	for _, msg := range [][]byte{Message(Input, []byte("ls\r")), Message(Size, SizePayload(120, 40)), Message(Input, []byte("exit\r"))} {
		if err := Forward(&wire, msg); err != nil {
			t.Fatal(err)
		}
	}
	var in bytes.Buffer
	var sizes [][2]uint16
	err := read(&wire, &in, func(cols, rows uint16) error {
		sizes = append(sizes, [2]uint16{cols, rows})
		return nil
	})
	if err != nil || in.String() != "ls\rexit\r" || len(sizes) != 1 || sizes[0] != [2]uint16{120, 40} {
		t.Fatalf("input %q, sizes %v, %v", in.String(), sizes, err)
	}
}

func TestForwardRefusesWhatIsNoFrame(t *testing.T) {
	for name, msg := range map[string][]byte{
		"empty":        nil,
		"unknown kind": Message(7, []byte("x")),
		"short size":   Message(Size, []byte{0, 80}),
		"too much":     Message(Input, make([]byte, MaxFrame+1)),
	} {
		var wire bytes.Buffer
		if err := Forward(&wire, msg); err == nil || wire.Len() > 0 {
			t.Errorf("%s: forwarded %d bytes, %v", name, wire.Len(), err)
		}
	}
}

func TestReadStopsAtABrokenFrame(t *testing.T) {
	wire := bytes.NewReader([]byte{Input, 0, 0, 0, 5, 'a'})
	if err := read(wire, io.Discard, nil); err == nil {
		t.Fatal("a cut frame was taken")
	}
	huge := bytes.NewReader([]byte{Input, 0xff, 0xff, 0xff, 0xff})
	if err := read(huge, io.Discard, nil); err == nil {
		t.Fatal("a frame beyond the limit was taken")
	}
}

type buffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (b *buffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.Write(p)
}

func (b *buffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.String()
}

func TestAShellGetsATerminalOfTheWindowsSize(t *testing.T) {
	var wire bytes.Buffer
	_ = Forward(&wire, Message(Size, SizePayload(100, 30)))
	_ = Forward(&wire, Message(Input, []byte("hi\n")))
	pr, pw := io.Pipe()
	go func() {
		_, _ = pw.Write(wire.Bytes())
	}()
	var out buffer
	err := Serve(context.Background(), pr, &out, exec.Command("sh", "-c", `read x; stty size; [ -t 0 ] && echo "got $x"`))
	if err != nil {
		t.Fatal(err)
	}
	if got := out.String(); !strings.Contains(got, "30 100") || !strings.Contains(got, "got hi") {
		t.Fatalf("output %q", got)
	}
}

func TestTheShellEndsWhenThePersonLeaves(t *testing.T) {
	pr, pw := io.Pipe()
	done := make(chan error, 1)
	go func() { done <- Serve(context.Background(), pr, io.Discard, exec.Command("sh", "-c", "sleep 30")) }()
	time.Sleep(100 * time.Millisecond)
	pw.Close()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the shell outlived the person")
	}
}

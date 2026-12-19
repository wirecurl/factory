package host

import (
	"io"
	"os/exec"
	"sync"
	"time"

	"factory/internal/event"
)

// Terminal opens a shell in the run's awake sandbox for a person, by
// name, and notes in the run's log that they did. The shell reads frames
// (see package terminal) and runs as the agent does. Using it counts as
// activity, so the sandbox stays awake meanwhile.
func (m *Manager) Terminal(runID, by string) (io.ReadWriteCloser, error) {
	m.mu.Lock()
	sb := m.live[runID]
	m.mu.Unlock()
	if sb == nil {
		if _, err := m.Store.Load(runID); err != nil {
			return nil, err
		}
		return nil, ErrAsleep
	}
	sb.mu.Lock()
	name, stopping, ready := sb.run.Container, sb.stopping, sb.ready
	sb.mu.Unlock()
	switch {
	case stopping || name == "":
		return nil, ErrAsleep
	case !ready:
		return nil, ErrStarting
	}
	args := []string{"exec", "-i", name, "/factory/factory", "terminal"}
	cmd := exec.Command("docker", args...)
	if m.attach != nil {
		cmd = m.attach(args)
	}
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, w := io.Pipe()
	cmd.Stdout, cmd.Stderr = w, w
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	done := make(chan struct{})
	go func() {
		w.CloseWithError(cmd.Wait())
		close(done)
	}()
	if err := m.Note(runID, event.New(event.TerminalOpened, map[string]string{"by": by})); err != nil {
		_ = cmd.Process.Kill()
		return nil, err
	}
	sb.touch()
	return &shell{sb: sb, cmd: cmd, in: in, out: out, done: done}, nil
}

type shell struct {
	sb   *sandbox
	cmd  *exec.Cmd
	in   io.WriteCloser
	out  *io.PipeReader
	done chan struct{} // closed once Docker ended
	once sync.Once
}

func (s *shell) Read(p []byte) (int, error) {
	n, err := s.out.Read(p)
	if n > 0 {
		s.sb.touch()
	}
	return n, err
}

func (s *shell) Write(p []byte) (int, error) {
	s.sb.touch()
	return s.in.Write(p)
}

// Close ends the shell: its input ends, so it hangs up; Docker is killed
// if it lingers.
func (s *shell) Close() error {
	s.once.Do(func() {
		_ = s.in.Close()
		go func() {
			select {
			case <-s.done:
			case <-time.After(5 * time.Second):
				_ = s.cmd.Process.Kill()
			}
		}()
	})
	return nil
}

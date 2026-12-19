package terminal

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// Serve runs the shell on a terminal of its own until it ends or in does:
// the frames from in reach it, its output goes to out.
func Serve(ctx context.Context, in io.Reader, out io.Writer, shell *exec.Cmd) error {
	pty, tty, err := open()
	if err != nil {
		return err
	}
	defer pty.Close()
	shell.Stdin, shell.Stdout, shell.Stderr = tty, tty, tty
	shell.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true}
	err = shell.Start()
	tty.Close()
	if err != nil {
		return err
	}
	ended := make(chan error, 1)
	go func() { ended <- shell.Wait() }()

	copied := make(chan struct{})
	go func() {
		defer close(copied)
		_, _ = io.Copy(out, pty)
	}()
	gone := make(chan error, 1)
	go func() {
		gone <- read(in, pty, func(cols, rows uint16) error {
			return unix.IoctlSetWinsize(int(pty.Fd()), unix.TIOCSWINSZ, &unix.Winsize{Col: cols, Row: rows})
		})
	}()

	// Job control gives every job a process group of its own, so the
	// whole session is hung up on, not just the shell's group.
	session := shell.Process.Pid
	hangUp := func() error {
		signal(session, syscall.SIGHUP)
		select {
		case err := <-ended:
			return err
		case <-time.After(2 * time.Second):
			signal(session, syscall.SIGKILL)
			return <-ended
		}
	}
	select {
	case err := <-ended:
		// The rest of the output follows once nothing holds the terminal;
		// what the shell left running is hung up on.
		select {
		case <-copied:
		case <-time.After(time.Second):
		}
		signal(session, syscall.SIGHUP)
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return nil
		}
		return err
	case err := <-gone:
		_ = hangUp()
		return err
	case <-ctx.Done():
		_ = hangUp()
		return ctx.Err()
	}
}

// signal sends sig to every process of the session.
func signal(session int, sig syscall.Signal) {
	dirs, _ := os.ReadDir("/proc")
	for _, d := range dirs {
		pid, err := strconv.Atoi(d.Name())
		if err != nil {
			continue
		}
		b, err := os.ReadFile("/proc/" + d.Name() + "/stat")
		if err != nil {
			continue
		}
		// After the command's name: state, parent, group, session.
		f := strings.Fields(string(b[bytes.LastIndexByte(b, ')')+1:]))
		if len(f) > 3 && f[3] == strconv.Itoa(session) {
			_ = syscall.Kill(pid, sig)
		}
	}
}

// open makes a terminal: its controlling side and the side a shell uses.
func open() (pty, tty *os.File, err error) {
	pty, err = os.OpenFile("/dev/ptmx", os.O_RDWR|syscall.O_NOCTTY|syscall.O_CLOEXEC, 0)
	if err != nil {
		return nil, nil, err
	}
	fd := int(pty.Fd())
	if err := unix.IoctlSetPointerInt(fd, unix.TIOCSPTLCK, 0); err != nil {
		pty.Close()
		return nil, nil, err
	}
	n, err := unix.IoctlGetInt(fd, unix.TIOCGPTN)
	if err != nil {
		pty.Close()
		return nil, nil, err
	}
	tty, err = os.OpenFile("/dev/pts/"+strconv.Itoa(n), os.O_RDWR|syscall.O_NOCTTY|syscall.O_CLOEXEC, 0)
	if err != nil {
		pty.Close()
		return nil, nil, err
	}
	return pty, tty, nil
}

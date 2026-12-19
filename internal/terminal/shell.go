package terminal

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"strconv"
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

	hangUp := func() error {
		_ = syscall.Kill(-shell.Process.Pid, syscall.SIGHUP)
		select {
		case err := <-ended:
			return err
		case <-time.After(2 * time.Second):
			_ = syscall.Kill(-shell.Process.Pid, syscall.SIGKILL)
			return <-ended
		}
	}
	select {
	case err := <-ended:
		// The rest of the output follows once nothing holds the terminal;
		// what the shell left running in the background is hung up on.
		select {
		case <-copied:
		case <-time.After(time.Second):
			_ = syscall.Kill(-shell.Process.Pid, syscall.SIGHUP)
		}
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

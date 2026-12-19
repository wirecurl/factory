package runner

import (
	"context"
	"io"
	"os"
	"os/exec"

	"factory/internal/terminal"
)

// TerminalMain runs a person's shell in the sandbox ("factory terminal"),
// as the image's user like the agent, in /work. Frames come on in, the
// shell's output goes to out.
func TerminalMain(ctx context.Context, in io.Reader, out io.Writer) error {
	if os.Geteuid() == 0 {
		if err := dropToUser(sandboxUser); err != nil {
			return err
		}
	}
	name := "sh"
	if _, err := exec.LookPath("bash"); err == nil {
		name = "bash"
	}
	shell := exec.Command(name, "-l")
	shell.Dir = "/work"
	shell.Env = append(os.Environ(), "TERM=xterm-256color")
	return terminal.Serve(ctx, in, out, shell)
}

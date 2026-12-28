//go:build unix

package tools

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
)

// Cancel the shell and its pipeline together. Otherwise a descendant can
// keep running and hold the combined output pipe open after the shell dies.
func configureShell(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		if errors.Is(err, syscall.ESRCH) {
			return os.ErrProcessDone
		}
		return err
	}
}

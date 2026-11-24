//go:build unix

package postproc

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
)

// setProcessGroup puts the tool in its own process group and makes the
// context kill the whole group.
func setProcessGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		if errors.Is(err, syscall.ESRCH) {
			return os.ErrProcessDone
		}
		return err //nolint:wrapcheck // os/exec reports it as is
	}
}

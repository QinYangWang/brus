//go:build unix

package tools

import (
	"context"
	"errors"
	"os/exec"
	"syscall"
)

func configureCmdProcessGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return nil
		}
		err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		if errors.Is(err, syscall.ESRCH) {
			return nil
		}
		return err
	}
}

func runManagedCmd(_ context.Context, cmd *exec.Cmd) error {
	configureCmdProcessGroup(cmd)
	return cmd.Run()
}

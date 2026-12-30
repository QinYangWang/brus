//go:build !unix && !windows

package tools

import (
	"context"
	"os/exec"
)

func configureCmdProcessGroup(*exec.Cmd) {}

func runManagedCmd(_ context.Context, cmd *exec.Cmd) error {
	return cmd.Run()
}

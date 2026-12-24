//go:build !darwin && !linux

package tools

import (
	"context"
	"errors"
	"os/exec"
)

func sandboxAvailable() bool {
	return false
}

func buildSandboxedCmd(context.Context, string, string, string) (*exec.Cmd, func(), error) {
	return nil, nil, errors.New("os sandbox unavailable on this platform")
}

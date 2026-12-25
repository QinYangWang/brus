//go:build !unix

package tools

import "os/exec"

func configureCmdProcessGroup(*exec.Cmd) {}

//go:build !windows

package mcp

import "os/exec"

func hideConsole(*exec.Cmd) {}

//go:build !windows && !darwin

package editor

import "os/exec"

func configureCustomTool(command *exec.Cmd) {}

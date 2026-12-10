//go:build !windows

package plugins

import "os/exec"

func configureWorker(*exec.Cmd) {}

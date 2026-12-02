package editor

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"
)

func configureBackgroundCommand(command *exec.Cmd) { configureCustomTool(command) }

func configureCustomTool(command *exec.Cmd) {
	command.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if command.Cancel != nil {
		command.Cancel = func() error {
			if command.Process == nil {
				return os.ErrProcessDone
			}
			err := syscall.Kill(-command.Process.Pid, syscall.SIGKILL)
			if errors.Is(err, syscall.ESRCH) {
				return os.ErrProcessDone
			}
			return err
		}
	}
}

func runIDEBuildCommand(command *exec.Cmd) error {
	if command.WaitDelay == 0 {
		command.WaitDelay = 2 * time.Second
	}
	if err := startEditorTool(command); err != nil {
		return err
	}
	err := waitEditorTool(command)
	if command.SysProcAttr != nil && command.SysProcAttr.Setpgid {
		// A successful wrapper may have left a background compiler in its group.
		cleanupErr := syscall.Kill(-command.Process.Pid, syscall.SIGKILL)
		// Wait reports ErrWaitDelay even on exit code zero when that compiler
		// kept the build output pipes open until the drain deadline.
		if cleanupErr == nil && errors.Is(err, exec.ErrWaitDelay) {
			return nil
		}
	}
	return err
}

func decodeIDEBuildText(value string) string { return strings.ToValidUTF8(value, "�") }

func ideBuildToolCommand(ctx context.Context, executable string, args []string) (*exec.Cmd, error) {
	command := exec.CommandContext(ctx, executable, args...)
	command.WaitDelay = 2 * time.Second
	configureCustomTool(command)
	return command, nil
}

// Starts and application exit must be serialized: a language server can still
// be launching on a worker when AppKit has already closed the final window.
type macToolProcesses struct {
	sync.Mutex
	closing  bool
	commands map[*exec.Cmd]struct{}
}

var macTools macToolProcesses

func startEditorTool(cmd *exec.Cmd) error { return macTools.start(cmd) }
func waitEditorTool(cmd *exec.Cmd) error  { return macTools.wait(cmd) }
func stopEditorTools()                    { macTools.stop() }

func (pool *macToolProcesses) start(cmd *exec.Cmd) error {
	pool.Lock()
	defer pool.Unlock()
	if pool.closing {
		cmd.Err = context.Canceled
	}
	if cmd.SysProcAttr == nil {
		configureCustomTool(cmd)
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	if pool.commands == nil {
		pool.commands = make(map[*exec.Cmd]struct{})
	}
	pool.commands[cmd] = struct{}{}
	return nil
}

func (pool *macToolProcesses) wait(cmd *exec.Cmd) error {
	err := cmd.Wait()
	pool.Lock()
	delete(pool.commands, cmd)
	pool.Unlock()
	return err
}

func (pool *macToolProcesses) stop() {
	pool.Lock()
	defer pool.Unlock()
	pool.closing = true
	for cmd := range pool.commands {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
}

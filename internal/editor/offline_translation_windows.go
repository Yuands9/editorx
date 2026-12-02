package editor

import (
	"context"
	"os/exec"
	"path/filepath"
	"syscall"
)

func offlineWorkerCommand(ctx context.Context, dir string) (*exec.Cmd, error) {
	cmd := exec.CommandContext(ctx, filepath.Join(dir, "python.exe"), "-I", "-B", "-c", offlineTranslationWorker)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000 | 0x00004000}
	return cmd, nil
}

package editor

/*
#include <stdlib.h>
char *editorInstalledTodoXBundle(void);
char *editorTodoXBundleExecutable(const char *path);
*/
import "C"

import (
	"context"
	"debug/buildinfo"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"unsafe"
)

const todoXSelectionError = "请选择 TodoX 的 Mac 应用。"
const todoXSelectionHint = "选择本机安装的 TodoX.app，也可以直接使用内置版。"
const todoXSelectionFilter = "*.app"
const todoXDownloadProbe = todoxGitHubRelease + "/download/TodoX-macos-" + runtime.GOARCH + ".zip"

func todoXDataDirectory() string {
	home, err := macAccountHome()
	if err != nil {
		return ""
	}
	root, _ := macAppDataRoot(home, "TodoX", false)
	return root
}

func isTodoXExecutable(bundle string) bool {
	if !filepath.IsAbs(bundle) || !strings.EqualFold(filepath.Ext(bundle), ".app") {
		return false
	}
	path := C.CString(bundle)
	defer C.free(unsafe.Pointer(path))
	executable := C.editorTodoXBundleExecutable(path)
	if executable == nil {
		return false
	}
	defer C.free(unsafe.Pointer(executable))
	info, err := buildinfo.ReadFile(C.GoString(executable))
	return err == nil && (info.Path == "todox/cmd/todox" || strings.EqualFold(info.Path, "github.com/Yuands9/todox/cmd/todox"))
}

func launchOrActivateTodoX(ctx context.Context, path, saved string) (bool, error) {
	home, _ := os.UserHomeDir()
	candidates := []string{path}
	if path == "" {
		candidates = []string{saved}
		if installed := C.editorInstalledTodoXBundle(); installed != nil {
			candidates = append(candidates, C.GoString(installed))
			C.free(unsafe.Pointer(installed))
		}
		candidates = append(candidates, filepath.Join(home, "Applications", "TodoX.app"), "/Applications/TodoX.app")
	}
	for _, candidate := range candidates {
		if err := ctx.Err(); err != nil {
			return false, err
		}
		if isTodoXExecutable(candidate) {
			// Launch Services reopens the existing instance when one is running.
			return true, exec.CommandContext(ctx, "/usr/bin/open", "-a", candidate).Run()
		}
	}
	return false, nil
}

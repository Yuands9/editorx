package editor

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

const editorCommandRegistration = "EDITORX_REGISTER_COMMAND"

func init() {
	home, _ := os.UserHomeDir()
	_ = os.Setenv("PATH", macToolSearchPath(os.Getenv("PATH"), home))
}

// Finder supplies only the system directories. Put installed tools before
// Apple's developer-tool shims in that case. Respect an explicit shell PATH.
func macToolSearchPath(inherited, home string) string {
	paths := filepath.SplitList(inherited)
	system := []string{"/usr/bin", "/bin", "/usr/sbin", "/sbin"}
	local := []string{"/opt/homebrew/bin", "/usr/local/bin"}
	if filepath.IsAbs(home) {
		local = append(local, filepath.Join(home, ".local/bin"), filepath.Join(home, ".cargo/bin"), filepath.Join(home, ".volta/bin"))
	}
	if !slices.ContainsFunc(paths, func(path string) bool { return !slices.Contains(system, path) }) {
		paths = local
	} else {
		for _, dir := range local {
			if !slices.Contains(paths, dir) {
				paths = append(paths, dir)
			}
		}
	}
	for _, dir := range system {
		if !slices.Contains(paths, dir) {
			paths = append(paths, dir)
		}
	}
	return strings.Join(paths, string(os.PathListSeparator))
}

func registerEditorCommand(executable string) error {
	if os.Getenv(editorCommandRegistration) != "1" {
		return nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	directory := filepath.Join(home, ".local", "bin")
	if err := os.MkdirAll(directory, 0755); err != nil {
		return err
	}
	link := filepath.Join(directory, "editorx")
	if dest, err := os.Readlink(link); err == nil && dest == executable {
		return nil
	}
	return os.Symlink(executable, link)
}

func needsNodeForCLI(ext string) bool { return ext == ".js" || ext == ".mjs" }

func (settings aiSettings) cliExecutable() (string, error) {
	if path := settings.CLIPath; path != "" {
		if !filepath.IsAbs(path) {
			return "", errors.New(uiText("请填写 CLI 的完整可执行文件路径"))
		}
		info, err := os.Stat(path)
		script := len(otherCLIPrograms[settings.Provider]) > 0 && needsNodeForCLI(strings.ToLower(filepath.Ext(path)))
		if err != nil || !info.Mode().IsRegular() || !script && !runnableTool(path, info) {
			return "", errors.New(uiText("找不到指定的 CLI 可执行文件"))
		}
		return path, nil
	}
	names := otherCLIPrograms[settings.Provider]
	switch settings.Provider {
	case aiCodexCLI:
		names = []string{"codex"}
	case aiClaudeCLI:
		names = []string{"claude"}
	}
	for _, name := range names {
		if path, err := exec.LookPath(name); err == nil {
			return path, nil
		}
	}
	return "", fmt.Errorf(uiText("未找到 %s，请安装后填写 CLI 路径"), aiProviderLabel(settings.Provider))
}

func fixedRuntimeVolumes() []string { return nil }

func registeredIDERuntimes(kind string) []string {
	home, _ := os.UserHomeDir()
	var patterns []string
	switch kind {
	case "JDK":
		patterns = []string{"/Library/Java/JavaVirtualMachines/*/Contents/Home", filepath.Join(home, "Library/Java/JavaVirtualMachines/*/Contents/Home"), "/opt/homebrew/opt/openjdk*/libexec/openjdk.jdk/Contents/Home", "/usr/local/opt/openjdk*/libexec/openjdk.jdk/Contents/Home"}
	case "Maven":
		patterns = []string{filepath.Join(home, ".sdkman/candidates/maven/*/bin/mvn")}
	case "Python":
		patterns = []string{"/Library/Frameworks/Python.framework/Versions/*/bin/python3", filepath.Join(home, ".pyenv/versions/*/bin/python3"), filepath.Join(home, "miniforge3/envs/*/bin/python3")}
	}
	var paths []string
	for _, pattern := range patterns {
		matches, _ := filepath.Glob(pattern)
		paths = append(paths, matches...)
	}
	return paths
}

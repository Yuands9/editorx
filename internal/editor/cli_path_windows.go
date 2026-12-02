package editor

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
)

func configureBackgroundCommand(command *exec.Cmd) {
	command.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
}
func needsNodeForCLI(ext string) bool { return ext != ".exe" }
func (settings aiSettings) cliExecutable() (string, error) {
	if settings.CLIPath != "" {
		path := settings.CLIPath
		extension := strings.ToLower(filepath.Ext(path))
		canUseScript := len(otherCLIPrograms[settings.Provider]) != 0
		if !filepath.IsAbs(path) || extension != ".exe" && !(canUseScript && (extension == ".js" || extension == ".mjs")) {
			return "", errors.New(uiText("请填写 CLI 的完整可执行文件路径"))
		}
		if info, err := os.Stat(path); err != nil || !info.Mode().IsRegular() {
			return "", errors.New(uiText("找不到指定的 CLI 可执行文件"))
		}
		return path, nil
	}

	if len(otherCLIPrograms[settings.Provider]) != 0 {
		return settings.findOtherCLI()
	}
	name, arch, target := "codex", "x64", "x86_64-pc-windows-msvc"
	if runtime.GOARCH == "arm64" {
		arch, target = "arm64", "aarch64-pc-windows-msvc"
	}
	modules := filepath.Join(os.Getenv("APPDATA"), "npm", "node_modules")
	npmPath := filepath.Join(modules, "@openai", "codex", "node_modules", "@openai", "codex-win32-"+arch, "vendor", target, "bin", "codex.exe")
	if settings.Provider == aiClaudeCLI {
		name = "claude"
		npmPath = filepath.Join(modules, "@anthropic-ai", "claude-code", "bin", "claude.exe")
	}
	if filepath.IsAbs(npmPath) {
		if info, err := os.Stat(npmPath); err == nil && info.Mode().IsRegular() {
			return npmPath, nil
		}
	}
	if path, err := exec.LookPath(name + ".exe"); err == nil {
		return path, nil
	}
	return "", fmt.Errorf(uiText("未找到 %s，请安装后填写可执行文件路径"), aiProviderLabel(settings.Provider))
}

func (settings aiSettings) findOtherCLI() (string, error) {
	for _, name := range otherCLIPrograms[settings.Provider] {
		if path, err := exec.LookPath(name + ".exe"); err == nil {
			return path, nil
		}
	}
	var moduleRoots []string
	for _, name := range otherCLIPrograms[settings.Provider] {
		if shim, err := exec.LookPath(name + ".cmd"); err == nil {
			moduleRoots = append(moduleRoots, filepath.Join(filepath.Dir(shim), "node_modules"))
		}
	}
	moduleRoots = append(moduleRoots, filepath.Join(os.Getenv("APPDATA"), "npm", "node_modules"))
	var entries []string
	switch settings.Provider {
	case aiOpenCodeCLI:
		entries = []string{"opencode-ai/bin/opencode.exe", "opencode-windows-x64/bin/opencode.exe", "opencode-ai/node_modules/opencode-windows-x64/bin/opencode.exe", "opencode-ai/bin/opencode"}
	case aiPiCLI:
		entries = []string{"@earendil-works/pi-coding-agent/dist/bundle/cli.js", "@earendil-works/pi-coding-agent/dist/cli.js", "@mariozechner/pi-coding-agent/dist/cli.js"}
	case aiCodeBuddyCLI:
		entries = []string{"@tencent-ai/codebuddy-code/bin/codebuddy.exe", "@tencent-ai/codebuddy-code/bin/codebuddy", "@tencent-ai/codebuddy-code/cli.js", "@tencent-ai/codebuddy-code/dist/cli.js"}
	}
	for _, modules := range moduleRoots {
		for _, entry := range entries {
			path := filepath.Join(modules, filepath.FromSlash(entry))
			if info, err := os.Stat(path); filepath.IsAbs(path) && err == nil && info.Mode().IsRegular() {
				return path, nil
			}
		}
	}
	return "", fmt.Errorf(uiText("未找到 %s，请安装后填写 CLI 路径"), aiProviderLabel(settings.Provider))
}

package editor

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// The Windows command may include a launcher suffix such as mvnw.cmd.
func toolName(windowsName string) string {
	if runtime.GOOS == "windows" {
		return windowsName
	}
	if strings.HasSuffix(windowsName, "python.exe") {
		return strings.ReplaceAll(strings.TrimSuffix(windowsName, "python.exe")+"python3", "Scripts/", "bin/")
	}
	switch filepath.Ext(windowsName) {
	case ".exe", ".cmd", ".bat":
		return strings.TrimSuffix(windowsName, filepath.Ext(windowsName))
	}
	return windowsName
}

func runnableTool(path string, info os.FileInfo) bool {
	if !info.Mode().IsRegular() {
		return false
	}
	if runtime.GOOS == "windows" {
		return strings.EqualFold(filepath.Ext(path), ".exe")
	}
	return info.Mode().Perm()&0111 != 0
}

func pythonEnvironmentBin() string {
	if runtime.GOOS == "windows" {
		return "Scripts"
	}
	return "bin"
}

func jdtConfiguration() string {
	if runtime.GOOS == "darwin" {
		if runtime.GOARCH == "arm64" {
			return "config_mac_arm"
		}
		return "config_mac"
	}
	return "config_win"
}

func npmCLIEntry(node string) (string, error) {
	if runtime.GOOS == "windows" {
		directory := filepath.Dir(node)
		if shim, err := exec.LookPath("npm.cmd"); err == nil {
			directory = filepath.Dir(shim)
		}
		return filepath.Join(directory, "node_modules", "npm", "bin", "npm-cli.js"), nil
	}
	// The Unix npm launcher is a script with a Node shebang, often a symlink.
	return exec.LookPath("npm")
}

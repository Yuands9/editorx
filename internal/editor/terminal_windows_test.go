package editor

import (
	"os"
	"path/filepath"
	"testing"
)

func TestWindowsTerminalShellCandidates(t *testing.T) {
	root := t.TempDir()
	system := filepath.Join(root, "Windows", "System32")
	powerShell := filepath.Join(system, "WindowsPowerShell", "v1.0", "powershell.exe")
	cmd := filepath.Join(system, "cmd.exe")
	modern := filepath.Join(root, "Custom", "pwsh.exe")
	shells := terminalShellCandidates(system, "", "", "\""+cmd+"\"", func(name string) (string, error) {
		switch name {
		case "pwsh.exe":
			return modern, nil
		case "powershell.exe":
			return powerShell, nil
		case "cmd.exe":
			return "project\\cmd.exe", nil
		default:
			return "", os.ErrNotExist
		}
	})
	if len(shells) != 3 || shells[0].path != modern || shells[1].path != powerShell || shells[2].path != cmd {
		t.Fatalf("incorrect startup order or unsafe relative shell: %+v", shells)
	}
	if len(shells[2].args) == 0 || shells[2].args[0] != "/D" {
		t.Fatalf("CMD fallback used PowerShell arguments: %+v", shells[2])
	}
}

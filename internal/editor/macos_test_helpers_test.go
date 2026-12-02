package editor

import (
	"runtime"
	"strings"

	"github.com/vivaui/viva/keymap"
)

// The same editor action uses Command on macOS and Control on Windows.
const testPrimary = keymap.Primary

func testPrimaryKeys(keys string) string {
	if runtime.GOOS == "darwin" {
		switch strings.ToLower(keys) {
		case "ctrl+home":
			return "cmd+up"
		case "ctrl+end":
			return "cmd+down"
		case "ctrl+shift+home":
			return "cmd+shift+up"
		case "ctrl+shift+end":
			return "cmd+shift+down"
		case "ctrl+shift+right":
			return "alt+shift+right"
		case "ctrl+shift+left":
			return "alt+shift+left"
		}
		return strings.NewReplacer("Ctrl", "Cmd", "ctrl", "cmd").Replace(keys)
	}
	return keys
}

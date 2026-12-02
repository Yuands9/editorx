//go:build !darwin

package editor

import "runtime"

func projectPathModeFor(root string) projectPathMode {
	return projectPathMode{caseSensitive: runtime.GOOS != "windows"}
}

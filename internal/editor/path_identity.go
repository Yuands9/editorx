package editor

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// A project scan uses the same spelling rules for file events, drafts and index lookups.
type projectPathMode struct {
	caseSensitive bool
}

func (mode projectPathMode) key(path string) string {
	path = filepath.Clean(path)
	if mode.caseSensitive {
		return path
	}
	return strings.ToLower(path)
}

func editorPathKey(path string) string {
	path = filepath.Clean(path)
	if runtime.GOOS == "windows" {
		return strings.ToLower(path)
	}
	return path
}

func editorPathsEqual(a, b string) bool {
	if a == b {
		return true
	}
	if !strings.EqualFold(a, b) {
		return false
	}
	if runtime.GOOS == "windows" {
		return true
	}
	// APFS can be either case sensitive or case insensitive, even on the same Mac.
	left, err := os.Stat(a)
	if err != nil {
		return false
	}
	right, err := os.Stat(b)
	return err == nil && os.SameFile(left, right)
}

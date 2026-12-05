//go:build !windows

package editor

import "os"

func captureLargeSaveVersion(_ *os.File, _ os.FileInfo) *largeSavedVersion {
	return nil
}

func openLargeSaveVersionTarget(_ string) *os.File {
	return nil
}

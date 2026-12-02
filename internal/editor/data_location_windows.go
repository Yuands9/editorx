package editor

import (
	"golang.org/x/sys/windows"
	"os"
	"path/filepath"
	"syscall"
)

func platformEditorDataLocation() (editorDataLocation, error) {
	executable, err := os.Executable()
	if err != nil {
		return editorDataLocation{}, err
	}
	return readEditorDataLocation(filepath.Join(filepath.Dir(executable), editorDataLocationFile))
}

var errDifferentVolume = windows.ERROR_NOT_SAME_DEVICE

func renameExclusive(from, to string) error { return syscall.Rename(from, to) }

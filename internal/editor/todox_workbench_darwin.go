package editor

/*
#include <stdlib.h>
char *editorTodoXReplacementDirectory(const char *parent, char **message);
*/
import "C"

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"unsafe"
)

func lockTodoXDirectory(directory string) (func(), error) {
	lock, err := os.OpenFile(filepath.Join(directory, ".todox.lock"), os.O_RDWR|os.O_CREATE, 0600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		lock.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, errTodoXInUse
		}
		return nil, err
	}
	// Keep the inode when releasing to avoid racing a new owner's flock.
	return func() { _ = lock.Close() }, nil
}

func todoXExportTempDir(scratch, parent string) (string, error) {
	var work, target syscall.Stat_t
	if err := syscall.Stat(scratch, &work); err != nil {
		return "", err
	}
	if err := syscall.Stat(parent, &target); err != nil {
		return "", err
	}
	if work.Dev == target.Dev {
		return os.MkdirTemp(scratch, "export-")
	}
	cParent := C.CString(parent)
	defer C.free(unsafe.Pointer(cParent))
	var message *C.char
	path := C.editorTodoXReplacementDirectory(cParent, &message)
	if path == nil {
		defer C.free(unsafe.Pointer(message))
		return "", errors.New(C.GoString(message))
	}
	defer C.free(unsafe.Pointer(path))
	return C.GoString(path), nil
}

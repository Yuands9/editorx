package editor

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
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

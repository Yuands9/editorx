package editor

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"strings"

	"golang.org/x/sys/windows"
)

func lockTodoXDirectory(directory string) (func(), error) {
	mutexName, err := todoXMutexName(directory)
	if err != nil {
		return nil, err
	}
	handle, err := windows.CreateMutex(nil, false, mutexName)
	if err != nil {
		if handle != 0 {
			_ = windows.CloseHandle(handle)
		}
		if errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
			return nil, errTodoXInUse
		}
		return nil, err
	}
	release := func() { _ = windows.CloseHandle(handle) }
	return release, nil
}

// Match TodoX's single-instance name so only one process owns its tasks and reminders.
func todoXMutexName(directory string) (*uint16, error) {
	digest := sha256.Sum256([]byte(strings.ToLower(directory)))
	return windows.UTF16PtrFromString(fmt.Sprintf(`Local\TodoX-%x`, digest[:12]))
}

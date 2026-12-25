package editor

import (
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"
)

func componentRuntimeInUse(directory, executable string) bool {
	handle, err := syscall.CreateToolhelp32Snapshot(syscall.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return true
	}
	defer syscall.CloseHandle(handle)
	var entry syscall.ProcessEntry32
	entry.Size = uint32(unsafe.Sizeof(entry))
	for err = syscall.Process32First(handle, &entry); err == nil; err = syscall.Process32Next(handle, &entry) {
		if strings.EqualFold(syscall.UTF16ToString(entry.ExeFile[:]), executable) {
			path := windowsProcessPath(entry.ProcessID)
			if path == "" || editorPathsEqual(path, filepath.Join(directory, executable)) {
				return true
			}
		}
	}
	return err != syscall.ERROR_NO_MORE_FILES
}

package editor

import (
	"errors"
	"fmt"
	"os"
	"syscall"
	"unsafe"
)

var projectShellFileOperation = syscall.NewLazyDLL("shell32.dll").NewProc("SHFileOperationW")

// SHFILEOPSTRUCTW is shared with the Windows shell.
type projectShellOperation struct {
	window   uintptr
	function uint32
	from, to *uint16
	flags    uint16
	aborted  int32
	mappings uintptr
	title    *uint16
}

func recycleProjectEntry(path string) error {
	const (
		deleteOperation     = 3
		silent              = 0x0004
		noConfirmation      = 0x0010
		allowUndo           = 0x0040 // Use the Windows Recycle Bin.
		noErrorUI           = 0x0400
		noConnectedElements = 0x2000
		warnPermanent       = 0x4000
	)
	from, err := syscall.UTF16FromString(path)
	if err != nil {
		return err
	}
	from = append(from, 0) // The shell expects a double-NUL-terminated path list.
	operation := projectShellOperation{function: deleteOperation, from: &from[0],
		flags: silent | noConfirmation | allowUndo | noErrorUI | noConnectedElements | warnPermanent}
	result, _, _ := projectShellFileOperation.Call(uintptr(unsafe.Pointer(&operation)))
	if result != 0 {
		return fmt.Errorf(uiText("Windows 回收站操作失败（%#x）"), result)
	}
	if operation.aborted != 0 {
		return errors.New(uiText("已取消删除"))
	}
	return nil
}

func projectEntryHidden(entry os.DirEntry) bool {
	info, err := entry.Info()
	if err != nil {
		return false
	}
	attributes, ok := info.Sys().(*syscall.Win32FileAttributeData)
	return ok && attributes.FileAttributes&syscall.FILE_ATTRIBUTE_HIDDEN != 0
}

func validProjectEntryName(name string) bool { return validWindowsEntryName(name) }

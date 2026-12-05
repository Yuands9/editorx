package editor

import (
	"os"
	"path/filepath"
	"unsafe"

	"golang.org/x/sys/windows"
)

func largeTextVersion(file *os.File, _ os.FileInfo) largeFileVersion {
	// FILE_BASIC_INFO has four LARGE_INTEGER timestamps followed by attributes.
	var info [5]int64
	if windows.GetFileInformationByHandleEx(windows.Handle(file.Fd()), windows.FileBasicInfo,
		(*byte)(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info))) != nil {
		return largeFileVersion{}
	}
	return largeFileVersion{change: info[3], fraction: info[2]}
}

func largeIndexFileIdentity(file *os.File, info os.FileInfo, version largeFileVersion, path string) [32]byte {
	if version.change == 0 {
		return [32]byte{}
	}
	// An existing writer can defer timestamp updates until its handle closes.
	// Require the same NTFS/ReFS handle that protects an editable source.
	stable := openStableLargeText(file, path)
	if stable == nil {
		return [32]byte{}
	}
	defer stable.Close()
	current, err := stable.Stat()
	if err != nil || !sameTextFile(info, current) || largeTextVersion(stable, current) != version {
		return [32]byte{}
	}
	// FILE_ID_INFO stores a 64-bit volume serial and a 128-bit file ID.
	// The native call requires an eight-byte aligned output buffer.
	var identity [4]uint64
	if windows.GetFileInformationByHandleEx(windows.Handle(stable.Fd()), windows.FileIdInfo,
		(*byte)(unsafe.Pointer(&identity)), 24) != nil {
		return [32]byte{}
	}
	return *(*[32]byte)(unsafe.Pointer(&identity))
}

func openStableLargeText(_ *os.File, path string) *os.File {
	// Active logs must remain writable. For local NTFS/ReFS files, deny in-place
	// writes while retaining delete sharing for atomic replacement.
	if documentFormat(path) == "日志" || windows.GetDriveType(windows.StringToUTF16Ptr(filepath.VolumeName(path)+`\`)) != windows.DRIVE_FIXED {
		return nil
	}
	file, err := openWindowsTextFile(path, windows.FILE_SHARE_READ|windows.FILE_SHARE_DELETE)
	if err != nil {
		return nil
	}
	var name [16]uint16
	err = windows.GetVolumeInformationByHandle(windows.Handle(file.Fd()), nil, 0, nil, nil, nil, &name[0], uint32(len(name)))
	if fs := windows.UTF16ToString(name[:]); err != nil || fs != "NTFS" && fs != "ReFS" {
		file.Close()
		return nil
	}
	return file
}

// Rename over an open original while keeping its handle valid for undo,
// subsequent edits and saving a conflicted revision under another name.
func replaceLargeEditFile(temporary, target string) error {
	return replaceWindowsFile(temporary, target, renameOpenLargeEditFile)
}

func renameOpenLargeEditFile(temporary, target string) error {
	source, err := windows.UTF16PtrFromString(temporary)
	if err != nil {
		return err
	}
	name, err := windows.UTF16FromString(target)
	if err != nil {
		return err
	}
	handle, err := windows.CreateFile(source, windows.DELETE, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return &os.LinkError{Op: "rename", Old: temporary, New: target, Err: err}
	}
	defer windows.CloseHandle(handle)

	var layout struct {
		flags      uint32
		root       windows.Handle
		nameLength uint32
		name       uint16
	}
	header := int(unsafe.Offsetof(layout.name))
	length := 2 * (len(name) - 1)
	data := make([]byte, header+2*len(name))
	info := unsafe.Pointer(&data[0])
	*(*uint32)(info) = windows.FILE_RENAME_REPLACE_IF_EXISTS | windows.FILE_RENAME_POSIX_SEMANTICS
	*(*uint32)(unsafe.Add(info, unsafe.Offsetof(layout.nameLength))) = uint32(length)
	copy(unsafe.Slice((*uint16)(unsafe.Add(info, header)), len(name)), name)
	if err := windows.SetFileInformationByHandle(handle, windows.FileRenameInfoEx, &data[0], uint32(len(data))); err != nil {
		return &os.LinkError{Op: "rename", Old: temporary, New: target, Err: err}
	}
	return nil
}

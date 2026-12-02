package editor

/*
#cgo LDFLAGS: -framework AppKit -framework CoreServices
#include <stdlib.h>
#include <stdio.h>
#include <errno.h>
#include <copyfile.h>
#include <sys/stat.h>
#include <sys/xattr.h>
#include <unistd.h>
static int editorRenameExclusive(const char *from, const char *to) {
	return renamex_np(from, to, RENAME_EXCL) == 0 ? 0 : errno;
}
static int editorCopyFileMetadata(const char *from, const char *to) {
	return copyfile(from, to, NULL, COPYFILE_ACL | COPYFILE_XATTR | COPYFILE_NOFOLLOW) == 0 ? 0 : errno;
}
static int editorHasResourceFork(const char *path) {
	ssize_t size = getxattr(path, XATTR_RESOURCEFORK_NAME, NULL, 0, 0, XATTR_NOFOLLOW);
	if (size < 0 && errno != ENOATTR && errno != ENOTSUP) return -errno;
	return size > 0;
}
int editorTrash(const char *path);
int editorRegisterBundle(void);
void editorZoom(void);
void editorWatchSession(void);
void editorStopWatchingSession(void);
*/
import "C"

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"
)

func platformEditorDataLocation() (editorDataLocation, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return editorDataLocation{}, err
	}
	return readEditorDataLocation(filepath.Join(base, applicationName, editorDataLocationFile))
}

var errDifferentVolume = syscall.EXDEV

// Darwin realpath returns the on-disk spelling on case-insensitive volumes and
// follows symlinks. The identity survives an atomic save that replaces the inode.
func protectedPathID(path string) string {
	if path == "" {
		return ""
	}
	name := C.CString(path)
	defer C.free(unsafe.Pointer(name))
	physical := C.realpath(name, nil)
	if physical == nil {
		return editorPathKey(path)
	}
	defer C.free(unsafe.Pointer(physical))
	return C.GoString(physical)
}

func renameExclusive(from, to string) error {
	a, b := C.CString(from), C.CString(to)
	defer C.free(unsafe.Pointer(a))
	defer C.free(unsafe.Pointer(b))
	if errno := C.editorRenameExclusive(a, b); errno != 0 {
		return &os.LinkError{Op: "rename", Old: from, New: to, Err: syscall.Errno(errno)}
	}
	return nil
}

func replaceSavedFile(temporary, target string) error {
	if info, err := os.Lstat(target); err == nil {
		if !info.Mode().IsRegular() {
			return fmt.Errorf("不是普通文件：%s", target)
		}
		if info.Mode().Perm()&0222 == 0 {
			return os.ErrPermission
		}
		stat := info.Sys().(*syscall.Stat_t)
		if stat.Nlink > 1 {
			return errors.New(uiText("此文件有多个硬链接。请另存为新文件，以保留已有链接。"))
		}
		if err := syscall.Access(target, C.W_OK); err != nil {
			return &os.PathError{Op: "write", Path: target, Err: err}
		}
		prepared, err := os.Stat(temporary)
		if err != nil {
			return err
		}
		owner := prepared.Sys().(*syscall.Stat_t)
		if owner.Uid != stat.Uid || owner.Gid != stat.Gid {
			if err := os.Chown(temporary, int(stat.Uid), int(stat.Gid)); err != nil {
				return err
			}
		}
		if err := os.Chmod(temporary, info.Mode().Perm()); err != nil {
			return err
		}
		src, dst := C.CString(target), C.CString(temporary)
		defer C.free(unsafe.Pointer(src))
		defer C.free(unsafe.Pointer(dst))
		if errno := C.editorCopyFileMetadata(src, dst); errno != 0 {
			return &os.PathError{Op: "copy file metadata", Path: target, Err: syscall.Errno(errno)}
		}
		flags := stat.Flags & (C.UF_HIDDEN | C.UF_NODUMP)
		if flags != 0 {
			if err := syscall.Chflags(temporary, int(flags)); err != nil {
				return err
			}
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return os.Rename(temporary, target)
}

func publishNewProtectedFile(temporary, target string) error {
	return renameExclusive(temporary, target)
}
func verifyProtectedFileLinks(path string) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if info.Sys().(*syscall.Stat_t).Nlink != 1 {
		return errors.New(uiText("此文件有多个硬链接。请复制到独立文件后再加密。"))
	}
	p := C.CString(path)
	defer C.free(unsafe.Pointer(p))
	if fork := C.editorHasResourceFork(p); fork < 0 {
		return &os.PathError{Op: "read resource fork", Path: path, Err: syscall.Errno(-fork)}
	} else if fork > 0 {
		return errors.New(uiText("此文件包含 macOS 资源分支。请将正文另存到新文件后再加密。"))
	}
	return nil
}

func validProjectEntryName(name string) bool {
	return name != "" && name != "." && name != ".." && !strings.ContainsAny(name, "/\x00") && len(name) <= 255
}

const finderHiddenFlag = 0x8000 // UF_HIDDEN from sys/stat.h
func projectEntryHidden(entry os.DirEntry) bool {
	if strings.HasPrefix(entry.Name(), ".") {
		return true
	}
	info, err := entry.Info()
	if err != nil {
		return false
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	return ok && stat.Flags&finderHiddenFlag != 0
}
func recycleProjectEntry(path string) error {
	p := C.CString(path)
	defer C.free(unsafe.Pointer(p))
	if status := C.editorTrash(p); status != 0 {
		return fmt.Errorf("Finder 无法移入废纸篓（%d）", status)
	}
	return nil
}
func (m *editorApp) openExplorerFolder(path string) {
	if err := exec.Command("/usr/bin/open", "--", path).Run(); err != nil {
		m.fail(err)
	}
}
func registerEditorOpenWith() error {
	if status := C.editorRegisterBundle(); status != 0 {
		return fmt.Errorf("Launch Services 错误 %d", status)
	}
	return nil
}
func maximizeEditorWindow() { C.editorZoom() }

// WKWebView uses a nonpersistent website data store on macOS.
func prepareEditorWebCache(string) func() { return func() {} }
func removeLegacyEditorWebCache(string)   {}

var macSessionLocked func()

//export editorMacSessionLocked
func editorMacSessionLocked() {
	if macSessionLocked != nil {
		macSessionLocked()
	}
}

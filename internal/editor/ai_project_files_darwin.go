package editor

/*
#include <stdio.h>
#include <stdlib.h>
#include <errno.h>
static int editorPublishProject(int parent, const char *from, const char *to) {
    return renameatx_np(parent, from, parent, to, RENAME_EXCL) == 0 ? 0 : errno;
}
*/
import "C"

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"
)

func aiProjectLink(info os.FileInfo) bool { return info.Mode()&os.ModeSymlink != 0 }

func publishValidatedAIProject(ctx context.Context, parent, name string, files []aiProjectFile) (string, error) {
	if !filepath.IsAbs(parent) || filepath.Clean(parent) != parent {
		return "", fmt.Errorf(uiText("无效的项目路径名称 %q"), parent)
	}
	parts := strings.FieldsFunc(parent, func(r rune) bool { return r == '/' })
	// macOS exposes these system-owned entry points as aliases of /private.
	if len(parts) > 0 && (parts[0] == "tmp" || parts[0] == "var" || parts[0] == "etc") {
		parts = append([]string{"private"}, parts...)
	}
	base, err := os.OpenRoot("/")
	if err != nil {
		return "", err
	}
	defer func() { base.Close() }()
	for len(parts) > 0 {
		info, err := base.Lstat(parts[0])
		if errors.Is(err, os.ErrNotExist) {
			break
		}
		if err != nil {
			return "", err
		}
		if !info.IsDir() {
			return "", fmt.Errorf(uiText("项目父目录必须是普通目录，不能通过链接或重解析点访问 %s"), parent)
		}
		next, err := base.OpenRoot(parts[0])
		if err != nil {
			return "", err
		}
		opened, err := next.Stat(".")
		if err != nil || !os.SameFile(info, opened) {
			next.Close()
			return "", fmt.Errorf(uiText("项目父目录必须是普通目录，不能通过链接或重解析点访问 %s"), parent)
		}
		base.Close()
		base = next
		parts = parts[1:]
	}
	remaining := append(parts, name)
	target := remaining[0]
	if _, err := base.Lstat(target); err == nil {
		return "", fmt.Errorf(uiText("项目路径已存在：%s"), target)
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	staged := ".editorx-project-" + rand.Text()
	if err := base.Mkdir(staged, 0700); err != nil {
		return "", err
	}
	defer base.RemoveAll(staged)
	root, err := base.OpenRoot(staged)
	if err != nil {
		return "", err
	}
	err = stageAIProject(ctx, root, filepath.Join(remaining[1:]...), files)
	root.Close()
	if err != nil {
		return "", err
	}
	fd, err := base.Open(".")
	if err != nil {
		return "", err
	}
	defer fd.Close()
	a, b := C.CString(staged), C.CString(target)
	defer C.free(unsafe.Pointer(a))
	defer C.free(unsafe.Pointer(b))
	if err = ctx.Err(); err != nil {
		return "", err
	}
	if code := C.editorPublishProject(C.int(fd.Fd()), a, b); code != 0 {
		return "", fmt.Errorf(uiText("无法创建项目目录 %s：%w"), target, syscall.Errno(code))
	}
	return filepath.Join(parent, name), nil
}

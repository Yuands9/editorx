package editor

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

func aiProjectLink(info os.FileInfo) bool {
	return info.Sys().(*syscall.Win32FileAttributeData).FileAttributes&syscall.FILE_ATTRIBUTE_REPARSE_POINT != 0
}

// Pin each ancestor without following reparse points. Denying delete sharing
// keeps the destination path from being renamed beneath the staging directory.
func openAIProjectParent(path string) (syscall.Handle, error) {
	name, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return 0, err
	}
	handle, err := syscall.CreateFile(name, 0, syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE,
		nil, syscall.OPEN_EXISTING, syscall.FILE_FLAG_BACKUP_SEMANTICS|syscall.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return 0, fmt.Errorf(uiText("无法访问项目父目录 %s：%w"), path, err)
	}
	var info syscall.ByHandleFileInformation
	err = syscall.GetFileInformationByHandle(handle, &info)
	if err == nil && info.FileAttributes&(syscall.FILE_ATTRIBUTE_DIRECTORY|syscall.FILE_ATTRIBUTE_REPARSE_POINT) != syscall.FILE_ATTRIBUTE_DIRECTORY {
		err = fmt.Errorf(uiText("项目父目录必须是普通目录，不能通过链接或重解析点访问 %s"), path)
	}
	if err != nil {
		syscall.CloseHandle(handle)
		return 0, err
	}
	return handle, nil
}

func publishValidatedAIProject(ctx context.Context, parent, name string, files []aiProjectFile) (string, error) {
	volume := filepath.VolumeName(parent)
	if !filepath.IsAbs(parent) || len(volume) != 2 || volume[1] != ':' {
		return "", errors.New(uiText("请指定本地盘符上的绝对项目父目录"))
	}
	components := strings.Trim(filepath.ToSlash(parent[len(volume):]), "/")
	if components != "" {
		if err := validateAIProjectPath(components); err != nil {
			return "", err
		}
	}
	ancestor := volume + string(filepath.Separator)
	drive, err := openAIProjectParent(ancestor)
	if err != nil {
		return "", err
	}
	defer syscall.CloseHandle(drive)
	remaining := append(strings.FieldsFunc(components, func(r rune) bool { return r == '/' }), name)
	for len(remaining) > 1 {
		next := filepath.Join(ancestor, remaining[0])
		handle, err := openAIProjectParent(next)
		if errors.Is(err, fs.ErrNotExist) {
			break
		}
		if err != nil {
			return "", err
		}
		defer syscall.CloseHandle(handle)
		ancestor, remaining = next, remaining[1:]
	}
	// If a parent is missing, stage the complete missing subtree and publish
	// its first component. Failures leave even intermediate folders untouched.
	publishPath := filepath.Join(ancestor, remaining[0])
	if _, err := os.Lstat(publishPath); err == nil {
		return "", fmt.Errorf(uiText("项目路径已存在：%s"), publishPath)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	staged, err := os.MkdirTemp(ancestor, ".editorx-project-")
	if err != nil {
		return "", err
	}
	published := false
	defer func() {
		if !published {
			os.RemoveAll(staged)
		}
	}()
	root, err := os.OpenRoot(staged)
	if err != nil {
		return "", err
	}
	err = stageAIProject(ctx, root, filepath.Join(remaining[1:]...), files)
	root.Close()
	if err != nil {
		return "", err
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	// MoveFile publishes the sibling directory in one step and fails if another
	// task has created the destination since the existence check above.
	if err := syscall.Rename(staged, publishPath); err != nil {
		return "", fmt.Errorf(uiText("无法创建项目目录 %s：%w"), publishPath, err)
	}
	published = true
	return filepath.Join(parent, name), nil
}

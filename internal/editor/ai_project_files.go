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
	"unicode/utf16"
	"unicode/utf8"
)

const (
	aiProjectMaxFiles      = 128
	aiProjectMaxFileBytes  = 1 << 20
	aiProjectMaxTotalBytes = 8 << 20
)

type aiProjectFile struct {
	Path    string `json:"path"`
	Content string `json:"content"`
}

func validateAIProjectName(name string) error {
	if name == "" || !utf8.ValidString(name) || strings.ContainsAny(name, `\/:"*?<>|`) ||
		strings.HasSuffix(name, ".") || strings.HasSuffix(name, " ") ||
		strings.IndexFunc(name, func(r rune) bool { return r < ' ' }) >= 0 || len(utf16.Encode([]rune(name))) > 255 {
		return fmt.Errorf(uiText("无效的项目路径名称 %q"), name)
	}
	base, _, _ := strings.Cut(name, ".")
	base = strings.TrimRight(base, " ")
	if base != "" && (!filepath.IsLocal(base) || strings.EqualFold(base, "CLOCK$")) {
		return fmt.Errorf(uiText("项目路径不能使用设备名 %q"), name)
	}
	return nil
}

func validateAIProjectPath(relative string) error {
	for _, part := range strings.Split(filepath.ToSlash(relative), "/") {
		if err := validateAIProjectName(part); err != nil {
			return fmt.Errorf(uiText("无效的项目相对路径 %q：%w"), relative, err)
		}
	}
	return nil
}

func validateAIProjectPlanPaths(name string, paths []string) error {
	if err := validateAIProjectName(name); err != nil {
		return err
	}
	if len(paths) == 0 || len(paths) > aiProjectMaxFiles {
		return fmt.Errorf(uiText("新项目需要 1 到 %d 个文件"), aiProjectMaxFiles)
	}
	files := make(map[string]bool, len(paths))
	directories := make(map[string]bool)
	for _, path := range paths {
		if err := validateAIProjectPath(path); err != nil {
			return err
		}
		key := strings.ToLower(filepath.FromSlash(path))
		if files[key] || directories[key] {
			return fmt.Errorf(uiText("项目文件路径重复或与文件夹冲突：%s"), path)
		}
		files[key] = true
		for dir := filepath.Dir(key); dir != "."; dir = filepath.Dir(dir) {
			if files[dir] {
				return fmt.Errorf(uiText("项目文件夹与文件冲突：%s"), dir)
			}
			directories[dir] = true
		}
	}
	return nil
}

func validateAIProjectFile(file aiProjectFile) error {
	if err := validateAIProjectPath(file.Path); err != nil {
		return err
	}
	if !utf8.ValidString(file.Content) || strings.IndexByte(file.Content, 0) >= 0 {
		return fmt.Errorf(uiText("%s 需要 UTF-8 文本内容"), file.Path)
	}
	if len(file.Content) > aiProjectMaxFileBytes {
		return fmt.Errorf(uiText("%s 超过单个项目文件的 1 MiB 上限"), file.Path)
	}
	return nil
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

func publishAIProject(ctx context.Context, parent, name string, files []aiProjectFile) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	paths := make([]string, 0, len(files))
	total := 0
	for _, file := range files {
		if err := validateAIProjectFile(file); err != nil {
			return "", err
		}
		paths = append(paths, file.Path)
		total += len(file.Content)
		if total > aiProjectMaxTotalBytes {
			return "", errors.New(uiText("项目文件总量超过 8 MiB 上限"))
		}
	}
	if err := validateAIProjectPlanPaths(name, paths); err != nil {
		return "", err
	}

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
	if err := stageAIProject(ctx, staged, filepath.Join(remaining[1:]...), files); err != nil {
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

func stageAIProject(ctx context.Context, staged, projectSubdir string, files []aiProjectFile) error {
	root, err := os.OpenRoot(staged)
	if err != nil {
		return err
	}
	defer root.Close()
	expected := make(map[string]string, len(files))
	for _, file := range files {
		if err := ctx.Err(); err != nil {
			return err
		}
		path := filepath.Join(projectSubdir, filepath.FromSlash(file.Path))
		expected[strings.ToLower(filepath.ToSlash(path))] = file.Content
		if err := root.MkdirAll(filepath.Dir(path), 0700); err != nil {
			return err
		}
		out, err := root.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			return err
		}
		_, err = out.WriteString(file.Content)
		closeErr := out.Close()
		if err != nil || closeErr != nil {
			return errors.Join(err, closeErr)
		}
	}
	verified := 0
	err = fs.WalkDir(root.FS(), ".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if info.Sys().(*syscall.Win32FileAttributeData).FileAttributes&syscall.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
			return fmt.Errorf(uiText("项目目录内不能包含重解析点：%s"), path)
		}
		if entry.IsDir() {
			return nil
		}
		content, ok := expected[strings.ToLower(path)]
		if !ok || !info.Mode().IsRegular() || info.Size() != int64(len(content)) {
			return fmt.Errorf(uiText("项目文件校验失败：%s"), path)
		}
		data, err := root.ReadFile(filepath.FromSlash(path))
		if err != nil {
			return err
		}
		if string(data) != content {
			return fmt.Errorf(uiText("项目文件内容校验失败：%s"), path)
		}
		verified++
		return nil
	})
	if err == nil && verified != len(expected) {
		return errors.New(uiText("项目文件数量与清单不一致"))
	}
	return err
}

//go:build darwin || windows

package editor

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/vivaui/viva/app"
)

const (
	editorDataDirectoryEnv = "VIVA_EDITOR_DATA_DIR"
	editorDataLocationFile = "editorx-data-location.json"
)

// The platform selects a stable location for this record before opening the data
// directory. An environment override has no record.
type editorDataLocation struct {
	Directory    string `json:"directory"`
	Pending      string `json:"pending,omitempty"`
	path         string
	legacyTarget string
	alternate    bool
	installed    bool
}

func editorDataDirectory() (string, error) {
	location, err := currentEditorDataLocation()
	return location.Directory, err
}

func currentEditorDataLocation() (editorDataLocation, error) {
	if configured := os.Getenv(editorDataDirectoryEnv); configured != "" {
		directory, err := filepath.Abs(configured)
		return editorDataLocation{Directory: directory}, err
	}
	return platformEditorDataLocation()
}

func readEditorDataLocation(path string) (editorDataLocation, error) {
	data, err := readTextAsset(path, 64<<10)
	if errors.Is(err, os.ErrNotExist) {
		return defaultEditorDataLocation(path)
	}
	location := editorDataLocation{path: path}
	if err == nil {
		err = json.Unmarshal(data, &location)
	}
	if err == nil && (!filepath.IsAbs(location.Directory) || location.Pending != "" && !filepath.IsAbs(location.Pending)) {
		err = errors.New(uiText("数据目录必须是绝对路径"))
	}
	if err == nil {
		var info os.FileInfo
		info, err = os.Stat(location.Directory)
		if err == nil && !info.IsDir() {
			err = fmt.Errorf(uiText("数据路径不是文件夹：%s"), location.Directory)
		}
	}
	if err != nil {
		return editorDataLocation{}, fmt.Errorf(uiText("无法读取数据目录设置 %s：%w"), path, err)
	}
	location.Directory = filepath.Clean(location.Directory)
	return location, nil
}

func defaultEditorDataLocation(path string) (editorDataLocation, error) {
	parent := filepath.Dir(path)
	legacy := filepath.Join(parent, "data")
	location := editorDataLocation{path: path, Directory: legacy}
	if strings.EqualFold(filepath.Base(parent), applicationName) {
		return location, nil
	}
	location.Directory = filepath.Join(parent, applicationName, "data")
	info, err := os.Stat(location.Directory)
	if err == nil && info.IsDir() || err != nil && !errors.Is(err, os.ErrNotExist) {
		return location, err
	}
	info, err = os.Stat(legacy)
	if errors.Is(err, os.ErrNotExist) || err == nil && !info.IsDir() {
		return location, nil
	}
	if err != nil {
		return location, fmt.Errorf(uiText("无法检查旧数据目录 %s：%w"), legacy, err)
	}
	entries, err := os.ReadDir(legacy)
	if errors.Is(err, os.ErrNotExist) {
		return location, nil
	}
	if err != nil {
		return location, fmt.Errorf(uiText("无法检查旧数据目录 %s：%w"), legacy, err)
	}
	for _, entry := range entries {
		// The executable may be in Downloads alongside another app's data folder.
		if isEditorDataEntry(entry.Name()) {
			location.Directory, location.legacyTarget = legacy, location.Directory
			return location, nil
		}
	}
	return location, nil
}

func isEditorDataEntry(name string) bool {
	switch strings.ToLower(name) {
	case "session.json" + sessionTextSuffix, ideSessionFile + sessionTextSuffix, "session.json" + sessionLayoutSuffix, ideSessionFile + sessionLayoutSuffix:
		return true
	case "session.json", "session.json.bak", ideSessionFile, ideSessionFile + ".bak", ideJavaSettingsFile, idePythonSettingsFile,
		applicationSettingsFile, templateLibraryFile, workflowSettingsFile, "ai-settings.json", passwordVaultName,
		passwordVaultArchives, translationLibraryFile, localHistoryDirectory, offlineTranslationDirectory, dictionaryDirectory:
		return true
	}
	return false
}

func (location editorDataLocation) save() error {
	data, err := json.MarshalIndent(location, "", "  ")
	if err != nil {
		return err
	}
	return writeFile(location.path, data)
}

func claimEditorDataLocation(location editorDataLocation, paths []string) (editorDataLocation, func(), string, error) {
	for {
		release, err := claimEditorInstance(location.Directory, paths)
		if err != nil || release == nil {
			return location, release, "", err
		}
		if location.installed {
			notice, err := location.prepareInstalledData()
			if err != nil {
				release()
				if errors.Is(err, app.ErrCanceled) {
					return location, nil, "", nil
				}
				return location, nil, "", err
			}
			return location, release, notice, nil
		}
		if location.path == "" {
			return location, release, "", nil
		}
		// Another launch may have completed the migration while this one was
		// waiting on the source lock.
		latest, err := readEditorDataLocation(location.path)
		if err != nil {
			release()
			return location, nil, "", err
		}
		latest.alternate = location.alternate
		if !editorPathsEqual(location.Directory, latest.Directory) {
			release()
			location = latest
			continue
		}
		location = latest
		if location.legacyTarget != "" {
			migrated, releaseTarget, err := location.migrateLegacyDefault()
			if err != nil {
				return location, release, uiText("无法迁移数据，已继续使用原目录：") + err.Error(), nil
			}
			release()
			return migrated, releaseTarget, uiText("数据已迁移至 ") + migrated.Directory, nil
		}
		if location.Pending == "" {
			var notice string
			if location.alternate {
				notice = fmt.Sprintf(uiText("正在使用备用数据目录：%s"), location.Directory)
			}
			return location, release, notice, nil
		}
		migrated, releaseTarget, err := location.migrate()
		if err != nil {
			return location, release, "无法迁移数据，已继续使用原目录：" + err.Error(), nil
		}
		release()
		return migrated, releaseTarget, "数据已迁移至 " + migrated.Directory, nil
	}
}

func editorDataDestination(source, destination string) (string, error) {
	resolvedSource, err := filepath.EvalSymlinks(source)
	if err != nil {
		return "", err
	}
	resolved, err := filepath.EvalSymlinks(destination)
	if err != nil {
		return "", err
	}
	if editorPathsEqual(resolved, resolvedSource) {
		return "", errors.New(uiText("所选文件夹是当前数据目录"))
	}
	containsTarget, err := editorDirectoryContains(resolvedSource, resolved)
	if err != nil {
		return "", err
	}
	containsSource, err := editorDirectoryContains(resolved, resolvedSource)
	if err != nil {
		return "", err
	}
	if containsTarget || containsSource {
		return "", errors.New(uiText("请选择与当前数据目录互不包含的文件夹"))
	}
	entries, err := os.ReadDir(resolved)
	if err != nil {
		return "", err
	}
	if len(entries) != 0 {
		return "", errors.New(uiText("请选择一个空文件夹"))
	}
	return resolved, nil
}

// Compare directory identities because case and Unicode normalization can vary by volume.
// Both arguments have already been resolved through symlinks.
func editorDirectoryContains(root, candidate string) (bool, error) {
	directory, err := os.Stat(root)
	if err != nil {
		return false, err
	}
	candidate, err = filepath.Abs(candidate)
	if err != nil {
		return false, err
	}
	for {
		info, err := os.Stat(candidate)
		if err != nil {
			return false, err
		}
		if os.SameFile(directory, info) {
			return true, nil
		}
		parent := filepath.Dir(candidate)
		if parent == candidate {
			return false, nil
		}
		candidate = parent
	}
}

func (location editorDataLocation) migrate() (editorDataLocation, func(), error) {
	target, err := editorDataDestination(location.Directory, location.Pending)
	if err != nil {
		return location, nil, err
	}
	if !editorPathsEqual(target, location.Pending) {
		return location, nil, errors.New(uiText("目标文件夹的位置已变化，请重新选择"))
	}
	release, err := lockSessionDirectory(target)
	if err != nil {
		return location, nil, err
	}
	migrated := location
	migrated.Directory, migrated.Pending = target, ""
	if err := copyEditorData(location.Directory, migrated); err != nil {
		release()
		return location, nil, err
	}
	removeLegacyEditorWebCache(location.Directory)
	return migrated, release, nil
}

func (location editorDataLocation) migrateLegacyDefault() (editorDataLocation, func(), error) {
	target := location.legacyTarget
	release, err := lockSessionDirectory(target)
	if err != nil {
		return location, nil, err
	}
	if err := publishLegacyEditorData(location.Directory, target); err != nil {
		release()
		return location, nil, err
	}
	location.Directory, location.legacyTarget = target, ""
	return location, release, nil
}

func publishLegacyEditorData(source, target string) error {
	parent := filepath.Dir(target)
	if err := os.MkdirAll(parent, 0700); err != nil {
		return err
	}
	sourcePath, err := filepath.EvalSymlinks(source)
	if err != nil {
		return err
	}
	targetParent, err := filepath.EvalSymlinks(parent)
	if err != nil {
		return err
	}
	containsTarget, err := editorDirectoryContains(sourcePath, targetParent)
	if err != nil {
		return err
	}
	if containsTarget {
		return errors.New(uiText("请选择与当前数据目录互不包含的文件夹"))
	}
	staged, err := os.MkdirTemp(parent, ".editorx-migration-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(staged)
	if err := stageEditorData(source, staged); err != nil {
		return err
	}
	// Publish only after copying so another launch never opens partial data.
	return renameExclusive(staged, target)
}

func stageEditorData(source, staged string) error {
	root, err := os.OpenRoot(source)
	if err != nil {
		return err
	}
	defer root.Close()
	return fs.WalkDir(root.FS(), ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil || name == "." {
			return err
		}
		if entry.IsDir() {
			switch strings.ToLower(name) {
			case "webview2", "preview", "cli":
				return fs.SkipDir
			}
			return os.Mkdir(filepath.Join(staged, filepath.FromSlash(name)), 0700)
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf(uiText("数据目录包含无法复制的条目：%s"), name)
		}
		file, err := root.Open(filepath.FromSlash(name))
		if err != nil {
			return err
		}
		defer file.Close()
		return writeFileFrom(filepath.Join(staged, filepath.FromSlash(name)), file, info.Size())
	})
}

func copyEditorData(source string, destination editorDataLocation) error {
	staged, err := os.MkdirTemp(destination.Directory, ".editorx-migration-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(staged)
	if err := stageEditorData(source, staged); err != nil {
		return err
	}
	entries, err := os.ReadDir(staged)
	if err != nil {
		return err
	}
	targetEntries, err := os.ReadDir(destination.Directory)
	if err != nil {
		return err
	}
	if len(targetEntries) != 1 || targetEntries[0].Name() != filepath.Base(staged) {
		return errors.New(uiText("目标文件夹已有其他内容"))
	}
	moved := 0
	for _, entry := range entries {
		// MoveFileW refuses to overwrite an entry created since validation.
		err = renameExclusive(filepath.Join(staged, entry.Name()), filepath.Join(destination.Directory, entry.Name()))
		if err != nil {
			break
		}
		moved++
	}
	if err == nil {
		err = destination.save()
	}
	if err != nil {
		for _, entry := range entries[:moved] {
			err = errors.Join(err, renameExclusive(filepath.Join(destination.Directory, entry.Name()), filepath.Join(staged, entry.Name())))
		}
	}
	return err
}

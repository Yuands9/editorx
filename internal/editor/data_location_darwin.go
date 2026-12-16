package editor

import (
	"errors"
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"syscall"
)

func (location editorDataLocation) prepareInstalledData() (string, error) { return "", nil }

const macDataFallbackMarker = ".use-alternate-data"

func macAccountHome() (string, error) {
	account, err := user.Current()
	if err != nil {
		return "", fmt.Errorf(uiText("无法读取 macOS 账户的主文件夹：%w"), err)
	}
	if !filepath.IsAbs(account.HomeDir) {
		return "", errors.New(uiText("macOS 账户的主文件夹路径无效"))
	}
	return account.HomeDir, nil
}

// Read only when looking up the separate TodoX app's data for migration.
func macAppDataRoot(home, name string, create bool) (string, error) {
	standard := filepath.Join(home, "Library", "Application Support", name)
	alternate := filepath.Join(home, ".local", "share", name)
	if activeMacDataFallback(alternate) {
		return alternate, nil
	}
	if !create {
		return standard, nil
	}
	_, existing := os.Lstat(standard)
	if err := os.MkdirAll(standard, 0700); err != nil {
		// Only a new installation can switch automatically. An existing or
		// inaccessible location may hold another copy of the user's data.
		if !errors.Is(existing, os.ErrNotExist) || !errors.Is(err, os.ErrPermission) {
			return "", err
		}
		if _, check := os.Lstat(standard); !errors.Is(check, os.ErrNotExist) {
			return "", err
		}
		if recoveryErr := os.MkdirAll(alternate, 0700); recoveryErr != nil {
			return "", errors.Join(err, recoveryErr)
		}
		info, recoveryErr := os.Lstat(alternate)
		if recoveryErr != nil {
			return "", errors.Join(err, recoveryErr)
		}
		if !privateMacDataDirectory(info) {
			return "", errors.Join(err, &os.PathError{Op: "use private data directory", Path: alternate, Err: os.ErrPermission})
		}
		entries, recoveryErr := os.ReadDir(alternate)
		if recoveryErr != nil {
			return "", errors.Join(err, recoveryErr)
		}
		if len(entries) != 0 {
			if activeMacDataFallback(alternate) {
				return alternate, nil
			}
			return "", errors.Join(err, fmt.Errorf(uiText("备用数据目录已包含其他文件：%s"), alternate))
		}
		recoveryErr = os.Mkdir(filepath.Join(alternate, macDataFallbackMarker), 0700)
		if recoveryErr != nil && !(errors.Is(recoveryErr, os.ErrExist) && activeMacDataFallback(alternate)) {
			return "", errors.Join(err, recoveryErr)
		}
		return alternate, nil
	}
	return standard, nil
}

func activeMacDataFallback(root string) bool {
	info, err := os.Lstat(root)
	if err != nil || !privateMacDataDirectory(info) {
		return false
	}
	marker, err := os.Lstat(filepath.Join(root, macDataFallbackMarker))
	return err == nil && privateMacDataDirectory(marker)
}

func privateMacDataDirectory(info os.FileInfo) bool {
	return info.IsDir() && info.Mode().Perm()&0077 == 0 && info.Sys().(*syscall.Stat_t).Uid == uint32(os.Getuid())
}

func platformEditorDataLocation() (editorDataLocation, error) {
	home, err := macAccountHome()
	if err != nil {
		return editorDataLocation{}, err
	}
	root, err := macAppDataRoot(home, applicationName, true)
	if err != nil {
		return editorDataLocation{}, editorDataPermissionError(filepath.Join(home, "Library", "Application Support", applicationName), err)
	}
	location, err := readEditorDataLocation(filepath.Join(root, editorDataLocationFile))
	if filepath.Dir(root) == filepath.Join(home, ".local", "share") {
		location.alternate = true
	}
	return location, editorDataPermissionError(root, err)
}

func editorDataPermissionError(directory string, err error) error {
	if !errors.Is(err, os.ErrPermission) && !errors.Is(err, syscall.EROFS) {
		return err
	}
	return fmt.Errorf(uiText("无法写入 EditorX 数据目录 %s。请在 Finder 的“显示简介 → 共享与权限”中检查当前账号对该目录及其上一级目录的访问权限。原数据仍保留。\n%w"), directory, err)
}

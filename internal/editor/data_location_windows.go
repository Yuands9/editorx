package editor

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"unsafe"

	"github.com/Yuands9/editorx/internal/installlayout"
	"github.com/vivaui/viva/app"
	"golang.org/x/sys/windows"
)

func platformEditorDataLocation() (editorDataLocation, error) {
	executable, err := os.Executable()
	if err != nil {
		return editorDataLocation{}, err
	}
	return windowsEditorDataLocation(filepath.Dir(executable))
}

func windowsEditorDataLocation(directory string) (editorDataLocation, error) {
	marker, err := os.Lstat(filepath.Join(directory, installlayout.Marker))
	if err == nil && marker.Mode().IsRegular() {
		return editorDataLocation{Directory: filepath.Join(directory, installlayout.Data), installed: true}, nil
	}
	return readEditorDataLocation(filepath.Join(directory, editorDataLocationFile))
}

func (location editorDataLocation) prepareInstalledData() (string, error) {
	entries, err := os.ReadDir(location.Directory)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	if len(entries) != 0 {
		return "", nil
	}
	install := filepath.Dir(location.Directory)
	source, _ := legacyWindowsEditorData(install)
	if source == "" || editorPathsEqual(source, location.Directory) {
		message, _ := syscall.UTF16PtrFromString(uiText("要导入旧版 EditorX 的标签、草稿和设置吗？选择“是”后可指定旧版程序目录或数据目录，选择“否”开始全新使用。"))
		title, _ := syscall.UTF16PtrFromString(applicationName)
		// MB_YESNOCANCEL | MB_ICONQUESTION.
		answer, _, dialogErr := editorUser.NewProc("MessageBoxW").Call(0, uintptr(unsafe.Pointer(message)), uintptr(unsafe.Pointer(title)), 0x23)
		switch answer {
		case 7: // No
			return "", nil
		case 6: // Yes
			folder, err := app.OpenDirectory(app.OpenDirectoryOptions{Title: uiText("选择旧版 EditorX 程序目录或数据目录")})
			if err != nil {
				return "", err
			}
			source, err = legacyWindowsEditorData(folder)
			if err != nil {
				return "", err
			}
		case 0:
			return "", dialogErr
		default:
			return "", app.ErrCanceled
		}
	}
	if err = importInstalledEditorData(source, location.Directory); err != nil {
		return "", fmt.Errorf(uiText("无法导入旧版 EditorX 数据：%w"), err)
	}
	return uiText("已导入旧版 EditorX 数据。"), nil
}

func legacyWindowsEditorData(folder string) (string, error) {
	location, readErr := readEditorDataLocation(filepath.Join(folder, editorDataLocationFile))
	candidates := []string{folder, location.Directory}
	if marker, err := os.Lstat(filepath.Join(folder, installlayout.Marker)); err == nil && marker.Mode().IsRegular() {
		candidates = append([]string{filepath.Join(folder, installlayout.Data)}, candidates...)
	}
	for _, candidate := range candidates {
		if candidate == "" {
			continue
		}
		entries, err := os.ReadDir(candidate)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
		for _, entry := range entries {
			if isEditorDataEntry(entry.Name()) {
				return candidate, nil
			}
		}
	}
	if readErr != nil {
		return "", readErr
	}
	return "", errors.New(uiText("所选目录未找到旧版 EditorX 数据"))
}

func importInstalledEditorData(source, destination string) error {
	if editorPathsEqual(source, destination) {
		return errors.New(uiText("请选择旧版 EditorX 程序目录或数据目录"))
	}
	release, err := lockSessionDirectory(source)
	if errors.Is(err, errSessionDirectoryInUse) {
		return errors.New(uiText("请先完全退出旧版 EditorX，再导入数据"))
	}
	if err != nil {
		return err
	}
	defer release()
	info, err := os.Lstat(destination)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if info != nil {
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return errors.New(uiText("目标文件夹已有其他内容"))
		}
		if err := os.Remove(destination); err != nil {
			return err
		}
	}
	return publishLegacyEditorData(source, destination)
}

var errDifferentVolume = windows.ERROR_NOT_SAME_DEVICE

func renameExclusive(from, to string) error { return syscall.Rename(from, to) }

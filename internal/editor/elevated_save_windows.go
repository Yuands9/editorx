package editor

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	adminSaveOK = iota
	adminSaveCanceled
	adminSaveConflict
	adminSaveFailed
)

func canElevateSave(doc document, path string, err error) bool {
	return errors.Is(err, windows.ERROR_ACCESS_DENIED) && doc.path == path && !windows.GetCurrentProcessToken().IsElevated() && localSaveTarget(path)
}

// Restrict the one-shot writer to existing local files. Do not redirect through junctions or streams.
func localSaveTarget(path string) bool {
	if len(path) < 4 || !filepath.IsAbs(path) || len(filepath.VolumeName(path)) != 2 ||
		strings.ContainsAny(path[2:], ":\r\n") || filepath.Clean(path) != path {
		return false
	}
	root, err := windows.UTF16PtrFromString(path[:3])
	if err != nil || windows.GetDriveType(root) != windows.DRIVE_FIXED {
		return false
	}
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil || !strings.EqualFold(resolved, path) {
		return false
	}
	info, err := os.Lstat(path)
	return err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0200 != 0
}

// SHELLEXECUTEINFOW, with SEE_MASK_NOCLOSEPROCESS to obtain the result of this save.
type saveShellExecuteInfo struct {
	size, mask                        uint32
	window                            windows.HWND
	verb, file, parameters, directory *uint16
	show                              int32
	instance, idList                  uintptr
	class                             *uint16
	key                               uintptr
	hotkey                            uint32
	icon                              uintptr
	process                           windows.Handle
}

func (doc *document) saveElevated(ctx context.Context, value string, history *localHistoryStore) error {
	return doc.saveWithApproval(ctx, value, history, requestAdminSave)
}

func (doc *document) saveWithApproval(ctx context.Context, value string, history *localHistoryStore, approve func(string, string, [32]byte, [32]byte) (int, error)) error {
	// Reserve this path while Windows waits for consent. The shared lock
	// also covers unrelated files and must not be held across the prompt.
	key := protectedPathID(doc.path)
	lock := documentWriteLock(doc.path)
	lock.Lock()
	_, busy := pendingAdminSaves.LoadOrStore(key, true)
	lock.Unlock()
	if busy {
		return errors.New(uiText("请等待当前输入或保存完成。"))
	}
	defer pendingAdminSaves.Delete(key)
	if _, err := doc.checkDisk(ctx, doc.path); err != nil {
		return err
	}
	if protectedFileOnDisk(doc.path) || registeredProtectedPath(doc.path) {
		return errFileProtected
	}
	data, err := doc.fileBytes(value)
	if err != nil {
		return err
	}
	digest := sha256.Sum256(data)
	file, err := os.CreateTemp("", "editorx-save-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	if _, err = file.Write(data); err != nil {
		file.Close()
		return err
	}
	if err = file.Close(); err != nil {
		return err
	}
	var draft *localHistoryDraft
	var historyErr error
	if history != nil {
		draft, _, historyErr = history.stage(ctx, doc.path, time.Now())
		if errors.Is(historyErr, errDocumentChanged) {
			return historyErr
		}
		if draft != nil {
			defer os.Remove(draft.temporary)
			if draft.version.digest != doc.diskHash {
				return &documentVersionChanged{digest: draft.version.digest}
			}
		}
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	code, err := approve(doc.path, file.Name(), doc.diskHash, digest)
	if err != nil {
		return err
	}
	switch code {
	case adminSaveCanceled:
		return errElevationCanceled
	case adminSaveConflict:
		if _, err := doc.checkDisk(ctx, doc.path); err != nil {
			return err
		}
		return errDocumentChanged
	case adminSaveOK:
		saved, err := inspectDiskFile(context.Background(), doc.path)
		if err != nil {
			return err
		}
		if saved.missing {
			return errDocumentChanged
		}
		if saved.digest != digest {
			return &documentVersionChanged{digest: saved.digest}
		}
	default:
		return errors.New(uiText("管理员保存未完成，请检查文件权限或另存为"))
	}
	if draft != nil && draft.version.digest != digest {
		historyErr = history.commit(draft)
	}
	if history != nil && (draft != nil || historyErr != nil) {
		history.noteProblem(historyErr)
	}
	doc.saved, doc.diskHash, doc.formatDirty = value, digest, false
	return nil
}

func requestAdminSave(target, payload string, original, expected [32]byte) (int, error) {
	exe, err := os.Executable()
	if err != nil {
		return adminSaveFailed, err
	}
	command := windows.ComposeCommandLine([]string{"--editorx-save-elevated", target, payload, fmt.Sprintf("%x", original), fmt.Sprintf("%x", expected)})
	params, err := windows.UTF16PtrFromString(command)
	if err != nil {
		return adminSaveFailed, err
	}
	program, err := windows.UTF16PtrFromString(exe)
	if err != nil {
		return adminSaveFailed, err
	}
	verb, _ := windows.UTF16PtrFromString("runas")
	request := saveShellExecuteInfo{mask: 0x40 | 0x100 | 0x400, verb: verb, file: program, parameters: params, show: 1}
	request.size = uint32(unsafe.Sizeof(request))
	ok, _, callErr := windows.NewLazySystemDLL("shell32.dll").NewProc("ShellExecuteExW").Call(uintptr(unsafe.Pointer(&request)))
	if ok == 0 {
		if errors.Is(callErr, windows.ERROR_CANCELLED) {
			return adminSaveCanceled, nil
		}
		return adminSaveFailed, callErr
	}
	defer windows.CloseHandle(request.process)
	if _, err = windows.WaitForSingleObject(request.process, windows.INFINITE); err != nil {
		return adminSaveFailed, err
	}
	var code uint32
	if err = windows.GetExitCodeProcess(request.process, &code); err != nil {
		return adminSaveFailed, err
	}
	return int(code), nil
}

// This mode exits before opening an editor, session or plugin. Confirm the exact destination
// in the elevated process itself, including when launched independently of the editor.
func runElevatedSave(args []string) int {
	if len(args) != 4 || !windows.GetCurrentProcessToken().IsElevated() || !localSaveTarget(args[0]) || !localSaveTarget(args[1]) {
		return adminSaveFailed
	}
	target, payload := args[0], args[1]
	original, ok := historyDigest(args[2])
	expected, valid := historyDigest(args[3])
	if !ok || !valid || !strings.HasPrefix(filepath.Base(payload), "editorx-save-") || filepath.Ext(payload) != ".tmp" {
		return adminSaveFailed
	}
	title, _ := windows.UTF16PtrFromString("EditorX")
	message, err := windows.UTF16PtrFromString(uiText("仅本次以管理员身份保存以下文件？请确认路径与您刚刚编辑的文件一致。") + "\n\n" + target)
	if err != nil {
		return adminSaveFailed
	}
	answer, _ := windows.MessageBox(0, message, title, windows.MB_YESNO|windows.MB_ICONWARNING|windows.MB_DEFBUTTON2|windows.MB_SETFOREGROUND)
	const idYes = 6
	if answer != idYes {
		return adminSaveCanceled
	}
	return replaceApprovedText(target, payload, original, expected)
}

func replaceApprovedText(target, payload string, original, expected [32]byte) int {
	if !localSaveTarget(target) || protectedFileOnDisk(target) {
		return adminSaveFailed
	}
	input, err := os.Open(payload)
	if err != nil {
		return adminSaveFailed
	}
	defer input.Close()
	err = writeFileAtomicallyWith(target, func(temp, path string) error {
		if !localSaveTarget(path) {
			return errDocumentChanged
		}
		current, err := inspectDiskFile(context.Background(), path)
		if err != nil {
			return err
		}
		if current.missing || current.digest != original {
			return errDocumentChanged
		}
		// ReplaceFile preserves the original ACL. Never fall back to deleting the destination.
		oldName, _ := windows.UTF16PtrFromString(path)
		newName, _ := windows.UTF16PtrFromString(temp)
		ok, _, callErr := windows.NewLazySystemDLL("kernel32.dll").NewProc("ReplaceFileW").Call(
			uintptr(unsafe.Pointer(oldName)), uintptr(unsafe.Pointer(newName)), 0, 0, 0, 0)
		if ok == 0 {
			return callErr
		}
		return nil
	}, func(out io.Writer) error {
		hash := sha256.New()
		if _, err := io.Copy(io.MultiWriter(out, hash), input); err != nil {
			return err
		}
		if [32]byte(hash.Sum(nil)) != expected {
			return os.ErrInvalid
		}
		return nil
	})
	if errors.Is(err, errDocumentChanged) {
		return adminSaveConflict
	}
	if err != nil {
		return adminSaveFailed
	}
	return adminSaveOK
}

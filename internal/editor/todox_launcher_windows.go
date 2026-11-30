package editor

import (
	"bytes"
	"context"
	"debug/pe"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/debug"
	"strings"
	"syscall"
	"unsafe"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

const todoXActivationEvent = `Local\TodoX.OpenWorkbench.v1`
const todoXCommandHome = "TODOX_HOME"

type todoXLauncher struct {
	open, settingsDownloadMenu, dialogDownloadMenu bool
	selected, problem                              string
	request                                        *ui.EffectState[bool, int]
}

func isTodoXExecutable(path string) bool {
	if !filepath.IsAbs(path) || !strings.EqualFold(filepath.Ext(path), ".exe") {
		return false
	}
	file, err := os.Open(path)
	if err != nil {
		return false
	}
	defer file.Close()
	var signature [2]byte
	if _, err := file.ReadAt(signature[:], 0); err != nil || signature != [2]byte{'M', 'Z'} {
		return false
	}
	exe, err := pe.NewFile(file)
	if err != nil || exe.OptionalHeader == nil {
		return false
	}
	section := exe.Section(".data")
	if section == nil || section.Size < 32 {
		return false
	}
	// TodoX uses Go's Windows linker, which writes inline build info at the start of .data.
	// Official releases use Go 1.26 or newer. Limit reads of user-selected files.
	data := make([]byte, min(section.Size, 64<<10))
	if _, err := section.ReadAt(data, 0); err != nil || !bytes.HasPrefix(data, []byte("\xff Go buildinf:")) || data[15]&2 == 0 {
		return false
	}
	payload := bytes.NewReader(data[32:])
	versionSize, err := binary.ReadUvarint(payload)
	if err != nil || versionSize == 0 || versionSize > uint64(payload.Len()) {
		return false
	}
	_, _ = payload.Seek(int64(versionSize), io.SeekCurrent)
	moduleSize, err := binary.ReadUvarint(payload)
	if err != nil || moduleSize < 33 || moduleSize > uint64(payload.Len()) {
		return false
	}
	module := data[len(data)-payload.Len():][:int(moduleSize)]
	if !bytes.HasPrefix(module, []byte("\x30\x77\xaf\x0c\x92\x74\x08\x02\x41\xe1\xc1\x07\xe6\xd6\x18\xe6")) ||
		!bytes.HasSuffix(module, []byte("\xf9\x32\x43\x31\x86\x18\x20\x72\x00\x82\x42\x10\x41\x16\xd8\xf2")) {
		return false
	}
	info, err := debug.ParseBuildInfo(string(module[16 : len(module)-16]))
	return err == nil && (info.Path == "todox/cmd/todox" || strings.EqualFold(info.Path, "github.com/Yuands9/todox/cmd/todox"))
}

func todoXDataDirectory() string {
	root := os.Getenv("LOCALAPPDATA")
	if root == "" {
		root, _ = os.UserConfigDir()
	}
	if root == "" {
		return ""
	}
	return filepath.Join(root, "TodoX")
}

func todoXDownloadsDirectory() string {
	keyName, _ := syscall.UTF16PtrFromString(`Software\Microsoft\Windows\CurrentVersion\Explorer\User Shell Folders`)
	var key syscall.Handle
	if syscall.RegOpenKeyEx(syscall.HKEY_CURRENT_USER, keyName, 0, syscall.KEY_QUERY_VALUE, &key) == nil {
		defer syscall.RegCloseKey(key)
		path := runtimeRegistryString(key, "{374DE290-123F-4565-9164-39C4925E467B}")
		if filepath.IsAbs(path) {
			return path
		}
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, "Downloads")
}

func todoXRegisteredHome() string {
	keyName, _ := syscall.UTF16PtrFromString("Environment")
	var key syscall.Handle
	if err := syscall.RegOpenKeyEx(syscall.HKEY_CURRENT_USER, keyName, 0, syscall.KEY_QUERY_VALUE, &key); err != nil {
		return ""
	}
	defer syscall.RegCloseKey(key)
	home, _, _ := readUserEnvironmentValue(key, todoXCommandHome)
	return home
}

func findTodoXExecutable(ctx context.Context, saved, registeredHome string) string {
	editor, _ := os.Executable()
	onPath, _ := exec.LookPath("TodoX.exe")
	downloads := todoXDownloadsDirectory()
	candidates := []string{
		saved, filepath.Join(registeredHome, "TodoX.exe"), filepath.Join(os.Getenv(todoXCommandHome), "TodoX.exe"),
		filepath.Join(filepath.Dir(editor), "TodoX.exe"), onPath,
		filepath.Join(todoXDataDirectory(), "TodoX.exe"),
		filepath.Join(os.Getenv("ProgramFiles"), "TodoX", "TodoX.exe"),
		filepath.Join(downloads, "TodoX.exe"),
		filepath.Join(downloads, "TodoX", "TodoX.exe"),
		filepath.Join(downloads, "TodoX-windows-x64", "TodoX.exe"),
	}
	duplicates, _ := filepath.Glob(filepath.Join(downloads, "TodoX (*).exe"))
	candidates = append(candidates, duplicates...)
	for _, path := range candidates {
		if ctx.Err() != nil {
			return ""
		}
		if isTodoXExecutable(path) {
			return path
		}
	}
	return ""
}

func activateRunningTodoX() (bool, error) {
	const eventModifyState = 0x0002
	name, _ := syscall.UTF16PtrFromString(todoXActivationEvent)
	event, _, _ := editorKernel.NewProc("OpenEventW").Call(eventModifyState, 0, uintptr(unsafe.Pointer(name)))
	if event != 0 {
		defer syscall.CloseHandle(syscall.Handle(event))
		_, pid := findTodoXWindow("TodoX 工作台", "TodoX 快捷面板", "TodoX 后台", "TodoX 桌面浮球")
		return signalTodoXWorkbench(event, pid)
	}
	if window, _ := findTodoXWindow("TodoX 工作台", "TodoX 快捷面板"); window != 0 {
		const showRestore = 9
		editorUser.NewProc("ShowWindowAsync").Call(window, showRestore)
		editorUser.NewProc("SetForegroundWindow").Call(window)
		return true, nil
	}
	if _, pid := findTodoXWindow("TodoX 后台", "TodoX 桌面浮球"); pid != 0 && activateLegacyTodoXTray(pid) {
		return true, nil
	}
	dir := todoXDataDirectory()
	if dir == "" {
		return false, nil
	}
	if resolved, err := filepath.EvalSymlinks(dir); err == nil {
		dir = resolved
	}
	mutexName, err := todoXMutexName(dir)
	if err != nil {
		return false, err
	}
	const synchronize = 0x00100000
	mutex, _, _ := editorKernel.NewProc("OpenMutexW").Call(synchronize, 0, uintptr(unsafe.Pointer(mutexName)))
	if mutex != 0 {
		_ = syscall.CloseHandle(syscall.Handle(mutex))
		return false, errors.New(uiText("TodoX 已在后台运行，可从系统托盘打开。"))
	}
	return false, nil
}

func signalTodoXWorkbench(event uintptr, pid uint32) (bool, error) {
	if pid != 0 {
		allowForegroundWindow.Call(uintptr(pid))
	}
	if result, _, err := editorKernel.NewProc("SetEvent").Call(event); result == 0 {
		return false, err
	}
	return true, nil
}

func findTodoXWindow(titles ...string) (uintptr, uint32) {
	findWindow := editorUser.NewProc("FindWindowW")
	for _, title := range titles {
		wide, _ := syscall.UTF16PtrFromString(title)
		window, _, _ := findWindow.Call(0, uintptr(unsafe.Pointer(wide)))
		if window != 0 {
			var pid uint32
			getWindowProcess.Call(window, uintptr(unsafe.Pointer(&pid)))
			if isTodoXExecutable(todoXProcessPath(pid)) {
				return window, pid
			}
		}
	}
	return 0, 0
}

// Older TodoX releases register their first and only tray item with Viva.
// Invoke its keyboard activation callback on the verified TodoX process.
func activateLegacyTodoXTray(pid uint32) bool {
	class, _ := syscall.UTF16PtrFromString("VivaStatusWindow")
	var window uintptr
	for {
		window, _, _ = findWindowEx.Call(0, window, uintptr(unsafe.Pointer(class)), 0)
		if window == 0 {
			return false
		}
		var owner uint32
		getWindowProcess.Call(window, uintptr(unsafe.Pointer(&owner)))
		if owner == pid {
			const notifyMessage, trayItem, keySelect = 0x8010, 2, 0x0401
			allowForegroundWindow.Call(uintptr(pid))
			posted, _, _ := editorUser.NewProc("PostMessageW").Call(window, notifyMessage, 0, trayItem<<16|keySelect)
			return posted != 0
		}
	}
}

func todoXProcessPath(pid uint32) string {
	const queryLimitedInformation = 0x1000
	process, err := syscall.OpenProcess(queryLimitedInformation, false, pid)
	if err != nil {
		return ""
	}
	defer syscall.CloseHandle(process)
	var buffer [32768]uint16
	size := uint32(len(buffer))
	result, _, _ := editorKernel.NewProc("QueryFullProcessImageNameW").Call(
		uintptr(process), 0, uintptr(unsafe.Pointer(&buffer[0])), uintptr(unsafe.Pointer(&size)),
	)
	if result == 0 {
		return ""
	}
	return syscall.UTF16ToString(buffer[:size])
}

func launchTodoXExecutable(path string) error {
	verb, _ := syscall.UTF16PtrFromString("open")
	binary, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	directory, err := syscall.UTF16PtrFromString(filepath.Dir(path))
	if err != nil {
		return err
	}
	const showNormal = 1
	status, _, _ := explorerShellExecute.Call(0, uintptr(unsafe.Pointer(verb)),
		uintptr(unsafe.Pointer(binary)), 0, uintptr(unsafe.Pointer(directory)), showNormal)
	if status <= 32 {
		return fmt.Errorf(uiText("无法打开 TodoX（代码 %d）。"), status)
	}
	return nil
}

func (m *editorApp) openTodoX(path string) {
	state := &m.todoX
	if state.request != nil {
		return
	}
	preferences, _ := m.allApplicationPreferences()
	state.problem = ""
	state.request = ui.NewEffect[bool, int](func(ctx context.Context) (bool, error) {
		if path != "" && !isTodoXExecutable(path) {
			return false, errors.New(uiText("请选择 TodoX 的 Windows 可执行文件。"))
		}
		if active, err := activateRunningTodoX(); active || err != nil {
			return active, err
		}
		executable := path
		if executable == "" {
			executable = findTodoXExecutable(ctx, preferences.TodoXExecutable, todoXRegisteredHome())
		}
		if err := ctx.Err(); err != nil || executable == "" {
			return false, err
		}
		return true, launchTodoXExecutable(executable)
	})
	state.selected = path
	m.invalidator.Invalidate()
}

func (m *editorApp) todoXRailButton(c ui.C, blocked bool) {
	button := ui.Row(c).Size(32, 34).Center().Radius(10).
		HitWith(ui.ID(c), "TodoX", gfx.HitOptions{Role: gfx.RoleButton, Disabled: blocked || m.todoX.request != nil}).
		Hover(ui.Look{}.Background(m.theme.Hover)).Focus(ui.Look{}.Background(m.theme.Hover)).Tooltip("TodoX")
	if m.todoPanel != nil {
		button.Background(m.theme.Hover)
	}
	button.Children(func() { ui.Image(c.Part("logo"), todoXLogo(m.light)).Size(20, 20) })
	if button.Clicked() {
		c.After(func() {
			if !m.todoXEnabled {
				m.promptTodoXEnable(true)
				return
			}
			if m.appSettings.open {
				m.closeSettings()
			}
			m.toggleTodoXPanel()
		})
	}
}

func (m *editorApp) todoXLaunchDialog(c ui.C) {
	state := &m.todoX
	if state.request != nil {
		ui.Effect(c.Part("launch"), state.request, 0)
		if opened, err, ready := state.request.Take(); ready {
			state.request = nil
			state.open = !opened || err != nil
			if err != nil {
				state.problem = err.Error()
			} else if opened && state.selected != "" {
				preferences, readErr := m.allApplicationPreferences()
				if readErr == nil && preferences.TodoXExecutable != state.selected {
					preferences.TodoXExecutable = state.selected
					readErr = preferences.save(m.dataDirectory)
					if readErr == nil && m.desktop != nil {
						m.desktop.preferences = preferences
					}
				}
				if readErr != nil {
					m.status = uiText("无法记住 TodoX 的位置。")
				}
			}
			state.selected = ""
		}
	}
	if !state.open {
		return
	}
	ui.ModalWith(c, &state.open, uiText("TodoX（独立版）"), ui.ModalSpec{Width: 485}, func() {
		ui.Column(c).FillWidth().Gap(8).Children(func() {
			ui.Wrap(c, uiText("下载 Windows 版，或选择本机的 TodoX.exe。")).FillWidth()
			if state.problem != "" {
				ui.Wrap(c, state.problem).FillWidth().Muted()
			}
		})
	}, func() {
		m.todoXDownloadButton(c.Part("download"), &state.dialogDownloadMenu)
		if ui.Button(c.Part("browse"), uiText("选择程序…")).Disabled(state.request != nil).Clicked() {
			c.After(func() {
				paths, err := app.OpenFiles(app.OpenFileOptions{Title: uiText("选择 TodoX 程序"),
					Filters: []app.FileFilter{{Name: "TodoX", Pattern: "*.exe"}}})
				if err != nil && !errors.Is(err, app.ErrCanceled) {
					state.problem = err.Error()
				}
				if err == nil && len(paths) > 0 {
					m.openTodoX(paths[0])
				}
			})
		}
	})
}

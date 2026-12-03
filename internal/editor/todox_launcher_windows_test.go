package editor

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"testing"

	"golang.org/x/sys/windows"
	"time"
	"unsafe"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

func TestTodoXSidebarKeepsBuiltInAndOtherOpensStandalone(t *testing.T) {
	name, _ := syscall.UTF16PtrFromString(todoXActivationEvent)
	event, _, err := editorKernel.NewProc("CreateEventW").Call(0, 0, 0, uintptr(unsafe.Pointer(name)))
	if event != 0 {
		defer syscall.CloseHandle(syscall.Handle(event))
	}
	if errors.Is(err, syscall.ERROR_ALREADY_EXISTS) {
		t.Skip("TodoX is already running in this Windows session")
	}
	if event == 0 {
		t.Fatal(err)
	}
	m := newIDEEditorApp()
	m.dataDirectory = t.TempDir()
	t.Cleanup(m.localTodoWorkbench.close)
	t.Setenv("LOCALAPPDATA", t.TempDir())
	canonical := todoXDataDirectory()
	if err := os.MkdirAll(canonical, 0700); err != nil {
		t.Fatal(err)
	}
	if resolved, err := filepath.EvalSymlinks(canonical); err == nil {
		canonical = resolved
	}
	mutexName, err := todoXMutexName(canonical)
	if err != nil {
		t.Fatal(err)
	}
	mutex, err := windows.CreateMutex(nil, false, mutexName)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(mutex)
	s := openTestSession(t, m)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(s.ClickLabel("button:设置"))
	check(s.ClickLabel("button:侧栏"))
	check(s.ClickLabel("switch:TodoX（内置版）"))
	check(s.ClickLabel("switch:TodoX（内置版）"))
	check(s.ClickLabel("button:启用"))
	check(s.ClickLabel("button:关闭设置页"))
	button, err := s.Locate("button:TodoX")
	check(err)
	settings, err := s.Locate("button:设置")
	check(err)
	if button.Bounds.X != settings.Bounds.X || button.Bounds.Y >= settings.Bounds.Y {
		t.Fatal("TodoX should be on the right sidebar above Settings")
	}
	check(s.Move(button.Bounds.X+button.Bounds.Width/2, button.Bounds.Y+button.Bounds.Height/2))
	check(s.Driver().Advance(time.Second))
	var tooltip bool
	for _, label := range s.Snapshot().Texts {
		if label.Layer == gfx.TooltipLayer && label.Value == "TodoX" {
			tooltip = true
		}
	}
	if !tooltip {
		t.Fatal("the TodoX sidebar icon did not show its name on hover")
	}
	check(s.ClickLabel("button:TodoX"))
	check(s.WaitFor(func(app.Snapshot) bool {
		return m.localTodoWorkbench.current != nil
	}, 3*time.Second))
	result, err := syscall.WaitForSingleObject(syscall.Handle(event), 0)
	check(err)
	if result != syscall.WAIT_TIMEOUT || m.todoX.open || m.todoPanel == nil {
		t.Fatal("the built-in sidebar should open even while standalone owns its data")
	}
	builtIn := m.localTodoWorkbench.database
	panel := m.todoPanel
	m.showSettings(settingsOther)
	check(s.Frame())
	check(s.ClickLabel("button:打开独立版"))
	check(s.WaitFor(func(app.Snapshot) bool {
		return m.todoX.request == nil && !m.todoX.open
	}, 3*time.Second))
	result, err = syscall.WaitForSingleObject(syscall.Handle(event), 0)
	check(err)
	if result != syscall.WAIT_OBJECT_0 || m.localTodoWorkbench.database != builtIn || m.todoPanel != panel {
		t.Fatal("Other should activate standalone without closing the built-in TodoX")
	}
}

func TestTodoXExecutableSearchUsesRegisteredHome(t *testing.T) {
	current, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if isTodoXExecutable(current) {
		t.Fatal("matched a different Go executable")
	}
	fixture := os.Getenv("EDITORX_TEST_TODOX_NATIVE")
	if fixture == "" {
		t.Skip("requires a local TodoX executable")
	}
	fixture, err = filepath.Abs(fixture)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(fixture)
	if err != nil {
		t.Fatal(err)
	}
	registered := t.TempDir()
	executable := filepath.Join(registered, todoXWindowsExecutableNames(runtime.GOARCH)[0])
	if err := os.WriteFile(executable, data, 0600); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	t.Setenv(todoXCommandHome, filepath.Dir(fixture))
	if actual := findTodoXExecutable(ctx, "", registered); actual != executable {
		t.Fatalf("live user registration should precede the process environment: %q", actual)
	}
	if actual := findTodoXExecutable(ctx, fixture, registered); actual != fixture {
		t.Fatalf("explicit executable should keep precedence: %q", actual)
	}
	if actual := findTodoXExecutable(ctx, "", t.TempDir()); actual != fixture {
		t.Fatalf("a stale registration should fall back to the process environment: %q", actual)
	}
}

func TestTodoXExecutableNamesPreferNativeARM64(t *testing.T) {
	if names := todoXWindowsExecutableNames("arm64"); !slices.Equal(names, []string{"TodoX-arm64.exe", "TodoX.exe"}) {
		t.Fatalf("Windows ARM64 launcher names = %v", names)
	}
	if names := todoXWindowsExecutableNames("amd64"); !slices.Equal(names, []string{"TodoX.exe"}) {
		t.Fatalf("Windows x64 launcher names = %v", names)
	}
}

func TestTodoXLaunchAndRestoreFromTray(t *testing.T) {
	fixture := os.Getenv("EDITORX_TEST_TODOX_NATIVE")
	if fixture == "" {
		t.Skip("requires a local TodoX executable")
	}
	data, err := os.ReadFile(fixture)
	if err != nil {
		t.Fatal(err)
	}
	directory := t.TempDir()
	binary := filepath.Join(directory, "TodoX.exe")
	if err := os.WriteFile(binary, data, 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("LOCALAPPDATA", directory)
	t.Cleanup(func() {
		for _, entry := range ideTestProcesses(t) {
			if strings.EqualFold(filepath.Base(syscall.UTF16ToString(entry.ExeFile[:])), "TodoX.exe") &&
				strings.EqualFold(todoXProcessPath(entry.ProcessID), binary) {
				process, err := os.FindProcess(int(entry.ProcessID))
				if err == nil {
					_ = process.Kill()
					_, _ = process.Wait()
				}
			}
		}
	})
	m := newEditorApp()
	m.dataDirectory = filepath.Join(directory, "editorx-data")
	t.Cleanup(m.localTodoWorkbench.close)
	s := openTestSession(t, m)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	activationName, _ := syscall.UTF16PtrFromString(todoXActivationEvent)
	openEvent := editorKernel.NewProc("OpenEventW")
	if running, _, _ := openEvent.Call(2, 0, uintptr(unsafe.Pointer(activationName))); running != 0 {
		syscall.CloseHandle(syscall.Handle(running))
		t.Skip("the default TodoX activation event is in use")
	}
	owned := func(titles ...string) (uintptr, uint32) {
		for _, title := range titles {
			name, _ := syscall.UTF16PtrFromString(title)
			var window uintptr
			for {
				window, _, _ = findWindowEx.Call(0, window, 0, uintptr(unsafe.Pointer(name)))
				if window == 0 {
					break
				}
				var pid uint32
				getWindowProcess.Call(window, uintptr(unsafe.Pointer(&pid)))
				if strings.EqualFold(todoXProcessPath(pid), binary) {
					return window, pid
				}
			}
		}
		return 0, 0
	}
	waitForWorkspace := func() (uintptr, uint32) {
		t.Helper()
		var window uintptr
		var pid uint32
		check(s.WaitFor(func(app.Snapshot) bool {
			window, pid = owned("TodoX 工作台", "TodoX 快捷面板")
			return window != 0
		}, 10*time.Second))
		return window, pid
	}
	if executable := findTodoXExecutable(context.Background(), binary, ""); executable != binary {
		t.Fatalf("configured TodoX executable not found: %q", executable)
	}
	check(launchTodoXExecutable(binary))
	window, process := waitForWorkspace()
	const wmClose = 0x10
	if posted, _, err := editorUser.NewProc("PostMessageW").Call(window, wmClose, 0, 0); posted == 0 {
		t.Fatal(err)
	}
	check(s.WaitFor(func(app.Snapshot) bool {
		_, pid := owned("TodoX 后台")
		return pid == process
	}, 8*time.Second))
	if event, _, _ := openEvent.Call(2, 0, uintptr(unsafe.Pointer(activationName))); event != 0 {
		defer syscall.CloseHandle(syscall.Handle(event))
		signaled, err := signalTodoXWorkbench(event, process)
		check(err)
		if !signaled {
			t.Fatal("did not signal the running TodoX")
		}
	} else if !activateLegacyTodoXTray(process) {
		t.Fatal("did not activate the legacy TodoX tray icon")
	}
	if _, restored := waitForWorkspace(); restored != process {
		t.Fatal("EditorX created a new instance instead of restoring the running TodoX")
	}
	m.todoXEnabled = true
	m.openTodoXPanel()
	check(s.WaitFor(func(app.Snapshot) bool {
		return m.localTodoWorkbench.current != nil
	}, 4*time.Second))
	m.todoPanel.detail = m.todoPanel.newTaskForm()
	m.todoPanel.detail.title.SetText("独立版运行期间的内置待办")
	m.todoXSaveTask(m.todoPanel, m.todoPanel.detail)
	check(s.WaitFor(func(app.Snapshot) bool {
		return len(m.localTodoWorkbench.current.tasks) == 1
	}, 4*time.Second))
	if _, running := owned("TodoX 工作台", "TodoX 快捷面板"); running != process {
		t.Fatal("standalone TodoX did not stay open while EditorX used its tasks")
	}
}

func TestTodoXSidebarDownloadDialog(t *testing.T) {
	stubTodoXDownload(t, http.StatusPartialContent)
	if path := os.Getenv("EDITORX_TEST_TODOX"); path != "" && !isTodoXExecutable(path) {
		t.Fatal("TodoX release executable was not recognized")
	}
	m := newEditorApp()
	m.dataDirectory = t.TempDir()
	s := openTestSession(t, m)
	m.openTodoX(filepath.Join(t.TempDir(), "TodoX.exe"))
	if err := s.WaitFor(func(app.Snapshot) bool { return m.todoX.open }, 3*time.Second); err != nil {
		t.Fatal(err)
	}
	if err := s.ClickLabel("button:下载"); err != nil {
		t.Fatal(err)
	}
	if err := s.ClickLabel("menuitem:GitHub 下载"); err != nil {
		t.Fatal(err)
	}
	if err := s.WaitFor(func(app.Snapshot) bool {
		_, opened := s.Driver().LastOpenedURL()
		return opened
	}, 3*time.Second); err != nil {
		t.Fatal(err)
	}
	if url, ok := s.Driver().LastOpenedURL(); !ok || url != todoxGitHubRelease {
		t.Fatalf("unexpected TodoX download address: %q", url)
	}
	if _, err := s.Locate("button:选择程序…"); err != nil {
		t.Fatal(err)
	}
}

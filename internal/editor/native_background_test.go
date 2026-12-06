//go:build windows

package editor

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"github.com/vivaui/viva/app"
	"golang.org/x/sys/windows"
)

func TestNativeEditorBackground(t *testing.T) {
	if os.Getenv("VIVA_NATIVE_SMOKE") != "1" {
		t.Skip("native background check is opt-in")
	}
	executable, err := filepath.Abs(os.Getenv("VIVA_EDITOR_TEST_EXE"))
	if err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(executable); err != nil || info.IsDir() {
		t.Fatal("set VIVA_EDITOR_TEST_EXE to a packaged EditorX.exe")
	}

	newLaunch := func(t *testing.T, directory string, paths ...string) *exec.Cmd {
		ctx, cancel := context.WithTimeout(context.Background(), 28*time.Second)
		t.Cleanup(cancel)
		command := exec.CommandContext(ctx, executable, paths...)
		command.Dir = filepath.Dir(directory)
		command.Env = append(os.Environ(), "VIVA_EDITOR_DATA_DIR="+directory, editorCommandRegistration+"=0")
		return command
	}
	class, _ := syscall.UTF16PtrFromString("VivaNativeWindow")
	windowForProcess := func(pid int, after uintptr, names ...string) uintptr {
		name := applicationName
		if len(names) > 0 {
			name = names[0]
		}
		title, _ := syscall.UTF16PtrFromString(name)
		for {
			window, _, _ := findWindowEx.Call(0, after, uintptr(unsafe.Pointer(class)), uintptr(unsafe.Pointer(title)))
			if window == 0 {
				return 0
			}
			var owner uint32
			getWindowProcess.Call(window, uintptr(unsafe.Pointer(&owner)))
			if owner == uint32(pid) {
				return window
			}
			after = window
		}
	}
	openWindow := func(t *testing.T, command *exec.Cmd, names ...string) (uintptr, <-chan error) {
		t.Helper()
		if err := command.Start(); err != nil {
			t.Fatal(err)
		}
		exited := make(chan error, 1)
		go func() { exited <- command.Wait(); close(exited) }()
		t.Cleanup(func() {
			select {
			case <-exited:
			default:
				command.Process.Kill()
				<-exited
			}
		})

		var window uintptr
		waitForNativeEditor(t, "main window appears", func() bool {
			window = windowForProcess(command.Process.Pid, 0, names...)
			return window != 0
		})
		return window, exited
	}

	post := editorUser.NewProc("PostMessageW")
	visible := editorUser.NewProc("IsWindowVisible")
	iconic := editorUser.NewProc("IsIconic")
	send := func(t *testing.T, window, message, param uintptr) {
		t.Helper()
		if result, _, err := post.Call(window, message, param, 0); result == 0 {
			t.Fatal(err)
		}
	}
	const closeMessage = 0x0010

	t.Run("caption and border follow the window's palette", func(t *testing.T) {
		if windows.RtlGetVersion().BuildNumber < 22000 {
			t.Skip("Windows 11 is required for native caption colors")
		}
		for _, appearance := range []struct{ name, tone, style, palette string }{
			{"default dark", themeDark, "", ""},
			{"default light", themeLight, "", ""},
			{"midnight dark", themeDark, flushWorkbench, "midnight-blue"},
			{"midnight light", themeLight, flushWorkbench, "midnight-blue"},
		} {
			t.Run(appearance.name, func(t *testing.T) {
				directory := filepath.Join(t.TempDir(), "data")
				preferences := defaultApplicationPreferences()
				preferences.ShowTrayIcon = false
				preferences.Theme = appearance.tone
				preferences.WorkbenchStyle, preferences.WorkbenchPalette = appearance.style, appearance.palette
				if err := preferences.save(directory); err != nil {
					t.Fatal(err)
				}
				window, _ := openWindow(t, newLaunch(t, directory))
				defer send(t, window, closeMessage, 0)
				card := styledWorkbenchTheme(appearance.style, appearance.palette, "", appearance.tone == themeLight).Card
				bytes := func(value float32) uint32 { return uint32(value*255 + .5) }
				want := bytes(card.Red) | bytes(card.Green)<<8 | bytes(card.Blue)<<16
				var actual uint32
				waitForNativeEditor(t, "caption and border use the selected palette", func() bool {
					actual = sampleNativeCaption(window)
					return actual == want
				})
				t.Logf("caption color %#06x", actual)
			})
		}
	})

	t.Run("hide and activate the same window", func(t *testing.T) {
		root := t.TempDir()
		directory := filepath.Join(root, "data")
		if err := os.Mkdir(directory, 0700); err != nil {
			t.Fatal(err)
		}
		preferences := applicationPreferences{ShowTrayIcon: false, ExitOnClose: false}
		if err := preferences.save(directory); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(root, "唤起测试.json")
		if err := os.WriteFile(path, []byte(`{"activated":true}`), 0600); err != nil {
			t.Fatal(err)
		}

		window, exited := openWindow(t, newLaunch(t, directory))
		waitForNativeEditor(t, "window initially visible", func() bool {
			value, _, _ := visible.Call(window)
			return value != 0
		})
		send(t, window, closeMessage, 0)
		waitForNativeEditor(t, "close hides the window", func() bool {
			value, _, _ := visible.Call(window)
			return value == 0
		})
		select {
		case <-exited:
			t.Fatal("close terminated the background editor")
		default:
		}

		if err := newLaunch(t, directory).Run(); err != nil {
			t.Fatalf("second launch: %v", err)
		}
		waitForNativeEditor(t, "same window restored without a tray icon", func() bool {
			value, _, _ := visible.Call(window)
			return value != 0
		})

		const systemCommand = 0x0112
		const minimize = 0xf020
		send(t, window, systemCommand, minimize)
		waitForNativeEditor(t, "window minimized", func() bool {
			value, _, _ := iconic.Call(window)
			return value != 0
		})
		if err := newLaunch(t, directory, filepath.Base(path)).Run(); err != nil {
			t.Fatalf("launch with a relative path: %v", err)
		}
		waitForNativeEditor(t, "same window restored after minimize", func() bool {
			minimized, _, _ := iconic.Call(window)
			shown, _, _ := visible.Call(window)
			return minimized == 0 && shown != 0
		})
		waitForNativeEditor(t, "relative Unicode path opened in the original process", func() bool {
			raw, err := os.ReadFile(filepath.Join(directory, "session.json"))
			if err != nil {
				return false
			}
			var saved savedSession
			if json.Unmarshal(raw, &saved) != nil || len(saved.Windows) != 1 {
				return false
			}
			tabs := saved.Windows[0].Tabs
			return len(tabs) == 1 && tabs[0].Path == path
		})
	})

	t.Run("legacy backup windows merge before the native window opens", func(t *testing.T) {
		directory := filepath.Join(t.TempDir(), "data")
		if err := os.MkdirAll(directory, 0700); err != nil {
			t.Fatal(err)
		}
		preferences := applicationPreferences{ExitOnClose: true, SkipExitSaveConfirmation: true}
		if err := preferences.save(directory); err != nil {
			t.Fatal(err)
		}
		state := savedSession{Version: editorSessionVersion, Windows: []windowSession{
			{Tabs: []tabSession{{Name: "原窗口.txt", Source: paneSession{Content: "current window draft"}}}},
			{Tabs: []tabSession{{Name: "旧备份.txt", Source: paneSession{Content: "old imported draft"}}}},
		}}
		raw, err := json.Marshal(state)
		if err != nil {
			t.Fatal(err)
		}
		sessionPath := filepath.Join(directory, "session.json")
		if err := os.WriteFile(sessionPath, raw, 0600); err != nil {
			t.Fatal(err)
		}
		for i := 0; i < 2; i++ {
			command := newLaunch(t, directory)
			window, exited := openWindow(t, command)
			if err := newLaunch(t, directory).Run(); err != nil {
				t.Fatal(err)
			}
			if windowForProcess(command.Process.Pid, window) != 0 {
				t.Fatal("a backup opened a second native window")
			}
			send(t, window, closeMessage, 0)
			select {
			case err := <-exited:
				if err != nil {
					t.Fatal(err)
				}
			case <-time.After(8 * time.Second):
				t.Fatal("closing the merged window did not exit")
			}
			raw, err := os.ReadFile(sessionPath)
			if err != nil {
				t.Fatal(err)
			}
			reopened, err := decodeEditorSession(raw)
			if err != nil || len(reopened.Windows) != 1 || len(reopened.Windows[0].Tabs) != 2 ||
				reopened.Windows[0].Tabs[1].Source.Content != "old imported draft" {
				t.Fatalf("closing the window lost part of the migrated session: %v", err)
			}
		}
	})

	t.Run("closing a dirty last window waits for a save decision", func(t *testing.T) {
		root := t.TempDir()
		directory := filepath.Join(root, "data")
		paths := []string{filepath.Join(root, "退出保存1.txt"), filepath.Join(root, "退出保存2.txt")}
		preferences := applicationPreferences{ExitOnClose: true, DisableAutoUpdate: true}
		if err := preferences.save(directory); err != nil {
			t.Fatal(err)
		}
		store, err := openSessionStore(directory)
		if err != nil {
			t.Fatal(err)
		}
		editor := newEditorApp()
		store.attach(editor)
		for _, path := range paths {
			if err := os.WriteFile(path, []byte("原文件"), 0600); err != nil {
				t.Fatal(err)
			}
			editor.load(path)
			editor.active.source.replace("确认退出后保存")
		}
		if err := store.save(); err != nil {
			t.Fatal(err)
		}

		window, exited := openWindow(t, newLaunch(t, directory))
		send(t, window, closeMessage, 0)
		select {
		case err := <-exited:
			t.Fatalf("close exited without a save decision: %v", err)
		case <-time.After(250 * time.Millisecond):
		}
		for _, path := range paths {
			data, err := os.ReadFile(path)
			if err != nil || string(data) != "原文件" {
				t.Fatalf("%s changed before the user confirmed: %v", path, err)
			}
		}
		const keyDown, returnKey = 0x0100, 0x0d
		if ok, _, err := post.Call(window, keyDown, returnKey, 0x001c0001); ok == 0 {
			t.Fatal(err)
		}
		select {
		case err := <-exited:
			if err != nil {
				t.Fatal(err)
			}
		case <-time.After(8 * time.Second):
			t.Fatal("confirming the save did not terminate the editor")
		}
		for _, path := range paths {
			data, err := os.ReadFile(path)
			if err != nil || string(data) != "确认退出后保存" {
				t.Fatalf("quit did not save %s: %v", path, err)
			}
		}
	})

	t.Run("portable executable migrates sibling data", func(t *testing.T) {
		root := t.TempDir()
		old := filepath.Join(root, "data")
		target := filepath.Join(root, applicationName, "data")
		putDataLocationFixture(t, old, translationLibraryFile, "old translation library")
		prefs := applicationPreferences{ExitOnClose: true, DisableAutoUpdate: true}
		if err := prefs.save(old); err != nil {
			t.Fatal(err)
		}
		binary, err := os.ReadFile(executable)
		if err != nil {
			t.Fatal(err)
		}
		portable := filepath.Join(root, updateExecutable)
		if err := os.WriteFile(portable, binary, 0700); err != nil {
			t.Fatal(err)
		}
		command := newLaunch(t, "")
		command.Path, command.Args[0], command.Dir = portable, portable, root
		window, exited := openWindow(t, command)
		for _, directory := range []string{old, target} {
			if got, err := os.ReadFile(filepath.Join(directory, translationLibraryFile)); err != nil || string(got) != "old translation library" {
				t.Fatalf("data not found at %s: %q, %v", directory, got, err)
			}
		}
		send(t, window, closeMessage, 0)
		select {
		case err := <-exited:
			if err != nil {
				t.Fatal(err)
			}
		case <-time.After(8 * time.Second):
			t.Fatal("close did not terminate the migrated editor")
		}
	})

	for _, warm := range []bool{false, true} {
		name := "direct IDE file launch leaves text session untouched"
		if warm {
			name = "direct IDE startup routes the next file to the same window"
		}
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			directory := filepath.Join(root, "data")
			prefs := defaultApplicationPreferences()
			prefs.OpenMode, prefs.ShowTrayIcon, prefs.DisableAutoUpdate = ideOpenMode, false, true
			if err := prefs.save(directory); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(root, "入口文件.py")
			if err := os.WriteFile(path, []byte("print(42)\n"), 0600); err != nil {
				t.Fatal(err)
			}
			textPath := filepath.Join(directory, "session.json")
			textSession := []byte(`{"version":` + strconv.Itoa(editorSessionVersion) + `,"windows":[]}`)
			if err := os.WriteFile(textPath, textSession, 0600); err != nil {
				t.Fatal(err)
			}

			const ideTitle = applicationName + " IDE"
			var command *exec.Cmd
			var ideWindow uintptr
			var exited <-chan error
			if warm {
				command = newLaunch(t, directory)
				ideWindow, exited = openWindow(t, command, ideTitle)
				if err := newLaunch(t, directory, filepath.Base(path)).Run(); err != nil {
					t.Fatal(err)
				}
			} else {
				command = newLaunch(t, directory, path)
				ideWindow, exited = openWindow(t, command, ideTitle)
			}
			waitForNativeEditor(t, "IDE session contains the launched file", func() bool {
				raw, err := os.ReadFile(filepath.Join(directory, ideSessionFile))
				saved, decodeErr := decodeEditorSession(raw)
				return err == nil && decodeErr == nil && len(saved.Windows) == 1 &&
					len(saved.Windows[0].Tabs) == 1 && saved.Windows[0].Tabs[0].Path == path
			})
			if windowForProcess(command.Process.Pid, 0) != 0 || windowForProcess(command.Process.Pid, ideWindow, ideTitle) != 0 {
				t.Fatal("activating the IDE opened an extra window")
			}
			send(t, ideWindow, closeMessage, 0)
			select {
			case err := <-exited:
				if err != nil {
					t.Fatal(err)
				}
			case <-time.After(8 * time.Second):
				t.Fatal("closing the last window did not exit")
			}
			got, err := os.ReadFile(textPath)
			if err != nil || string(got) != string(textSession) {
				t.Fatalf("IDE-only use changed the text session: %s, %v", got, err)
			}
		})
	}

	t.Run("restores independent IDE project windows", func(t *testing.T) {
		root := t.TempDir()
		directory := filepath.Join(root, "data")
		prefs := defaultApplicationPreferences()
		prefs.OpenMode, prefs.ShowTrayIcon, prefs.DisableAutoUpdate = ideOpenMode, false, true
		if err := prefs.save(directory); err != nil {
			t.Fatal(err)
		}
		paths := []string{filepath.Join(root, "project A"), filepath.Join(root, "project B")}
		for _, path := range paths {
			if err := os.Mkdir(path, 0700); err != nil {
				t.Fatal(err)
			}
		}
		state := savedSession{Version: editorSessionVersion, SeparateWindows: true, Windows: []windowSession{
			{Projects: []projectSession{{Path: paths[0]}}},
			{Projects: []projectSession{{Path: paths[1]}}},
		}}
		raw, err := json.Marshal(state)
		if err != nil {
			t.Fatal(err)
		}
		sessionPath := filepath.Join(directory, ideSessionFile)
		if err := os.WriteFile(sessionPath, raw, 0600); err != nil {
			t.Fatal(err)
		}
		const title = applicationName + " IDE"
		command := newLaunch(t, directory)
		_, exited := openWindow(t, command, title)
		var windows [2]uintptr
		waitForNativeEditor(t, "two independent IDE windows restore", func() bool {
			windows[0] = windowForProcess(command.Process.Pid, 0, title)
			windows[1] = windowForProcess(command.Process.Pid, windows[0], title)
			return windows[0] != 0 && windows[1] != 0
		})
		send(t, windows[0], closeMessage, 0)
		waitForNativeEditor(t, "only the selected IDE window closes", func() bool {
			return windowForProcess(command.Process.Pid, 0, title) == windows[1]
		})
		send(t, windows[1], closeMessage, 0)
		select {
		case err := <-exited:
			if err != nil {
				t.Fatal(err)
			}
		case <-time.After(8 * time.Second):
			t.Fatal("closing restored IDE windows did not exit")
		}
		raw, err = os.ReadFile(sessionPath)
		saved, decodeErr := decodeEditorSession(raw)
		if err != nil || decodeErr != nil || len(saved.Windows) != 1 || len(saved.Windows[0].Projects) != 1 {
			t.Fatalf("closing an IDE window changed the remaining project session: %s, %v, %v", raw, err, decodeErr)
		}
	})

	t.Run("default startup follows system and close saves session", func(t *testing.T) {
		directory := filepath.Join(t.TempDir(), "data")
		window, exited := openWindow(t, newLaunch(t, directory))
		send(t, window, closeMessage, 0)
		select {
		case err := <-exited:
			if err != nil {
				t.Fatal(err)
			}
		case <-time.After(8 * time.Second):
			t.Fatal("close did not terminate the editor")
		}
		data, err := os.ReadFile(filepath.Join(directory, "session.json"))
		if err != nil {
			t.Fatalf("session was not saved before exit: %v", err)
		}
		saved, err := decodeEditorSession(data)
		wantLight := app.SystemAppearance() == app.AppearanceLight
		if err != nil || len(saved.Windows) != 1 || saved.Windows[0].Light != wantLight {
			t.Fatalf("a fresh EXE did not follow the Windows app theme: want light=%v, %v", wantLight, err)
		}
	})
}

func sampleNativeCaption(window uintptr) uint32 {
	dpi, _, _ := editorUser.NewProc("GetDpiForWindow").Call(window)
	return sampleNativeWindowPixelAt(window, -1, int32(16*max(dpi, 96)/96))
}

func sampleNativeWindowPixelAt(window uintptr, x, y int32) uint32 {
	const invalidPixel = 0xFFFFFFFF
	dc, _, _ := editorUser.NewProc("GetWindowDC").Call(window)
	if dc == 0 {
		return invalidPixel
	}
	defer editorUser.NewProc("ReleaseDC").Call(window, dc)
	var bounds struct{ Left, Top, Right, Bottom int32 }
	if ok, _, _ := editorUser.NewProc("GetWindowRect").Call(window, uintptr(unsafe.Pointer(&bounds))); ok == 0 {
		return invalidPixel
	}
	width, height := uintptr(bounds.Right-bounds.Left), uintptr(bounds.Bottom-bounds.Top)
	if width == 0 || height == 0 {
		return invalidPixel
	}
	gdi := syscall.NewLazyDLL("gdi32.dll")
	copyDC, _, _ := gdi.NewProc("CreateCompatibleDC").Call(dc)
	if copyDC == 0 {
		return invalidPixel
	}
	defer gdi.NewProc("DeleteDC").Call(copyDC)
	bitmap, _, _ := gdi.NewProc("CreateCompatibleBitmap").Call(dc, width, height)
	if bitmap == 0 {
		return invalidPixel
	}
	defer gdi.NewProc("DeleteObject").Call(bitmap)
	selectObject := gdi.NewProc("SelectObject")
	old, _, _ := selectObject.Call(copyDC, bitmap)
	defer selectObject.Call(copyDC, old)
	if ok, _, _ := editorUser.NewProc("PrintWindow").Call(window, copyDC, 2); ok == 0 {
		return invalidPixel
	}
	if x < 0 {
		x = int32(width / 2)
	}
	color, _, _ := gdi.NewProc("GetPixel").Call(copyDC, uintptr(x), uintptr(y))
	return uint32(color)
}

func waitForNativeEditor(t *testing.T, description string, condition func() bool) {
	t.Helper()
	deadline := time.Now().Add(8 * time.Second)
	for !condition() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out while waiting for %s", description)
		}
		time.Sleep(30 * time.Millisecond)
	}
}

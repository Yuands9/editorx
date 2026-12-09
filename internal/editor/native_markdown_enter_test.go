//go:build windows

package editor

import (
	"fmt"
	"os"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"github.com/vivaui/viva/app"
)

func TestNativeMarkdownPreviewEnter(t *testing.T) {
	if os.Getenv("VIVA_NATIVE_SMOKE") != "1" {
		t.Skip("native Markdown editing check is opt-in")
	}
	m := newEditorApp()
	m.dataDirectory = t.TempDir()
	tab := m.addTab(document{saved: "正文", eol: "LF"}, "回车.md")
	editor := tab.source.text
	editor.MoveTo(editor.RuneCount(), false)
	var failure error
	done := make(chan struct{})
	defer close(done)
	err := app.RunApplication(func(application *app.Application) error {
		if err := openEditorWindow(application, m); err != nil {
			return err
		}
		title, _ := syscall.UTF16PtrFromString(applicationName)
		hwnd, _, _ := editorUser.NewProc("FindWindowW").Call(0, uintptr(unsafe.Pointer(title)))
		var pid uint32
		editorUser.NewProc("GetWindowThreadProcessId").Call(hwnd, uintptr(unsafe.Pointer(&pid)))
		if hwnd == 0 || pid != uint32(os.Getpid()) {
			return fmt.Errorf("native Markdown window not found")
		}
		editorUser.NewProc("SetActiveWindow").Call(hwnd)
		editorUser.NewProc("SetFocus").Call(hwnd)
		dpi, _, _ := editorUser.NewProc("GetDpiForWindow").Call(hwnd)
		scale := float32(dpi) / 96
		post := editorUser.NewProc("PostMessageW")
		getKeys := editorUser.NewProc("GetKeyboardState")
		setKeys := editorUser.NewProc("SetKeyboardState")
		var originalKeys [256]byte
		shiftHeld := false
		step := 0
		clicked := false
		firstBlankY := float32(0)
		expected := []string{"正文", "正文\n\n", "正文\n\n\n", "正文\n\n\n\n"}
		deadline := time.Now().Add(8 * time.Second)
		go func() {
			ticker := time.NewTicker(100 * time.Millisecond)
			defer ticker.Stop()
			for {
				select {
				case <-done:
					return
				case <-ticker.C:
					application.Post(func() {
						if shiftHeld {
							setKeys.Call(uintptr(unsafe.Pointer(&originalKeys[0])))
							shiftHeld = false
						}
						live := &tab.markdownInput.live
						got := editor.CommittedString()
						if time.Now().After(deadline) {
							failure = fmt.Errorf("native Return step %d: got %q, want %q, enabled %t, preview bounds %v, caret visible %t", step, got, expected[step], live.enabled, tab.markdownInput.bounds, live.caretVisible)
							application.Quit()
							return
						}
						if step == 0 && !live.caretVisible && !clicked {
							if caret, ok := tab.markdown.View.CaretAtSource(len(got)); ok {
								x, y := uintptr((caret.X+1)*scale), uintptr((caret.Y+caret.Height/2)*scale)
								point := x | y<<16
								post.Call(hwnd, 0x0201, 1, point) // WM_LBUTTONDOWN
								post.Call(hwnd, 0x0202, 0, point) // WM_LBUTTONUP
								clicked = true
							}
						}
						if !live.caretVisible || got != expected[step] {
							return
						}
						switch step {
						case 1:
							firstBlankY = live.caret.Y
						case 2:
							if live.caret.Y <= firstBlankY {
								failure = fmt.Errorf("native Return did not move the caret to the next blank line")
								application.Quit()
								return
							}
							getKeys.Call(uintptr(unsafe.Pointer(&originalKeys[0])))
							keys := originalKeys
							keys[0x10] = 0x80 // VK_SHIFT
							setKeys.Call(uintptr(unsafe.Pointer(&keys[0])))
							shiftHeld = true
						case 3:
							application.Quit()
							return
						}
						step++
						post.Call(hwnd, 0x0100, 0x0d, 0x001c0001) // WM_KEYDOWN, VK_RETURN
					})
				}
			}
		}()
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if failure != nil {
		t.Fatal(failure)
	}
}

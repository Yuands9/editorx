package editor

import (
	"fmt"
	"os"
	"syscall"
	"testing"
	"unsafe"

	"github.com/vivaui/viva/app"
)

func TestNativeMouseSideButtonsNavigate(t *testing.T) {
	if os.Getenv("VIVA_NATIVE_SMOKE") != "1" {
		t.Skip("native mouse side button check is opt-in")
	}
	cases := []struct {
		editor *editorApp
		title  string
	}{
		{newEditorApp(), fmt.Sprintf("EditorX mouse navigation test %d", os.Getpid())},
		{newIDEEditorApp(), fmt.Sprintf("EditorX IDE mouse navigation test %d", os.Getpid())},
	}
	directory := t.TempDir()
	var failure error
	completed := false
	err := app.RunApplication(func(application *app.Application) error {
		for _, entry := range cases {
			entry.editor.dataDirectory = directory
			if err := openEditorWindow(application, entry.editor); err != nil {
				return err
			}
			if err := entry.editor.nativeWindow.SetTitle(entry.title); err != nil {
				return err
			}
		}
		application.Post(func() {
			defer application.Quit()
			find := editorUser.NewProc("FindWindowW")
			send := editorUser.NewProc("SendMessageW")
			const (
				xButtonDown = 0x020B
				xButtonUp   = 0x020C
				appCommand  = 0x0319
				mouseDevice = 0x8000
				keyDown     = 0x0100
				keyUp       = 0x0101
			)
			for _, entry := range cases {
				m := entry.editor
				title, _ := syscall.UTF16PtrFromString(entry.title)
				handle, _, _ := find.Call(0, uintptr(unsafe.Pointer(title)))
				if handle == 0 {
					failure = fmt.Errorf("%s window not found", entry.title)
					return
				}
				first := m.addTab(document{saved: "first file"}, "first.txt")
				first.source.text.MoveTo(4, false)
				m.observeNavigation()
				second := m.addTab(document{saved: "second file"}, "second.txt")
				second.source.text.MoveTo(6, false)
				m.observeNavigation()
				pressSideButton := func(button, flags uintptr) {
					const at = 480 | 240<<16
					send.Call(handle, xButtonDown, button<<16|flags, at)
					send.Call(handle, xButtonUp, button<<16, at)
				}
				pressCommand := func(command uintptr) {
					send.Call(handle, appCommand, handle, (command|mouseDevice)<<16)
				}
				pressBrowserKey := func(key uintptr) {
					send.Call(handle, keyDown, key, 1)
					send.Call(handle, keyUp, key, 1|3<<30)
				}
				for _, step := range []struct {
					name  string
					press func()
					tab   *editorTab
					caret int
				}{
					{"side button back", func() { pressSideButton(1, 0x20) }, first, 4},
					{"application command forward", func() { pressCommand(2) }, second, 6},
					{"application command back", func() { pressCommand(1) }, first, 4},
					{"side button forward", func() { pressSideButton(2, 0x40) }, second, 6},
					{"browser key back", func() { pressBrowserKey(0xA6) }, first, 4},
					{"browser key forward", func() { pressBrowserKey(0xA7) }, second, 6},
				} {
					step.press()
					if m.active != step.tab || m.active.source.text.Caret() != step.caret {
						failure = fmt.Errorf("%s %s selected %s at %d (history index %d of %d)", entry.title, step.name, m.active.name, m.active.source.text.Caret(), m.navigation.index, len(m.navigation.points))
						return
					}
				}
			}
			completed = true
		})
		return nil
	})
	if err != nil || failure != nil || !completed {
		t.Fatalf("native side buttons: application=%v, navigation=%v, completed=%t", err, failure, completed)
	}
}

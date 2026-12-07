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
	}{{newEditorApp(), applicationName}, {newIDEEditorApp(), applicationIDEName}}
	directory := t.TempDir()
	var failure error
	completed := false
	err := app.RunApplication(func(application *app.Application) error {
		for _, entry := range cases {
			entry.editor.dataDirectory = directory
			if err := openEditorWindow(application, entry.editor); err != nil {
				return err
			}
		}
		application.Post(func() {
			defer application.Quit()
			find := editorUser.NewProc("FindWindowW")
			send := editorUser.NewProc("SendMessageW")
			const xButtonDown, xButtonUp = 0x020B, 0x020C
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
				for _, step := range []struct {
					button, flags uintptr
					tab           *editorTab
					caret         int
				}{{1, 0x20, first, 4}, {2, 0x40, second, 6}} {
					const at = 480 | 240<<16
					send.Call(handle, xButtonDown, step.button<<16|step.flags, at)
					send.Call(handle, xButtonUp, step.button<<16, at)
					if m.active != step.tab || m.active.source.text.Caret() != step.caret {
						failure = fmt.Errorf("%s button %d selected %s at %d", entry.title, step.button, m.active.name, m.active.source.text.Caret())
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

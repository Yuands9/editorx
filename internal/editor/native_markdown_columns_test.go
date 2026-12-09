//go:build windows

package editor

import (
	"fmt"
	"os"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
)

func TestNativeMarkdownColumnsDrag(t *testing.T) {
	if os.Getenv("VIVA_NATIVE_SMOKE") != "1" {
		t.Skip("native Markdown column check is opt-in")
	}
	m := newEditorApp()
	m.dataDirectory = t.TempDir()
	source := "待移动段落\n\n" + strings.Replace(markdownColumnsPrefix+"左栏"+markdownColumnsSuffix, "\n\n\n\n"+markdown.ColumnsClose,
		"\n\n右栏\n\n"+markdown.ColumnsClose, 1)
	tab := m.addTab(document{saved: source, eol: "LF"}, "分栏拖动.md")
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
		point := func(x, y float32) uintptr {
			return uintptr(uint16(x*scale)) | uintptr(uint16(y*scale))<<16
		}
		step := 0
		var end, drop uintptr
		deadline := time.Now().Add(8 * time.Second)
		go func() {
			ticker := time.NewTicker(70 * time.Millisecond)
			defer ticker.Stop()
			for {
				select {
				case <-done:
					return
				case <-ticker.C:
					application.Post(func() {
						input := &tab.markdownInput
						groups := tab.markdown.View.ColumnGroups()
						if time.Now().After(deadline) {
							failure = fmt.Errorf("native column drag timed out at step %d, pointer %+v, preview %+v, handle %+v, enabled %t, source %q", step, input.blockControls.point, input.bounds, input.blockControls.handle, input.live.enabled, tab.source.text.CommittedString())
							application.Quit()
							return
						}
						if len(groups) != 1 || input.bounds.Width == 0 {
							return
						}
						group := groups[0]
						switch step {
						case 0:
							x := input.bounds.X + group.Divider.X + group.Divider.Width/2
							y := input.bounds.Y + group.Divider.Y + min(group.Divider.Height/2, 30)
							end = point(x+(group.Bounds.Width-group.Divider.Width)*.14, y)
							post.Call(hwnd, 0x0201, 1, point(x, y)) // WM_LBUTTONDOWN
							step++
						case 1:
							if !input.columnDrag.id.IsZero() {
								post.Call(hwnd, 0x0200, 1, end) // WM_MOUSEMOVE, MK_LBUTTON
								step++
							}
						case 2:
							if group.Percent > 60 && tab.source.text.CommittedString() == source {
								post.Call(hwnd, 0x0202, 0, end) // WM_LBUTTONUP
								step++
							}
						case 3:
							if strings.Contains(tab.source.text.CommittedString(), markdown.ColumnsOpen+"064") && input.columnDrag.id.IsZero() {
								if caret, ok := tab.markdown.View.CaretAtSource(0); ok {
									// Posted hover messages cannot move the physical pointer
									// onto this isolated desktop. Seed the visible handle,
									// then use Win32 presses and moves for the block drag.
									input.blockControls.point = gfx.Point{X: caret.X + 6, Y: caret.Y + caret.Height/2}
									input.blockControls.hovering = true
									m.invalidator.Invalidate()
									step++
								}
							}
						case 4:
							controls := input.blockControls
							if !controls.handleID.IsZero() && controls.start == 0 {
								right := group.Contents[1].Bounds.Offset(input.bounds.X, input.bounds.Y-tab.markdown.Offset)
								drop = point(right.X+right.Width/2, right.Bottom()-4)
								handle := controls.handle
								post.Call(hwnd, 0x0201, 1, point(handle.X+handle.Width/2, handle.Y+handle.Height/2))
								step++
							}
						case 5:
							if input.blockControls.drag.armed {
								post.Call(hwnd, 0x0200, 1, drop)
								step++
							}
						case 6:
							if input.blockControls.drag.started {
								post.Call(hwnd, 0x0202, 0, drop)
								step++
							}
						case 7:
							right := group.Contents[1]
							got := tab.source.text.CommittedString()
							if right.End <= len(got) && got[right.Start:right.End] == "右栏\n\n待移动段落" && group.Start == 0 {
								application.Quit()
							}
						}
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

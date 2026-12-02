package desktop

import (
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	newBallMenu        = user32.NewProc("CreatePopupMenu")
	appendBallMenu     = user32.NewProc("AppendMenuW")
	trackBallMenu      = user32.NewProc("TrackPopupMenuEx")
	destroyBallMenu    = user32.NewProc("DestroyMenu")
	foregroundBallMenu = user32.NewProc("SetForegroundWindow")
)

// Use a window owned by the calling UI thread so keyboard navigation, Escape
// and clicks outside the menu are handled by the system menu tracking loop.
func PopupBallMenu(items []BallMenuItem) Action {
	class, _ := windows.UTF16PtrFromString("STATIC")
	owner, _, _ := createWindow.Call(wsExToolWindow, uintptr(unsafe.Pointer(class)), 0, wsPopup, 0, 0, 0, 0, 0, 0, 0, 0)
	runtime.KeepAlive(class)
	if owner == 0 {
		return 0
	}
	defer destroyWindow.Call(owner)
	menu, _, _ := newBallMenu.Call()
	if menu == 0 {
		return 0
	}
	defer destroyBallMenu.Call(menu)
	for _, item := range items {
		if item.Action == HideBall {
			appendBallMenu.Call(menu, 0x800, 0, 0) // MF_SEPARATOR
		}
		var flags uintptr
		if item.Disabled {
			flags = 1 // MF_GRAYED
		}
		title, err := windows.UTF16PtrFromString(item.Title)
		if err != nil {
			continue
		}
		appendBallMenu.Call(menu, flags, uintptr(item.Action), uintptr(unsafe.Pointer(title)))
		runtime.KeepAlive(title)
	}
	position := cursorPosition()
	foregroundBallMenu.Call(owner)
	const rightButtonNoNotifyReturnCmd = 0x0002 | 0x0080 | 0x0100
	chosen, _, _ := trackBallMenu.Call(menu, rightButtonNoNotifyReturnCmd, uintptr(position.X), uintptr(position.Y), owner, 0)
	postMessage.Call(owner, 0, 0, 0)
	return Action(chosen)
}

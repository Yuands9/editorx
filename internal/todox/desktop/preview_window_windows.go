package desktop

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	enumThreadWindows = user32.NewProc("EnumThreadWindows")
	getWindowTitle    = user32.NewProc("GetWindowTextW")
	isWindowVisible   = user32.NewProc("IsWindowVisible")
	getWindowBounds   = user32.NewProc("GetWindowRect")
	setWindowRegion   = user32.NewProc("SetWindowRgn")
	createRoundRegion = gdi32.NewProc("CreateRoundRectRgn")
)

type threadWindowLookup struct {
	title  string
	window uintptr
}

var matchThreadWindow = windows.NewCallback(func(window uintptr, lookup *threadWindowLookup) uintptr {
	if visible, _, _ := isWindowVisible.Call(window); visible == 0 {
		return 1
	}
	var title [128]uint16
	getWindowTitle.Call(window, uintptr(unsafe.Pointer(&title[0])), uintptr(len(title)))
	if windows.UTF16ToString(title[:]) == lookup.title {
		lookup.window = window
		return 0
	}
	return 1
})

func currentThreadWindow(title string) uintptr {
	lookup := threadWindowLookup{title: title}
	enumThreadWindows.Call(uintptr(windows.GetCurrentThreadId()), matchThreadWindow, uintptr(unsafe.Pointer(&lookup)))
	return lookup.window
}

func CursorInCurrentThreadWindow(title string) bool {
	bounds, found := CurrentThreadWindowBounds(title)
	if !found {
		return false
	}
	point := cursorPosition()
	return point.X >= bounds.Left && point.X < bounds.Right && point.Y >= bounds.Top && point.Y < bounds.Bottom
}

func CurrentThreadWindowBounds(title string) (Rect, bool) {
	return windowBounds(currentThreadWindow(title))
}

func windowBounds(window uintptr) (Rect, bool) {
	var bounds Rect
	if window == 0 {
		return bounds, false
	}
	ok, _, _ := getWindowBounds.Call(window, uintptr(unsafe.Pointer(&bounds)))
	return bounds, ok != 0
}

// ResizeCurrentThreadPreview applies a physical rectangle after the task list changes.
func ResizeCurrentThreadPreview(title string, bounds Rect) {
	if window := currentThreadWindow(title); window != 0 {
		setWindowPos.Call(window, 0, uintptr(bounds.Left), uintptr(bounds.Top),
			uintptr(bounds.Right-bounds.Left), uintptr(bounds.Bottom-bounds.Top), swpNoZOrder|swpNoActivate)
	}
}

// RoundCurrentThreadPreview clips to the window's actual pixels after DPI changes.
func RoundCurrentThreadPreview(title string, radius int) {
	window := currentThreadWindow(title)
	bounds, found := windowBounds(window)
	if !found {
		return
	}
	dpi := uintptr(96)
	if getDPI.Find() == nil {
		if actual, _, _ := getDPI.Call(window); actual != 0 {
			dpi = actual
		}
	}
	diameter := (uintptr(2*radius)*dpi + 48) / 96
	region, _, _ := createRoundRegion.Call(0, 0, uintptr(bounds.Right-bounds.Left), uintptr(bounds.Bottom-bounds.Top), diameter, diameter)
	if region != 0 {
		if applied, _, _ := setWindowRegion.Call(window, region, 1); applied == 0 {
			deleteObject.Call(region)
		}
	}
}

func PreviewCoordinateScale(pixelScale float32) float32 { return pixelScale }

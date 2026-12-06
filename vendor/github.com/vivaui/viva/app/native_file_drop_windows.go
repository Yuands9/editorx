package app

import "github.com/vivaui/viva/internal/platform/windows"

// BindNativeFileDrop serves a custom Win32 window on its owning message thread.
// Forward WM_DROPFILES to legacyDrop and call stop before destroying the HWND.
func BindNativeFileDrop(window uintptr, over func(bool) bool, dropped func([]string) bool) (stop func(), legacyDrop func(uintptr)) {
	return windows.BindNativeFileDrop(window, over, dropped)
}

package editor

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"unsafe"
)

func TestNativePasswordVaultSessionLock(t *testing.T) {
	if os.Getenv("VIVA_NATIVE_SMOKE") != "1" {
		t.Skip("native session notification test is opt-in")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	directory := filepath.Join(t.TempDir(), "vault-lock")
	var locked bool
	stop, watch, err := listenForEditorActivation(directory, func([]string) bool { return false }, func() { locked = true })
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	if !watch() {
		t.Fatal("Windows session notification registration failed")
	}
	title := activationWindowTitle(directory)
	handle, _, _ := findWindowEx.Call(messageOnlyWindow, 0, uintptr(unsafe.Pointer(activationClassName)), uintptr(unsafe.Pointer(title)))
	if handle == 0 {
		t.Fatal("activation window was not created")
	}
	editorUser.NewProc("SendMessageW").Call(handle, 0x02B1, 7, 0)
	if !locked {
		t.Fatal("Windows lock notification did not reach the registered handler")
	}
}

package editor

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"unsafe"
)

func TestProtectedFileWindowsSessionLock(t *testing.T) {
	if os.Getenv("VIVA_NATIVE_SMOKE") != "1" {
		t.Skip("native session notification test is opt-in")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	m := newEditorApp()
	tab := m.addTab(document{}, "notes.txt")
	key := &protectedKey{key: [32]byte{1, 2, 3}}
	pane := newEditorPane("protected", false)
	tab.protection = &protectedFileState{key: key, pane: pane, saved: pane.text.TrackEdits()}
	desktop := &editorDesktop{store: &sessionStore{windows: []*editorApp{m}}}
	directory := filepath.Join(t.TempDir(), "file-protection")
	stop, watch, err := listenForEditorActivation(directory, func([]string) bool { return false }, desktop.lockPasswordVaults)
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
	if tab.protection.pane != nil || key.key != [32]byte{} {
		t.Fatal("Windows session lock retained decrypted text or its key")
	}
}

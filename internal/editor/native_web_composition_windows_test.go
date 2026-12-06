package editor

import (
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"github.com/vivaui/viva/app"
	"golang.org/x/sys/windows"
)

// The marker covers only the test document. Sampling the parent HWND catches a
// canvas covering a healthy WebView2, which DOM and child-window checks miss.
const webPixelMarker = `const mark = document.createElement('div');
	mark.id = 'editorx-pixel-test';
	mark.style.cssText = 'position:fixed;inset:0;z-index:2147483647;background:#ed169b;pointer-events:none';
	document.documentElement.appendChild(mark);`

func visibleWebHost(window uintptr) uintptr {
	class, _ := syscall.UTF16PtrFromString("VivaWebHost")
	find := editorUser.NewProc("FindWindowExW")
	var host uintptr
	for {
		host, _, _ = find.Call(window, host, uintptr(unsafe.Pointer(class)), 0)
		if host == 0 {
			return 0
		}
		if visible, _, _ := editorUser.NewProc("IsWindowVisible").Call(host); visible != 0 {
			return host
		}
	}
}

func nativeWebMarkerVisible(window, host uintptr) bool {
	var parent, child windows.Rect
	rect := editorUser.NewProc("GetWindowRect")
	if ok, _, _ := rect.Call(window, uintptr(unsafe.Pointer(&parent))); ok == 0 {
		return false
	}
	if ok, _, _ := rect.Call(host, uintptr(unsafe.Pointer(&child))); ok == 0 {
		return false
	}
	pixel := sampleNativeWindowPixelAt(window, (child.Left+child.Right)/2-parent.Left, (child.Top+child.Bottom)/2-parent.Top)
	return byte(pixel) > 205 && byte(pixel>>8) < 55 && byte(pixel>>16) > 125 && byte(pixel>>16) < 185
}

func TestNativeDocumentComposition(t *testing.T) {
	if os.Getenv("VIVA_NATIVE_SMOKE") != "1" {
		t.Skip("native document composition is opt-in")
	}
	directory := t.TempDir()
	setNativeWebViewProfile(t, directory)
	files := []string{"sample.xlsx", "sample.pdf", "sample.xmind"}
	for name, data := range map[string][]byte{files[0]: sampleWorkbook(t), files[1]: previewFixturePDF()} {
		if err := os.WriteFile(filepath.Join(directory, name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	writeMindMapFixture(t, filepath.Join(directory, files[2]), "content.json", nativeMindMap)
	m := newEditorApp()
	m.dataDirectory = directory
	stop := make(chan struct{})
	defer close(stop)
	var failure error
	index := 0
	err := runNativeTestApplication(func(application *app.Application) error {
		if err := openEditorWindow(application, m); err != nil {
			return err
		}
		window, _, _ := editorUser.NewProc("GetActiveWindow").Call()
		phase := "open"
		deadline := time.Now().Add(25 * time.Second)
		go func() {
			ticker := time.NewTicker(80 * time.Millisecond)
			defer ticker.Stop()
			for {
				select {
				case <-stop:
					return
				case <-ticker.C:
					application.Post(func() {
						if index == len(files) || failure != nil {
							return
						}
						if time.Now().After(deadline) || m.showError {
							failure = fmt.Errorf("%s at %s: %s", files[index], phase, m.errorText)
							m.releaseWindowState()
							application.Quit()
							return
						}
						switch phase {
						case "open":
							m.load(filepath.Join(directory, files[index]))
							m.invalidator.Invalidate()
							phase = "load"
						case "load":
							tab := m.active
							if tab == nil || tab.doc.path != filepath.Join(directory, files[index]) {
								return
							}
							if office := tab.office; office != nil && office.ready {
								office.view.Eval("(() => {" + webPixelMarker + "})()")
							} else if preview := tab.preview; preview != nil && preview.ready {
								probe := ""
								if preview.kind == "XMind" {
									probe = checkNativeMindMap
								}
								preview.view.Eval("(() => {" + probe + webPixelMarker + "})()")
							} else {
								return
							}
							phase = "show"
						case "show", "restore":
							host := visibleWebHost(window)
							if host == 0 || !nativeWebMarkerVisible(window, host) {
								return
							}
							if phase == "show" {
								m.showSettings(settingsAppearance)
								m.invalidator.Invalidate()
								phase = "hide"
								return
							}
							t.Logf("%s is visible before and after Settings", files[index])
							index++
							if index == len(files) {
								m.releaseWindowState()
								application.Quit()
								return
							}
							phase, deadline = "open", time.Now().Add(25*time.Second)
						case "hide":
							if visibleWebHost(window) == 0 {
								m.closeSettings()
								phase = "restore"
							}
						}
					})
				}
			}
		}()
		return nil
	})
	if err != nil || failure != nil || index != len(files) {
		t.Fatalf("document composition: %v, %v, completed %d/%d", err, failure, index, len(files))
	}
}

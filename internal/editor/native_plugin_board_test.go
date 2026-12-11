//go:build windows || darwin

package editor

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Yuands9/editorx/internal/doccomponents"
	"github.com/vivaui/viva/app"
)

func TestNativeExcalidrawPlugin(t *testing.T) {
	if os.Getenv("VIVA_NATIVE_SMOKE") != "1" {
		t.Skip("native Excalidraw check is opt-in")
	}
	root := t.TempDir()
	setNativeWebViewProfile(t, root)
	if externalDocumentComponents {
		useBundledExcalidrawComponent(t)
	}
	m := newEditorApp()
	store, err := openSessionStore(root)
	if err != nil {
		t.Fatal(err)
	}
	store.attach(m)
	path := filepath.Join(root, "drawing.excalidraw")
	const scene = `{"type":"excalidraw","version":2,"elements":[{"id":"native-smoke","type":"rectangle","x":10,"y":20,"width":120,"height":80,"version":1,"versionNonce":2,"seed":3,"angle":0,"strokeColor":"#000000","backgroundColor":"transparent","fillStyle":"solid","strokeWidth":2,"strokeStyle":"solid","roughness":1,"opacity":100,"groupIds":[],"isDeleted":false}],"appState":{},"files":{}}`
	if err := os.WriteFile(path, []byte(scene), 0600); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	defer close(done)
	var failure error
	err = runNativeTestApplication(func(application *app.Application) error {
		if err := openEditorWindow(application, m); err != nil {
			return err
		}
		m.openPluginCenter()
		m.openPluginBoard(path)
		deadline := time.Now().Add(28 * time.Second)
		step := 0
		go func() {
			ticker := time.NewTicker(80 * time.Millisecond)
			defer ticker.Stop()
			for {
				select {
				case <-done:
					return
				case <-ticker.C:
					application.Post(func() {
						if step == 3 {
							return
						}
						finish := func(err error) {
							failure, step = err, 3
							m.closePluginBoard()
							application.Quit()
						}
						board := m.pluginBoard
						if board == nil {
							if step != 2 || !m.pluginCenterOpen() || len(store.history) == 0 || !editorPathsEqual(store.history[0].Path, path) {
								finish(fmt.Errorf("whiteboard did not return to the plugin center with its recent file"))
							} else {
								finish(nil)
							}
							return
						}
						if time.Now().After(deadline) {
							finish(fmt.Errorf("whiteboard timed out at step %d: webReady=%t view=%t ready=%t status=%s", step, m.webReady, board.view != nil, board.ready, m.status))
							return
						}
						if board.issue != "" {
							finish(fmt.Errorf("whiteboard failed: %s", board.issue))
							return
						}
						if !board.ready {
							return
						}
						if step == 0 {
							board.view.Eval(`(() => {
        const api = window.editorxDrawing;
        const element = api?.getSceneElements()[0];
        if (!element || !document.querySelector(".excalidraw canvas")) return;
        api.updateScene({elements:[{...element,width:224,version:element.version+1,versionNonce:2701}]});
       })()`)
							step = 1
							return
						}
						if step == 1 {
							data, err := os.ReadFile(path)
							if err != nil {
								finish(err)
								return
							}
							if !strings.Contains(string(data), `"width": 224`) {
								return
							}
							step = 2
							m.leavePluginBoard()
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

func useBundledExcalidrawComponent(t *testing.T) {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	kind := doccomponents.Excalidraw
	packages, err := filepath.Glob(filepath.Join(filepath.Dir(exe), doccomponents.Folder, "EditorX-component-"+kind+"-*.zip"))
	if err != nil || len(packages) != 1 {
		t.Fatalf("expected one whiteboard component beside the test executable: %v, %v", packages, err)
	}
	data, err := os.ReadFile(packages[0])
	if err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256(data)
	spec := doccomponents.Spec{Bytes: int64(len(data)), SHA256: hex.EncodeToString(digest[:])}
	if !spec.Valid() || filepath.Base(packages[0]) != spec.Filename(kind) {
		t.Fatalf("unexpected packaged whiteboard: %s", packages[0])
	}
	archive, err := readDocumentComponent(packages[0], spec)
	if err != nil {
		t.Fatal(err)
	}
	fonts, err := fs.Glob(archive, kind+"/fonts/Xiaolai/*.woff2")
	if err != nil || len(fonts) == 0 {
		t.Fatalf("bundled whiteboard is missing its Chinese fonts: %v", err)
	}
	original := documentComponents
	documentComponents = func() map[string]doccomponents.Spec { return map[string]doccomponents.Spec{kind: spec} }
	t.Cleanup(func() { documentComponents = original })
	t.Setenv("EDITORX_COMPONENT_SOURCE", "http://127.0.0.1:1")
}

//go:build windows || darwin

package editor

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
)

func TestNativeExcalidrawPlugin(t *testing.T) {
	if os.Getenv("VIVA_NATIVE_SMOKE") != "1" {
		t.Skip("native Excalidraw check is opt-in")
	}
	root := t.TempDir()
	setNativeWebViewProfile(t, root)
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

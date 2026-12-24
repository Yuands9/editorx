//go:build windows || darwin

package editor

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Yuands9/editorx/internal/doccomponents"
	"github.com/vivaui/viva/app"
)

func TestNativeDrawioOfflineEditor(t *testing.T) {
	path := os.Getenv("EDITORX_TEST_DRAWIO_ARCHIVE")
	if os.Getenv("VIVA_NATIVE_SMOKE") != "1" || path == "" {
		t.Skip("set VIVA_NATIVE_SMOKE and EDITORX_TEST_DRAWIO_ARCHIVE")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	spec := doccomponents.Spec{Bytes: int64(len(data)), SHA256: fmt.Sprintf("%x", sha256.Sum256(data))}
	original := documentComponents
	documentComponents = func() map[string]doccomponents.Spec { return map[string]doccomponents.Spec{doccomponents.Drawio: spec} }
	t.Cleanup(func() { documentComponents = original })
	root := t.TempDir()
	setNativeWebViewProfile(t, root)
	t.Setenv("EDITORX_COMPONENT_SOURCE", "http://127.0.0.1:1")
	cache := filepath.Join(root, doccomponents.Folder)
	if err := os.MkdirAll(cache, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cache, spec.Filename(doccomponents.Drawio)), data, 0600); err != nil {
		t.Fatal(err)
	}
	diagram := filepath.Join(root, "流程.drawio")
	if err := os.WriteFile(diagram, []byte(drawioTestDiagram), 0600); err != nil {
		t.Fatal(err)
	}
	const editedLabel = "EditorX native diagram change"
	edited := strings.ReplaceAll(drawioTestDiagram, "Original diagram", editedLabel)
	merge, err := json.Marshal(map[string]string{"action": "merge", "xml": edited})
	if err != nil {
		t.Fatal(err)
	}
	m := newEditorApp()
	m.dataDirectory = root
	done := make(chan struct{})
	defer close(done)
	var failure error
	err = runNativeTestApplication(func(application *app.Application) error {
		if err := openEditorWindow(application, m); err != nil {
			return err
		}
		m.load(diagram)
		deadline := time.Now().Add(38 * time.Second)
		step := 0
		finished := false
		go func() {
			ticker := time.NewTicker(100 * time.Millisecond)
			defer ticker.Stop()
			for {
				select {
				case <-done:
					return
				case <-ticker.C:
					application.Post(func() {
						if finished {
							return
						}
						finish := func(err error) {
							failure, finished = err, true
							for _, tab := range m.tabs {
								tab.preview.close()
							}
							application.Quit()
						}
						if m.showError {
							finish(fmt.Errorf("draw.io operation failed: %s", m.errorText))
							return
						}
						if time.Now().After(deadline) {
							finish(fmt.Errorf("draw.io did not finish step %d", step))
							return
						}
						tab := m.active
						if tab == nil || tab.preview == nil || tab.preview.drawio == nil {
							return
						}
						if tab.preview.issue != "" {
							finish(fmt.Errorf("draw.io preview failed: %s", tab.preview.issue))
							return
						}
						if !tab.preview.ready {
							return
						}
						switch step {
						case 0:
							tab.preview.view.Eval(`(() => { const editor = document.querySelector('iframe'); editor.contentWindow.postMessage(JSON.stringify(` + string(merge) + `), new URL(editor.src).origin); })()`)
						case 1:
							tab.preview.view.Eval("window.editorxDrawio.save()")
						case 2:
							saved, err := os.ReadFile(diagram)
							if err != nil {
								finish(err)
								return
							}
							if !strings.Contains(string(saved), editedLabel) {
								return
							}
							if !validDrawioXML(string(saved)) {
								finish(fmt.Errorf("draw.io did not save valid XML"))
								return
							}
							m.removeTab(tab)
							m.documentResources = nil
							alternate := filepath.Join(root, "流程.dio")
							if err := os.WriteFile(alternate, saved, 0600); err != nil {
								finish(err)
								return
							}
							m.load(alternate)
						case 3:
							if filepath.Ext(tab.doc.path) != ".dio" || !strings.Contains(tab.doc.saved, editedLabel) || m.documentComponentDownload != nil {
								finish(fmt.Errorf("the edited .dio did not reopen offline"))
								return
							}
							finish(nil)
						}
						step++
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

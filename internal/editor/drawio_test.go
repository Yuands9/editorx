package editor

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Yuands9/editorx/internal/doccomponents"
	"github.com/vivaui/viva/app"
)

const drawioTestDiagram = `<mxfile><diagram id="page1" name="Page 1"><mxGraphModel><root><mxCell id="0"/><mxCell id="1" parent="0"/><mxCell id="sample" value="Original diagram" vertex="1" parent="1"><mxGeometry x="40" y="40" width="120" height="60" as="geometry"/></mxCell></root></mxGraphModel></diagram></mxfile>`

func TestDrawioOpensEditsSavesAndRestoresDrafts(t *testing.T) {
	for _, name := range []string{"diagram.drawio", "流程图.DIO"} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), name)
			if err := os.WriteFile(path, []byte(drawioTestDiagram), 0600); err != nil {
				t.Fatal(err)
			}
			m := newEditorApp()
			m.load(path)
			tab := m.active
			if tab == nil || tab.format() != drawioPreviewKind || tab.preview.drawio == nil || tab.largeText != nil {
				t.Fatal("file did not open in the draw.io editor")
			}
			m.handleDrawioMessage(tab, `{"event":"load"}`)
			edited := strings.ReplaceAll(drawioTestDiagram, "Original diagram", "Edited diagram")
			message, err := json.Marshal(map[string]string{"event": "autosave", "xml": edited})
			if err != nil {
				t.Fatal(err)
			}
			m.handleDrawioMessage(tab, string(message))
			if !tab.modified() || tab.source.text.CommittedString() != edited {
				t.Fatal("draw.io edit was not kept as a draft")
			}
			if saved, err := os.ReadFile(path); err != nil || string(saved) != drawioTestDiagram {
				t.Fatal("editing changed the file before explicit save")
			}
			restored := newEditorApp()
			restored.restoreSession(m.snapshotSession())
			if restored.active == nil || restored.active.preview.drawio == nil || !restored.active.modified() ||
				restored.active.source.text.CommittedString() != edited || !restored.saveTab(restored.active, false) {
				t.Fatal("restored diagram draft was not saved")
			}
			if saved, err := os.ReadFile(path); err != nil || string(saved) != edited {
				t.Fatal("save did not write the edited diagram")
			}
		})
	}
}

func TestDrawioComponentDownloadsAndReopensOffline(t *testing.T) {
	var archive bytes.Buffer
	writer := zip.NewWriter(&archive)
	file, err := writer.CreateHeader(&zip.FileHeader{Name: "index.html", Method: zip.Store})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.Write([]byte("<html>draw.io test</html>")); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	data := archive.Bytes()
	if path := os.Getenv("EDITORX_TEST_DRAWIO_ARCHIVE"); path != "" {
		data, err = os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
	}
	spec := doccomponents.Spec{Bytes: int64(len(data)), SHA256: fmt.Sprintf("%x", sha256.Sum256(data))}
	original := documentComponents
	documentComponents = func() map[string]doccomponents.Spec { return map[string]doccomponents.Spec{doccomponents.Drawio: spec} }
	t.Cleanup(func() { documentComponents = original })
	var requests atomic.Int32
	mirror := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/"+spec.Filename(doccomponents.Drawio) {
			http.NotFound(w, r)
			return
		}
		requests.Add(1)
		_, _ = w.Write(data)
	}))
	defer mirror.Close()
	t.Setenv("EDITORX_COMPONENT_SOURCE", mirror.URL)

	m := newEditorApp()
	m.dataDirectory = t.TempDir()
	path := filepath.Join(m.dataDirectory, "diagram.drawio")
	if err := os.WriteFile(path, []byte(drawioTestDiagram), 0600); err != nil {
		t.Fatal(err)
	}
	m.load(path)
	session := openTestSession(t, m)
	if err := session.WaitFor(func(app.Snapshot) bool { return m.documentComponentDownload != nil }, 3*time.Second); err != nil {
		t.Fatal(err)
	}
	if m.documentComponentDownload.kind != doccomponents.Drawio || requests.Load() != 0 {
		t.Fatal("opening a draw.io file should offer the component before downloading it")
	}
	if err := session.ClickLabel("button:下载并继续"); err != nil {
		t.Fatal(err)
	}
	if err := session.WaitFor(func(app.Snapshot) bool { return m.documentResources[doccomponents.Drawio] != nil }, 5*time.Second); err != nil {
		t.Fatal(err)
	}
	mirror.Close()
	next := newEditorApp()
	next.dataDirectory = m.dataDirectory
	next.load(path)
	session = openTestSession(t, next)
	if err := session.Frame(); err != nil {
		t.Fatal(err)
	}
	if next.active == nil || next.active.format() != drawioPreviewKind || next.documentResources[doccomponents.Drawio] == nil ||
		next.documentComponentDownload != nil || requests.Load() != 1 {
		t.Fatal("draw.io did not reopen from the installed component without a network server")
	}
}

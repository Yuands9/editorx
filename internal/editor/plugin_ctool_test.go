package editor

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Yuands9/editorx/internal/doccomponents"
	"github.com/vivaui/viva/app"
)

func TestCtoolDownloadsOnOpenAndReopensOffline(t *testing.T) {
	var buffer bytes.Buffer
	writer := zip.NewWriter(&buffer)
	page, err := writer.CreateHeader(&zip.FileHeader{Name: ctoolPage, Method: zip.Store})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = io.WriteString(page, "<html>Ctool</html>"); err != nil {
		t.Fatal(err)
	}
	if err = writer.Close(); err != nil {
		t.Fatal(err)
	}
	contents := buffer.Bytes()
	if path := os.Getenv("EDITORX_TEST_CTOOL_ARCHIVE"); path != "" {
		contents, err = os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
	}
	spec := doccomponents.Spec{Bytes: int64(len(contents)), SHA256: fmt.Sprintf("%x", sha256.Sum256(contents))}
	original := documentComponents
	documentComponents = func() map[string]doccomponents.Spec { return map[string]doccomponents.Spec{doccomponents.Ctool: spec} }
	t.Cleanup(func() { documentComponents = original })
	var downloads atomic.Int32
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/"+spec.Filename(doccomponents.Ctool) {
			http.NotFound(w, r)
			return
		}
		downloads.Add(1)
		_, _ = w.Write(contents)
	}))
	defer source.Close()
	t.Setenv("EDITORX_COMPONENT_SOURCE", source.URL)
	m := newTestEditorWithDocument()
	m.dataDirectory = t.TempDir()
	m.post = func(after func()) { after() }
	m.openPluginCenter()
	session := openTestSession(t, m)
	click := func(label string) {
		t.Helper()
		if err := session.ClickLabel("button:" + label); err != nil {
			t.Fatal(err)
		}
	}
	click("Ctool")
	click("打开 Ctool")
	if m.documentComponentDownload == nil || m.ctool != nil || downloads.Load() != 0 {
		t.Fatal("Ctool did not wait for download consent")
	}
	click("取消")
	if m.documentComponentDownload != nil || m.ctool != nil || downloads.Load() != 0 || !m.pluginCenterOpen() {
		t.Fatal("canceling Ctool changed the view or downloaded assets")
	}
	click("打开 Ctool")
	click("下载并继续")
	if err = session.WaitFor(func(app.Snapshot) bool { return m.ctool != nil }, 5*time.Second); err != nil {
		t.Fatalf("Ctool did not open after download: %v, %v", err, m.documentComponentDownload)
	}
	click("返回插件中心")
	if m.ctool != nil || !m.pluginCenterOpen() || downloads.Load() != 1 {
		t.Fatal("Ctool did not restore the plugin center")
	}
	source.Close()
	m.documentResources = nil
	click("打开 Ctool")
	if m.ctool == nil || m.documentComponentDownload != nil || downloads.Load() != 1 {
		t.Fatal("Ctool did not open from disk with the network unavailable")
	}
}

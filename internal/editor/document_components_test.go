package editor

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"io/fs"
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

func TestDocumentComponentOfflineFont(t *testing.T) {
	var data bytes.Buffer
	w := zip.NewWriter(&data)
	const font = "excalidraw/fonts/subset.woff2"
	const page = "excalidraw/index.html"
	for _, name := range []string{font, page} {
		f, err := w.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Store})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(f, "content of "+name); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	hash := sha256.Sum256(data.Bytes())
	spec := doccomponents.Spec{Bytes: int64(data.Len()), SHA256: hex.EncodeToString(hash[:])}
	path := filepath.Join(t.TempDir(), spec.Filename(doccomponents.Excalidraw))
	if err := os.WriteFile(path, data.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	a, err := sharedDocumentComponent(path, spec)
	if err != nil {
		t.Fatal(err)
	}
	if b, err := fs.ReadFile(a, font); err != nil || string(b) != "content of "+font {
		t.Fatal("offline font missing", err)
	}
	data.Bytes()[bytes.Index(data.Bytes(), []byte("content of "+font))] ^= 1
	if err := os.WriteFile(path, data.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := fs.ReadFile(a, font); err == nil {
		t.Fatal("changed font accepted")
	}
	if b, err := fs.ReadFile(a, page); err != nil || string(b) != "content of "+page {
		t.Fatal("cached page lost", err)
	}
}

func TestDocumentComponentReleaseSources(t *testing.T) {
	t.Setenv("EDITORX_COMPONENT_SOURCE", "")
	legacy := documentComponentSources("0.56.9")
	if len(legacy) != 1 || legacy[0].base != editorRepositoryURL+"/releases/download/v0.56.9/" {
		t.Fatalf("legacy component source changed: %v", legacy)
	}
	sources := documentComponentSources("0.56.10")
	if len(sources) != 2 || sources[0].base != editorRepositoryURL+"/releases/download/components-v0.56.10/" ||
		sources[1].base != officialCNBRepository+"/-/releases/download/components-v0.56.10/" {
		t.Fatalf("unexpected split component sources: %v", sources)
	}

	const payload = "verified component"
	digest := sha256.Sum256([]byte(payload))
	spec := doccomponents.Spec{Bytes: int64(len(payload)), SHA256: hex.EncodeToString(digest[:])}
	name := spec.Filename(doccomponents.Excalidraw)
	for _, test := range []struct {
		name, githubBody string
		githubStatus     int
		wantMirror       bool
	}{
		{"GitHub available", payload, http.StatusOK, false},
		{"GitHub missing", "", http.StatusNotFound, true},
		{"GitHub corrupt", strings.Repeat("x", len(payload)), http.StatusOK, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			sources[0].client = &http.Client{Transport: updateTestTransport(func(request *http.Request) (*http.Response, error) {
				if request.URL.String() != sources[0].base+name {
					t.Errorf("unexpected GitHub URL %s", request.URL)
				}
				return &http.Response{StatusCode: test.githubStatus, Body: io.NopCloser(strings.NewReader(test.githubBody))}, nil
			})}
			var mirrorCalled bool
			sources[1].client = &http.Client{Transport: updateTestTransport(func(request *http.Request) (*http.Response, error) {
				mirrorCalled = true
				if request.URL.String() != sources[1].base+name {
					t.Errorf("unexpected CNB URL %s", request.URL)
				}
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(payload))}, nil
			})}
			path := filepath.Join(t.TempDir(), name)
			progress := &dictionaryProgress{}
			if err := downloadDocumentComponent(context.Background(), sources, name, spec, path, progress); err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(path)
			if err != nil || string(data) != payload || progress.received.Load() != spec.Bytes || mirrorCalled != test.wantMirror {
				t.Fatalf("unexpected download %q, mirror used %t: %v", data, mirrorCalled, err)
			}
		})
	}
}

func TestDocumentComponentsInstallIndependentlyAndOpenOffline(t *testing.T) {
	work := t.TempDir()
	contents := make(map[string][]byte)
	specs := make(map[string]doccomponents.Spec)
	kinds := []string{doccomponents.Excel, doccomponents.PDF, doccomponents.PDFFont, doccomponents.Excalidraw}
	for _, kind := range kinds {
		var buffer bytes.Buffer
		writer := zip.NewWriter(&buffer)
		file, err := writer.CreateHeader(&zip.FileHeader{Name: "content.txt", Method: zip.Store})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(file, kind); err != nil {
			t.Fatal(err)
		}
		if err := writer.Close(); err != nil {
			t.Fatal(err)
		}
		data := buffer.Bytes()
		digest := sha256.Sum256(data)
		spec := doccomponents.Spec{Bytes: int64(len(data)), SHA256: hex.EncodeToString(digest[:])}
		contents["/"+spec.Filename(kind)] = data
		specs[kind] = spec
	}
	var downloads atomic.Int32
	var corrupt atomic.Bool
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, ok := contents[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		downloads.Add(1)
		if corrupt.Load() {
			bad := bytes.Clone(data)
			bad[0] ^= 1
			data = bad
		}
		w.Write(data)
	}))
	defer source.Close()
	t.Setenv("EDITORX_COMPONENT_SOURCE", source.URL)
	check := func(archive *doccomponents.Archive, kind string) {
		t.Helper()
		file, err := archive.Open("content.txt")
		if err != nil {
			t.Fatal(err)
		}
		defer file.Close()
		stream, ok := file.(io.ReadSeeker)
		if !ok {
			t.Fatal("packed asset is not seekable")
		}
		if _, err := stream.Seek(1, io.SeekStart); err != nil {
			t.Fatal(err)
		}
		text, err := io.ReadAll(stream)
		if err != nil || string(text) != kind[1:] {
			t.Fatalf("%s: got %q, %v", kind, text, err)
		}
	}
	for i, kind := range kinds {
		archive, err := installDocumentComponent(context.Background(), work, kind, specs[kind], &dictionaryProgress{})
		if err != nil {
			t.Fatal(err)
		}
		check(archive, kind)
		entries, err := os.ReadDir(filepath.Join(work, doccomponents.Folder))
		if err != nil || len(entries) != i+1 || downloads.Load() != int32(i+1) {
			t.Fatalf("installing %s included unexpected components: %v, %v", kind, entries, err)
		}
	}
	corrupt.Store(true)
	corruptWork := t.TempDir()
	kind := doccomponents.Excel
	if _, err := installDocumentComponent(context.Background(), corruptWork, kind, specs[kind], &dictionaryProgress{}); err == nil {
		t.Fatal("accepted a damaged release archive")
	}
	if _, err := os.Stat(filepath.Join(corruptWork, doccomponents.Folder, specs[kind].Filename(kind))); !os.IsNotExist(err) {
		t.Fatalf("damaged archive was published: %v", err)
	}
	corrupt.Store(false)
	if _, err := installDocumentComponent(context.Background(), corruptWork, kind, specs[kind], &dictionaryProgress{}); err != nil {
		t.Fatalf("retry failed: %v", err)
	}
	m := newTestEditorWithDocument()
	m.dataDirectory = t.TempDir()
	m.post = func(resume func()) { resume() }
	resumed := false
	m.documentComponentDownload = &documentComponentRequest{
		kind: kind, label: "Excel 编辑", open: true, spec: specs[kind],
		resume: func() {
			check(m.documentResources[kind], kind)
			resumed = true
		},
		dismiss: func() { t.Error("the installed component was dismissed") },
	}
	session := openTestSession(t, m)
	if err := session.ClickLabel("button:下载并继续"); err != nil {
		t.Fatal(err)
	}
	if err := session.WaitFor(func(app.Snapshot) bool { return resumed }, 3*time.Second); err != nil {
		t.Fatalf("successful download did not resume the requested operation: %+v; %v", m.documentComponentDownload, err)
	}
	source.Close()
	for _, kind := range kinds {
		archive, err := installDocumentComponent(context.Background(), work, kind, specs[kind], &dictionaryProgress{})
		if err != nil {
			t.Fatalf("offline request for %s: %v", kind, err)
		}
		check(archive, kind)
	}
	if downloads.Load() != int32(len(kinds)+3) || !strings.HasPrefix(source.URL, "http://127.0.0.1:") {
		t.Fatalf("unexpected download count or fixture address: %d, %s", downloads.Load(), source.URL)
	}
}

func testExcalidrawArchive(t *testing.T, page string) ([]byte, doccomponents.Spec) {
	t.Helper()
	var buffer bytes.Buffer
	writer := zip.NewWriter(&buffer)
	entry, err := writer.CreateHeader(&zip.FileHeader{Name: doccomponents.Excalidraw + "/index.html", Method: zip.Store})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(entry, page); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256(buffer.Bytes())
	spec := doccomponents.Spec{Bytes: int64(buffer.Len()), SHA256: hex.EncodeToString(digest[:])}
	return buffer.Bytes(), spec
}

func TestExcalidrawComponentDownloadsAndReopensOffline(t *testing.T) {
	if !externalDocumentComponents {
		t.Skip("on-demand Windows build only")
	}
	kind := doccomponents.Excalidraw
	const page = "<html>Excalidraw</html>"
	data, spec := testExcalidrawArchive(t, page)
	original := documentComponents
	documentComponents = func() map[string]doccomponents.Spec { return map[string]doccomponents.Spec{kind: spec} }
	t.Cleanup(func() { documentComponents = original })

	var downloads atomic.Int32
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/"+spec.Filename(kind) {
			http.NotFound(w, r)
			return
		}
		downloads.Add(1)
		w.Write(data)
	}))
	defer source.Close()
	t.Setenv("EDITORX_COMPONENT_SOURCE", source.URL)

	m := newTestEditorWithDocument()
	m.dataDirectory = t.TempDir()
	m.post = func(resume func()) { resume() }
	path := filepath.Join(m.dataDirectory, "drawing.excalidraw")
	m.openPluginCenter()
	m.load(path)
	if request := m.documentComponentDownload; request == nil || request.kind != kind || m.pluginBoard != nil {
		t.Fatal("opening the whiteboard did not request its component before opening a board")
	}
	session := openTestSession(t, m)
	if err := session.ClickLabel("button:取消"); err != nil {
		t.Fatal(err)
	}
	if m.documentComponentDownload != nil || !m.pluginCenterOpen() || downloads.Load() != 0 {
		t.Fatal("canceling the component prompt changed the plugin center or started a download")
	}
	m.load(path)
	if err := session.Frame(); err != nil {
		t.Fatal(err)
	}
	if err := session.ClickLabel("button:下载并继续"); err != nil {
		t.Fatal(err)
	}
	if err := session.WaitFor(func(app.Snapshot) bool { return m.pluginBoard != nil }, 5*time.Second); err != nil {
		t.Fatalf("whiteboard did not open after download: downloads=%d request=%+v status=%q: %v", downloads.Load(), m.documentComponentDownload, m.status, err)
	}
	defer m.closePluginBoard()
	if body, err := fs.ReadFile(m.pluginBoard.assets, "index.html"); err != nil || string(body) != page {
		t.Fatalf("downloaded board page = %q, %v", body, err)
	}
	if m.pluginBoard.path != path || !m.pluginBoard.returnToCenter || downloads.Load() != 1 {
		t.Fatal("download did not resume the original whiteboard")
	}

	m.closePluginBoard()
	m.documentResources = nil
	source.Close()
	m.load(path)
	if m.pluginBoard == nil || m.documentComponentDownload != nil || downloads.Load() != 1 {
		t.Fatal("an installed whiteboard did not reopen without the download server")
	}
}

func TestDocumentComponentDialogWaitsForConsentAndCancels(t *testing.T) {
	var started, stopped atomic.Bool
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("PK"))
		w.(http.Flusher).Flush()
		started.Store(true)
		<-r.Context().Done()
		stopped.Store(true)
	}))
	defer source.Close()
	defer source.CloseClientConnections()
	t.Setenv("EDITORX_COMPONENT_SOURCE", source.URL)
	m := newTestEditorWithDocument()
	m.dataDirectory = t.TempDir()
	var dismissed bool
	m.documentComponentDownload = &documentComponentRequest{
		kind: doccomponents.PDF, label: "PDF 预览", open: true,
		spec:    doccomponents.Spec{Bytes: 1024, SHA256: strings.Repeat("0", 64)},
		dismiss: func() { dismissed = true },
		resume:  func() { t.Error("canceled download resumed the preview") },
	}
	s := openTestSession(t, m)
	if started.Load() {
		t.Fatal("download started before confirmation")
	}
	if err := s.ClickLabel("button:下载并继续"); err != nil {
		t.Fatal(err)
	}
	if err := s.WaitFor(func(app.Snapshot) bool { return started.Load() }, 2*time.Second); err != nil {
		t.Fatal(err)
	}
	if err := s.ClickLabel("button:取消"); err != nil {
		t.Fatal(err)
	}
	if err := s.WaitFor(func(app.Snapshot) bool {
		files, _ := os.ReadDir(filepath.Join(m.dataDirectory, doccomponents.Folder))
		return dismissed && stopped.Load() && len(files) == 0
	}, 2*time.Second); err != nil {
		t.Fatalf("cancel did not stop and clean the download: %v", err)
	}
}

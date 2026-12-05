package editor

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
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

func TestDocumentComponentsInstallIndependentlyAndOpenOffline(t *testing.T) {
	work := t.TempDir()
	contents := make(map[string][]byte)
	specs := make(map[string]doccomponents.Spec)
	kinds := []string{doccomponents.Excel, doccomponents.PDF, doccomponents.PDFFont}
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
	if downloads.Load() != 6 || !strings.HasPrefix(source.URL, "http://127.0.0.1:") {
		t.Fatalf("unexpected download count or fixture address: %d, %s", downloads.Load(), source.URL)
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

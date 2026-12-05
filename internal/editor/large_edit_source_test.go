package editor

import (
	"context"
	"crypto/sha256"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/ui"
)

func TestLargeUTF8StableSourceSaveAndContinueEditing(t *testing.T) {
	ctx := context.Background()
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(t.TempDir(), "source.txt")
	const bom = "\ufeff"
	raw := "中\r\n" + strings.Repeat("a", largeEditIndexStride) + "\nlast"
	check(os.WriteFile(path, []byte(bom+raw), 0600))
	browseIndex, err := indexLargeText(ctx, path, utf8Encoding)
	check(err)
	prepared := browseIndex.utf8
	if prepareUTF8WhileIndexing(path, utf8Encoding, false) &&
		(!prepared.verified || prepared.digest != sha256.Sum256([]byte(bom+raw))) {
		t.Fatal("the index scan did not verify the original bytes")
	}
	source, err := openSharedTextFile(path)
	check(err)
	defer source.Close()
	info, err := source.Stat()
	check(err)
	store, err := newLargeEditStorage()
	check(err)
	defer store.close()
	loaded, ok, err := loadStableUTF8(ctx, store, source, info, document{
		path: path, encoding: utf8Encoding, bom: true, eol: "LF",
	}, int64(len(bom+"中\r\n")), prepared)
	check(err)
	if !ok {
		t.Skip("filesystem does not support a stable direct source")
	}
	staged, err := store.file.Stat()
	check(err)
	if staged.Size() != 0 || loaded.start != int64(len("中\r\n")) || loaded.doc.eol != "混合" ||
		loaded.doc.diskHash != sha256.Sum256([]byte(bom+raw)) {
		t.Fatal("direct editing staged original bytes or lost file metadata")
	}
	original := loaded.revision
	wrong := loaded.doc
	wrong.diskHash[0] ^= 1
	if _, err := original.checkSaveTarget(ctx, wrong, path); !errors.Is(err, errDocumentChanged) {
		t.Fatalf("save accepted a different expected digest: %v", err)
	}
	line, err := original.lineStart(1)
	check(err)
	if line != int64(len("中\r\n")) {
		t.Fatalf("line after BOM/CRLF begins at %d", line)
	}
	next, err := original.apply(ctx, []largeEditChange{
		{Start: line, End: line, Text: "插入\n"},
		{Start: original.size, End: original.size, Text: "\n结尾"},
	})
	check(err)
	want := raw[:line] + "插入\n" + raw[line:] + "\n结尾"
	saved, err := saveLargeEdit(ctx, loaded.doc, path, next, nil)
	check(err)
	data, err := os.ReadFile(path)
	check(err)
	if string(data) != bom+want {
		t.Fatal("atomic replacement did not save the direct revision")
	}
	if runtime.GOOS == "windows" {
		file, _ := saved.verifiedLargeSaveTarget(path)
		if file == nil {
			t.Fatal("the next save could not reuse the published file version")
		}
		file.Close()
	}
	before, err := original.read(0, original.size)
	check(err)
	if before != raw {
		t.Fatal("replacement changed the original revision used by undo")
	}
	again, err := next.apply(ctx, []largeEditChange{{Start: 0, End: line, Text: "改\r\n"}})
	check(err)
	saved, err = saveLargeEdit(ctx, saved, path, again, nil)
	check(err)
	info, err = os.Stat(path)
	check(err)
	changed := strings.Repeat("x", int(info.Size()))
	check(os.WriteFile(path, []byte(changed), 0600))
	check(os.Chtimes(path, info.ModTime(), info.ModTime()))
	if file, _ := saved.verifiedLargeSaveTarget(path); file != nil {
		file.Close()
		t.Fatal("an external same-size write reused the previously saved version")
	}
	if _, err := saveLargeEdit(ctx, saved, path, again, nil); !errors.Is(err, errDocumentChanged) {
		t.Fatalf("external modification did not trigger a save conflict: %v", err)
	}
	copyPath := filepath.Join(filepath.Dir(path), "conflicted-copy.txt")
	if _, err := saveLargeEdit(ctx, saved, copyPath, again, nil); err != nil {
		t.Fatalf("could not save original revision and changes after conflict: %v", err)
	}
	data, err = os.ReadFile(copyPath)
	check(err)
	if string(data) != bom+"改\r\n"+want[line:] {
		t.Fatal("save as after conflict did not preserve the edited version")
	}
}

func TestLargeUTF8IgnoresPreparedVerificationAfterSourceChanges(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "source.txt")
	if err := os.WriteFile(path, []byte("before\n"), 0600); err != nil {
		t.Fatal(err)
	}
	index, err := indexLargeText(ctx, path, utf8Encoding)
	if err != nil {
		t.Fatal(err)
	}
	prepared := index.utf8
	if !prepared.verified {
		t.Skip("filesystem does not support stable source preparation")
	}
	const changed = "changed after preparation\r\n"
	if err := os.WriteFile(path, []byte(changed), 0600); err != nil {
		t.Fatal(err)
	}
	file, err := openSharedTextFile(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		t.Fatal(err)
	}
	store, err := newLargeEditStorage()
	if err != nil {
		t.Fatal(err)
	}
	defer store.close()
	load, ok, err := loadStableUTF8(ctx, store, file, info,
		document{path: path, encoding: utf8Encoding, eol: "LF"}, 0, prepared)
	if err != nil || !ok || load.doc.diskHash != sha256.Sum256([]byte(changed)) || load.doc.eol != "CRLF" {
		t.Fatalf("opening reused a stale verification: opened=%t, error=%v", ok, err)
	}
}

func TestLargeEditWaitsForRunningUTF8Index(t *testing.T) {
	path := filepath.Join(t.TempDir(), "shared.txt")
	if err := os.WriteFile(path, []byte("第一行\r\n第二行\r\n"), 0600); err != nil {
		t.Fatal(err)
	}
	page, err := readLargeTextPage(path, 0, -1, "", utf8Encoding)
	if err != nil {
		t.Fatal(err)
	}
	m := newEditorApp()
	tab := m.addTab(document{path: path}, "shared")
	tab.startLargeText(page)
	defer tab.largeText.close()
	state := tab.largeText
	resume := make(chan struct{})
	state.indexingForEdit = true
	state.indexing = ui.NewEffect[largeLineIndex, int](func(ctx context.Context) (largeLineIndex, error) {
		select {
		case <-resume:
			return indexLargeText(ctx, path, utf8Encoding)
		case <-ctx.Done():
			return largeLineIndex{}, ctx.Err()
		}
	})
	job := state.indexing
	if !m.startLargeTextEdit(tab, utf8Encoding) || !state.openingEdit() || state.edit != nil || state.indexing != job {
		t.Fatal("opening discarded the running scan")
	}
	m.newDocument()
	s := openTestSession(t, m)
	close(resume)
	if err := s.WaitFor(func(app.Snapshot) bool { return tab.hasLargeEdit() }, 3*time.Second); err != nil {
		t.Fatal(err)
	}
	if state.openingEdit() || state.indexing != nil || state.editing.revision.breaks != 2 {
		t.Fatal("shared scan did not finish opening the file")
	}
}

func TestLargeUTF8BrowseIndexSurvivesTextValidationError(t *testing.T) {
	path := filepath.Join(t.TempDir(), "invalid.txt")
	const raw = "first\n"
	data := raw + strings.Repeat("x", largeTextPageBytes) + "\x00\nlast\n"
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	if !prepareUTF8WhileIndexing(path, utf8Encoding, false) {
		t.Skip("filesystem has no direct UTF-8 editing path")
	}
	index, err := indexLargeText(context.Background(), path, utf8Encoding)
	if err != nil || index.total != 3 || index.utf8 == nil || index.utf8.verified ||
		!errors.Is(index.utf8.textError, errTextHasNUL) {
		t.Fatalf("expected browse offsets and a validation error, got %+v: %v", index.utf8, err)
	}
}

func TestLargeUTF8StagingKeepsDigestAndInitialOffset(t *testing.T) {
	path := filepath.Join(t.TempDir(), "staged.log")
	body := strings.Repeat("a", largeTextScanBytes-4) + "中\r\n" + strings.Repeat("x", plainTextThreshold) + "\nlast"
	raw := []byte("\ufeff" + body)
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	store, err := newLargeEditStorage()
	if err != nil {
		t.Fatal(err)
	}
	defer store.close()
	open, err := loadLargeEdit(context.Background(), store, path, utf8Encoding, largeTextScanBytes, nil)
	if err != nil {
		t.Fatal(err)
	}
	if open.start != largeTextScanBytes-4 || open.doc.diskHash != sha256.Sum256(raw) ||
		open.doc.eol != "混合" || !open.doc.bom || open.revision.size != int64(len(body)) {
		t.Fatalf("staging lost original metadata: start=%d eol=%q size=%d", open.start, open.doc.eol, open.revision.size)
	}
	content, err := open.revision.read(open.start, open.start+5)
	if err != nil || content != "中\r\n" {
		t.Fatalf("staging split the original character or line ending: %q, %v", content, err)
	}
}

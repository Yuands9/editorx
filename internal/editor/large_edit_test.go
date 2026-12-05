package editor

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/window"
)

func TestLargeEditPreservesEncodingAndMixedLineEndings(t *testing.T) {
	for _, enc := range []textEncoding{utf8Encoding, utf16LEEncoding, utf16BEEncoding, gbkEncoding, gb18030Encoding, big5Encoding, shiftJISEncoding, windows1252Encoding, latin1Encoding} {
		t.Run(string(enc), func(t *testing.T) {
			char := "語"
			if enc == windows1252Encoding || enc == latin1Encoding {
				char = "é"
			}
			content := strings.Repeat("X", largeTextPageBytes-3) + strings.Repeat(char, 100) + "\r\nfirst\nlast\r\n"
			path := filepath.Join(t.TempDir(), "sample.out")
			doc := document{encoding: enc, bom: len(enc.bomPrefix()) > 0}
			raw, err := doc.fileBytes(content)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, raw, 0600); err != nil {
				t.Fatal(err)
			}
			store, err := newLargeEditStorage()
			if err != nil {
				t.Fatal(err)
			}
			defer store.close()
			ctx := context.Background()
			loaded, err := loadLargeEdit(ctx, store, path, enc, 0, nil)
			if err != nil || loaded.doc.eol != "混合" || loaded.doc.encoding != enc || loaded.doc.bom != doc.bom {
				t.Fatalf("metadata or load: %v %+v", err, loaded.doc)
			}
			position := int64(strings.Index(content, "first"))
			next, err := loaded.revision.apply(ctx, []largeEditChange{{Start: position, End: position + 5, Text: char}})
			if err != nil {
				t.Fatal(err)
			}
			if at, err := next.lineStart(1); err != nil || at != position {
				t.Fatalf("line start %d, want %d, err %v", at, position, err)
			}
			if line, err := next.lineAt(position + int64(len(char)) + 1); err != nil || line != 2 {
				t.Fatalf("line %d, err %v", line, err)
			}
			history := &localHistoryStore{directory: filepath.Join(t.TempDir(), localHistoryDirectory)}
			if _, err := saveLargeEdit(ctx, loaded.doc, path, next, history); err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(storedHistoryBytes(t, history, path), raw) {
				t.Fatal("the large-file snapshot lost the original bytes")
			}
			got, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			want, err := doc.fileBytes(strings.Replace(content, "first", char, 1))
			if err != nil || !bytes.Equal(got, want) {
				t.Fatalf("saved bytes differ: %v", err)
			}
			if err := os.WriteFile(path, raw, 0600); err != nil {
				t.Fatal(err)
			}
			if enc == gbkEncoding {
				bad, err := loaded.revision.apply(ctx, []largeEditChange{{Start: position, End: position, Text: "😀"}})
				if err != nil {
					t.Fatal(err)
				}
				if _, err := saveLargeEdit(ctx, loaded.doc, path, bad, nil); err == nil {
					t.Fatal("unencodable text was saved")
				}
				if bytesAfter, err := os.ReadFile(path); err != nil || !bytes.Equal(bytesAfter, raw) {
					t.Fatal("failed encoding replaced the original file")
				}
			}
			if err := os.WriteFile(path, append(raw, '!'), 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := saveLargeEdit(ctx, loaded.doc, path, next, nil); err == nil {
				t.Fatal("overwrote an external modification")
			}
		})
	}
}

func TestLargeEditSearchAcrossPiecesAndDenseReplace(t *testing.T) {
	store, err := newLargeEditStorage()
	if err != nil {
		t.Fatal(err)
	}
	defer store.close()
	p, err := store.append([]byte(strings.Repeat("x", largeTextPageBytes-3) + "甲尾 end\n" + strings.Repeat("va ", 20000)))
	if err != nil {
		t.Fatal(err)
	}
	r := &largeEditRevision{store: store}
	r.addPiece(p)
	ctx := context.Background()
	position := int64(largeTextPageBytes - 3 + len("甲"))
	next, err := r.apply(ctx, []largeEditChange{{Start: position, End: position, Text: "中"}})
	if err != nil {
		t.Fatal(err)
	}
	query := "甲中尾"
	for _, direction := range []int{1, -1} {
		start := int64(0)
		if direction < 0 {
			start = next.size
		}
		match, err := findLargeEdit(ctx, next, query, start, direction)
		if match != int64(largeTextPageBytes-3) || err != nil {
			t.Fatalf("direction %d missed cross-piece match: %d, %v", direction, match, err)
		}
	}
	literal, err := (searchOptions{CaseSensitive: true}).compile("va")
	if err != nil {
		t.Fatal(err)
	}
	replacement, err := newLargeEditQuery(literal)
	if err != nil {
		t.Fatal(err)
	}
	result, err := replaceAllLargeEdit(ctx, next, replacement, "茶")
	if err != nil || result.count != 20000 || len(result.revision.pieces) != 1 {
		t.Fatalf("dense replacement count %d: %v", result.count, err)
	}
	tail, err := result.revision.read(result.revision.size-4, result.revision.size)
	if tail != "茶 " || err != nil {
		t.Fatalf("last replacement missing: %q, %v", tail, err)
	}

	for _, revisions := range [][2]*largeEditRevision{{r, next}, {next, r}, {next, result.revision}, {result.revision, next}} {
		changes, err := inlineLargeEditChanges(revisions[1], largeEditSpans(revisions[0], revisions[1]))
		if err != nil {
			t.Fatal(err)
		}
		restored, err := revisions[0].apply(ctx, changes)
		if err != nil {
			t.Fatal(err)
		}
		actual, err := restored.read(0, restored.size)
		if err != nil {
			t.Fatal(err)
		}
		expected, err := revisions[1].read(0, revisions[1].size)
		if err != nil || actual != expected {
			t.Fatal("snapshot changes do not reconstruct the target revision")
		}
	}
}

func TestLargeEditViewportKeyboardIMEAndDraft(t *testing.T) {
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(t.TempDir(), "sample.out")
	line := strings.Repeat("a文", 80) + "\r\n"
	raw := strings.Repeat(line, 1800) + "END"
	check(os.WriteFile(path, []byte(raw), 0600))
	page, err := readLargeTextPage(path, 0, -1, "", "")
	check(err)
	m := newEditorApp()
	tab := m.addTab(document{path: path}, "sample")
	tab.startLargeText(page)
	defer tab.largeText.close()
	session := openTestSession(t, m)
	check(session.Resize(1060, 670))
	check(session.ClickLabel("button:打开完整编辑"))
	check(session.WaitFor(func(app.Snapshot) bool { return tab.largeText.editing != nil }, 3*time.Second))
	ed := tab.largeText.editing
	if ed.revision.breaks != 1800 || len(tab.source.text.String()) > largeEditWindowBytes {
		t.Fatal("editor did not bound its visible text")
	}
	check(session.Frame())
	editor, beforeScroll := tab.source.text, ed.top
	check(session.Scroll(gfx.ScrollEvent{X: ed.bounds.X + 120, Y: ed.bounds.Y + 120, DeltaY: 40, Precise: true}))
	if tab.source.text != editor || ed.top <= beforeScroll {
		t.Fatal("small scroll did not reuse the current editor window")
	}
	startWindow := ed.viewport.start
	for i := 0; i < 12; i++ {
		check(session.Scroll(gfx.ScrollEvent{X: ed.bounds.X + 120, Y: ed.bounds.Y + 120, DeltaY: 330, Precise: true}))
	}
	if ed.viewport.start <= startWindow || ed.top == 0 {
		t.Fatalf("wheel did not cross the viewport boundary: top=%d, windowStart=%d", ed.top, ed.viewport.start)
	}
	if ed.barBounds.Width > 0 {
		check(session.Driver().Click(ed.barBounds.X+6, ed.barBounds.Bottom()-3))
		check(session.WaitFor(func(app.Snapshot) bool { return ed.scrollJob == nil && !ed.scrollPending }, 3*time.Second))
		line, err := ed.revision.lineAt(ed.top)
		check(err)
		if line < 1600 {
			t.Fatalf("scrollbar did not navigate the whole file: line %d", line)
		}
	} else {
		t.Fatal("global document scrollbar is missing")
	}
	check(m.revealTextLine(tab, 1751))
	check(session.Frame())
	start := ed.position.caret
	original := ed.revision
	editor = tab.source.text
	check(session.Type("甲"))
	if tab.source.text != editor || ed.position.caret != start+int64(len("甲")) {
		t.Fatal("single-line insert did not reuse the current editor")
	}
	edited := ed.viewport
	windowBytes, err := ed.revision.read(edited.start, edited.end)
	check(err)
	expectedWindow := newLargeEditWindow(edited.start, edited.line, windowBytes)
	if edited.value != expectedWindow.value || editor.String() != expectedWindow.value || !slices.Equal(edited.crlf, expectedWindow.crlf) {
		t.Fatal("in-place insert did not update the viewport and its CRLF offsets")
	}
	check(session.Driver().Key(gfx.KeyBackspace, 0))
	if tab.source.text != editor || tab.modified() || ed.viewport.value != editor.String() {
		t.Fatal("backspace did not restore the unchanged viewport")
	}
	check(session.Driver().Compose("zhong"))
	if tab.modified() || ed.revision != original || !strings.Contains(tab.source.text.String(), "zhong") {
		t.Fatal("IME preview did not stay in the viewport")
	}
	check(session.Type("中"))
	if !tab.modified() || ed.position.caret != start+int64(len("中")) {
		t.Fatal("IME commit did not update the document")
	}
	shortcut := func(key rune) {
		t.Helper()
		handled, err := session.Driver().ShortcutChord(testPrimary, key)
		check(err)
		if !handled {
			t.Fatalf("ctrl+%c not handled", key)
		}
	}
	shortcut('z')
	if tab.modified() || ed.revision != original {
		t.Fatal("undo did not restore the pre-IME revision")
	}
	shortcut('y')
	if !tab.modified() {
		t.Fatal("redo lost the committed IME edit")
	}
	check(session.Keys(testPrimaryKeys("ctrl+home")))
	if ed.position.caret != 0 {
		t.Fatal("Ctrl+Home did not move to the document start")
	}
	check(session.Keys(testPrimaryKeys("ctrl+shift+end")))
	if ed.position.anchor != 0 || ed.position.caret != ed.revision.size {
		t.Fatalf("Ctrl+Shift+End did not select the whole document: %+v", ed.position)
	}
	shortcut('c')
	if len(session.Driver().Clipboard()) != int(ed.revision.size) {
		t.Fatal("copy did not include offscreen text")
	}
	position, revision := ed.position, ed.revision
	ed.position = largeEditPosition{anchor: ed.position.caret - largeEditCopyLimit - 1, caret: ed.position.caret}
	oversized, clipboard := ed.position, session.Driver().Clipboard()
	if m.copyEditorSelection(tab, tab.source) || tab.largeText.problem == "" {
		t.Fatal("copy accepted an oversized selection")
	}
	shortcut('x')
	if ed.revision != revision || ed.position != oversized || session.Driver().Clipboard() != clipboard {
		t.Fatal("oversized cut changed the selection, document, or clipboard")
	}
	ed.position = position
	tab.moveLargeEditCaret(start, false)
	check(session.Frame())
	tab.handleLargeEditText(window.TextEvent{Kind: window.TextSetMarked, CompositionPhase: text.CompositionUpdate, Text: "ni", MarkedSelection: window.TextRange{Start: 2, End: 2}})
	if _, ok := tab.source.text.Composition(); !ok {
		t.Fatal("explicit composition did not start")
	}
	rev := ed.revision
	tab.handleLargeEditText(window.TextEvent{Kind: window.TextCancelComposition, CompositionPhase: text.CompositionCancel})
	if _, ok := tab.source.text.Composition(); ok || ed.revision != rev {
		t.Fatal("cancelled composition changed document or left marked text")
	}
	tab.search.field.SetText("中")
	m.findAll(tab, false)
	check(session.WaitFor(func(app.Snapshot) bool { return m.results.total == 1 }, 3*time.Second))
	result := m.results.groups[0].stream.hits[0]
	if result.line != 1751 || int64(result.span.Start) != start {
		t.Fatal("find all did not see an unsaved edit at its absolute line")
	}
	tab.search.replaceField.SetText("新词")
	tab.replaceInLargeEdit(true)
	check(session.WaitFor(func(app.Snapshot) bool { return tab.largeText.replacing == nil }, 3*time.Second))
	found, err := findLargeEdit(context.Background(), ed.revision, "新词", 0, 1)
	check(err)
	if found != start {
		t.Fatal("whole-document replacement did not use the unsaved revision")
	}
	snapshot := m.snapshotSession()
	data, err := json.Marshal(snapshot)
	check(err)
	if len(data) > 12<<10 || snapshot.Tabs[0].Source.Content != "" {
		t.Fatal("session includes viewport or original contents")
	}
	restored := newEditorApp()
	restored.restoreSession(snapshot)
	defer restored.active.largeText.close()
	again := openTestSession(t, restored)
	check(again.WaitFor(func(app.Snapshot) bool { return restored.active.largeText.editing != nil }, 3*time.Second))
	if !restored.active.modified() {
		t.Fatal("unsaved edit was not restored")
	}
	reopened := restored.active.largeText.editing.revision
	found, err = findLargeEdit(context.Background(), reopened, "新词", 0, 1)
	check(err)
	if found != start {
		t.Fatal("restored content lost the replacement")
	}
	m.saveTab(tab, false)
	check(session.WaitFor(func(app.Snapshot) bool { return tab.largeText.saving == nil }, 3*time.Second))
	if m.showError || tab.modified() || len(tab.snapshotLargeEdit(m.dataDirectory).Changes) != 0 {
		t.Fatalf("save did not mark the revision clean, error=%s", m.errorText)
	}
	tab.undoLargeEdit(false)
	draft := tab.snapshotLargeEdit(m.dataDirectory)
	check(os.WriteFile(path, []byte("different original\n"), 0600))
	conflict := newEditorApp()
	conflict.restoreSession(m.snapshotSession())
	defer conflict.active.largeText.close()
	conflictSession := openTestSession(t, conflict)
	check(conflictSession.WaitFor(func(app.Snapshot) bool {
		return strings.Contains(conflict.active.largeText.problem, "原文件已变化")
	}, 3*time.Second))
	if conflict.active.largeText.editing != nil || len(draft.Changes) == 0 || len(conflict.active.snapshotLargeEdit(conflict.dataDirectory).Changes) != len(draft.Changes) {
		t.Fatal("conflicting recovery lost data or applied stale byte coordinates")
	}
}

func TestLargeEditSaveKeepsLaterChangesDirty(t *testing.T) {
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(t.TempDir(), "save.out")
	check(os.WriteFile(path, []byte("原文\r\n"), 0600))
	page, err := readLargeTextPage(path, 0, -1, "", "")
	check(err)
	m := newEditorApp()
	tab := m.addTab(document{path: path}, "save")
	tab.startLargeText(page)
	defer tab.largeText.close()
	s := openTestSession(t, m)
	check(s.ClickLabel("button:打开完整编辑"))
	check(s.WaitFor(func(app.Snapshot) bool { return tab.hasLargeEdit() }, 3*time.Second))
	edit := tab.largeText.editing
	tab.handleLargeEditText(window.TextEvent{Kind: window.TextInsert, Text: "甲"})
	m.saveTab(tab, false)
	first := edit.revision
	if tab.largeText.saving == nil || tab.largeText.savingRevision != first {
		t.Fatal("save did not capture the current revision")
	}
	tab.handleLargeEditText(window.TextEvent{Kind: window.TextInsert, Text: "乙"})
	later := edit.revision
	if later == first {
		t.Fatal("typing was blocked during a regular save")
	}
	check(s.WaitFor(func(app.Snapshot) bool { return tab.largeText.saving == nil }, 3*time.Second))
	data, err := os.ReadFile(path)
	check(err)
	if m.showError || string(data) != "甲原文\r\n" || edit.saved != first || edit.revision != later || !tab.modified() {
		t.Fatalf("first save lost its snapshot or later edit: disk %q, error %q", data, m.errorText)
	}
	draft := tab.snapshotLargeEdit(m.dataDirectory)
	if len(draft.Changes) != 1 || draft.Changes[0].Text != "乙" || draft.BaseHash != tab.doc.diskHash {
		t.Fatalf("draft is not based on the saved revision: %+v", draft)
	}
	tab.undoLargeEdit(false)
	if edit.revision != first || tab.modified() {
		t.Fatal("undo did not return to the saved revision")
	}
	tab.undoLargeEdit(true)
	m.saveTab(tab, false)
	check(s.WaitFor(func(app.Snapshot) bool { return tab.largeText.saving == nil }, 3*time.Second))
	data, err = os.ReadFile(path)
	check(err)
	if m.showError || string(data) != "甲乙原文\r\n" || tab.modified() {
		t.Fatalf("second save missed the remaining changes: disk %q, error %q", data, m.errorText)
	}
}

func TestLargeEditHorizontalScrollAcrossLongLine(t *testing.T) {
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(t.TempDir(), "long.json")
	raw := `{"value":"` + strings.Repeat("a中文", largeEditWindowBytes/2) + "\"}\r\nend"
	check(os.WriteFile(path, []byte(raw), 0600))
	page, err := readLargeTextPage(path, 0, -1, "", "")
	check(err)
	m := newEditorApp()
	tab := m.addTab(document{path: path}, "long")
	tab.startLargeText(page)
	defer tab.largeText.close()
	s := openTestSession(t, m)
	check(s.Resize(1060, 650))
	check(s.ClickLabel("button:打开完整编辑"))
	check(s.WaitFor(func(app.Snapshot) bool { return tab.hasLargeEdit() }, 3*time.Second))
	edit, code := tab.largeText.editing, &tab.source.view.Code
	position := largeEditPosition{anchor: 10, caret: 101}
	tab.moveLargeEdit(position, false)
	check(s.Frame())
	scroll := func(dx, dy float32, mods gfx.Modifiers) {
		t.Helper()
		check(s.Scroll(gfx.ScrollEvent{
			X: edit.bounds.X + 150, Y: edit.bounds.Y + 32,
			DeltaX: dx, DeltaY: dy, Precise: true, Modifiers: mods,
		}))
		check(s.Frame())
	}
	first := edit.viewport
	code.SetScrollX(code.MaxScrollX())
	at, _, ok := code.ScrollXOffset(0)
	if !ok {
		t.Fatal("test could not locate the horizontal edge")
	}
	scroll(100, 0, 0)
	next := edit.viewport
	if next.start <= first.start || next.end <= first.end || edit.position != position {
		t.Fatal("scrolling right did not advance the window or preserve the selection")
	}
	visible, _, ok := code.ScrollXOffset(0)
	advance := next.absolute(visible) - first.absolute(at)
	if !ok || advance <= 0 || advance > 512 {
		t.Fatalf("viewport transition jumped over visible text: %d bytes", advance)
	}
	if next.value != raw[next.start:next.end] || !utf8.ValidString(next.value) {
		t.Fatal("horizontal shift loaded the wrong byte range or split UTF-8")
	}
	code.SetScrollX(0)
	scroll(0, -100, gfx.ModifierShift)
	if edit.viewport.start >= next.start || edit.position != position || tab.modified() {
		t.Fatal("shift-wheel did not move back without editing the document")
	}
}

func TestLargeEditStreamsSessionDraft(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	path := filepath.Join(dir, "draft.out")
	const original = "original\r\n"
	if err := os.WriteFile(path, []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	largeStore, err := newLargeEditStorage()
	if err != nil {
		t.Fatal(err)
	}
	defer largeStore.close()
	loaded, err := loadLargeEdit(ctx, largeStore, path, "", 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	m := newEditorApp()
	store, err := openSessionStore(filepath.Join(dir, "session"))
	if err != nil {
		t.Fatal(err)
	}
	store.attach(m)
	tab := m.addTab(loaded.doc, "draft.out")
	tab.startLargeText(largeTextPage{})
	if err := tab.enterLargeEdit(loaded, loaded.revision, largeEditPosition{}, 0); err != nil {
		t.Fatal(err)
	}
	content := "xy" + strings.Repeat("拉😀\r\n", 130000)
	tab.replaceLargeEdit(0, 0, content, false)

	if err := store.save(); err != nil {
		t.Fatal(err)
	}
	sessionPath := filepath.Join(store.directory, "session.json")
	info, err := os.Stat(sessionPath)
	if err != nil {
		t.Fatal(err)
	}
	draft := tab.snapshotLargeEdit(store.directory)
	if info.Size() >= 16<<10 || draft.Patch == "" || len(draft.Changes) != 0 {
		t.Fatal("large draft contents were not streamed to a separate file")
	}
	saved, err := openSessionStore(store.directory)
	if err != nil {
		t.Fatal(err)
	}
	staged := saved.windows[0].active.largeText.editSession
	if staged == nil || staged.patchPath != draft.patchPath {
		t.Fatal("session did not bind the streamed draft")
	}

	verify := func(draft *largeEditSession) {
		t.Helper()
		opening, err := restoreLargeEditOpening(ctx, loaded, draft)
		if err != nil {
			t.Fatal(err)
		}
		r := opening.loaded.revision
		if r.size != int64(len(content)+len(original)) || r.breaks != 130001 {
			t.Fatalf("restored file has wrong size or line count")
		}
		at, err := r.lineStart(129999)
		if err != nil {
			t.Fatal(err)
		}
		tail, err := r.read(at, r.size)
		if err != nil || tail != "拉😀\r\n"+original {
			t.Fatal("streamed patch lost the last line")
		}
	}
	verify(staged)
	if err := os.WriteFile(staged.patchPath, []byte("invalid data"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := restoreLargeEditOpening(ctx, loaded, staged); err == nil {
		t.Fatal("accepted a corrupted streamed draft")
	}
}

func TestLargeEditReturnsToBrowsing(t *testing.T) {
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(t.TempDir(), "browse.out")
	original := strings.Repeat(strings.Repeat("日志内容 ", 20)+"\r\n", 1600) + "末行\r\n"
	check(os.WriteFile(path, []byte(original), 0600))
	page, err := readLargeTextPage(path, 0, -1, "", "")
	check(err)
	m := newEditorApp()
	tab := m.addTab(document{path: path}, "browse.out")
	tab.startLargeText(page)
	t.Cleanup(func() { tab.largeText.close() })
	s := openTestSession(t, m)
	hover := func(label string) gfx.Hit {
		t.Helper()
		hit, err := s.Locate("button:" + label)
		check(err)
		check(s.Move(hit.Bounds.X+hit.Bounds.Width/2, hit.Bounds.Y+hit.Bounds.Height/2))
		return hit
	}

	open := hover("打开完整编辑")
	hoverFill := m.theme.Muted
	hoverFill.Alpha *= .5
	filled := false
	for _, primitive := range s.Snapshot().Primitives {
		if primitive.Kind == app.RectanglePrimitive && primitive.Bounds.X == float32(math.Round(float64(open.Bounds.X))) &&
			primitive.Bounds.Right() == float32(math.Round(float64(open.Bounds.Right()))) &&
			primitive.Bounds.Y == open.Bounds.Y && primitive.Bounds.Height == open.Bounds.Height && primitive.Color == hoverFill {
			filled = true
			break
		}
	}
	if !filled {
		t.Fatal("open full editor had no hover background in the dark theme")
	}
	hover("到末尾")
	check(s.Wait(time.Second))
	if s.HasText("重新读取文件大小并跳到末尾") {
		t.Fatal("jump to end still showed its tooltip")
	}
	check(s.ClickLabel("button:到末尾"))
	last := largeTextPageCount(int64(len(original))) - 1
	check(s.WaitFor(func(app.Snapshot) bool { return tab.largeText.index == last }, 3*time.Second))
	check(s.ClickLabel("button:上一页"))
	check(s.WaitFor(func(app.Snapshot) bool { return tab.largeText.index == last-1 }, 3*time.Second))
	browsePage := tab.largeText.index

	startEdit := func() *os.File {
		t.Helper()
		check(s.ClickLabel("button:打开完整编辑"))
		check(s.WaitFor(func(app.Snapshot) bool { return tab.hasLargeEdit() }, 3*time.Second))
		return tab.largeText.editing.revision.store.file
	}
	assertBrowsing := func(scratch *os.File) {
		t.Helper()
		if m.active != tab || len(m.tabs) != 1 || !tab.readOnlyPreview() || !tab.source.readOnly ||
			tab.largeText.index != browsePage || tab.modified() || tab.source.input.CopyOverride {
			t.Fatal("exit did not restore the same tab as a read-only browsing page")
		}
		if _, err := scratch.ReadAt(make([]byte, 1), 0); !errors.Is(err, os.ErrClosed) {
			t.Fatalf("scratch file was not closed: %v", err)
		}
		if m.snapshotSession().Tabs[0].LargeEdit != nil {
			t.Fatal("browsing session would reopen in full edit mode")
		}
	}
	diskContents := func() string {
		t.Helper()
		data, err := os.ReadFile(path)
		check(err)
		return string(data)
	}

	scratch := startEdit()
	check(s.Keys(testPrimaryKeys("ctrl+home")))
	check(s.ClickLabel("button:退出完整编辑"))
	assertBrowsing(scratch)

	scratch = startEdit()
	check(s.Type("放弃这段"))
	check(s.ClickLabel("button:退出完整编辑"))
	check(s.ClickLabel("button:取消"))
	if !tab.hasLargeEdit() || !tab.modified() || diskContents() != original {
		t.Fatal("cancelling exit did not preserve unsaved changes in the editor")
	}
	check(s.ClickLabel("button:退出完整编辑"))
	check(s.ClickLabel("button:放弃修改"))
	assertBrowsing(scratch)
	if diskContents() != original {
		t.Fatal("discarding changes wrote to the original file")
	}

	scratch = startEdit()
	check(s.Type("保存这段"))
	check(s.ClickLabel("button:退出完整编辑"))
	check(s.ClickLabel("button:保存并继续"))
	check(s.WaitFor(func(app.Snapshot) bool { return !tab.hasLargeEdit() || m.showError }, 3*time.Second))
	if m.showError || !strings.Contains(diskContents(), "保存这段") {
		t.Fatalf("save and exit did not persist the edit: %s", m.errorText)
	}
	assertBrowsing(scratch)
}

func TestLargeEditTabAndLineCommands(t *testing.T) {
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(t.TempDir(), "commands.out")
	raw := "a\r\nb\nc"
	check(os.WriteFile(path, []byte(raw), 0600))
	page, err := readLargeTextPage(path, 0, -1, "", "")
	check(err)
	m := newEditorApp()
	tab := m.addTab(document{path: path}, "commands")
	tab.startLargeText(page)
	defer tab.largeText.close()
	s := openTestSession(t, m)
	check(s.ClickLabel("button:打开完整编辑"))
	check(s.WaitFor(func(app.Snapshot) bool { return tab.largeText.editing != nil }, 3*time.Second))
	read := func() string {
		t.Helper()
		revision := tab.largeText.editing.revision
		value, err := revision.read(0, revision.size)
		check(err)
		return value
	}
	check(s.Driver().Key(gfx.KeyTab, 0))
	if !tab.modified() || !strings.HasSuffix(read(), raw) {
		t.Fatal("Tab changed the visible copy instead of the full buffer")
	}
	tab.undoLargeEdit(false)
	check(m.revealTextLine(tab, 3))
	check(s.Frame())
	check(s.Driver().Key(gfx.KeyUp, gfx.ModifierAlt))
	if read() != "a\r\nc\nb" {
		t.Fatal("moving the last line changed the original mixed line endings")
	}
	_, err = s.Driver().ShortcutChord(testPrimary, 'd')
	check(err)
	if read() != "a\r\nc\nc\nb" {
		t.Fatal("duplicate line failed")
	}
	_, err = s.Driver().ShortcutChord(testPrimary, 'l')
	check(err)
	if read() != "a\r\nc\nb" {
		t.Fatal("delete line failed")
	}
}

package editor

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
)

func TestSessionRecoverOnlyDamagedDraft(t *testing.T) {
	for _, shared := range []bool{false, true} {
		dir := t.TempDir()
		check := func(err error) {
			t.Helper()
			if err != nil {
				t.Fatal(err)
			}
		}
		store, err := openSessionStore(dir)
		check(err)
		m := newEditorApp()
		store.attach(m)
		m.newDocument()
		a := m.active
		value := strings.Repeat("原文", 50000)
		a.source.replace(value)
		m.newDocument()
		m.active.source.replace("旧版本")
		check(store.save())
		if !shared {
			a.source.replace(value + "新")
		}
		m.active.source.replace("保留最新版")
		check(store.save())
		root := filepath.Join(dir, "session.json"+sessionTextSuffix)
		for name := range store.textFiles {
			check(os.WriteFile(filepath.Join(root, name), []byte("broken"), 0600))
		}
		restored, err := openSessionStore(dir)
		check(err)
		window := restored.windows[0]
		if !restored.recovered || len(window.tabs) != 2 || window.active.source.text.String() != "保留最新版" {
			t.Fatal("unrelated tab reverted")
		}
		current := window.tabs[0]
		if shared && (!strings.HasPrefix(current.displayName, "未恢复") || current.doc.path != "") {
			t.Fatal("missing recovery notice")
		}
		if !shared && current.source.text.String() != value {
			t.Fatal("backup did not follow the same draft")
		}
		check(restored.save())
		window.active.source.text.Insert("!")
		check(restored.save())
		files, err := filepath.Glob(filepath.Join(root, "*.recovery.json"))
		check(err)
		if len(files) != 1 {
			t.Fatal("original record not retained")
		}
		again, err := openSessionStore(dir)
		check(err)
		if again.recovered || again.windows[0].active.source.text.String() != window.active.source.text.String() {
			t.Fatal("repaired session did not persist")
		}
	}
}

func TestSessionMissingIndexAndInterruptedSnapshot(t *testing.T) {
	dir := t.TempDir()
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	store, err := openSessionStore(dir)
	check(err)
	m := newTestEditorWithDocument()
	store.attach(m)
	index := filepath.Join(dir, "session.json")
	value := strings.Repeat("正文\n", 50000)
	m.active.source.replace(value)
	check(store.save())
	m.active.source.replace(value + "2")
	check(store.save())
	for name := range store.textFiles {
		check(os.Remove(filepath.Join(index+sessionTextSuffix, name)))
	}
	// A layout-only change must repair the missing file before publishing the layout.
	m.filesSplit.Pos = 287
	check(store.save())
	reopened, err := openSessionStore(dir)
	check(err)
	if reopened.recovered || reopened.windows[0].active.source.text.String() != value+"2" {
		t.Fatal("unchanged source was not repaired")
	}
	for name := range store.textFiles {
		check(os.Remove(filepath.Join(index+sessionTextSuffix, name)))
	}
	m.active.source.replace(value + "3")
	check(store.save())
	check(os.Remove(index))
	backup, err := openSessionStore(dir)
	check(err)
	if !backup.recovered || backup.windows[0].active.source.text.String() != value {
		t.Fatal("a broken primary displaced the last valid backup")
	}
	check(backup.save())
	again, err := openSessionStore(dir)
	check(err)
	if again.recovered || again.windows[0].active.source.text.String() != value {
		t.Fatal("recovered session was not repaired on save")
	}
}

func TestSessionSharedBaseRecovery(t *testing.T) {
	dir := t.TempDir()
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(dir, "shared.txt")
	value := strings.Repeat("行\n", 70000)
	check(os.WriteFile(path, []byte(value), 0600))
	store, err := openSessionStore(dir)
	check(err)
	m := newEditorApp()
	store.attach(m)
	m.load(path)
	m.active.source.replace("first")
	check(store.save())
	m.active.source.replace("second")
	check(store.save())
	for name := range store.textFiles {
		check(os.Remove(filepath.Join(dir, "session.json"+sessionTextSuffix, name)))
	}
	restored, err := openSessionStore(dir)
	check(err)
	tab := restored.windows[0].active
	if restored.recovered || tab.doc.saved != value || tab.source.text.String() != "second" || !tab.modified() {
		t.Fatal("failed to reconstruct unchanged base or lost latest draft")
	}
	check(os.WriteFile(path, []byte("external"), 0600))
	detached, err := openSessionStore(dir)
	check(err)
	draft := detached.windows[0].active
	if !detached.recovered || draft.doc.path != "" || draft.source.text.String() != "second" || !draft.modified() {
		t.Fatal("the latest draft must remain available without a writable path")
	}
	check(restored.save())
	again, err := openSessionStore(dir)
	check(err)
	tab = again.windows[0].active
	if tab.doc.saved != value || tab.source.text.String() != "second" || again.windows[0].saveTab(tab, false) {
		t.Fatal("external changes were overwritten or draft not recovered")
	}
}

func TestSessionSmallDraftsStaySplitAcrossBudget(t *testing.T) {
	dir := t.TempDir()
	store, err := openSessionStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	m := newEditorApp()
	store.attach(m)
	for i := range 16 {
		m.newDocument()
		m.active.source.replace(strings.Repeat(string(rune('a'+i)), 128<<10))
	}
	if err := store.save(); err != nil {
		t.Fatal(err)
	}
	m.active.source.replace(strings.Repeat("小", 37000))
	if err := store.save(); err != nil {
		t.Fatal(err)
	}
	if len(store.textFiles) != 16 {
		t.Fatalf("repacked %d snapshots at the budget boundary", len(store.textFiles))
	}
	loaded, err := openSessionStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.windows[0].active.source.text.CommittedString() != m.active.source.text.CommittedString() {
		t.Fatal("smaller draft changed on restart")
	}
}

func TestSessionMediumDraftsRoundTrip(t *testing.T) {
	dir := t.TempDir()
	store, err := openSessionStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	m := newEditorApp()
	store.attach(m)
	const count = 12
	for i := range count {
		m.newDocument()
		m.active.source.replace(strings.Repeat(string(rune('a'+i)), 192<<10))
	}
	if err := store.save(); err != nil {
		t.Fatal(err)
	}
	if len(store.textFiles) != count {
		t.Fatalf("got %d snapshots", len(store.textFiles))
	}
	m.active.source.text.Insert("修改")
	if err := store.save(); err != nil {
		t.Fatal(err)
	}
	restored, err := openSessionStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(restored.windows) != 1 || len(restored.windows[0].tabs) != count {
		t.Fatal("missing drafts")
	}
	for i, tab := range restored.windows[0].tabs {
		if tab.source.text.CommittedString() != m.tabs[i].source.text.CommittedString() {
			t.Fatalf("draft %d changed", i)
		}
	}
}

func TestSessionTextFilesBackupAndPurge(t *testing.T) {
	dir := t.TempDir()
	store, err := openSessionStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	m := newEditorApp()
	store.attach(m)
	path := filepath.Join(dir, "example.txt")
	value := strings.Repeat("正文\n", 50000)
	tab := m.addTab(document{path: path, eol: "LF"}, "example.txt")
	save := func(content string) {
		tab.source.replace(content)
		if err := store.save(); err != nil {
			t.Fatal(err)
		}
	}
	save(value)
	save(value + "1")
	save(value + "2")
	root := filepath.Join(dir, "session.json"+sessionTextSuffix)
	files, err := os.ReadDir(root)
	if err != nil || len(files) != 2 {
		t.Fatal("expected only the current and backup texts", files, err)
	}
	reopened, err := openSessionStore(dir)
	if err != nil || reopened.windows[0].active.source.text.CommittedString() != value+"2" {
		t.Fatal("missing original lost draft", err)
	}
	for name := range store.textFiles {
		if err := os.WriteFile(filepath.Join(root, name), []byte("broken"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	reopened, err = openSessionStore(dir)
	if err != nil || !reopened.recovered || reopened.windows[0].active.source.text.CommittedString() != value+"1" {
		t.Fatal("backup not restored", err)
	}
	if err := purgeProtectedSessionFiles(dir, "session.json", path, store); err != nil {
		t.Fatal(err)
	}
	if files, err = os.ReadDir(root); err != nil || len(files) != 0 {
		t.Fatal("plaintext remained after protection", files, err)
	}
}

func TestSessionRestartKeepsDraftsAndLayout(t *testing.T) {
	directory := t.TempDir()
	path := filepath.Join(directory, "配置.json")
	content := "{\n\"list\":[\n" + strings.Repeat("{\"名称\":\"中文\"},\n", 79) + "{\"名称\":\"结束\"}\n]}"
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	store, err := openSessionStore(filepath.Join(directory, "data"))
	if err != nil {
		t.Fatal(err)
	}
	m := newEditorApp()
	store.attach(m)
	m.load(path)
	fileTab := m.active
	fileTab.source.replace(strings.Replace(content, "结束", "未保存", 1))
	m.togglePin(fileTab)
	m.setLightMode(true)
	m.showFiles = true
	m.showOutline = false
	m.outlineSplit.Ratio = 0.25
	m.filesSplit.Pos = 290
	m.windowFrame = gfx.Rect{X: 72, Y: 55, Width: 1200, Height: 780}
	m.maximized = true
	m.newDocument()
	draft := m.active
	draft.source.replace("未保存草稿 中文😀\n第二行")
	draft.source.text.SetSelection(text.Range{Start: 8, End: 2})
	draft.toggleWrap()
	m.newDocument()
	htmlTab := m.active
	htmlTab.name = "页面.html"
	htmlTab.source.replace("<html><body>草稿页面</body></html>")
	htmlTab.htmlMode = "预览"
	htmlTab.html.scroll = gfx.Point{Y: 422}
	m.activate(fileTab)
	s := openTestSession(t, m)
	fileTab.source.text.MoveTo(600, false)
	if err := s.Frame(); err != nil {
		t.Fatal(err)
	}
	fileTab.source.view.Code.SetScrollY(260)
	expectedScroll := fileTab.source.view.Code.ScrollY()
	fileTab.source.collapsed[3] = true
	allowed := false
	m.requestClose(func() { allowed = true })
	if !allowed || m.confirm {
		t.Fatal("exit did not save a draft snapshot")
	}
	disk, _ := os.ReadFile(path)
	if string(disk) != content {
		t.Fatal("snapshot wrote unsaved changes into original")
	}
	restored, err := openSessionStore(store.directory)
	if err != nil {
		t.Fatal(err)
	}
	if len(restored.windows) != 1 {
		t.Fatal("window not restored")
	}
	again := restored.windows[0]
	if len(again.tabs) != 3 || again.active != again.tabs[0] || !again.tabs[0].pinned || !again.light || !again.showFiles || again.showOutline || again.filesSplit.Pos != 290 || again.windowFrame != m.windowFrame || !again.maximized {
		t.Fatal("window or tab layout not restored")
	}
	if again.outlineSplit.Ratio != 0.25 || again.snapshotSession().OutlineRatio != 0.75 {
		t.Fatal("outline width did not round trip with the legacy editor ratio")
	}
	if again.tabs[0].source.text.String() != fileTab.source.text.String() || !again.tabs[0].modified() || again.tabs[1].source.text.String() != draft.source.text.String() || again.tabs[1].source.text.Caret() != 2 || !again.tabs[1].source.view.Snapshot.Wrap {
		t.Fatal("draft or selection missing")
	}
	if again.tabs[2].htmlMode != "预览" || again.tabs[2].html.scroll.Y != 422 {
		t.Fatal("HTML view state missing")
	}
	recoveredSession := openTestSession(t, again)
	if err := recoveredSession.Frame(); err != nil {
		t.Fatal(err)
	}
	if again.active.source.view.Code.ScrollY() != expectedScroll || !again.active.source.collapsed[3] {
		t.Fatalf("scroll/fold missing: want=%g got=%g", expectedScroll, again.active.source.view.Code.ScrollY())
	}
	if len(restored.history) != 1 || restored.history[0].Path != path {
		t.Fatal("recent history missing")
	}
}

func TestSessionExternalChangesAndRecovery(t *testing.T) {
	directory := t.TempDir()
	store, _ := openSessionStore(filepath.Join(directory, "data"))
	m := newEditorApp()
	store.attach(m)
	paths := []string{filepath.Join(directory, "clean.txt"), filepath.Join(directory, "dirty.txt"), filepath.Join(directory, "missing.txt")}
	for _, path := range paths {
		if err := os.WriteFile(path, []byte("原文"), 0600); err != nil {
			t.Fatal(err)
		}
		m.load(path)
	}
	m.tabs[1].source.replace("我的未保存修改")
	if err := store.save(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(paths[0], []byte("磁盘新版本"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(paths[1], []byte("其他人的修改"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(paths[2]); err != nil {
		t.Fatal(err)
	}
	restored, err := openSessionStore(store.directory)
	if err != nil {
		t.Fatal(err)
	}
	again := restored.windows[0]
	again.activate(again.tabs[0])
	if again.tabs[0].source.text.String() != "磁盘新版本" || again.tabs[1].source.text.String() != "我的未保存修改" || again.tabs[2].source.text.String() != "原文" {
		t.Fatal("external/missing files lost contents")
	}
	if again.saveTab(again.tabs[1], false) {
		t.Fatal("external changes overwritten")
	}
	data, _ := os.ReadFile(paths[1])
	if string(data) != "其他人的修改" {
		t.Fatal("conflict changed disk")
	}
	again.showError = false
	if err := restored.save(); err != nil {
		t.Fatal(err)
	}
	sessionPath := filepath.Join(store.directory, "session.json")
	if err := os.WriteFile(sessionPath, []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	backup, err := openSessionStore(store.directory)
	if err != nil || len(backup.windows[0].tabs) != 3 {
		t.Fatalf("backup recovery: %v", err)
	}
	if err := os.WriteFile(sessionPath+".bak", []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := openSessionStore(store.directory); err == nil {
		t.Fatal("invalid sessions silently reset")
	}
}

func TestSessionWriteFailureAndGeneration(t *testing.T) {
	directory := t.TempDir()
	store, _ := openSessionStore(directory)
	m := newTestEditorWithDocument()
	store.attach(m)
	m.active.source.replace("旧快照")
	old, older := store.capture()
	m.active.source.replace("新快照")
	current, newer := store.capture()
	if err := store.write(current, newer); err != nil {
		t.Fatal(err)
	}
	if err := store.write(old, older); err != nil {
		t.Fatal(err)
	}
	recovered, err := openSessionStore(directory)
	if err != nil || recovered.windows[0].active.source.text.String() != "新快照" {
		t.Fatal("stale background snapshot replaced final snapshot")
	}
	blocked := filepath.Join(directory, "not-a-directory")
	if err := os.WriteFile(blocked, []byte("保留"), 0600); err != nil {
		t.Fatal(err)
	}
	store.directory = blocked
	m.active.source.replace("保存失败也要保留")
	allowed := false
	m.requestClose(func() { allowed = true })
	if allowed || !m.showError || m.active.source.text.String() != "保存失败也要保留" {
		t.Fatal("failed snapshot closed window or lost draft")
	}
	data, _ := os.ReadFile(blocked)
	if string(data) != "保留" {
		t.Fatal("failed snapshot damaged existing file")
	}
}

func TestSessionLayoutWritesWithoutRewritingDraft(t *testing.T) {
	store, err := openSessionStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	m := newTestEditorWithDocument()
	store.attach(m)
	const draft = "草稿内容"
	m.active.source.replace(draft)
	if err := store.save(); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(store.directory, "session.json")
	before, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	m.active.source.text.MoveTo(2, false)
	m.filesSplit.Pos = 314
	if err := store.save(); err != nil {
		t.Fatal(err)
	}
	if !sessionFileUnchanged(path, before) {
		t.Fatal("layout change rewrote the complete session")
	}
	reopened, err := openSessionStore(store.directory)
	if err != nil {
		t.Fatal(err)
	}
	tab := reopened.windows[0].active
	if tab.source.text.CommittedString() != draft || tab.source.text.Caret() != 2 || reopened.windows[0].filesSplit.Pos != 314 {
		t.Fatal("layout or draft did not survive a restart")
	}
	layout, err := os.ReadFile(path + sessionLayoutSuffix)
	if err != nil || bytes.Contains(layout, []byte(draft)) {
		t.Fatal("layout should only contain positions", err)
	}
	m.active.source.replace("新的草稿")
	m.filesSplit.Pos = 350
	if err := store.save(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path + sessionLayoutSuffix); !os.IsNotExist(err) {
		t.Fatal("obsolete layout survived the complete session write", err)
	}
	for _, stale := range [][]byte{layout, layout[:len(layout)/2]} {
		if err := os.WriteFile(path+sessionLayoutSuffix, stale, 0600); err != nil {
			t.Fatal(err)
		}
		reopened, err := openSessionStore(store.directory)
		if err != nil || reopened.windows[0].filesSplit.Pos != 350 || reopened.windows[0].active.source.text.CommittedString() != "新的草稿" {
			t.Fatal("stale or truncated layout affected the new session", err)
		}
	}
}

func TestSessionIMEAndExplicitClose(t *testing.T) {
	store, _ := openSessionStore(t.TempDir())
	m := newTestEditorWithDocument()
	store.attach(m)
	m.active.source.replace("已提交中文")
	s := openTestSession(t, m)
	if err := s.Compose("pinyin"); err != nil {
		t.Fatal(err)
	}
	if err := store.save(); err != nil {
		t.Fatal(err)
	}
	if _, ok := m.active.source.text.Composition(); !ok {
		t.Fatal("snapshot canceled active IME")
	}
	restored, err := openSessionStore(store.directory)
	if err != nil || restored.windows[0].active.source.text.String() != "已提交中文" {
		t.Fatal("uncommitted pinyin saved")
	}
	m.active.source.text.CancelComposition()
	m.closeTab(m.active)
	if err := s.Frame(); err != nil {
		t.Fatal(err)
	}
	if err := s.ClickLabel("放弃修改"); err != nil {
		t.Fatal(err)
	}
	if err := store.save(); err != nil {
		t.Fatal(err)
	}
	restored, err = openSessionStore(store.directory)
	if err != nil || len(restored.windows[0].tabs) != 0 || restored.windows[0].active != nil {
		t.Fatal("explicitly closed draft or implicit blank tab restored")
	}
}

func TestRecentHistoryOpenRemoveAndPersist(t *testing.T) {
	directory := t.TempDir()
	store, _ := openSessionStore(filepath.Join(directory, "data"))
	m := newEditorApp()
	store.attach(m)
	older := []string{filepath.Join(directory, "较早.json"), filepath.Join(directory, "配置.xml")}
	for _, path := range older {
		if err := os.WriteFile(path, []byte("历史内容"), 0600); err != nil {
			t.Fatal(err)
		}
		m.rememberPath(path, false)
	}
	a, b := filepath.Join(directory, "甲.txt"), filepath.Join(directory, "乙.txt")
	for _, path := range []string{a, b} {
		if err := os.WriteFile(path, []byte("历史内容"), 0600); err != nil {
			t.Fatal(err)
		}
		m.load(path)
	}
	m.load(a)
	if len(store.history) != 4 || store.history[0].Path != a {
		t.Fatal("history not deduplicated or ordered")
	}
	m.addProjects(directory)
	loadProjectFixture(t, m)
	if !store.history[0].Directory {
		t.Fatal("folder not remembered")
	}
	s := openTestSession(t, m)
	if err := s.DoubleClickLabel("双击新建"); err != nil {
		t.Fatal(err)
	}
	quickFiles := []string{}
	for _, hit := range s.Snapshot().Hits {
		if strings.HasPrefix(hit.Label, "最近文件 ") {
			quickFiles = append(quickFiles, strings.TrimPrefix(hit.Label, "最近文件 "))
		}
	}
	if len(quickFiles) != 3 || quickFiles[0] != a || quickFiles[1] != b || quickFiles[2] != older[1] {
		t.Fatalf("empty tab recent files: %v", quickFiles)
	}
	for _, label := range []string{"最近打开文件", "关闭历史", "最近文件 " + b} {
		if err := s.ClickLabel(label); err != nil {
			t.Fatal(err)
		}
	}
	if m.active.doc.path != b || len(m.tabs) != 3 {
		t.Fatal("quick recent file did not reuse open tab")
	}
	if err := s.DoubleClickLabel("双击新建"); err != nil {
		t.Fatal(err)
	}
	if err := s.Compose("zhongwen"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Locate("最近打开文件"); err == nil {
		t.Fatal("recent card covers IME composition")
	}
	if err := s.Type("中文草稿"); err != nil {
		t.Fatal(err)
	}
	if m.active.source.text.String() != "中文草稿" {
		t.Fatal("recent card lost first Chinese input")
	}
	if _, err := s.Locate("最近打开文件"); err == nil {
		t.Fatal("recent card covers nonempty document")
	}
	for _, label := range []string{"主菜单", "menuitem:文件与标签", "最近打开…", "打开历史 " + b} {
		if err := s.ClickLabel(label); err != nil {
			t.Fatal(err)
		}
	}
	if m.active.doc.path != b || m.showHistory {
		t.Fatal("history did not open file")
	}
	for _, label := range []string{"主菜单", "menuitem:文件与标签", "最近打开…", "移除历史 " + a, "关闭历史"} {
		if err := s.ClickLabel(label); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.save(); err != nil {
		t.Fatal(err)
	}
	restored, err := openSessionStore(store.directory)
	if err != nil || len(restored.history) != 4 {
		t.Fatal("history removal not persisted")
	}
	m.showHistory = true
	if err := s.Frame(); err != nil {
		t.Fatal(err)
	}
	if err := s.ClickLabel("清空打开历史"); err != nil {
		t.Fatal(err)
	}
	if err := s.ClickLabel("关闭历史"); err != nil {
		t.Fatal(err)
	}
	m.newDocument()
	if err := s.Frame(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Locate("最近打开文件"); err != nil {
		t.Fatal(err)
	}
	for _, hit := range s.Snapshot().Hits {
		if strings.HasPrefix(hit.Label, "最近文件 ") {
			t.Fatal("cleared history still shown in empty tab")
		}
	}
	if err := store.save(); err != nil {
		t.Fatal(err)
	}
	restored, err = openSessionStore(store.directory)
	if err != nil || len(restored.history) != 0 {
		t.Fatal("clear history not persisted")
	}
}

func TestSessionDirectoryLock(t *testing.T) {
	path := t.TempDir()
	release, err := lockSessionDirectory(path)
	if err != nil {
		t.Fatal(err)
	}
	if second, err := lockSessionDirectory(path); err == nil {
		second()
		t.Fatal("two processes could write same session")
	}
	release()
	release, err = lockSessionDirectory(path)
	if err != nil {
		t.Fatal(err)
	}
	release()
}

func TestPreviewHTMLKeepsRelativeResources(t *testing.T) {
	original, rootURL := htmlPreviewFixture(t)
	source := `<!doctype html><!-- <head>fake --><html><head><script>const example="<base href='fake/'>"</script></head><body><img src="图.png"></body></html>`
	output := previewHTML(source, original)
	if !strings.Contains(output, `<head><meta charset="utf-8"><base href="`+rootURL+`%E9%A1%B9%E7%9B%AE%20%E4%B8%AD%E6%96%87/page.html">`) || !strings.Contains(output, `<img src="图.png">`) || !strings.Contains(output, `const example="<base href='fake/'>"`) {
		t.Fatal(output)
	}
	withBase := previewHTML(`<head><base href="../assets/"></head>`, original)
	if !strings.Contains(withBase, `<base href="`+rootURL+`assets/">`) || strings.Count(withBase, `<base href=`) != 1 {
		t.Fatal(withBase)
	}
	if !strings.Contains(previewHTML("<h1>中文</h1>", ""), `<meta charset="utf-8">`) {
		t.Fatal("new HTML charset missing")
	}
	if bytes.Equal([]byte(source), []byte(output)) {
		t.Fatal("preview fixture did not exercise preparation")
	}
}

func TestSessionInactiveTabsAcrossRepeatedRestarts(t *testing.T) {
	directory := t.TempDir()
	project := filepath.Join(directory, "project")
	child := filepath.Join(project, "child")
	if err := os.MkdirAll(child, 0700); err != nil {
		t.Fatal(err)
	}
	imagePath := filepath.Join(project, "image.png")
	if err := os.WriteFile(imagePath, applicationIconPNG, 0600); err != nil {
		t.Fatal(err)
	}
	store, _ := openSessionStore(filepath.Join(directory, "data"))
	m := newTestEditorWithDocument()
	store.attach(m)
	m.addProjects(project)
	loadProjectFixture(t, m)
	if err := m.workspace.toggle(m.workspace.roots[0].children[0]); err != nil {
		t.Fatal(err)
	}
	m.active.name = "草稿.md"
	m.active.source.replace("# 标题\n\n" + strings.Repeat("中文段落\n\n", 80))
	m.active.markdownMode = "分屏"
	m.active.markdown.Offset = 270
	m.active.outlineCollapsed[0] = true
	scroll := gfx.Point{Y: 210}
	m.active.source.restoreScroll = &scroll
	m.active.openSearch()
	m.active.search.query.Insert("中文")
	m.active.search.bounds = gfx.Rect{X: 72, Y: 64, Width: 600, Height: 260}
	m.load(imagePath)
	m.active.picture.zoom = 2
	m.active.picture.pan = gfx.Point{X: 31, Y: 21}
	second := newTestEditorWithDocument()
	store.attach(second)
	second.active.source.replace("第二个窗口的草稿")
	for i := 0; i < 3; i++ {
		if err := store.save(); err != nil {
			t.Fatal(err)
		}
		var err error
		store, err = openSessionStore(store.directory)
		if err != nil {
			t.Fatal(err)
		}
	}
	again := store.windows[0]
	tab := again.tabs[0]
	if len(store.windows) != 2 || store.windows[1].active.source.text.String() != "第二个窗口的草稿" {
		t.Fatal("multiple windows not restored")
	}
	if tab.source.restoreScroll == nil || tab.source.restoreScroll.Y != 210 || tab.markdown.Offset != 270 || !tab.outlineCollapsed[0] || !tab.search.open || tab.search.query.String() != "中文" || tab.search.bounds.X != 72 {
		t.Fatal("inactive view state lost across restarts")
	}
	loadProjectFixture(t, again)
	if again.workspace == nil || !again.workspace.roots[0].children[0].expanded || again.active.picture.zoom != 2 || again.active.picture.pan.X != 31 {
		t.Fatal("folder or image view state not restored")
	}
	if err := os.Remove(imagePath); err != nil {
		t.Fatal(err)
	}
	missing, err := openSessionStore(store.directory)
	if err != nil || missing.windows[0].active.picture.errorText == "" {
		t.Fatalf("missing image recovery: %v", err)
	}
	session := openTestSession(t, missing.windows[0])
	if err := session.Frame(); err != nil {
		t.Fatal(err)
	}
}

func TestSessionDefersCleanTextUntilNeeded(t *testing.T) {
	dir := t.TempDir()
	plain := filepath.Join(dir, "background.txt")
	large := filepath.Join(dir, "background.log")
	draft := filepath.Join(dir, "draft.txt")
	write := func(path, value string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(value), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(plain, "old")
	write(large, "old page\r\n")
	write(draft, "on disk")
	pageIndex := int64(0)
	state := windowSession{Active: 0, Tabs: []tabSession{
		{Name: "active", Source: paneSession{Content: "active"}},
		{Name: "background", Path: plain, Source: paneSession{Content: "session copy", Caret: 3, Selection: text.Range{Start: 3, End: 3}}, SavedMatchesSource: true, Pinned: true},
		{Name: "background.log", Path: large, LargeTextPage: &pageIndex},
		{Name: "draft", Path: draft, Saved: "on disk", Source: paneSession{Content: "unsaved"}},
	}}
	m := newEditorApp()
	m.restoreSession(state)
	background, log, unsaved := m.tabs[1], m.tabs[2], m.tabs[3]
	if m.active != m.tabs[0] || background.pendingText == nil || background.source.text.String() != "" ||
		log.pendingText == nil || log.largeText.file != nil || !unsaved.modified() || unsaved.source.text.String() != "unsaved" {
		t.Fatal("restore opened a clean background file or skipped a draft")
	}
	snapshot := m.snapshotSession()
	if snapshot.Tabs[1].Source.Content != "session copy" || !snapshot.Tabs[1].SavedMatchesSource || !snapshot.Tabs[1].Pinned ||
		snapshot.Tabs[2].LargeTextPage == nil {
		t.Fatal("pending files lost their saved metadata")
	}
	write(plain, "current text")
	write(large, "current page\r\n")
	m.activate(background)
	if background.pendingText != nil || background.source.text.String() != "current text" || background.source.text.Caret() != 3 || background.modified() {
		t.Fatal("activating the tab did not restore the current document and its caret")
	}
	m.activate(log)
	if log.pendingText != nil || log.largeText.file == nil || !strings.Contains(log.source.text.String(), "current page") {
		t.Fatal("activating the large file did not load its latest page")
	}
	m.restoreSession(snapshot)
	m.openEditorSplit(m.active)
	if split := m.editorSplit; split == nil || split.right != m.tabs[1] || split.right.source.text.String() != "current text" {
		t.Fatal("the right split did not load its background file")
	}
	m.editorSplit = nil
	if err := os.Remove(plain); err != nil {
		t.Fatal(err)
	}
	m.restoreSession(snapshot)
	m.activate(m.tabs[1])
	if m.active.source.text.String() != "session copy" || m.active.modified() {
		t.Fatal("missing file did not retain its backup text")
	}
}

func TestLegacyHeapDumpTabRestoresBinaryPreview(t *testing.T) {
	path := filepath.Join(t.TempDir(), "heap.hprof")
	if err := os.WriteFile(path, []byte("JAVA PROFILE 1.0.2"), 0600); err != nil {
		t.Fatal(err)
	}
	page := int64(0)
	m := newEditorApp()
	m.restoreSession(windowSession{Tabs: []tabSession{{Name: filepath.Base(path), Path: path, LargeTextPage: &page}}})
	if m.active.largeText != nil || m.active.preview == nil || m.active.preview.kind != heapDumpPreviewKind ||
		!strings.Contains(m.active.preview.binary.page.value, "JAVA PROFILE 1.0") {
		t.Fatal("restored heap dump did not use the binary viewer")
	}
}

func TestLegacySessionRestoresImportedWindowsIntoTheMainWindow(t *testing.T) {
	directory := t.TempDir()
	path := filepath.Join(directory, "shared.txt")
	if err := os.WriteFile(path, []byte("on disk"), 0600); err != nil {
		t.Fatal(err)
	}
	first := newEditorApp()
	first.load(path)
	other := newEditorApp()
	other.load(path)
	other.active.source.replace("uncommitted text from the backup")
	other.newTabGroup(other.active)
	other.addProjects(directory)
	other.ai.draft = "unfinished question"
	other.ai.attachments = []aiAttachment{{tabID: other.active.id}}
	saved := savedSession{
		Version: editorSessionVersion, Windows: []windowSession{first.snapshotSession(), other.snapshotSession()},
	}
	data, err := json.Marshal(saved)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(directory, "session.json"), data, 0600); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		store, err := openSessionStore(directory)
		if err != nil {
			t.Fatal(err)
		}
		if len(store.windows) != 1 {
			t.Fatalf("opening the legacy session showed %d windows", len(store.windows))
		}
		main := store.windows[0]
		if len(main.tabs) != 2 || main.active.doc.path != path || main.active.source.text.String() != "on disk" ||
			main.tabs[1].doc.path != "" || main.tabs[1].source.text.String() != "uncommitted text from the backup" ||
			!main.tabs[1].modified() || main.tabs[1].group == nil || main.workspace.project(directory) == nil {
			t.Fatal("merging the session changed the active file or lost the backup draft, group, or project")
		}
		if len(main.ai.history) != 1 || main.ai.history[0].draft != "unfinished question" ||
			len(main.ai.history[0].attachments) != 1 || main.ai.history[0].attachments[0].tabID != main.tabs[1].id {
			t.Fatal("the merged window's AI draft lost its link to the recovered tab")
		}
		if err := store.save(); err != nil {
			t.Fatal(err)
		}
	}
}

func TestDesktopClosesOnlyRequestedWindowAndPersistsRemainingSession(t *testing.T) {
	store, err := openSessionStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	desktop := &editorDesktop{store: store, preferences: applicationPreferences{ExitOnClose: true}}
	for _, text := range []string{"keep this window", "close this window"} {
		window := newTestEditorWithDocument()
		window.active.source.replace(text)
		store.attach(window)
		window.desktop = desktop
	}

	first, second := store.windows[0], store.windows[1]
	closed := false
	closeSecond := func() {
		closed = true
		second.releaseWindowState()
	}
	desktop.close(second, closeSecond)
	if !second.confirm || closed {
		t.Fatal("closing a window with a draft did not ask for confirmation")
	}
	second.clearSaveConfirmation()
	if len(store.windows) != 2 || second.active.source.text.String() != "close this window" {
		t.Fatal("canceling the close changed the session")
	}

	desktop.close(second, closeSecond)
	second.finishSaveConfirmation()
	if !closed || desktop.exiting || len(store.windows) != 1 || store.windows[0] != first || first.windowClosed {
		t.Fatal("closing one window also closed the application or the other window")
	}
	reopened, err := openSessionStore(store.directory)
	if err != nil {
		t.Fatal(err)
	}
	if len(reopened.windows) != 1 || reopened.windows[0].active.source.text.String() != "keep this window" {
		t.Fatal("opening the saved session brought back a window the user closed")
	}
}

func TestDesktopKeepsEditorSessionWhenIDEStaysOpen(t *testing.T) {
	directory := t.TempDir()
	store, err := openSessionStore(directory)
	if err != nil {
		t.Fatal(err)
	}
	window := newTestEditorWithDocument()
	window.active.source.replace("unsaved text in the editor window")
	store.attach(window)
	ideStore := &sessionStore{directory: directory, fileName: ideSessionFile}
	ide := newIDEEditorApp()
	ideStore.attach(ide)
	store.windows = append(store.windows, ide)
	desktop := &editorDesktop{store: store, ide: ide, preferences: applicationPreferences{ExitOnClose: true}}
	window.desktop, ide.desktop = desktop, desktop

	desktop.close(window, window.releaseWindowState)
	if !window.windowClosed || desktop.exiting || len(store.windows) != 1 || store.windows[0] != ide || !desktop.textSessionDeferred {
		t.Fatal("closing the last ordinary editor must leave IDE open and defer the ordinary session")
	}
	reopened, err := openSessionStore(directory)
	if err != nil {
		t.Fatal(err)
	}
	if len(reopened.windows) != 1 || reopened.windows[0].active == nil ||
		reopened.windows[0].active.source.text.String() != "unsaved text in the editor window" || !reopened.windows[0].active.modified() {
		t.Fatal("closing the ordinary editor lost its unsaved draft")
	}
}

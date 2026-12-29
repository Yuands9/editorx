package editor

import (
	"archive/zip"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
)

func TestMarkdownSaveAsCopiesLocalImages(t *testing.T) {
	root := t.TempDir()
	from, to := filepath.Join(root, "来源"), filepath.Join(root, "副本")
	workflowCheck(t, os.MkdirAll(filepath.Join(from, "assets"), 0700))
	workflowCheck(t, os.Mkdir(to, 0700))
	source, target := filepath.Join(from, "笔记.md"), filepath.Join(to, "副本.md")
	const value = "# Title\n\n![][photo]\n\n[photo]: assets/图.png\n\n<img src='assets/图.png'>\n"
	picture := filepath.Join(from, "assets", "图.png")
	workflowCheck(t, os.WriteFile(source, []byte(value), 0600))
	workflowCheck(t, os.WriteFile(picture, []byte("original image"), 0600))
	m := newEditorApp()
	m.load(source)
	session := openTestSession(t, m)
	open := func() {
		workflowCheck(t, session.Driver().QueueSaveFile(target, nil))
		workflowCheck(t, session.Keys(testPrimaryKeys("ctrl+shift+s")))
		workflowCheck(t, session.WaitFor(func(app.Snapshot) bool {
			return m.markdownSaveAs != nil && m.markdownSaveAs.wait == nil
		}, 3*time.Second))
	}
	open()
	workflowCheck(t, session.Keys("escape"))
	if _, err := os.Stat(target); !os.IsNotExist(err) || m.active.doc.path != source {
		t.Fatal("cancelling Save As changed the source or destination")
	}
	open()
	if len(m.markdownSaveAs.plan.files) != 1 {
		t.Fatal("reference and HTML image were not deduplicated")
	}
	workflowCheck(t, session.ClickLabel("复制图片并保存"))
	workflowCheck(t, session.WaitFor(func(app.Snapshot) bool { return m.active.doc.path == target }, 3*time.Second))
	for _, path := range []string{picture, filepath.Join(to, "assets", "图.png")} {
		data, err := os.ReadFile(path)
		workflowCheck(t, err)
		if string(data) != "original image" {
			t.Fatal("original or copied image changed")
		}
	}
	for _, path := range []string{source, target} {
		data, err := os.ReadFile(path)
		workflowCheck(t, err)
		if string(data) != value {
			t.Fatal("Save As changed the relative document references")
		}
	}
}

func TestMarkdownSaveAsPreservesConflictingAssets(t *testing.T) {
	from, to := t.TempDir(), t.TempDir()
	for _, name := range []string{"one.png", "two.png"} {
		workflowCheck(t, os.WriteFile(filepath.Join(from, name), []byte("source"), 0600))
	}
	conflict := filepath.Join(to, "two.png")
	workflowCheck(t, os.WriteFile(conflict, []byte("destination"), 0600))
	plan, err := planMarkdownImageCopies(context.Background(), "![](one.png)\n\n![](two.png)",
		filepath.Join(from, "source.md"), filepath.Join(to, "copy.md"), from, to)
	workflowCheck(t, err)
	if len(plan.files) != 2 || plan.copy(context.Background()) == nil {
		t.Fatal("copy did not reject a different file at the selected destination")
	}
	data, err := os.ReadFile(conflict)
	workflowCheck(t, err)
	_, partial := os.Stat(filepath.Join(to, "one.png"))
	if string(data) != "destination" || !os.IsNotExist(partial) {
		t.Fatal("the failed preflight changed the destination")
	}
}

func TestSearchResultsPauseWhenCollapsed(t *testing.T) {
	m := newEditorApp()
	tab := m.addTab(document{saved: "hit 中文\n", eol: "LF"}, "sample.txt")
	s := openTestSession(t, m)
	openSearchForTest(t, s, "hit")
	workflowCheck(t, s.ClickLabel("查找当前文档全部"))
	workflowCheck(t, s.ClickLabel("收起搜索结果"))
	tab.source.replace("new text")
	workflowCheck(t, s.Driver().Advance(time.Second))
	workflowCheck(t, s.Frame())
	if !m.results.panelCollapsed || m.results.total != 1 || m.results.groups[0].source != "hit 中文\n" {
		t.Fatal("a hidden panel refreshed on input")
	}
	workflowCheck(t, s.ClickLabel("展开搜索结果"))
	if m.results.total != 0 || m.results.groups[0].source != "new text" {
		t.Fatal("reopening did not catch up")
	}
}

func TestRecoveryCleanupIsolatesDamagedReceipt(t *testing.T) {
	dir := t.TempDir()
	store, err := openSessionStore(dir)
	workflowCheck(t, err)
	m := newEditorApp()
	store.attach(m)
	tab := m.addTab(document{eol: "LF"}, "draft.md")
	folder := filepath.Join(dir, "session.json.texts")
	owner := strings.Repeat("a", 64)
	digest := strings.Repeat("d", 64)
	receipt := filepath.Join(folder, owner+"-"+digest+".recovery.json")
	possibleBody := filepath.Join(folder, owner+"-"+digest+".gz")
	for _, revision := range []string{"1", "2", "3", "4"} {
		tab.source.replace(revision + strings.Repeat("实际草稿内容\n", 16000))
		workflowCheck(t, store.save())
		if revision == "1" {
			workflowCheck(t, os.WriteFile(receipt, []byte("{bad"), 0600))
			workflowCheck(t, os.WriteFile(possibleBody, []byte("keep this recovery candidate"), 0600))
		}
	}
	files, err := filepath.Glob(filepath.Join(folder, "*.gz"))
	workflowCheck(t, err)
	if len(files) != 3 {
		t.Fatalf("expected current, backup, and the damaged owner's candidate; got %d", len(files))
	}
	_, err = os.Stat(possibleBody)
	workflowCheck(t, err)
	scan, err := scanEditorStorageDirectory(context.Background(), dir, false, "")
	workflowCheck(t, err)
	if len(scan.recoveries) != 1 || !scan.recoveries[0].damaged {
		t.Fatal("damaged receipt was not listed")
	}
	out := filepath.Join(dir, "export.zip")
	workflowCheck(t, scan.recoveries[0].export(out))
	archive, err := zip.OpenReader(out)
	workflowCheck(t, err)
	defer archive.Close()
	if len(archive.File) != 1 || archive.File[0].Name != filepath.Base(receipt) {
		t.Fatal("damaged export did not retain the original receipt")
	}
}

func TestRecentSameNameFindAndOpenByKeyboard(t *testing.T) {
	store, err := openSessionStore(t.TempDir())
	workflowCheck(t, err)
	m := newEditorApp()
	store.attach(m)
	shared := filepath.Join(store.directory, strings.Repeat("共同目录", 15))
	var target string
	for _, project := range []string{"支付平台", "退款服务", "配置模板"} {
		path := filepath.Join(shared, project, "src", "main", "resources", "application.yml")
		workflowCheck(t, os.MkdirAll(filepath.Dir(path), 0700))
		workflowCheck(t, os.WriteFile(path, []byte(project), 0600))
		m.rememberPath(path, false)
		if project == "退款服务" {
			target = path
		}
	}
	s := openTestSession(t, m)
	workflowCheck(t, s.Resize(900, 560))
	workflowCheck(t, s.ClickLabel("最近打开文件"))
	for _, project := range []string{"支付平台", "退款服务", "配置模板"} {
		if !s.HasText(project + " · application.yml") {
			t.Fatal("missing distinguishable recent file", project)
		}
	}
	workflowCheck(t, s.Type("退款服务"))
	workflowCheck(t, s.Keys("enter"))
	if m.active == nil || m.active.doc.path != target || m.showHistory {
		t.Fatal("filter and Enter did not open the intended file")
	}
}

func TestTabManagerPreservesCurrentDirtyAndPinnedTabs(t *testing.T) {
	m := newEditorApp()
	makeTab := func(name string) *editorTab {
		return m.addTab(document{path: filepath.Join(t.TempDir(), name), saved: "saved", eol: "LF"}, name)
	}
	saved, pinned, draft, current, other := makeTab("saved.txt"), makeTab("pinned.txt"), makeTab("draft.txt"), makeTab("current.txt"), makeTab("other.txt")
	group := &tabGroup{ID: 1, Name: "配置"}
	saved.group, draft.group, current.group = group, group, group
	pinned.pinned = true
	m.tabs = []*editorTab{pinned, saved, draft, current, other}
	draft.source.replace("unsaved changes")
	m.activate(current)
	s := openTestSession(t, m)
	workflowCheck(t, s.Keys(testPrimaryKeys("ctrl+alt+p")))
	if m.palette.matches[0].tabID != current.id || m.palette.matches[1].tabID != other.id {
		t.Fatal("tab list did not order by last activation")
	}
	m.palette.tabGroup, m.palette.dirty = group.ID, true
	workflowCheck(t, s.Frame())
	workflowCheck(t, s.ClickLabel("关闭已保存…"))
	workflowCheck(t, s.ClickLabel("确认关闭已保存标签"))
	if m.hasTab(saved) || !m.hasTab(pinned) || !m.hasTab(draft) || !m.hasTab(current) || !m.hasTab(other) {
		t.Fatal("bulk close affected tabs outside the clean filtered selection")
	}
}

func TestSessionDefersCleanBackgroundTextWithoutLosingFallback(t *testing.T) {
	dir := t.TempDir()
	store, err := openSessionStore(dir)
	workflowCheck(t, err)
	m := newEditorApp()
	store.attach(m)
	path := filepath.Join(dir, "large.txt")
	value := strings.Repeat("旧版本回退文本\n", 20000)
	workflowCheck(t, os.WriteFile(path, []byte(value), 0600))
	doc, err := readDocument(path)
	workflowCheck(t, err)
	m.addTab(doc, "large.txt")
	m.newDocument()
	workflowCheck(t, store.save())
	first, err := openSessionStore(dir)
	workflowCheck(t, err)
	background := first.windows[0].tabs[0]
	if background.pendingText == nil || background.pendingText.SourceText == nil || background.pendingText.Source.Content != "" {
		t.Fatal("verified background snapshot was decompressed into a retained string")
	}
	first.windows[0].active.source.replace("save while background snapshot is deferred")
	workflowCheck(t, first.save())
	workflowCheck(t, os.Remove(path))
	first.windows[0].activate(background)
	if background.source.text.String() != value || background.modified() {
		t.Fatal("deferred fallback was lost after another tab was saved")
	}
}

func TestNamedWorkspaceRetainsLayoutWithoutDuplicatingDrafts(t *testing.T) {
	dir := t.TempDir()
	store, err := openSessionStore(dir)
	workflowCheck(t, err)
	m := newEditorApp()
	store.attach(m)
	path := filepath.Join(dir, "note.md")
	workflowCheck(t, os.WriteFile(path, []byte("# Disk\n\nbody"), 0600))
	m.load(path)
	saved := m.active
	saved.markdownMode = "分屏"
	saved.source.replace("# Unsaved")
	m.newDocument()
	m.active.source.replace("private temporary draft")
	workspace := m.workspaceSnapshot("项目文档")
	workflowCheck(t, m.writeNamedWorkspaces([]namedWorkspace{workspace}))
	items, err := m.readNamedWorkspaces()
	workflowCheck(t, err)
	if len(items) != 1 || len(items[0].State.Tabs) != 1 || items[0].State.Tabs[0].Source.Content != "" {
		t.Fatal("workspace included a draft or omitted the file")
	}
	reopened := newEditorApp()
	workflowCheck(t, reopened.restoreSessionWithProgress(context.Background(), items[0].State, nil))
	if reopened.active == nil || reopened.active.markdownMode != "分屏" || reopened.active.source.text.String() != "# Disk\n\nbody" ||
		saved.source.text.String() != "# Unsaved" || m.active.source.text.String() != "private temporary draft" {
		t.Fatal("workspace did not use disk content or changed the original drafts")
	}
}

func TestSessionSkippedLaunchIsolatedFromPriorDrafts(t *testing.T) {
	base := t.TempDir()
	t.Setenv(editorDataDirectoryEnv, base)
	original := filepath.Join(base, "session.json")
	workflowCheck(t, os.WriteFile(original, []byte("normal draft"), 0600))
	first, err := freshEditorDataDirectory()
	workflowCheck(t, err)
	workflowCheck(t, os.WriteFile(filepath.Join(first, "session.json"), []byte("isolated draft"), 0600))
	second, err := freshEditorDataDirectory()
	workflowCheck(t, err)
	if first == second || filepath.Dir(first) != filepath.Join(base, "safe-workspaces") || filepath.Dir(second) != filepath.Dir(first) {
		t.Fatal("isolated launches reused a session directory")
	}
	for path, want := range map[string]string{original: "normal draft", filepath.Join(first, "session.json"): "isolated draft"} {
		data, err := os.ReadFile(path)
		workflowCheck(t, err)
		if string(data) != want {
			t.Fatal("skipping restore overwrote an earlier draft")
		}
	}
}

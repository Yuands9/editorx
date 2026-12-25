package editor

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

func TestTablessHomeThroughUI(t *testing.T) {
	t.Cleanup(func() { setUILanguage(menuChinese) })
	directory := t.TempDir()
	store, err := openSessionStore(filepath.Join(directory, "data"))
	if err != nil {
		t.Fatal(err)
	}
	m := newEditorApp()
	store.attach(m)
	var latest string
	for _, name := range []string{"早期.json", "部署", "使用说明.md", "config.xml"} {
		latest = filepath.Join(directory, name)
		if err := os.WriteFile(latest, []byte("测试内容"), 0600); err != nil {
			t.Fatal(err)
		}
		m.rememberPath(latest, false)
	}
	m.rememberPath(directory, true)

	s := openTestSession(t, m)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	expectHome := func() {
		t.Helper()
		if len(m.tabs) != 0 || m.active != nil {
			t.Fatal("home created a document")
		}
		for _, label := range []string{"代码编辑区", "保存文件", "查找内容", "关闭 未命名-1"} {
			if _, err := s.Locate(label); err == nil {
				t.Fatalf("document control visible without a tab: %s", label)
			}
		}
		for _, label := range []string{"打开文件", "打开项目", "最近打开文件", "最近文件 " + latest} {
			_, err := s.Locate(label)
			check(err)
		}
		count := 0
		for _, hit := range s.Snapshot().Hits {
			if strings.HasPrefix(hit.Label, "最近文件 ") {
				count++
			}
		}
		if count != 3 {
			t.Fatalf("want three recent files, got %d", count)
		}
	}
	check(s.Resize(900, 560))
	expectHome()
	projectButton, err := s.Locate("button:打开项目")
	check(err)
	fileButton, err := s.Locate("button:打开文件")
	check(err)
	recentButton, err := s.Locate("button:最近打开文件")
	check(err)
	more, err := s.Locate("button:更多")
	check(err)
	if projectButton.Bounds.X >= fileButton.Bounds.X || fileButton.Bounds.X >= more.Bounds.X || recentButton.Bounds.Y <= fileButton.Bounds.Y {
		t.Fatal("recent files should be next to quick open below the primary actions")
	}
	if _, err := s.Locate("menuitem:打开链接文件…"); err == nil {
		t.Fatal("link action visible before opening More")
	}
	check(s.ClickLabel("button:更多"))
	check(s.ClickLabel("menuitem:打开链接文件…"))
	if !m.linkedFile.open {
		t.Fatal("More did not open the linked file dialog")
	}
	check(s.ClickLabel("button:取消"))
	expectHome()
	if m.projectPanelVisible() {
		t.Fatal("empty home left the project panel expanded")
	}
	check(s.ClickLabel("button:" + m.shortcutHint(uiText("快速打开文件"), shortcutQuickOpen)))
	if _, err := s.Locate("快速打开文件搜索"); err != nil {
		t.Fatal("quick open did not show its search input")
	}
	check(s.Keys("escape"))
	button := projectButton.Bounds
	check(s.Move(button.X+button.Width/2, button.Y+button.Height/2))
	check(s.Driver().Advance(time.Second))
	for _, text := range s.Snapshot().Texts {
		if text.Layer == gfx.TooltipLayer {
			t.Fatalf("unexpected tooltip on a labeled action: %+v", text)
		}
	}
	if s.HasText("打开的文件会显示在这里") || s.HasText(testPrimaryKeys("打开已有文件或新建文件 · Ctrl+N")) {
		t.Fatal("tabless welcome page displayed redundant copy")
	}
	if preview := os.Getenv("VIVA_PREVIEW_DIR"); preview != "" {
		check(s.Move(0, 0))
		check(s.Screenshot(filepath.Join(preview, "home-no-tabs-dark.png")))
		m.setLightMode(true)
		check(s.Frame())
		check(s.Screenshot(filepath.Join(preview, "home-no-tabs-light.png")))
	}
	check(s.Driver().QueueOpenFiles(nil, app.ErrCanceled))
	check(s.ClickLabel("打开文件"))
	expectHome()
	check(s.Driver().QueueOpenFiles([]string{filepath.Join(directory, "缺失文件")}, nil))
	check(s.Keys(testPrimaryKeys("ctrl+o")))
	check(s.ClickLabel("确定"))
	expectHome()
	check(s.Keys(testPrimaryKeys("ctrl+n")))
	if len(m.tabs) != 1 || m.active.title() != "未命名-1" {
		t.Fatal("Ctrl+N did not create the first tab")
	}
	if _, found := s.AccessByRole(gfx.RoleTextField, "代码编辑区"); !found {
		t.Fatal("blank welcome page has no editor")
	}
	for _, label := range []string{"打开文件", "最近打开文件", "打开项目", "更多"} {
		_, err := s.Locate("button:" + label)
		check(err)
	}
	if !s.HasText("开始编辑") || s.HasText("直接输入内容，或打开已有文件") || s.HasText("打开的文件会显示在这里") {
		t.Fatal("blank document did not retain the compact welcome page")
	}
	if _, found := s.AccessByRole(gfx.RoleButton, "打开链接文件"); found {
		t.Fatal("home still shows the link button")
	}
	if preview := os.Getenv("VIVA_PREVIEW_DIR"); preview != "" {
		check(s.Screenshot(filepath.Join(preview, "home-blank-light.png")))
		m.setLightMode(false)
		check(s.Frame())
		check(s.Screenshot(filepath.Join(preview, "home-blank-dark.png")))
	}
	setUILanguage(menuEnglish)
	m.menuLanguage = menuEnglish
	check(s.Frame())
	for _, label := range []string{"打开文件", "最近打开文件", "打开项目", "更多"} {
		_, err := s.Locate("button:" + uiText(label))
		check(err)
	}
	if preview := os.Getenv("VIVA_PREVIEW_DIR"); preview != "" {
		check(s.Screenshot(filepath.Join(preview, "home-blank-english.png")))
	}
	setUILanguage(menuChinese)
	m.menuLanguage = menuChinese
	check(s.Frame())
	blank := m.active
	check(s.ClickLabel("最近文件 " + latest))
	if len(m.tabs) != 1 || m.active != blank || m.active.doc.path != latest {
		t.Fatal("opening a recent file did not reuse the current blank page")
	}
	check(s.RightClickLabel(filepath.Base(latest)))
	check(s.ClickLabel("关闭全部标签页"))
	expectHome()

	check(s.ClickLabel("最近打开文件"))
	check(s.ClickLabel("打开历史 " + latest))
	if len(m.tabs) != 1 || m.active.doc.path != latest {
		t.Fatal("recent dialog did not open a file from home")
	}
	check(s.Keys(testPrimaryKeys("ctrl+w")))
	expectHome()
	check(s.Driver().QueueOpenFiles([]string{directory}, nil))
	check(s.ClickLabel("打开项目"))
	if m.workspace == nil || !m.showFiles || m.active != nil {
		t.Fatal("opening a folder should leave the editor tabless")
	}
	check(store.save())
	reopened, err := openSessionStore(store.directory)
	check(err)
	m = reopened.windows[0]
	s = openTestSession(t, m)
	expectHome()
}

func TestOpenFilesReusesBlankOnceAndPreservesDraft(t *testing.T) {
	m := newTestEditorWithDocument()
	blank := m.active
	s := openTestSession(t, m)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	root := t.TempDir()
	first, second, third := filepath.Join(root, "first.txt"), filepath.Join(root, "second.txt"), filepath.Join(root, "third.txt")
	for _, path := range []string{first, second, third} {
		check(os.WriteFile(path, []byte("文件正文"), 0600))
	}
	check(s.Driver().QueueOpenFiles([]string{first, second}, nil))
	check(s.Keys(testPrimaryKeys("ctrl+o")))
	if len(m.tabs) != 2 || m.tabs[0] != blank || blank.doc.path != first || m.active.doc.path != second {
		t.Fatal("opening multiple files did not use the blank page exactly once")
	}
	check(s.Keys(testPrimaryKeys("ctrl+n")))
	draft := m.active
	check(s.Type("保留这份草稿"))
	check(s.Driver().QueueOpenFiles([]string{third}, nil))
	check(s.Keys(testPrimaryKeys("ctrl+o")))
	if len(m.tabs) != 4 || m.active.doc.path != third || draft.doc.path != "" || draft.source.text.String() != "保留这份草稿" {
		t.Fatal("opening another file replaced the active draft")
	}
}

func TestOpenBackgroundFilePreservesAnotherBlankTab(t *testing.T) {
	m := newTestEditorWithDocument()
	original := m.active
	path := filepath.Join(t.TempDir(), "large.txt")
	if err := os.WriteFile(path, []byte(strings.Repeat("x\n", backgroundTextBytes/2)), 0600); err != nil {
		t.Fatal(err)
	}
	s := openTestSession(t, m)
	m.load(path)
	if len(m.textOpens) != 1 {
		t.Fatal("expected a background open")
	}
	m.newDocument()
	other := m.active
	if err := s.WaitFor(func(app.Snapshot) bool { return m.tabAtPath(path) != nil }, 8*time.Second); err != nil {
		t.Fatal(err)
	}
	if len(m.tabs) != 3 || m.tabs[0] != original || m.tabs[1] != other || original.doc.path != "" || other.doc.path != "" {
		t.Fatal("background open replaced a blank after the user switched tabs")
	}
}

func TestIDEWelcomeOpensRecentProjectFromRow(t *testing.T) {
	root := t.TempDir()
	store := &sessionStore{directory: filepath.Join(root, "data")}
	m := newIDEEditorApp()
	store.attach(m)
	m.rememberPath(filepath.Join(root, "last-file.txt"), false)
	for _, name := range []string{"old", "one", "two", "three", "four", "five"} {
		path := filepath.Join(root, name)
		if err := os.Mkdir(path, 0700); err != nil {
			t.Fatal(err)
		}
		m.rememberIDEProject(path)
	}
	s := openTestSession(t, m)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(s.Resize(900, 560))
	for _, label := range []string{"打开文件", "最近打开文件", "old", "最近文件 " + filepath.Join(root, "last-file.txt")} {
		if _, visible := s.AccessByRole(gfx.RoleButton, label); visible {
			t.Fatalf("unexpected IDE home entry: %s", label)
		}
	}
	for _, label := range []string{"打开项目", "克隆仓库…", "one", "two", "three", "four", "five"} {
		_, err := s.Locate("button:" + label)
		check(err)
	}
	if preview := os.Getenv("VIVA_PREVIEW_DIR"); preview != "" {
		check(s.Screenshot(filepath.Join(preview, "ide-home-recent-projects.png")))
	}
	project, err := s.Locate("button:four")
	check(err)
	check(s.Click(project.Bounds.X+project.Bounds.Width-22, project.Bounds.Y+project.Bounds.Height/2))
	want := filepath.Join(root, "four")
	if m.currentToolbarProject() != want {
		t.Fatalf("clicking the path side of the row opened %q, want %q", m.currentToolbarProject(), want)
	}
}

func TestCollapseOnlyGroupKeepsStartPageAndRestores(t *testing.T) {
	m := newTestEditorWithDocument()
	m.newTabGroup(m.active)
	group := m.active.group
	s := openTestSession(t, m)
	if err := s.ClickLabel(group.label()); err != nil {
		t.Fatal(err)
	}
	if !group.Collapsed || m.active != nil || len(m.tabs) != 1 {
		t.Fatal("collapsing the only group created a blank tab or selected a hidden member")
	}
	if _, err := s.Locate("打开文件"); err != nil {
		t.Fatal(err)
	}
	again := newEditorApp()
	again.restoreSession(m.snapshotSession())
	if again.active != nil || len(again.tabs) != 1 || !again.tabs[0].group.Collapsed {
		t.Fatal("collapsed session restored with a visible editor")
	}
	restored := openTestSession(t, again)
	if err := restored.ClickLabel(group.label()); err != nil {
		t.Fatal(err)
	}
	if again.active != again.tabs[0] || again.active.group.Collapsed {
		t.Fatal("expanding the group did not return to the original tab")
	}
}

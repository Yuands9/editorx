package editor

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"
)

func TestIDEToolWindowsRetainStateAndEditorSpace(t *testing.T) {
	m := newIDEEditorApp()
	root := t.TempDir()
	m.dataDirectory, m.menuLanguage = t.TempDir(), menuChinese
	m.addProjects(root)
	m.addTab(document{saved: "editor\n"}, "sample.txt")
	usages := &m.ide.java
	for i := 0; i < 45; i++ {
		path := filepath.Join(root, fmt.Sprintf("Ref%02d.java", i))
		usages.locations = append(usages.locations, lspLocation{URI: lspFileURI(path)})
	}
	search := &directorySearchState{panelOpen: true}
	search.root.SetText(root)
	search.replacement.SetText("keep this replacement")
	search.result.hits = []directorySearchHit{{path: filepath.Join(root, "Search.java"), line: 2, excerpt: "search result"}}
	m.directorySearch = search
	usages.routeQuery.SetText("/orders")
	usages.routes = []javaSourceRoute{}
	task := &ideBuildRun{directory: root}
	buildLog := strings.Repeat("build output remains available\n", 55)
	_, _ = task.Write([]byte(buildLog))
	m.ide.build.output = task
	shell := &localShell{directory: root, issue: "existing terminal"}
	m.tools.terminal, m.tools.terminals = shell, []*localShell{shell}

	session := openTestSession(t, m)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	click := func(label string) {
		t.Helper()
		check(session.ClickLabel("button:" + label))
	}
	check(session.Resize(1150, 780))
	editorBounds := func() gfx.Rect {
		t.Helper()
		hit, err := session.Locate("textfield:代码编辑区")
		check(err)
		return hit.Bounds
	}
	projectSplit := func() gfx.Rect {
		t.Helper()
		hit, err := session.Locate("slider:调整项目栏宽度")
		check(err)
		return hit.Bounds
	}
	if !m.showFiles || editorBounds().X <= projectSplit().X {
		t.Fatal("the IDE project pane is not left of the editor")
	}
	projectButton, err := session.Locate("button:项目工具窗口")
	check(err)
	endpoints, err := session.Locate("button:接口")
	check(err)
	commit, err := session.Locate("button:Commit")
	check(err)
	if projectButton.Bounds.X > 44 || endpoints.Bounds.X < 1090 || commit.Bounds.X != projectButton.Bounds.X || commit.Bounds.Y <= projectButton.Bounds.Y {
		t.Fatal("project and endpoints are not on opposite sides")
	}
	click("Commit")
	if !m.tools.gitOpen || !m.tools.git.focusCommit && m.tools.git.stashPage != "" {
		t.Fatal("Commit did not open the Git commit panel")
	}
	click("Commit")
	if m.tools.gitOpen {
		t.Fatal("Commit did not close the commit panel on the second click")
	}
	m.showSettings(settingsSidebar)
	check(session.Frame())
	if !session.HasText("左侧侧栏") || !session.HasText("右侧侧栏") || session.HasText("侧栏位置") {
		t.Fatal("IDE sidebar settings did not show fixed left/right groups")
	}
	commitSetting, err := session.Locate("switch:Commit")
	check(err)
	endpointSetting, err := session.Locate("switch:接口")
	check(err)
	projectSetting, err := session.Locate("switch:项目工具窗口")
	check(err)
	if commitSetting.Bounds.X != projectSetting.Bounds.X || commitSetting.Bounds.Y <= projectSetting.Bounds.Y ||
		endpointSetting.Bounds.X <= commitSetting.Bounds.X {
		t.Fatal("settings order did not match the left and right rails")
	}
	check(session.ClickLabel("switch:接口"))
	m.closeSettings()
	check(session.Frame())
	if _, err := session.Locate("button:接口"); err == nil {
		t.Fatal("right rail still showed Endpoints after disabling it")
	}
	m.showSettings(settingsSidebar)
	check(session.Frame())
	check(session.ClickLabel("switch:接口"))
	m.closeSettings()
	check(session.Frame())
	fullEditor := editorBounds().Height
	for _, label := range []string{"查找", "问题", "构建输出", "终端"} {
		button, err := session.Locate("button:" + label)
		check(err)
		if button.Bounds.X >= toolRailWidth || button.Bounds.Y < 520 || button.Bounds.Y+button.Bounds.Height > 780 {
			t.Fatalf("%s is not on the lower left tool rail: %v", label, button.Bounds)
		}
	}
	if m.ide.dock.expanded {
		t.Fatal("the tool panel occupied space before opening a tool")
	}
	prefs := m.sidebarPrefs
	prefs.Hidden = true
	m.applySidebarPreferences(prefs)
	check(session.Frame())
	check(session.Move(2, 390))
	check(session.Frame())
	if _, err := session.Locate("button:项目工具窗口"); err != nil {
		t.Fatal("left edge did not reveal the IDE project rail", err)
	}
	if _, err := session.Locate("button:接口"); err == nil {
		t.Fatal("hovering the left edge also revealed the right rail")
	}
	prefs.Hidden = false
	m.applySidebarPreferences(prefs)
	check(session.Frame())

	check(session.Keys("Alt+3"))
	click("查找用法")
	first, err := session.Locate("button:Ref00.java:1")
	check(err)
	check(session.Scroll(gfx.ScrollEvent{
		X: first.Bounds.X + 20, Y: first.Bounds.Y + 10, DeltaY: 460, Precise: true,
	}))
	offset := usages.locationScroll
	if offset < 150 {
		t.Fatalf("reference list did not scroll: %v", offset)
	}

	click("项目文件")
	if !session.HasText("search result") || search.replacement.Text() != "keep this replacement" {
		t.Fatal("search state was lost")
	}
	check(session.Keys("Alt+6"))
	if !m.ideToolVisible(ideProblems) {
		t.Fatal("Alt+6 did not open Problems")
	}
	click("接口")
	if usages.routeQuery.Text() != "/orders" || !m.ideToolVisible(ideProblems) {
		t.Fatal("opening a right tool should preserve the bottom tool and the endpoint query")
	}
	if out := os.Getenv("VIVA_PREVIEW_DIR"); out != "" {
		check(session.Screenshot(filepath.Join(out, "ide-docked-panels.png")))
	}
	click("接口")
	click("构建输出")
	if !m.ideToolVisible(ideBuild) || m.ide.build.field.Text() != buildLog {
		t.Fatal("build output is missing")
	}
	buildField, err := session.Locate("textfield:构建输出")
	check(err)
	check(session.Scroll(gfx.ScrollEvent{
		X: buildField.Bounds.X + 20, Y: buildField.Bounds.Y + 10, DeltaY: -460, Precise: true,
	}))
	buildScroll := m.ide.build.field.GetArea().Scroll
	click("终端")
	if m.tools.terminal != shell || !session.HasText("existing terminal") {
		t.Fatal("existing terminal was replaced")
	}
	_, _ = task.Write([]byte("more output while hidden\n"))
	click("构建输出")
	if m.ide.build.field.GetArea().Scroll != buildScroll || !strings.HasSuffix(m.ide.build.field.Text(), "more output while hidden\n") {
		t.Fatal("background build output reset the scroll position")
	}
	click("查找")
	click("查找用法")
	if usages.locationScroll != offset || m.tools.terminal != shell {
		t.Fatalf("switch lost reference scroll or terminal session: offset = %v, want %v", usages.locationScroll, offset)
	}
	expanded := editorBounds().Height
	if fullEditor-expanded < 130 {
		t.Fatalf("opening did not leave space for the tool window: full %v, open %v", fullEditor, expanded)
	}
	split, err := session.Locate("slider:调整底部面板高度")
	check(err)
	x, y := split.Bounds.X+split.Bounds.Width/2, split.Bounds.Y+split.Bounds.Height/2
	check(session.Driver().Press(x, y, gfx.PointerButtonPrimary))
	check(session.Move(x, y-85))
	check(session.Driver().Release(x, y-85, gfx.PointerButtonPrimary))
	check(session.Frame())
	resized := editorBounds().Height
	if expanded-resized < 50 {
		t.Fatalf("drag did not resize the tool window: before %v, after %v", expanded, resized)
	}
	click("收起底部工具窗口")
	if m.ide.dock.expanded || fullEditor != editorBounds().Height {
		t.Fatal("hiding the dock did not return the available space to the editor")
	}
	click("查找")
	if editorBounds().Height != resized {
		t.Fatal("reopening the dock lost the resized height")
	}
	check(session.Driver().Key(gfx.KeyEscape, gfx.ModifierShift))
	check(session.Frame())
	if m.ide.dock.expanded || fullEditor != editorBounds().Height {
		t.Fatal("Shift+Escape did not hide the tool window")
	}

	openSearchForTest(t, session, "editor")
	click("查找范围")
	check(session.ClickLabel("查找当前文档全部"))
	if !m.ideToolVisible(ideFind) || m.results.total != 1 || !session.HasText("搜索结果") {
		t.Fatal("document search results did not open in the Find tool window")
	}
	click("项目文件")
	if !session.HasText("search result") {
		t.Fatal("changing search scopes lost existing directory results")
	}
	click("打开的文件")
	if m.results.total != 1 || !session.HasText("搜索结果") {
		t.Fatal("changing search scopes lost existing document results")
	}
	fullWidth := editorBounds().Width
	click("移动工具窗口")
	check(session.ClickLabel("左侧"))
	if _, err := session.Locate("slider:调整工具窗口宽度"); err != nil ||
		m.ide.dock.edges[ideFind] != "left" || editorBounds().Width >= fullWidth {
		t.Fatalf("moving Find did not dock it to the left: %v", err)
	}
	click("移动工具窗口")
	check(session.ClickLabel("顶部"))
	top, err := session.Locate("button:查找")
	check(err)
	if top.Bounds.X >= toolRailWidth || m.ide.dock.edges[ideFind] != "top" {
		t.Fatal("moving Find to the top did not keep its button in the left rail")
	}
	click("收起工具窗口")
	if m.snapshotSession().IDEToolEdges[ideFind] != "top" || editorBounds().Height < fullEditor-50 {
		t.Fatal("closing the relocated window lost its position or editor space")
	}
}

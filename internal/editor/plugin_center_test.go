package editor

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Yuands9/editorx/internal/doccomponents"
	"github.com/Yuands9/editorx/internal/plugins"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
)

func TestPluginCenterFilePickerFeedback(t *testing.T) {
	m := newEditorApp()
	m.dataDirectory = t.TempDir()
	cacheExcalidrawForPluginCenterTest(t, m)
	s := openTestSession(t, m)
	t.Cleanup(m.closePluginBoard)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	m.openPluginCenter()
	check(s.Frame())
	check(s.Driver().QueueOpenFiles(nil, errors.New("test picker failure")))
	check(s.ClickLabel("button:从文件安装…"))
	if !s.HasText("无法打开文件选择窗口：test picker failure") || m.plugins.problem == "" {
		t.Fatal("the file picker failure was not shown with its action context")
	}
	check(s.Driver().QueueOpenFiles(nil, app.ErrCanceled))
	check(s.ClickLabel("button:从文件安装…"))
	if !s.HasText("已取消安装插件") || m.plugins.problem != "" || m.plugins.proposal != nil || m.showError {
		t.Fatal("canceling plugin installation was treated as an error or started installation")
	}
	if out := os.Getenv("VIVA_PREVIEW_DIR"); out != "" {
		check(s.Screenshot(filepath.Join(out, "plugin-center-feedback.png")))
	}
	check(s.ClickLabel("button:关闭提示"))
	if s.HasText("已取消安装插件") {
		t.Fatal("the notice could not be dismissed")
	}
	check(s.Driver().QueueOpenFiles(nil, app.ErrCanceled))
	check(s.ClickLabel("button:打开白板文件…"))
	if !s.HasText("已取消打开白板文件") || m.showError || m.pluginBoard != nil {
		t.Fatal("canceling the whiteboard picker did not stay in the plugin center")
	}
	check(s.ClickLabel("button:开发者"))
	check(s.Driver().QueueOpenDirectory("", app.ErrCanceled))
	check(s.ClickLabel("button:加载插件目录…"))
	if !s.HasText("已取消加载插件目录") || m.plugins.problem != "" {
		t.Fatal("canceling a plugin directory picker was treated as an error")
	}
	path, err := filepath.Abs(filepath.Join("..", "..", "plugins", "examples", "selection-prefix"))
	check(err)
	check(s.Driver().QueueOpenDirectory(path, nil))
	check(s.Driver().QueueSaveFile("", app.ErrCanceled))
	check(s.ClickLabel("button:更多"))
	check(s.ClickLabel("menuitem:打包插件…"))
	if !s.HasText("已取消保存插件包") || m.plugins.problem != "" {
		t.Fatal("canceling the plugin package save was treated as an error")
	}
	check(s.ClickLabel("button:已安装"))
	check(s.ClickLabel("button:打开白板"))
	board := m.pluginBoard
	if board == nil {
		t.Fatal("the whiteboard did not open")
	}
	board.ready = true
	check(s.Frame())
	check(s.Driver().QueueSaveFile("", app.ErrCanceled))
	check(s.ClickLabel("button:另存白板…"))
	if !s.HasText("已取消另存白板") || m.pluginBoard != board || m.showError {
		t.Fatal("canceling a whiteboard save interrupted the current board")
	}
}

func TestPluginCenterLocalInstallAndCommandPreview(t *testing.T) {
	m := newEditorApp()
	m.dataDirectory = t.TempDir()
	s := openTestSession(t, m)
	m.plugins.catalogAsked = true
	m.openPluginCenter()
	if err := s.Frame(); err != nil {
		t.Fatal(err)
	}
	if !s.HasText("Excalidraw") {
		t.Fatal("built-in drawing card did not render")
	}
	path, err := filepath.Abs(filepath.Join("..", "..", "plugins", "examples", "selection-prefix"))
	if err != nil {
		t.Fatal(err)
	}
	m.loadLocalPlugin(path, true)
	if err = s.WaitFor(func(app.Snapshot) bool { return m.plugins.load == nil }, 3*time.Second); err != nil {
		t.Fatal(err)
	}
	proposal := m.plugins.proposal
	if proposal == nil {
		t.Fatalf("could not load plugin: %s", m.plugins.problem)
	}
	if len(m.enabledPluginCommands()) > 0 {
		t.Fatal("unapproved plugin was enabled")
	}
	if err := s.ClickLabel("button:授权并安装"); err != nil {
		t.Fatal(err)
	}
	commands := m.enabledPluginCommands()
	if len(commands) != 1 || commands[0].pluginCommand != "prefix-lines" {
		t.Fatalf("plugin command not registered: %v", commands)
	}
	if !s.HasText("example.selection-prefix") {
		t.Fatal("newly installed plugin was not selected")
	}
	if err := s.ClickLabel("button:禁用"); err != nil {
		t.Fatal(err)
	}
	if len(m.enabledPluginCommands()) != 0 || !s.HasText("已禁用") {
		t.Fatal("disabling a plugin did not update its commands and visible status")
	}
	if err := s.ClickLabel("button:启用"); err != nil {
		t.Fatal(err)
	}
	m.closeSettings()
	m.newDocument()
	tab := m.active
	tab.source.text.Insert("甲\n乙")
	tab.source.text.SetSelection(text.Range{Start: 0, End: 3})
	editor := tab.source.text
	preview := &pluginPreview{Tab: tab, Selection: editor.Selection(), Revision: editor.TrackEdits(), Output: "> 甲\n> 乙", Write: true}
	m.applyPluginPreview(preview)
	if editor.CommittedString() != preview.Output {
		t.Fatal("plugin result did not replace selection")
	}
	editor.Undo()
	if editor.CommittedString() != "甲\n乙" {
		t.Fatal("plugin change was not a single undo step")
	}
	editor.Insert("用户新修改")
	m.applyPluginPreview(preview)
	if editor.CommittedString() == preview.Output {
		t.Fatal("stale plugin result overwrote a later edit")
	}
}

func TestPluginCenterNavigationAndSearch(t *testing.T) {
	m := newIDEEditorApp()
	m.dataDirectory = t.TempDir()
	p := &m.plugins
	p.catalogAsked = true
	p.catalog = []plugins.Release{
		{Manifest: plugins.Manifest{ID: "example.outline", Name: "提纲助手", Version: "2.0.0", API: plugins.API + 1}},
		{Manifest: plugins.Manifest{ID: "example.outline", Name: "提纲助手", Version: "1.0.0", API: plugins.API}},
		{Manifest: plugins.Manifest{ID: "sample.cleanup", Name: "文本整理", Version: "1.0.0", API: plugins.API}},
	}
	s := openTestSession(t, m)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(s.Resize(1080, 690))
	m.openApplicationSettings()
	check(s.Frame())
	appearance := "button:" + m.settingsLabel(settingsAppearance)
	before, err := s.Locate(appearance)
	check(err)
	check(s.ClickLabel("button:插件中心"))
	check(s.Frame())
	if p.page != pluginInstalled || !s.HasText("打开白板") || !s.HasText("从文件安装…") {
		t.Fatal("common actions are not visible on opening the plugin center")
	}
	if s.HasText("搜索设置") {
		t.Fatal("general settings search is still visible in the plugin center")
	}
	if out := os.Getenv("VIVA_PREVIEW_DIR"); out != "" {
		check(s.Screenshot(filepath.Join(out, "plugin-center-installed.png")))
	}
	check(s.ClickLabel("button:市场"))
	check(s.Frame())
	marketNavigation, err := s.Locate(appearance)
	check(err)
	if before.Bounds != marketNavigation.Bounds {
		t.Fatal("the plugin marketplace changed the settings sidebar layout")
	}
	if p.page != pluginMarket || s.HasText("2.0.0") || !s.HasText("提纲助手") {
		t.Fatal("market did not select the latest compatible version")
	}
	p.pages[pluginMarket].search.SetText("outline 提纲")
	check(s.Frame())
	if !s.HasText("提纲助手") || s.HasText("文本整理") {
		t.Fatal("market search did not match the name and ID")
	}
	check(s.ClickLabel("button:开发者"))
	check(s.Frame())
	if !s.HasText("加载插件目录…") || !s.HasText("还没有本地开发插件") {
		t.Fatal("developer actions are missing in the empty state")
	}
	check(s.ClickLabel("button:更多"))
	if !s.HasText("打包插件…") || !s.HasText("在 GitHub 提交插件") {
		t.Fatal("developer menu is missing actions")
	}
	check(s.Driver().Key(gfx.KeyEscape, 0))
	check(s.ClickLabel("button:市场"))
	check(s.Frame())
	if p.pages[pluginMarket].search.Text() != "outline 提纲" {
		t.Fatal("market search was reset when switching tabs")
	}
	check(s.ClickLabel("button:清空插件搜索"))
	check(s.Frame())
	if !s.HasText("文本整理") {
		t.Fatal("clearing market search did not restore matching plugins")
	}
	check(s.Keys(testPrimaryKeys("ctrl+f")))
	check(s.Driver().Key(gfx.KeyDown, 0))
	check(s.Frame())
	if !s.HasText("sample.cleanup") || s.HasText("example.outline") {
		t.Fatal("selecting another plugin did not replace the detail")
	}
	check(s.Resize(900, 560))
	if out := os.Getenv("VIVA_PREVIEW_DIR"); out != "" {
		check(s.Screenshot(filepath.Join(out, "plugin-center-market.png")))
	}
	check(s.ClickLabel("button:返回上一页"))
	check(s.Frame())
	if m.appSettings.section != settingsAppearance {
		t.Fatal("back did not return to the previous settings page")
	}
	check(s.ClickLabel("button:插件中心"))
	check(s.ClickLabel("button:" + m.settingsLabel(settingsEditor)))
	if m.appSettings.section != settingsEditor {
		t.Fatal("the settings sidebar did not navigate away from the plugin center")
	}
}

func TestPluginCenterOfflineGuideAndCatalogStatus(t *testing.T) {
	root := t.TempDir()
	m := newEditorApp()
	m.dataDirectory = t.TempDir()
	p := &m.plugins
	p.catalogAsked = true
	p.catalogIssue = errors.New("raw.githubusercontent.com connection reset")
	s := openTestSession(t, m)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	m.openPluginCenter()
	check(s.Frame())
	check(s.ClickLabel("button:市场"))
	if !s.HasText("暂时无法连接插件市场") || !s.HasText("离线安装插件") || s.HasText("raw.githubusercontent.com") {
		t.Fatal("connectivity failure did not show an offline option")
	}
	p.catalogIssue = plugins.ErrCatalogNotPublished
	check(s.Frame())
	if !s.HasText("市场目录尚未发布") || s.HasText("暂无社区插件") {
		t.Fatal("a missing catalog did not report its publication state")
	}
	check(s.ClickLabel("button:开发者"))
	check(s.ClickLabel("button:开发指南"))
	if !s.HasText("插件开发指南") || !s.HasText("API v1 与权限") || !s.HasText("selection.read") {
		t.Fatal("plugin protocol is missing from the offline developer guide")
	}
	check(s.Driver().QueueSaveFile("", app.ErrCanceled))
	check(s.ClickLabel("button:保存 AI 开发文档…"))
	if !p.guideOpen || !s.HasText("已取消保存开发文档") || m.showError {
		t.Fatal("canceling the export should leave the guide open")
	}
	guidePath := filepath.Join(root, pluginAgentGuideFilename)
	check(s.Driver().QueueSaveFile(guidePath, nil))
	check(s.ClickLabel("button:保存 AI 开发文档…"))
	document, err := os.ReadFile(guidePath)
	check(err)
	if string(document) != pluginAgentGuide || !s.HasText("已保存开发文档") {
		t.Fatal("export did not save the complete offline guide or show confirmation")
	}
	if out := os.Getenv("VIVA_PREVIEW_DIR"); out != "" {
		check(s.Screenshot(filepath.Join(out, "plugin-developer-guide.png")))
	}
	check(s.ClickLabel("button:复制 manifest.json"))
	check(os.WriteFile(filepath.Join(root, "manifest.json"), []byte(s.Driver().Clipboard()), 0600))
	check(s.ClickLabel("button:复制 uppercase.js"))
	check(os.WriteFile(filepath.Join(root, "uppercase.js"), []byte(s.Driver().Clipboard()), 0600))
	check(s.Driver().Key(gfx.KeyEscape, 0))
	check(s.Frame())
	if p.guideOpen || !m.pluginCenterOpen() || p.page != pluginDeveloper {
		t.Fatal("Escape did not return from the guide to the Developer tab")
	}
	check(s.Driver().QueueOpenDirectory(root, nil))
	check(s.ClickLabel("button:加载插件目录…"))
	check(s.WaitFor(func(app.Snapshot) bool { return p.reviewOpen }, 3*time.Second))
	check(s.ClickLabel("button:授权并安装"))
	if len(m.enabledPluginCommands()) != 1 || !s.HasText("将选区转为大写") {
		t.Fatal("the copied guide example was not installed through the developer entry point")
	}
}

func TestPluginCenterUpdatesAndDrop(t *testing.T) {
	root := t.TempDir()
	m := newEditorApp()
	m.dataDirectory = root
	p := &m.plugins
	p.catalogAsked = true
	pkg, err := plugins.ReadDirectory(filepath.Join("..", "..", "plugins", "examples", "selection-prefix"))
	if err != nil {
		t.Fatal(err)
	}
	installed := pkg.Manifest
	installed.Permissions = []string{"selection.read"}
	pkg.Manifest = installed
	pkgData, err := pkg.Archive()
	if err != nil {
		t.Fatal(err)
	}
	if err := m.changePluginRecord(installed.ID, func(item *pluginRecord) error {
		item.Active = pluginEdition{Manifest: installed, Package: pkgData, Market: true}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	pkg.Manifest.Version = "1.1.0"
	pkg.Manifest.Permissions = []string{"selection.read", "selection.write"}
	compatible := pkg.Manifest
	incompatible := compatible
	incompatible.Version, incompatible.API = "2.0.0", plugins.API+1
	p.catalog = []plugins.Release{{Manifest: incompatible}, {Manifest: compatible}}
	data, err := pkg.Archive()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "selection-prefix.editorx-plugin")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	s := openTestSession(t, m)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(s.Resize(900, 560))
	m.openPluginCenter()
	check(s.Frame())
	if !s.HasText("检查插件更新") {
		t.Fatal("update check is missing for installed market plugins")
	}
	check(s.ClickLabel("button:可更新"))
	check(s.Frame())
	if !s.HasText("更新到 1.1.0") || s.HasText("Excalidraw") {
		t.Fatal("update filter did not show only the available compatible update")
	}
	accepted, err := s.Drop(gfx.FileDropEvent{Phase: gfx.FileDropDrop, X: 320, Y: 260, Paths: []string{path}})
	check(err)
	if !accepted {
		t.Fatal("plugin package drop was rejected")
	}
	check(s.WaitFor(func(app.Snapshot) bool { return p.reviewOpen }, 3*time.Second))
	if !s.HasText("新增权限：经确认替换当前选区") || !s.HasText("授权并更新") {
		t.Fatal("the dropped package was not reviewed for increased permissions")
	}
	if out := os.Getenv("VIVA_PREVIEW_DIR"); out != "" {
		check(s.Screenshot(filepath.Join(out, "plugin-center-review.png")))
	}
	check(s.Driver().Key(gfx.KeyEscape, 0))
	check(s.Frame())
	record := p.installedPlugin(installed.ID)
	if p.proposal != nil || p.reviewOpen || record == nil || record.Enabled || record.Active.Manifest.Version != installed.Version ||
		!m.appSettings.open || m.appSettings.section != settingsPlugins {
		t.Fatal("canceling validation changed the installed plugin or left the plugin center")
	}
}

func TestPluginCenterRecentWhiteboardAndReturn(t *testing.T) {
	root := t.TempDir()
	m := newEditorApp()
	store, err := openSessionStore(root)
	if err != nil {
		t.Fatal(err)
	}
	store.attach(m)
	cacheExcalidrawForPluginCenterTest(t, m)
	path := filepath.Join(root, "项目白板.excalidraw")
	if err := os.WriteFile(path, []byte(emptyPluginBoard), 0600); err != nil {
		t.Fatal(err)
	}
	m.rememberPath(path, false)
	m.rememberPath(m.defaultPluginBoardPath(), false)
	s := openTestSession(t, m)
	t.Cleanup(m.closePluginBoard)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	m.openPluginCenter()
	check(s.Frame())
	if !s.HasText("最近打开的白板") || s.HasText("excalidraw.excalidraw") {
		t.Fatal("recent list did not show external whiteboards independently of the default board")
	}
	if out := os.Getenv("VIVA_PREVIEW_DIR"); out != "" {
		check(s.Screenshot(filepath.Join(out, "plugin-center-whiteboards.png")))
	}
	check(s.ClickLabel("button:项目白板.excalidraw"))
	check(s.Frame())
	if board := m.pluginBoard; board == nil || board.path != path || !board.returnToCenter || m.appSettings.open {
		t.Fatal("opening a recent board did not enter the whiteboard from the plugin center")
	}
	m.openPluginCenter()
	check(s.Frame())
	check(s.ClickLabel("button:继续当前白板"))
	check(s.Frame())
	if m.pluginBoard == nil || m.pluginBoard.path != path {
		t.Fatal("resume replaced the open board")
	}
	check(s.ClickLabel("button:返回插件中心"))
	check(s.Frame())
	if m.pluginBoard != nil || !m.pluginCenterOpen() || !s.HasText("项目白板.excalidraw") {
		t.Fatal("leaving the whiteboard did not return to recent boards in the plugin center")
	}
	check(s.ClickLabel("button:项目白板.excalidraw"))
	m.openPluginCenter()
	check(s.Frame())
	check(s.ClickLabel("button:打开默认白板"))
	if board := m.pluginBoard; board == nil || !editorPathsEqual(board.path, m.defaultPluginBoardPath()) {
		t.Fatal("the direct default-board action did not switch boards")
	}
	m.openPluginCenter()
	check(s.Frame())
	check(s.ClickLabel("button:禁用白板"))
	if m.drawingPluginEnabled() || m.pluginBoard != nil || s.HasText("打开白板文件…") {
		t.Fatal("disabling from the action bar did not close the active board and update the controls")
	}
	check(s.ClickLabel("button:启用白板"))
	if !m.drawingPluginEnabled() || !s.HasText("打开白板文件…") {
		t.Fatal("enabling the whiteboard did not restore its actions")
	}
}

func cacheExcalidrawForPluginCenterTest(t *testing.T, m *editorApp) {
	t.Helper()
	if !externalDocumentComponents {
		return
	}
	data, spec := testExcalidrawArchive(t, "<html>Excalidraw</html>")
	archive, err := doccomponents.Read(bytes.NewReader(data), spec)
	if err != nil {
		t.Fatal(err)
	}
	m.cacheDocumentComponent(doccomponents.Excalidraw, archive)
}

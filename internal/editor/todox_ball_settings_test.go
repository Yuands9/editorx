package editor

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Yuands9/editorx/internal/todox/todo"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

func TestTodoXFloatingBallSettings(t *testing.T) {
	m := newIDEEditorApp()
	m.dataDirectory = t.TempDir()
	disableTodoXForTest(t, m)
	t.Setenv("LOCALAPPDATA", t.TempDir())
	m.localTodoWorkbench.problem = errors.New("无法复制旧待办数据")
	m.showSettings(settingsOther)
	session := openTestSession(t, m)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(session.Resize(1220, 1270))
	m.appSettings.query.SetText("浮球透明度")
	check(session.Frame())
	check(session.ClickLabel("button:打开 浮球设置"))
	if m.appSettings.section != settingsTodoXBall || !session.HasText("浮球外观") || m.todoWorkbench().pending != nil {
		t.Fatal("the standalone floating ball page must open without initializing TodoX")
	}
	if m.appSettings.draft.FloatingBall.hoverMode() != ballHoverTodo || m.appSettings.draft.FloatingBall.clickPage() != ballPageTodo {
		t.Fatal("the legacy settings did not default to the TodoX preview and panel")
	}
	check(session.ClickLabel("combobox:悬停时显示"))
	check(session.ClickLabel("option:固定入口"))
	check(session.ClickLabel("combobox:单击时打开"))
	check(session.ClickLabel("option:记一笔"))
	check(session.ClickLabel("button:查看更多"))
	check(session.ClickLabel("button:猫猫"))
	check(session.ClickLabel("button:C 星屑眼"))
	check(session.ClickLabel("button:收起"))
	check(session.ClickLabel("slider:浮球透明度"))
	before := m.appSettings.draft.FloatingBall.applyTo(nil).BallOpacity
	check(session.Driver().Key(gfx.KeyLeft, 0))
	check(session.WaitFor(func(app.Snapshot) bool { return m.appSettings.draft.FloatingBall.Opacity == before-1 }, time.Second))
	check(session.ClickLabel("switch:贴边自动隐藏"))
	check(session.ClickLabel("switch:浮球动画"))
	check(session.ClickLabel("button:找回浮球"))
	stored, err := readApplicationPreferences(m.dataDirectory)
	check(err)
	if stored.FloatingBall.hoverMode() != ballHoverPinned || stored.FloatingBall.clickPage() != ballPageNote {
		t.Fatalf("the hover and click settings did not persist independently: %+v", stored.FloatingBall)
	}
	options := stored.FloatingBall.applyTo(nil)
	if !stored.floatingBallEnabled() || stored.TodoXEnabled || options.BallMaterial != "folded-ear" ||
		options.BallEyes != "c" || options.BallOpacity != 100 || options.BallAutoHide || options.BallAnimations {
		t.Fatalf("floating ball settings did not persist independently: %+v", options)
	}
	if m.todoWorkbench().pending != nil || m.todoWorkbench().database != nil {
		t.Fatal("changing floating ball settings opened TodoX")
	}

	legacy := todo.DefaultSettings()
	legacy.BallMaterial, legacy.BallEyes, legacy.BallOpacity = "ceramic-key", "b", 64
	legacy.BallAutoHide, legacy.BallAnimations = false, false
	snapshot := &todoXSnapshot{settings: legacy}
	overrides := floatingBallPreferences{Opacity: 80}
	inherited := overrides.applyTo(snapshot)
	if inherited.BallMaterial != legacy.BallMaterial || inherited.BallEyes != legacy.BallEyes ||
		inherited.BallAutoHide != legacy.BallAutoHide || inherited.BallAnimations != legacy.BallAnimations ||
		inherited.BallOpacity != 80 || snapshot.settings.BallOpacity != 64 {
		t.Fatalf("editing opacity should preserve the other legacy settings: %+v", inherited)
	}
}

func TestTodoXFloatingBallNativeWithoutWorkbench(t *testing.T) {
	if os.Getenv("VIVA_NATIVE_SMOKE") != "1" {
		t.Skip("native floating ball check is opt-in")
	}
	visible := true
	desktop := &editorDesktop{store: &sessionStore{directory: t.TempDir()}, preferences: defaultApplicationPreferences()}
	desktop.preferences.TodoXEnabled = false
	desktop.preferences.FloatingBall.Visible = &visible
	if err := runNativeTestApplication(func(application *app.Application) error {
		desktop.application = application
		if _, err := application.OpenWindow(app.Config{Title: "Floating ball settings test", Width: 320, Height: 200}, nil); err != nil {
			return err
		}
		defer application.Quit()
		defer desktop.closeTodoXBall()
		desktop.syncFloatingBall()
		if desktop.todoDesktop.ball == nil || !desktop.todoDesktop.ballVisible || desktop.todoWorkbench.pending != nil {
			t.Errorf("the floating ball did not open independently: %s", desktop.todoDesktop.problem)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestTodoXFloatingBallSettingsFromWorkbench(t *testing.T) {
	for _, mode := range []struct {
		name string
		open func() *editorApp
	}{
		{"EditorX", newEditorApp},
		{"EditorX IDE", newIDEEditorApp},
	} {
		t.Run(mode.name, func(t *testing.T) {
			verifyTodoXWorkbenchSettings(t, mode.open())
		})
	}
}

func verifyTodoXWorkbenchSettings(t *testing.T, m *editorApp) {
	t.Helper()
	m.dataDirectory = t.TempDir()
	t.Setenv("LOCALAPPDATA", t.TempDir())
	preferences := defaultApplicationPreferences()
	preferences.TodoXEnabled, preferences.TodoXFloatingBall = true, false
	m.desktop = &editorDesktop{preferences: preferences, store: &sessionStore{windows: []*editorApp{m}}}
	m.applyModePreferences(preferences)
	t.Cleanup(m.desktop.todoWorkbench.close)
	file := m.addTab(document{saved: "可编辑的测试文档"}, "TodoX-test.txt")
	m.applySidebarPreferences(sidebarPreferences{Position: "left"})
	m.openTodoXPanel()
	panel := m.todoPanel
	panel.filter = "all"

	session := openTestSession(t, m)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(session.WaitFor(func(app.Snapshot) bool {
		return m.todoWorkbench().current != nil
	}, 3*time.Second))
	check(session.ClickLabel("button:待办操作"))
	for _, label := range []string{"桌面浮球", "浮球设置", "TodoX 设置"} {
		if _, err := session.Locate("menuitem:" + label); err == nil {
			t.Fatalf("duplicate settings entry in the TodoX operations menu: %s", label)
		}
	}
	check(session.Driver().Key(gfx.KeyEscape, 0))
	check(session.ClickLabel("button:TodoX 设置"))
	if m.appSettings.open || m.maximizedPanel != panelNone {
		t.Fatal("TodoX settings should stay docked when opened from the sidebar")
	}
	selectTodoXSettingsSection(t, session, m, settingsShortcuts)
	visibility, err := session.Locate("switch:全局待办快捷键")
	check(err)
	if session.HasText("浮球外观") || panel.toolsMenu {
		t.Fatal("the docked TodoX settings should leave floating ball settings to EditorX")
	}
	editor, err := session.Locate("代码编辑区")
	check(err)
	if visibility.Bounds.X <= editor.Bounds.Right() {
		t.Fatal("TodoX settings should sit to the right of the code editor")
	}
	check(session.ClickLabel("代码编辑区"))
	check(session.Type("继续编辑"))
	check(session.Driver().Key(gfx.KeyEscape, 0))
	if !strings.Contains(file.source.text.String(), "继续编辑") || panel.preferences == nil {
		t.Fatal("editing a document should keep the docked settings open")
	}
	if output := os.Getenv("VIVA_PREVIEW_DIR"); output != "" {
		check(session.Screenshot(filepath.Join(output, "TodoX-Right-Settings.png")))
	}
	check(session.ClickLabel("button:返回上一页"))
	if m.appSettings.open || m.todoPanel != panel || panel.preferences != nil || panel.filter != "all" || m.maximizedPanel != panelNone {
		t.Fatal("returning from floating ball settings did not preserve the docked workbench")
	}

	check(session.ClickLabel("button:全屏显示面板"))
	check(session.ClickLabel("button:TodoX 设置"))
	check(session.WaitFor(func(app.Snapshot) bool {
		return panel.preferences != nil && panel.preferences.wide
	}, 2*time.Second))
	if m.appSettings.open || m.maximizedPanel != panelTodoX {
		t.Fatal("TodoX settings should keep the work area when opened from maximized TodoX")
	}
	if _, err := session.Locate("代码编辑区"); err == nil {
		t.Fatal("the editor should be hidden while TodoX settings fill the work area")
	}
	selectTodoXSettingsSection(t, session, m, settingsShortcuts)
	form := panel.preferences
	check(session.ClickLabel("button:还原面板大小"))
	check(session.WaitFor(func(app.Snapshot) bool {
		return !form.wide
	}, 2*time.Second))
	if panel.preferences != form || form.section != settingsShortcuts || m.maximizedPanel != panelNone {
		t.Fatal("restoring the panel should preserve the selected settings page")
	}
	check(session.ClickLabel("button:全屏显示面板"))
	check(session.ClickLabel("button:返回上一页"))
	if m.todoPanel != panel || panel.preferences != nil || m.maximizedPanel != panelTodoX {
		t.Fatal("going back should return to the maximized TodoX workbench")
	}
}

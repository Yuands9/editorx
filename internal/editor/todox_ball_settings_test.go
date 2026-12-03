package editor

import (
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
	t.Setenv("LOCALAPPDATA", t.TempDir())
	t.Cleanup(m.localTodoWorkbench.close)
	m.showSettings(settingsOther)
	session := openTestSession(t, m)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	waitForSave := func(match func(todo.Settings) bool) {
		t.Helper()
		check(session.WaitFor(func(app.Snapshot) bool {
			workbench := m.todoWorkbench()
			return workbench.pending == nil && workbench.current != nil && match(workbench.current.settings)
		}, 3*time.Second))
	}
	check(session.Resize(1220, 1040))
	if _, err := session.Locate("button:内置 TodoX 设置"); err == nil {
		t.Fatal("the floating ball settings link should wait for TodoX to be enabled")
	}
	check(session.ClickLabel("switch:启用内置 TodoX"))
	for _, hit := range session.Snapshot().Hits {
		if hit.Role == gfx.RoleButton && (hit.Label == "浮球" || hit.Label == settingsTodoXBall) {
			t.Fatal("the floating ball should not have a top-level settings category")
		}
	}
	m.appSettings.query.SetText("浮球透明度")
	check(session.Frame())
	check(session.ClickLabel("button:打开 其他"))
	check(session.ClickLabel("button:内置 TodoX 设置"))
	waitForSave(func(settings todo.Settings) bool { return settings.BallOpacity == 100 })
	selectTodoXSettingsSection(t, session, m, settingsTodoXBall)
	if !m.todoXBallSettingsOpen() || !session.HasText("浮球外观") {
		t.Fatal("the TodoX settings page did not show the floating ball controls")
	}
	back, err := session.Locate("button:返回上一页")
	check(err)
	if !paintedTextInBounds(session.Snapshot().Texts, "返回上一页", back.Bounds) {
		t.Fatal("the TodoX settings page needs a labeled back button")
	}
	preview, err := session.Locate("浮球搭配预览")
	check(err)
	check(session.Move(preview.Bounds.X+30, preview.Bounds.Y+30))
	form := m.activeTodoXSettings()
	if form.ball.preview.entered.IsZero() || form.ball.preview.pointer.X == 0 {
		t.Fatal("hovering the appearance sample did not start the preview")
	}
	check(session.ClickLabel("button:查看更多"))
	check(session.ClickLabel("button:猫猫"))
	waitForSave(func(settings todo.Settings) bool { return settings.BallMaterial == "folded-ear" })
	check(session.ClickLabel("button:C 星屑眼"))
	waitForSave(func(settings todo.Settings) bool {
		material, eyes := settings.BallAppearanceKeys()
		return material == "folded-ear" && eyes == "c"
	})
	check(session.ClickLabel("button:收起"))
	check(session.ClickLabel("slider:浮球透明度"))
	waitForSave(func(todo.Settings) bool { return true })
	previous := m.todoWorkbench().current.settings.BallOpacity
	check(session.Driver().Key(gfx.KeyLeft, 0))
	waitForSave(func(settings todo.Settings) bool { return settings.BallOpacity == previous-1 })
	check(session.ClickLabel("switch:贴边自动隐藏"))
	waitForSave(func(settings todo.Settings) bool { return !settings.BallAutoHide })
	check(session.ClickLabel("switch:浮球动画"))
	waitForSave(func(settings todo.Settings) bool { return !settings.BallAnimations })
	check(session.Move(preview.Bounds.X+30, preview.Bounds.Y+30))
	if !form.ball.preview.entered.IsZero() {
		t.Fatal("appearance preview still animated with the setting off")
	}
	check(session.ClickLabel("switch:显示桌面浮球"))
	if m.appSettings.draft.TodoXFloatingBall {
		t.Fatal("the desktop ball visibility switch did not save")
	}
	check(session.ClickLabel("button:找回浮球"))
	waitForSave(func(settings todo.Settings) bool {
		return settings.BallOpacity == 100 && m.appSettings.draft.TodoXFloatingBall
	})
	stored, err := m.todoWorkbench().database.Settings()
	check(err)
	if stored.BallMaterial != "folded-ear" || stored.BallEyes != "c" || stored.BallOpacity != 100 || stored.BallAutoHide || stored.BallAnimations {
		t.Fatalf("floating ball settings were not saved together: %+v", stored)
	}
	if output := os.Getenv("VIVA_PREVIEW_DIR"); output != "" {
		check(session.ClickLabel("button:查看更多"))
		check(session.Screenshot(filepath.Join(output, "todox-ball-settings.png")))
	}
	check(session.ClickLabel("button:返回上一页"))
	if m.appSettings.section != settingsOther || m.appSettings.query.Text() != "" {
		t.Fatal("the floating ball settings page did not return to Other")
	}
	check(session.ClickLabel("button:返回上一页"))
	if m.appSettings.query.Text() != "浮球透明度" || !session.HasText("搜索结果") {
		t.Fatal("returning again did not restore the settings search")
	}
	check(session.ClickLabel("button:返回上一页"))
	if m.appSettings.section != settingsOther || m.appSettings.query.Text() != "" {
		t.Fatal("leaving settings search did not restore Other")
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
	selectTodoXSettingsSection(t, session, m, settingsTodoXBall)
	visibility, err := session.Locate("switch:显示桌面浮球")
	check(err)
	if visibility.Checked || !m.todoXBallSettingsOpen() || !session.HasText("浮球外观") || panel.toolsMenu {
		t.Fatal("the TodoX settings gear should open the subpage even when the floating ball is hidden")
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
	selectTodoXSettingsSection(t, session, m, settingsTodoXBall)
	form := panel.preferences
	check(session.ClickLabel("button:还原面板大小"))
	check(session.WaitFor(func(app.Snapshot) bool {
		return !form.wide
	}, 2*time.Second))
	if panel.preferences != form || form.section != settingsTodoXBall || m.maximizedPanel != panelNone {
		t.Fatal("restoring the panel should preserve the selected settings page")
	}
	check(session.ClickLabel("button:全屏显示面板"))
	check(session.ClickLabel("button:返回上一页"))
	if m.todoPanel != panel || panel.preferences != nil || m.maximizedPanel != panelTodoX {
		t.Fatal("going back should return to the maximized TodoX workbench")
	}
}

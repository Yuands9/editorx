package editor

import (
	"os"
	"path/filepath"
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
	if _, err := session.Locate("button:浮球设置…"); err == nil {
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
	check(session.ClickLabel("button:浮球设置…"))
	waitForSave(func(settings todo.Settings) bool { return settings.BallOpacity == 100 })
	if m.appSettings.section != settingsTodoXBall || !session.HasText("浮球设置") || !session.HasText("浮球外观") {
		t.Fatal("the settings link did not open the floating ball subpage")
	}
	other, err := session.Locate("button:其他")
	check(err)
	if !other.Selected {
		t.Fatal("Other should remain the active category in the floating ball subpage")
	}
	if _, err := session.Locate("button:浮球设置"); err == nil {
		t.Fatal("the floating ball subpage appeared in the category menu")
	}
	back, err := session.Locate("button:返回上一页")
	check(err)
	if back.Bounds.X < other.Bounds.Right() || !paintedTextInBounds(session.Snapshot().Texts, "返回上一页", back.Bounds) {
		t.Fatal("the floating ball subpage needs a labeled back button in its content header")
	}
	preview, err := session.Locate("浮球搭配预览")
	check(err)
	check(session.Move(preview.Bounds.X+30, preview.Bounds.Y+30))
	if m.appSettings.todoXBall.preview.entered.IsZero() || m.appSettings.todoXBall.preview.pointer.X == 0 {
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
	if !m.appSettings.todoXBall.preview.entered.IsZero() {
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

func TestTodoXFloatingBallSettingsFromTaskMenu(t *testing.T) {
	m := newEditorApp()
	m.dataDirectory = t.TempDir()
	t.Setenv("LOCALAPPDATA", t.TempDir())
	preferences := defaultApplicationPreferences()
	preferences.TodoXEnabled, preferences.TodoXFloatingBall = true, false
	m.desktop = &editorDesktop{preferences: preferences, store: &sessionStore{windows: []*editorApp{m}}}
	m.applyModePreferences(preferences)
	t.Cleanup(m.desktop.todoWorkbench.close)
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
	visibility, err := session.Locate("menuitem:桌面浮球")
	check(err)
	settings, err := session.Locate("menuitem:浮球设置")
	check(err)
	tasks, err := session.Locate("menuitem:待办设置")
	check(err)
	if visibility.Checked || settings.Bounds.Y <= visibility.Bounds.Y || tasks.Bounds.Y <= settings.Bounds.Y {
		t.Fatal("floating ball settings should follow desktop ball visibility, including when hidden")
	}
	if output := os.Getenv("VIVA_PREVIEW_DIR"); output != "" {
		check(session.Screenshot(filepath.Join(output, "todox-ball-settings-menu.png")))
	}
	check(session.ClickLabel("menuitem:浮球设置"))
	if m.appSettings.section != settingsTodoXBall || !session.HasText("浮球外观") || panel.toolsMenu {
		t.Fatal("the TodoX menu did not open the floating ball subpage")
	}
	check(session.ClickLabel("button:返回上一页"))
	if m.appSettings.open || m.todoPanel != panel || panel.filter != "all" || !session.HasText("TodoX") {
		t.Fatal("returning from floating ball settings did not restore the same TodoX panel")
	}
}

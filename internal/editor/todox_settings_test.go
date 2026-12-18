package editor

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

func disableTodoXForTest(t *testing.T, m *editorApp) {
	t.Helper()
	preferences := defaultApplicationPreferences()
	preferences.TodoXEnabled = false
	if err := preferences.save(m.dataDirectory); err != nil {
		t.Fatal(err)
	}
	m.applyModePreferences(preferences.forMode(m.ide != nil))
}

func TestTodoXOpensFromSidebarByDefault(t *testing.T) {
	for _, mode := range []string{"EditorX", "IDE"} {
		t.Run(mode, func(t *testing.T) {
			m := newEditorApp()
			if mode == "IDE" {
				m = newIDEEditorApp()
			}
			m.dataDirectory = t.TempDir()
			m.menuLanguage = menuChinese
			t.Setenv("LOCALAPPDATA", t.TempDir())
			t.Cleanup(m.localTodoWorkbench.close)
			session := openTestSession(t, m)
			if err := session.ClickLabel("button:TodoX"); err != nil {
				t.Fatal(err)
			}
			if err := session.WaitFor(func(app.Snapshot) bool {
				return m.todoXEnabled && m.todoXEnablePrompt == nil && m.todoPanel != nil && m.todoWorkbench().current != nil
			}, 3*time.Second); err != nil {
				t.Fatal("first click should open the built-in workbench", err)
			}
			for _, size := range [][2]int{{1440, 900}, {900, 560}} {
				if err := session.Resize(size[0], size[1]); err != nil {
					t.Fatal(err)
				}
				var bounds gfx.Rect
				var tabWidth float32
				for _, label := range []string{"列表", "看板", "日历", "记录", "项目"} {
					hit, err := session.Locate("tab:" + label)
					if err != nil {
						t.Fatal(err)
					}
					if tabWidth == 0 {
						bounds, tabWidth = hit.Bounds, hit.Bounds.Width
					}
					if hit.Bounds.Y != bounds.Y || hit.Bounds.Width < tabWidth-1 || hit.Bounds.Width > tabWidth+1 {
						t.Fatalf("TodoX tabs do not share a row equally at %v: %q %+v", size, label, hit.Bounds)
					}
					bounds.Width = hit.Bounds.X + hit.Bounds.Width - bounds.X
				}
				if bounds.Width < m.todoPanel.bounds.Width-40 {
					t.Fatalf("TodoX tabs leave unused space at %v: tabs=%.0f panel=%.0f", size, bounds.Width, m.todoPanel.bounds.Width)
				}
			}
		})
	}
}

func TestTodoXSidebarEnablePrompt(t *testing.T) {
	for _, mode := range []string{"EditorX", "EditorX IDE"} {
		t.Run(mode, func(t *testing.T) {
			m := newEditorApp()
			if mode == "EditorX IDE" {
				m = newIDEEditorApp()
			}
			m.dataDirectory = t.TempDir()
			disableTodoXForTest(t, m)
			t.Setenv("LOCALAPPDATA", t.TempDir())
			t.Cleanup(m.localTodoWorkbench.close)
			session := openTestSession(t, m)
			check := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			click := func(label string) {
				t.Helper()
				check(session.ClickLabel(label))
			}
			check(session.Resize(1120, 760))
			click("button:TodoX")
			if m.todoXEnablePrompt == nil || !m.todoXEnablePrompt.openPanel || m.todoXEnabled || m.todoWorkbench().pending != nil {
				t.Fatal("the disabled TodoX entry should offer to enable it")
			}
			click("button:取消")
			m.showSettings(settingsSidebar)
			check(session.Frame())
			if _, err := session.Locate("button:内置 TodoX 设置"); err == nil {
				t.Fatal("obsolete sidebar settings button is still present")
			}
			click("switch:TodoX（内置版）")
			click("switch:TodoX（内置版）")
			if m.todoXEnablePrompt == nil || m.todoXEnablePrompt.openPanel || m.todoXEnabled ||
				m.appSettings.draft.Sidebar.ShowTodoX || m.todoWorkbench().pending != nil {
				t.Fatal("prompt changed settings before confirmation")
			}
			click("switch:桌面浮球")
			click("button:取消")
			preferences, err := m.applicationPreferences()
			check(err)
			if m.todoXEnablePrompt != nil || preferences.TodoXEnabled || !preferences.TodoXFloatingBall || preferences.Sidebar.ShowTodoX {
				t.Fatal("canceling the prompt wrote its draft")
			}
			click("switch:TodoX（内置版）")
			click("switch:桌面浮球")
			click("button:启用")
			preferences, err = m.applicationPreferences()
			check(err)
			if m.todoXEnablePrompt != nil || !preferences.TodoXEnabled || !preferences.Sidebar.ShowTodoX || preferences.TodoXFloatingBall {
				t.Fatal("confirming the prompt did not save the selected options")
			}

			m.showSettings(settingsOther)
			check(session.Frame())
			click("switch:启用内置 TodoX")
			click("button:关闭设置页")
			click("button:TodoX")
			if m.todoXEnablePrompt == nil || m.todoPanel != nil {
				t.Fatal("the visible TodoX icon should offer to enable the disabled feature")
			}
			click("button:启用")
			check(session.WaitFor(func(app.Snapshot) bool { return m.todoPanel != nil && m.todoWorkbench().current != nil }, time.Second))
		})
	}
}

func TestTodoXMasterSwitchControlsPanelAndPreservesFloatingPreference(t *testing.T) {
	m := newEditorApp()
	m.dataDirectory = t.TempDir()
	disableTodoXForTest(t, m)
	t.Setenv("LOCALAPPDATA", t.TempDir())
	t.Cleanup(m.localTodoWorkbench.close)
	session := openTestSession(t, m)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(session.Resize(1040, 760))
	m.showSettings(settingsOther)
	check(session.Frame())
	if _, err := session.Locate("switch:桌面浮球"); err == nil {
		t.Fatal("floating settings should be hidden while TodoX is disabled")
	}
	m.openTodoXPanel()
	if m.todoPanel != nil || m.todoWorkbench().pending != nil {
		t.Fatal("disabled TodoX started a workbench")
	}
	check(session.ClickLabel("switch:启用内置 TodoX"))
	preferences, err := readApplicationPreferences(m.dataDirectory)
	check(err)
	if !preferences.TodoXEnabled || !preferences.TodoXFloatingBall || !m.todoXEnabled {
		t.Fatal("enabling TodoX did not apply its floating preference")
	}
	for _, label := range []string{"switch:桌面浮球", "switch:全局待办快捷键", "button:浮球设置…", "button:设置快捷键…"} {
		if _, err := session.Locate(label); err == nil {
			t.Fatalf("duplicate TodoX settings control in Other: %s", label)
		}
	}
	check(session.ClickLabel("button:内置 TodoX 设置"))
	other, err := session.Locate("button:其他")
	check(err)
	if !other.Selected {
		t.Fatal("the TodoX subpage should keep Other selected in the main settings navigation")
	}
	check(session.ClickLabel("button:浮球设置"))
	check(session.ClickLabel("switch:显示桌面浮球"))
	check(session.ClickLabel("button:其他"))
	check(session.ClickLabel("button:打开待办"))
	check(session.WaitFor(func(app.Snapshot) bool { return m.todoPanel != nil && m.todoWorkbench().current != nil }, time.Second))
	m.showSettings(settingsOther)
	check(session.Frame())
	check(session.ClickLabel("switch:启用内置 TodoX"))
	preferences, err = readApplicationPreferences(m.dataDirectory)
	check(err)
	if preferences.TodoXEnabled || preferences.floatingBallEnabled() || m.todoPanel != nil || m.todoWorkbench().database != nil {
		t.Fatal("disabling TodoX did not close the workbench or retain its settings")
	}
	if _, err := session.Locate("button:打开独立版"); err != nil {
		t.Fatal("the standalone app should remain available")
	}
	check(session.ClickLabel("switch:启用内置 TodoX"))
	preferences, err = readApplicationPreferences(m.dataDirectory)
	check(err)
	if !preferences.TodoXEnabled || preferences.floatingBallEnabled() {
		t.Fatal("re-enabling TodoX lost the manual floating-ball preference")
	}
	check(session.ClickLabel("button:内置 TodoX 设置"))
	selectTodoXSettingsSection(t, session, m, settingsShortcuts)
	check(session.ClickLabel("switch:全局待办快捷键"))
	preferences, err = readApplicationPreferences(m.dataDirectory)
	check(err)
	if preferences.TodoXBackground {
		t.Fatal("the TodoX shortcut switch did not save")
	}
	check(session.ClickLabel("switch:全局待办快捷键"))
	if err := session.WaitFor(func(app.Snapshot) bool {
		_, err := session.Locate("button:Ctrl+Alt+T")
		return m.appSettings.section == settingsTodoX && err == nil
	}, 2*time.Second); err != nil {
		service := m.todoWorkbench()
		t.Fatalf("shortcut page %q, query %q, enabled=%t, ready=%t, pending=%t, error=%v: %v (%v)",
			m.appSettings.section, m.appSettings.query.Text(), m.todoXEnabled, service.current != nil,
			service.pending != nil, service.problem, err, session.Texts())
	}
	check(session.ClickLabel("button:Ctrl+Alt+T"))
	for _, key := range "acvx" {
		_, err := session.Driver().ShortcutChord(gfx.ModifierControl, key)
		check(err)
		if !m.shortcutEditing().recording() || m.shortcutEditing().problem == "" {
			t.Fatalf("TodoX accepted Ctrl+%c as a global shortcut", key)
		}
		if _, err := parseTodoXShortcut("Ctrl+" + string(key)); err == nil {
			t.Fatalf("an existing Ctrl+%c binding could still register globally", key)
		}
	}
	_, err = session.Driver().ShortcutChord(gfx.ModifierControl|gfx.ModifierAlt, 'y')
	check(err)
	if !session.HasText("Ctrl+Alt+Y 已用于「全局快速添加」。") {
		t.Fatal("duplicate TodoX shortcuts must show a conflict")
	}
	_, err = session.Driver().ShortcutChord(gfx.ModifierControl|gfx.ModifierShift, 't')
	check(err)
	check(session.WaitFor(func(app.Snapshot) bool { return session.HasText("Ctrl+Shift+T") }, time.Second))
	check(session.ClickLabel("button:Ctrl+Alt+Y"))
	check(session.ClickLabel("button:清除"))
	check(session.WaitFor(func(app.Snapshot) bool { return session.HasText("未绑定") }, time.Second))
	config, err := m.todoWorkbench().database.Settings()
	check(err)
	if config.Hotkey != "Ctrl+Shift+T" || config.CaptureHotkey != "" {
		t.Fatalf("shortcut settings were not saved: %q, %q", config.Hotkey, config.CaptureHotkey)
	}
	check(session.ClickLabel("button:未绑定"))
	check(session.ClickLabel("button:恢复默认"))
	check(session.WaitFor(func(app.Snapshot) bool { return session.HasText("Ctrl+Alt+Y") }, time.Second))
	check(session.ClickLabel("button:Ctrl+Shift+T"))
	check(session.Driver().Key(gfx.KeyEscape, 0))
	if !m.appSettings.open || m.shortcutEditing().recording() || !session.HasText("Ctrl+Shift+T") {
		t.Fatal("canceling shortcut recording should keep the previous binding and settings page")
	}
	check(session.ClickLabel("button:恢复默认待办快捷键"))
	check(session.WaitFor(func(app.Snapshot) bool {
		return m.todoWorkbench().pending == nil && session.HasText("Ctrl+Alt+T") && session.HasText("Ctrl+Alt+Y")
	}, time.Second))
	check(session.ClickLabel("button:返回上一页"))
	if !m.appSettings.open || m.appSettings.section != settingsOther || !session.HasText(todoXBuiltInLabel) {
		t.Fatal("the shortcut settings back button did not return to the TodoX settings page")
	}
	check(session.ClickLabel("button:打开待办"))
	panel := m.todoPanel
	panel.filter = "all"
	check(session.ClickLabel("button:TodoX 设置"))
	selectTodoXSettingsSection(t, session, m, settingsShortcuts)
	form := panel.preferences
	if m.appSettings.open || form == nil || !session.HasText("全局打开待办") {
		t.Fatal("TodoX should show its shortcut bindings directly")
	}
	check(session.ClickLabel("button:Ctrl+Alt+T"))
	if err := session.WaitFor(func(snapshot app.Snapshot) bool {
		return !form.shortcutEdit.id.IsZero() && snapshot.Focused == form.shortcutEdit.id
	}, time.Second); err != nil {
		t.Fatalf("docked shortcut capture did not take focus (focused %v, capture %v): %v", session.Driver().Snapshot().Focused, form.shortcutEdit.id, session.Texts())
	}
	handled, err := session.Driver().ShortcutChord(gfx.ModifierControl|gfx.ModifierShift, 't')
	check(err)
	if err := session.WaitFor(func(app.Snapshot) bool { return session.HasText("Ctrl+Shift+T") }, time.Second); err != nil {
		t.Fatalf("docked shortcut capture did not save (handled %t, recording %t, error %q): %v", handled, form.shortcutEdit.recording(), form.shortcutEdit.problem, session.Texts())
	}
	check(session.ClickLabel("button:恢复默认待办快捷键"))
	check(session.WaitFor(func(app.Snapshot) bool { return session.HasText("Ctrl+Alt+T") }, time.Second))
	for _, section := range []string{settingsAppearance, settingsAI, settingsUpdate, settingsAbout} {
		if _, err := session.Locate("tab:" + section); err == nil {
			t.Fatalf("unrelated TodoX settings page: %s", section)
		}
	}
	selectTodoXSettingsSection(t, session, m, todoXSettingsCategories)
	check(session.ClickLabel("button:添加分类"))
	check(session.Type("样例分类"))
	check(session.ClickLabel("button:保存"))
	check(session.WaitFor(func(app.Snapshot) bool {
		data := m.todoWorkbench().current
		return len(data.categories) > 3 && form.categoryEdit == nil
	}, time.Second))
	check(session.ClickLabel("button:排序 样例分类"))
	check(session.Driver().Key(gfx.KeyUp, 0))
	check(session.WaitFor(func(app.Snapshot) bool {
		categories := m.todoWorkbench().current.categories
		return categories[len(categories)-2].Name == "样例分类"
	}, time.Second))
	if output := os.Getenv("VIVA_PREVIEW_DIR"); output != "" {
		check(session.Screenshot(filepath.Join(output, "TodoX-Docked-Category-Settings.png")))
	}
	check(session.Resize(700, 760))
	selectTodoXSettingsSection(t, session, m, settingsShortcuts)
	if output := os.Getenv("VIVA_PREVIEW_DIR"); output != "" {
		check(session.Screenshot(filepath.Join(output, "TodoX-Compact-Shortcut-Settings.png")))
	}
	if form.wide || !session.HasText("全局打开待办") {
		t.Fatalf("compact TodoX settings should expose the same shortcut controls (wide %t, section %q): %v", form.wide, form.section, session.Texts())
	}
	check(session.ClickLabel("button:返回上一页"))
	if m.appSettings.open || m.todoPanel != panel || panel.preferences != nil || panel.filter != "all" {
		t.Fatal("leaving TodoX settings did not restore the task list")
	}
}

func TestTodoXDownloadEntry(t *testing.T) {
	stubTodoXDownload(t, http.StatusPartialContent)
	for _, ide := range []bool{false, true} {
		name := "EditorX"
		if ide {
			name = "EditorX IDE"
		}
		t.Run(name, func(t *testing.T) {
			m := newEditorApp()
			if ide {
				m = newIDEEditorApp()
			}
			m.menuLanguage, m.dataDirectory = menuChinese, t.TempDir()
			m.setLightMode(false)
			m.showSettings(settingsAppearance)
			session := openTestSession(t, m)
			check := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			check(session.Resize(1120, 720))
			about, err := session.Locate("button:关于")
			check(err)
			other, err := session.Locate("button:其他")
			check(err)
			if other.Bounds.Y <= about.Bounds.Y {
				t.Fatal("Other should be below About")
			}
			check(session.ClickLabel("button:其他"))
			check(session.Frame())
			if !session.HasText("TodoX（独立版）") {
				t.Fatal("Other did not show TodoX")
			}
			m.appSettings.query.SetText("TodoX")
			check(session.Frame())
			check(session.ClickLabel("button:打开 其他"))
			check(session.Frame())
			if m.appSettings.section != settingsOther || !session.HasText("TodoX（独立版）") || session.HasText("同系列应用") {
				t.Fatal("TodoX is not visible from Other or settings search")
			}
			if _, err := session.Locate("button:TodoX"); err != nil || !m.todoXEnabled {
				t.Fatalf("the default built-in workbench should be available alongside the standalone download: %v", err)
			}
			if _, err := session.Locate("button:打开独立版"); err != nil {
				t.Fatal("TodoX is missing its Open button", err)
			}
			for _, channel := range []struct{ label, expected string }{
				{"GitHub 下载", todoxGitHubRelease}, {"CNB 镜像", todoxCNBRelease},
			} {
				check(session.ClickLabel("button:下载"))
				check(session.ClickLabel("menuitem:" + channel.label))
				check(session.WaitFor(func(app.Snapshot) bool {
					url, ok := session.Driver().LastOpenedURL()
					return ok && url == channel.expected
				}, 3*time.Second))
			}
			if output := os.Getenv("VIVA_PREVIEW_DIR"); output != "" && ide {
				check(session.Screenshot(filepath.Join(output, "todox-settings.png")))
				m.setLightMode(true)
				check(session.Frame())
				check(session.Screenshot(filepath.Join(output, "todox-settings-light.png")))
			}
		})
	}
}

func stubTodoXDownload(t *testing.T, status int) {
	t.Helper()
	old := editorUpdateHTTP
	editorUpdateHTTP = &http.Client{Transport: updateTestTransport(func(request *http.Request) (*http.Response, error) {
		if request.URL.String() != todoXDownloadProbe || request.Header.Get("Range") != "bytes=0-0" {
			t.Errorf("unexpected TodoX download probe: %s", request.URL)
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader("")), Request: request}, nil
	})}
	t.Cleanup(func() { editorUpdateHTTP = old })
}

func TestTodoXDownloadOffersCNBOnForbidden(t *testing.T) {
	stubTodoXDownload(t, http.StatusForbidden)
	m := newEditorApp()
	m.dataDirectory = t.TempDir()
	m.showSettings(settingsOther)
	session := openTestSession(t, m)
	if err := session.ClickLabel("button:下载"); err != nil {
		t.Fatal(err)
	}
	if err := session.ClickLabel("menuitem:GitHub 下载"); err != nil {
		t.Fatal(err)
	}
	if err := session.WaitFor(func(app.Snapshot) bool { return m.todoXDownload.open }, 3*time.Second); err != nil {
		t.Fatal(err)
	}
	if url, opened := session.Driver().LastOpenedURL(); opened {
		t.Fatalf("blocked GitHub download opened automatically: %s", url)
	}
	if err := session.ClickLabel("button:从 CNB 下载"); err != nil {
		t.Fatal(err)
	}
	if url, ok := session.Driver().LastOpenedURL(); !ok || url != todoxCNBRelease {
		t.Fatalf("CNB button opened %q", url)
	}
}

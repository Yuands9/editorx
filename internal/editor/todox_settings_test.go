package editor

import (
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"path/filepath"
	"testing"
)

func TestTodoXSidebarEnablePrompt(t *testing.T) {
	for _, mode := range []string{"EditorX", "EditorX IDE"} {
		t.Run(mode, func(t *testing.T) {
			m := newEditorApp()
			if mode == "EditorX IDE" {
				m = newIDEEditorApp()
			}
			m.dataDirectory = t.TempDir()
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
				t.Fatal("the default TodoX entry should offer to enable it")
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
	check(session.ClickLabel("switch:桌面浮球"))
	check(session.ClickLabel("button:打开待办"))
	check(session.WaitFor(func(app.Snapshot) bool { return m.todoPanel != nil && m.todoWorkbench().current != nil }, time.Second))
	m.showSettings(settingsOther)
	check(session.Frame())
	check(session.ClickLabel("switch:启用内置 TodoX"))
	preferences, err = readApplicationPreferences(m.dataDirectory)
	check(err)
	if preferences.TodoXEnabled || preferences.TodoXFloatingBall || m.todoPanel != nil || m.todoWorkbench().database != nil {
		t.Fatal("disabling TodoX did not close the workbench or retain its settings")
	}
	if _, err := session.Locate("button:打开独立版"); err != nil {
		t.Fatal("the standalone app should remain available")
	}
	check(session.ClickLabel("switch:启用内置 TodoX"))
	preferences, err = readApplicationPreferences(m.dataDirectory)
	check(err)
	if !preferences.TodoXEnabled || preferences.TodoXFloatingBall {
		t.Fatal("re-enabling TodoX lost the manual floating-ball preference")
	}
	check(session.ClickLabel("button:设置快捷键…"))
	if err := session.WaitFor(func(app.Snapshot) bool {
		_, err := session.Locate("button:Ctrl+Alt+T")
		return m.appSettings.section == settingsShortcuts && err == nil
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
		if !m.appSettings.shortcutEdit.recording() || m.appSettings.shortcutEdit.problem == "" {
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
	if !m.appSettings.open || m.appSettings.shortcutEdit.recording() || !session.HasText("Ctrl+Shift+T") {
		t.Fatal("canceling shortcut recording should keep the previous binding and settings page")
	}
	check(session.ClickLabel("button:返回上一页"))
	if !m.appSettings.open || m.appSettings.section != settingsOther || !session.HasText(todoXBuiltInLabel) {
		t.Fatal("the shortcut settings back button did not return to the TodoX settings page")
	}
	check(session.ClickLabel("button:打开待办"))
	check(session.ClickLabel("button:待办操作"))
	check(session.ClickLabel("menuitem:待办设置"))
	form := m.todoPanel.preferences
	backup, err := session.Locate("combobox:自动备份")
	check(err)
	shortcut, err := session.Locate("button:设置快捷键…")
	check(err)
	if shortcut.Bounds.Y <= backup.Bounds.Bottom() {
		t.Fatal("the shortcut link should be below the backup settings")
	}
	check(session.ClickLabel("button:设置快捷键…"))
	check(session.ClickLabel("button:返回上一页"))
	if m.appSettings.open || m.todoPanel == nil || m.todoPanel.preferences != form || !session.HasText("待办设置") {
		t.Fatal("going back did not restore the TodoX workbench settings")
	}
	check(session.ClickLabel("button:返回上一页"))
	if m.todoPanel == nil || m.todoPanel.preferences != nil {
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
			if _, err := session.Locate("button:TodoX"); err != nil || m.todoXEnabled {
				t.Fatalf("TodoX should show its sidebar entry while staying disabled: %v", err)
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
		if !strings.HasSuffix(request.URL.Path, "/download/TodoX.exe") || request.Header.Get("Range") != "bytes=0-0" {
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

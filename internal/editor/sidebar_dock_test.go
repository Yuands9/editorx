package editor

import (
	"testing"

	"github.com/vivaui/viva/gfx"
)

func TestSidebarHorizontalDockAndHiddenRail(t *testing.T) {
	m := newEditorApp()
	m.dataDirectory = t.TempDir()
	m.translationEnabled = true
	m.addTab(document{saved: "test document", eol: "LF"}, "dock.txt")
	m.applySidebarPreferences(sidebarPreferences{Position: "top", Transparent: true})
	s := openTestSession(t, m)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(s.Resize(900, 560))
	for _, position := range []string{"top", "bottom"} {
		m.applySidebarPreferences(sidebarPreferences{Position: position, Transparent: true})
		check(s.Frame())
		save, err := s.Locate("button:保存文件")
		check(err)
		editor, err := s.Locate("textfield:代码编辑区")
		check(err)
		if position == "top" && save.Bounds.Y >= editor.Bounds.Y ||
			position == "bottom" && save.Bounds.Y <= editor.Bounds.Y {
			t.Fatalf("toolbar did not dock at %s: save %v editor %v", position, save.Bounds, editor.Bounds)
		}
		if m.translation == nil {
			check(s.ClickLabel("button:翻译"))
		}
		entry, err := s.Locate("textfield:查询文本")
		check(err)
		editor, err = s.Locate("textfield:代码编辑区")
		check(err)
		if position == "top" && entry.Bounds.Y >= editor.Bounds.Y ||
			position == "bottom" && entry.Bounds.Y <= editor.Bounds.Y {
			t.Fatalf("tool panel did not follow %s: tool %v editor %v", position, entry.Bounds, editor.Bounds)
		}
	}
	m.translation = nil
	m.applySidebarPreferences(sidebarPreferences{Position: "bottom", Hidden: true})
	check(s.Frame())
	if _, err := s.Locate("button:设置"); err == nil {
		t.Fatal("hidden rail still presents a settings button")
	}
	before, err := s.Locate("textfield:代码编辑区")
	check(err)
	check(s.Move(500, 558))
	check(s.Frame())
	if _, err := s.Locate("button:设置"); err != nil {
		t.Fatal("pointer over the bottom edge did not reveal the toolbar", err)
	}
	after, err := s.Locate("textfield:代码编辑区")
	check(err)
	if after.Bounds != before.Bounds {
		t.Fatal("revealing a hidden toolbar moved the editor")
	}
	entry, err := s.Locate("button:翻译")
	check(err)
	check(s.Move(entry.Bounds.X+10, entry.Bounds.Y+10))
	check(s.Frame())
	if _, err := s.Locate("button:设置"); err != nil {
		t.Fatal("toolbar collapsed when entering its buttons", err)
	}
	check(s.Move(500, 230))
	check(s.Frame())
	if _, err := s.Locate("button:设置"); err == nil {
		t.Fatal("toolbar remained visible after leaving its edge")
	}
	check(s.ClickLabel("button:主菜单"))
	if _, err := s.Locate("menuitem:显示工具栏"); err != nil {
		t.Fatal("hidden rail has no recovery action", err)
	}
	check(s.Keys("Escape"))
	m.showSettings(settingsSidebar)
	m.appSettings.draft.Sidebar.Transparent = true
	m.appSettings.draft.Sidebar.Transparency = 65
	m.saveApplicationSettings()
	check(s.Resize(1250, 1120))
	check(s.Frame())
	check(s.ClickLabel("slider:工具栏透明度"))
	previous := m.sidebarPrefs.transparencyPercent()
	check(s.Driver().Key(gfx.KeyLeft, 0))
	check(s.Frame())
	if m.sidebarPrefs.transparencyPercent() != previous-1 {
		t.Fatalf("toolbar transparency did not persist its keyboard-adjusted value: before %d, saved %d, draft %d, slider %.0f, dragging %v",
			previous, m.sidebarPrefs.transparencyPercent(), m.appSettings.draft.Sidebar.Transparency, m.appSettings.sidebarTransparency.Value, m.appSettings.sidebarTransparency.Dragging())
	}
}

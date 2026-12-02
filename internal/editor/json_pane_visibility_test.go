package editor

import (
	"strings"
	"testing"

	"github.com/vivaui/viva/ui"
)

func TestJSONPaneVisibilityAndSession(t *testing.T) {
	m := newEditorApp()
	tab := m.addTab(document{saved: `{"value":1}`}, "sample.json")
	s := openTestSession(t, m)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	both, err := s.Locate("JSON 处理结果")
	check(err)
	check(s.ClickLabel("button:收起源文件"))
	result, err := s.Locate("JSON 处理结果")
	check(err)
	if _, err := s.Locate("代码编辑区"); err == nil || result.Bounds.Width <= both.Bounds.Width ||
		m.splitEditingPane() != tab.result {
		t.Fatal("closing the source did not leave a full-width result editor")
	}
	tab.result.replace(`{"value":2}`)
	check(s.Frame())
	if !strings.Contains(tab.source.text.CommittedString(), `"value": 2`) {
		t.Fatal("a result edit did not sync to the hidden source")
	}
	handled, err := s.Driver().ShortcutChord(ui.Ctrl, 'f')
	check(err)
	if !handled || !tab.search.open || tab.search.target != tab.result {
		t.Fatal("find did not target the visible result")
	}
	check(s.Keys("escape"))
	restored := newEditorApp()
	restored.restoreSession(m.snapshotSession())
	if restored.active == nil || restored.active.jsonPane != jsonResultOnly {
		t.Fatal("single pane did not survive restoring the session")
	}
	check(s.ClickLabel("button:显示源文件"))
	if _, err := s.Locate("代码编辑区"); err != nil {
		t.Fatal(err)
	}
	check(s.ClickLabel("button:收起处理结果"))
	if _, err := s.Locate("JSON 处理结果"); err == nil || m.splitEditingPane() != tab.source {
		t.Fatal("closing the result did not leave the source editor")
	}
	tab.source.replace(`{"value":3}`)
	check(s.Frame())
	check(s.Resize(468, 660))
	check(s.ClickLabel("button:显示处理结果"))
	check(s.Frame())
	if tab.jsonPane != jsonBothPanes || !tab.jsonStacked ||
		!strings.Contains(tab.result.text.CommittedString(), `"value": 3`) {
		t.Fatal("the narrow layout did not restore two panes and the current result")
	}
}

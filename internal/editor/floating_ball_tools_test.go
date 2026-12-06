package editor

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFloatingBallToolsReadTrialDataAndRememberPage(t *testing.T) {
	directory := t.TempDir()
	legacy := `{"pinned":[{"Path":"sample.md"}],"draft":"# draft","markdown":true,"placement":{"X":123,"Saved":true}}`
	if err := os.WriteFile(filepath.Join(directory, "floating-ball.json"), []byte(legacy), 0600); err != nil {
		t.Fatal(err)
	}
	d := &editorDesktop{store: &sessionStore{directory: directory}}
	m := newEditorApp()
	m.desktop = d
	m.todoXEnabled = false // Exercise standalone floating tools with the workbench disabled.
	m.openTodoXPanelAt(ballPageOpen)
	d.loadFloatingBallTools().panel = m
	session := openTestSession(t, m)
	click := func(label string) {
		t.Helper()
		if err := session.ClickLabel(label); err != nil {
			t.Fatal(err)
		}
	}
	click("button:已固定")
	if !session.HasText("sample.md") || m.todoWorkbench().pending != nil {
		t.Fatal("pinned entries should be available without loading TodoX")
	}
	click("button:记一笔")
	state := d.loadFloatingBallTools()
	if state.draft.Text() != "# draft" || !state.markdown {
		t.Fatal("the previous draft and its format were not restored")
	}
	state.draft.SetText("# revised")
	if err := session.Frame(); err != nil {
		t.Fatal(err)
	}
	click("button:保存草稿")
	click("button:剪贴板工具")
	m.todoPanel.floating.clipboard.SetText(`{"amount":9007199254740993}`)
	if err := session.Frame(); err != nil {
		t.Fatal(err)
	}
	click("button:转换")
	if !strings.Contains(m.todoPanel.floating.result, "9007199254740993") {
		t.Fatalf("JSON formatter altered a number: %q", m.todoPanel.floating.result)
	}
	click("button:待办")
	if !session.HasText("启用 TodoX") {
		t.Fatal("the TodoX page should offer to enable the built-in workbench")
	}
	reloaded := (&editorDesktop{store: d.store}).loadFloatingBallTools()
	if reloaded.lastPage != ballPageTodo || reloaded.draft.Text() != "# revised" || reloaded.data.Placement == nil ||
		reloaded.data.Placement.X != 123 || len(reloaded.data.Pinned) != 1 {
		t.Fatalf("saving a draft or page discarded older values: %+v", reloaded.data)
	}
}

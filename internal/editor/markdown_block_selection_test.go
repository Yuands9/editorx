package editor

import (
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
)

func TestMarkdownBatchTaskTogglePreservesSelectionsAndUndo(t *testing.T) {
	const source = "开头\n\n安排任务\n\n- [x] 已完成\n\n# 确认结果\n\n结尾"
	const applied = "开头\n\n- [ ] 安排任务\n\n- [x] 已完成\n\n- [ ] 确认结果\n\n结尾"
	const cleared = "开头\n\n安排任务\n\n已完成\n\n确认结果\n\n结尾"
	m := newEditorApp()
	tab := m.addTab(document{saved: source}, "批量任务.md")
	session := openTestSession(t, m)
	editor := tab.source.text
	from := strings.Index(source, "安排任务") + len("安")
	to := strings.Index(source, "确认结果") + len("确认")
	markdownLiveClick(t, session, tab, from)
	editor.SetSelection(text.Range{Start: editor.RuneIndex(to), End: editor.RuneIndex(from)})
	if err := session.Frame(); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{applied, cleared} {
		if err := session.ClickLabel("button:任务清单"); err != nil {
			t.Fatal(err)
		}
		got, selection := editor.CommittedString(), editor.Selection()
		chosen := got[editor.ByteOffset(selection.Start):editor.ByteOffset(selection.End)]
		if got != want || !strings.HasPrefix(chosen, "排任务") || !strings.HasSuffix(chosen, "确认") || editor.Caret() != selection.Start {
			t.Fatalf("got %q and selected %q with caret %d, want %q with original selection", got, chosen, editor.Caret(), want)
		}
	}
	for _, want := range []string{applied, source} {
		if err := session.Keys("Ctrl+Z"); err != nil {
			t.Fatal(err)
		}
		if got := editor.CommittedString(); got != want {
			t.Fatalf("undo = %q, want %q", got, want)
		}
	}
}

func TestMarkdownBatchHeadingSelectionLeavesNextBlockAlone(t *testing.T) {
	const source = "第一段\n\n第二段\n\n保留正文"
	m := newEditorApp()
	tab := m.addTab(document{saved: source}, "批量标题.md")
	session := openTestSession(t, m)
	editor := tab.source.text
	markdownLiveClick(t, session, tab, 0)
	editor.SetSelection(text.Range{End: editor.RuneIndex(strings.Index(source, "保留正文"))})
	handled, err := session.Driver().ShortcutChord(gfx.ModifierControl|gfx.ModifierAlt, '3')
	if err != nil || !handled {
		t.Fatalf("heading shortcut handled=%t: %v", handled, err)
	}
	if got := editor.CommittedString(); got != "### 第一段\n\n### 第二段\n\n保留正文" {
		t.Fatalf("batch heading changed the neighboring block: %q", got)
	}
}

func TestMarkdownBatchFormatLeavesTableUnchanged(t *testing.T) {
	const source = "第一段\n\n| 项目 | 值 |\n| --- | --- |\n| 内容 | 记录 |\n\n最后一段"
	m := newEditorApp()
	tab := m.addTab(document{saved: source}, "混合选区.md")
	session := openTestSession(t, m)
	editor := tab.source.text
	markdownLiveClick(t, session, tab, 0)
	editor.SetSelection(text.Range{End: editor.RuneCount()})
	if err := session.Frame(); err != nil {
		t.Fatal(err)
	}
	if err := session.ClickLabel("button:任务清单"); err != nil {
		t.Fatal(err)
	}
	if got := editor.CommittedString(); got != source || editor.Selection().End != editor.RuneCount() {
		t.Fatalf("unsupported selection was partially edited: %q", got)
	}
}

package editor

import (
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"
)

func TestMarkdownRenderedCodeEditUndo(t *testing.T) {
	const opening = "````go linenos=1  \n"
	const closing = "````` \t"
	const oldCode = "\tfmt.Println(\"旧\")  "
	const newCode = "\tfmt.Println(\"新\")  \n\n```\n"
	const source = "前文\n\n" + opening + oldCode + "\n" + closing + "\n\n后文\n"
	m := newEditorApp()
	tab := m.addTab(document{saved: source, eol: "LF"}, "排版代码.md")
	tab.markdownMode = "分屏"
	s := openTestSession(t, m)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	ctrl := func(key rune) {
		t.Helper()
		if handled, err := s.Driver().ShortcutChord(gfx.ModifierControl, key); err != nil || !handled {
			t.Fatalf("Ctrl+%c was not handled: %v", key, err)
		}
	}
	anchor := tab.markdown.View.Anchors()[1]
	x := tab.markdownInput.bounds.X + 24
	y := tab.markdownInput.bounds.Y + (anchor.Top+anchor.Bottom)/2 - tab.markdown.Offset
	check(s.RightClick(x, y))
	check(s.ClickLabel("menuitem:编辑代码块"))
	edit := tab.markdownTextEdit
	if edit == nil || edit.field.Text() != oldCode {
		t.Fatal("the code editor did not open with the original whitespace and body")
	}
	ctrl('a')
	check(s.Type(newCode))
	check(s.Driver().Key(gfx.KeyEnter, gfx.ModifierControl))
	want := strings.Replace(source, oldCode, newCode, 1)
	if got := tab.source.text.CommittedString(); got != want || tab.markdownTextEdit != nil {
		t.Fatalf("code edit = %q, want %q, problem = %q", got, want, edit.problem)
	}
	ctrl('z')
	if got := tab.source.text.CommittedString(); got != source {
		t.Fatalf("code undo = %q, want %q", got, source)
	}
}

func TestMarkdownRenderedCodeClickEmptyFence(t *testing.T) {
	const source = "~~~text\n~~~"
	m := newEditorApp()
	tab := m.addTab(document{saved: source, eol: "LF"}, "空代码块.md")
	tab.markdownMode = "预览"
	s := openTestSession(t, m)
	if err := s.ClickLabel("button:排版编辑"); err != nil {
		t.Fatal(err)
	}
	anchor := tab.markdown.View.Anchors()[0]
	if err := s.Click(tab.markdownInput.bounds.X+24, tab.markdownInput.bounds.Y+anchor.Bottom-5); err != nil {
		t.Fatal(err)
	}
	if tab.markdownTextEdit != nil || !tab.markdownInput.live.caretVisible {
		t.Fatal("empty fence did not take an inline caret")
	}
	if err := s.Type("第一行"); err != nil {
		t.Fatal(err)
	}
	if got, want := tab.source.text.CommittedString(), "~~~text\n第一行\n~~~"; got != want || tab.markdownTextEdit != nil {
		t.Fatalf("empty fence edit = %q, want %q", got, want)
	}
}

func TestMarkdownRenderedCodePreservesFenceVariants(t *testing.T) {
	tests := []struct {
		name, source, initial, value, want string
	}{
		{
			name:    "quoted tilde fence with indentation and quote characters in code",
			source:  "> >  ~~~~ yaml attr=example  \n> >  key: |  \n> > > literal\n> >  ~~~~~ \n\n结尾",
			initial: "key: |  \n> literal",
			value:   "改动: |  \n > literal\n  next",
			want:    "> >  ~~~~ yaml attr=example  \n> >  改动: |  \n> >   > literal\n> >    next\n> >  ~~~~~ \n\n结尾",
		},
		{
			name:    "clear tagged fence body",
			source:  "  ```text key=value\n \t令牌\n  ````",
			initial: "\t令牌",
			value:   "",
			want:    "  ```text key=value\n  ````",
		},
		{
			name:    "unclosed opener at EOF",
			source:  "~~~toml",
			initial: "",
			value:   "value = 1",
			want:    "~~~toml\nvalue = 1",
		},
		{
			name:    "unclosed fence with original final newline",
			source:  "~~~toml\nvalue = 1\n",
			initial: "value = 1",
			value:   "",
			want:    "~~~toml\n",
		},
		{
			name:    "unclosed fence receives a trailing blank line",
			source:  "~~~toml\nvalue = 1",
			initial: "value = 1",
			value:   "value = 2\n",
			want:    "~~~toml\nvalue = 2\n\n",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			m := newEditorApp()
			tab := m.addTab(document{saved: tc.source, eol: "LF"}, "围栏.md")
			tab.markdownMode = "预览"
			openTestSession(t, m)
			if !m.openMarkdownTextEdit(tab, 0) {
				t.Fatal("could not open the fenced code block")
			}
			if got := tab.markdownTextEdit.field.Text(); got != tc.initial {
				t.Fatalf("code text = %q, want %q", got, tc.initial)
			}
			tab.markdownTextEdit.field.SetText(tc.value)
			if err := m.commitMarkdownTextEdit(tab); err != nil {
				t.Fatal(err)
			}
			if got := tab.source.text.CommittedString(); got != tc.want {
				t.Fatalf("updated code source = %q, want %q", got, tc.want)
			}
			tab.source.text.Undo()
			if got := tab.source.text.CommittedString(); got != tc.source {
				t.Fatalf("undo = %q, want %q", got, tc.source)
			}
		})
	}
}

func TestMarkdownRenderedCodeRejectsClosingFenceInBody(t *testing.T) {
	for _, source := range []string{"```text\n正文\n```\n\n尾段", "```text\n正文"} {
		m := newEditorApp()
		tab := m.addTab(document{saved: source, eol: "LF"}, "围栏结构.md")
		tab.markdownMode = "预览"
		openTestSession(t, m)
		if !m.openMarkdownTextEdit(tab, 0) {
			t.Fatal("could not open the fenced code block")
		}
		edit := tab.markdownTextEdit
		edit.field.SetText("正文\n```")
		if err := m.commitMarkdownTextEdit(tab); err == nil ||
			tab.source.text.CommittedString() != source || tab.markdownTextEdit != edit {
			t.Fatal("a closing fence in the draft changed the Markdown structure or lost the draft")
		}
	}
}

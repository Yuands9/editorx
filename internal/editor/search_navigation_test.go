package editor

import (
	"regexp"
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
)

func TestSearchPanelOffsetsSurviveAnotherQuery(t *testing.T) {
	m := newEditorApp()
	tab := m.addTab(document{saved: "first hit\nsecond hit\nfirst again", eol: "LF"}, "sample.log")
	s := openTestSession(t, m)
	tab.openSearch()
	tab.search.field.SetText("first")
	m.findAll(tab, false)
	workflowCheck(t, s.Frame())
	workflowCheck(t, s.DoubleClickLabel("结果 sample.log 行 1 列 1"))
	openSearchForTest(t, s, "second")
	workflowCheck(t, s.Frame())
	workflowCheck(t, s.Driver().Key(gfx.KeyEscape, 0))
	workflowCheck(t, s.Frame())
	workflowCheck(t, s.DoubleClickLabel("结果 sample.log 行 1 列 1"))
	if tab.source.text.Selection() != (text.Range{Start: 0, End: 5}) {
		t.Fatal("the original search row followed a newer query")
	}
}

func TestMarkdownReplaceStopsAtEndWithoutWrap(t *testing.T) {
	m := newEditorApp()
	tab := m.addTab(document{saved: "首处 候选项\n\n末处 候选项", eol: "LF"}, "demo.md")
	s := openTestSession(t, m)
	openSearchForTest(t, s, "候选项")
	workflowCheck(t, s.Frame())
	workflowCheck(t, s.ClickLabel("button:循环查找"))
	workflowCheck(t, s.ClickLabel("button:查找与替换"))
	workflowCheck(t, s.Type("完成"))
	workflowCheck(t, s.Frame())
	workflowCheck(t, s.ClickLabel("button:下一个匹配"))
	workflowCheck(t, s.Frame())
	if tab.search.wrap || tab.search.markdown.current != 1 {
		t.Fatal("last hit not selected")
	}
	workflowCheck(t, s.ClickLabel("button:替换"))
	workflowCheck(t, s.Frame())
	m.replaceMarkdownPreview(tab, false)
	if tab.search.markdown.current != -1 || tab.source.text.String() != "首处 候选项\n\n末处 完成" {
		t.Fatal("replacement wrapped")
	}
	tab.stepMarkdownPreviewSearch(-1)
	if tab.search.markdown.current != 0 {
		t.Fatal("previous hit not reachable after stopping")
	}
}

func TestSearchRegexpPagingMatchesStandardLibrary(t *testing.T) {
	value := "aA\n\nA界🙂\nword path\n1_2\nßΣσ\n"
	for _, pattern := range []string{".", "(?s:.)", "A", "[a-z]", "[Σ]", "^", "$", "a*", "(^a)|(界$)", "\\b", "\\B", "\\A|\\z", "\\b(\\w+)\\b", "(a)?(界)?", "(?s:^.*?$)", "\\s+|\\w+"} {
		for _, sensitive := range []bool{false, true} {
			q, err := (searchOptions{mode: searchRegexp, CaseSensitive: sensitive}).compile(pattern)
			workflowCheck(t, err)
			flags := "(?mi)"
			if sensitive {
				flags = "(?m)"
			}
			want := regexp.MustCompile(flags + pattern)
			hits := want.FindAllStringIndex(value, -1)
			i := 0
			for got := range q.All(value) {
				if i >= len(hits) || got.Start != hits[i][0] || got.End != hits[i][1] {
					t.Fatalf("%q at %d: got %v, want %v", pattern, i, got, hits)
				}
				i++
			}
			if i != len(hits) {
				t.Fatalf("%q found %d instead of %d", pattern, i, len(hits))
			}
			if got, _ := q.ReplaceAll(value, "[$1]"); got != want.ReplaceAllString(value, "[$1]") {
				t.Fatalf("%q expanded captures incorrectly: %q", pattern, got)
			}
		}
	}
}

func TestMarkdownLongAppendSnapshotsAndUndo(t *testing.T) {
	base := strings.Repeat("原始内容🙂\n", 9000)
	ed := text.NewEditor(base)
	ed.Insert("甲")
	first := ed.String()
	ed.Insert("🙂乙")
	second := ed.String()
	ed.BreakUndoGroup()
	ed.MoveTo(1, false)
	ed.Insert("中")
	if ed.String() != "原中"+second[len("原"):] || !ed.Undo() || ed.String() != second {
		t.Fatal("middle edit or undo changed the original snapshot")
	}
	ed.MoveTo(ed.RuneCount(), false)
	ed.Insert("末")
	if first != base+"甲" || second != first+"🙂乙" || ed.String() != second+"末" {
		t.Fatal("appending mutated a previous snapshot")
	}
}

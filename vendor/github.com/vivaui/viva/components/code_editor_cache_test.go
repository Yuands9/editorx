// Added for EditorX to verify its local Viva changes.
package components

import (
	"slices"
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"
)

func TestCodeEditorChangedLineMatchesFullLayout(t *testing.T) {
	padding := strings.Repeat("中文 text\r\n", 6300)
	for _, wrap := range []bool{true, false} {
		var cached CodeEditor
		for _, middle := range []string{"短", strings.Repeat("中 abc ", 16), "短", "段落🦊", "段落🐇",
			"组合e\u0301", "", "下一行\n新行", "含\t制表", "换行\r", "普通"} {
			value := "\t前缀\n" + padding + middle + "\r\n" + padding + "结尾\t"
			cached.fit(value, 13, wrap, 4)
			var full CodeEditor
			full.fit(value, 13, wrap, 4)
			if !slices.Equal(cached.rows, full.rows) || !slices.Equal(cached.shown, full.shown) ||
				cached.widest != full.widest || cached.lineCount != full.lineCount || cached.text != value {
				t.Fatalf("changed line %q differs from fresh layout, wrap=%v", middle, wrap)
			}
		}
	}
}

func TestBracketCacheFollowsTextAndCaret(t *testing.T) {
	var editor CodeEditor
	var canvas gfx.Canvas
	for _, sample := range []struct {
		value string
		caret int
		pair  [2]int
		found bool
	}{
		{"[1]", 0, [2]int{0, 2}, true},
		{"[1]", 0, [2]int{0, 2}, true},
		{"[中文]", 0, [2]int{0, 7}, true},
		{"[中文", 0, [2]int{}, false},
		{"[中文", 0, [2]int{}, false},
		{"[{}]", 2, [2]int{1, 2}, true},
		{"[{}]", 4, [2]int{0, 3}, true},
		{"abc", 1, [2]int{}, false},
	} {
		canvas.Reset()
		editor.Paint(&canvas, gfx.DarkTheme(), gfx.Rect{Width: 600, Height: 400}, CodeEditorSnapshot{Value: sample.value, Caret: sample.caret, MatchBrackets: true})
		if editor.bracketFound != sample.found || editor.bracketPair != sample.pair {
			t.Fatalf("%q caret %d: %v %v", sample.value, sample.caret, editor.bracketPair, editor.bracketFound)
		}
	}
}

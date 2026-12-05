package editor

import (
	"strings"
	"testing"
)

func TestAIReviewAppliesSelectedHunksAsOneUndo(t *testing.T) {
	const before = "改动一\n保留中段\n改动二\n保留结尾\n"
	const after = "采纳一\n保留中段\n跳过二\n保留结尾\n新增\n"
	m := newEditorApp()
	tab := m.addTab(document{saved: before, eol: "LF"}, "review.md")
	turn := &aiTurn{changes: []aiChange{{
		target: aiTarget{file: aiFileContext{ID: tab.id, Name: tab.name, Format: "Markdown", Text: before},
			base: before, end: len(before)}, value: after,
	}}}
	change := &turn.changes[0]
	change.prepareReview()
	if len(change.decisions) != 3 {
		t.Fatalf("want three review blocks, got %d", len(change.decisions))
	}
	copy(change.decisions, []aiReviewDecision{aiReviewAccepted, aiReviewRejected, aiReviewAccepted})
	if err := m.applyAIReview(turn, false); err != nil {
		t.Fatal(err)
	}
	const want = "采纳一\n保留中段\n改动二\n保留结尾\n新增\n"
	if got := tab.source.text.CommittedString(); got != want {
		t.Fatalf("applied hunks = %q, want %q", got, want)
	}
	if !tab.source.text.Undo() || tab.source.text.CommittedString() != before {
		t.Fatal("could not undo all accepted hunks in one step")
	}
}

func TestAIReviewValidatesSelectedJSON(t *testing.T) {
	const before = "{\n  \"a\": 1\n}\n"
	const after = "{\n  \"a\": 1,\n  \"b\": 2\n}\n"
	m := newEditorApp()
	tab := m.addTab(document{saved: before, eol: "LF"}, "review.json")
	change := aiChange{
		target: aiTarget{file: aiFileContext{ID: tab.id, Format: "JSON", Text: before}, base: before, end: len(before)},
		value:  strings.Replace(after, "  \"b\": 2\n", "", 1),
	}
	if _, err := m.prepareAIChange(&change, true); err == nil || tab.source.text.CommittedString() != before {
		t.Fatal("review applied an invalid partially selected JSON change")
	}
}

package editor

import (
	"strings"
	"testing"

	"github.com/vivaui/viva/text"
)

func editorAIChange(t *testing.T, tab *editorTab, value string) aiChange {
	t.Helper()
	target, err := aiTabTarget(tab, false)
	if err != nil {
		t.Fatal(err)
	}
	return aiChange{target: target, value: value}
}

func TestAIMultiFileReviewAndUndo(t *testing.T) {
	m := newEditorApp()
	m.dataDirectory = t.TempDir()
	const original = "first\nunchanged\nlast\n"
	left := m.addTab(document{saved: original}, "first.txt")
	right := m.addTab(document{saved: "old\n"}, "second.txt")
	turn := &aiTurn{prompt: "修改两个文件", changes: []aiChange{
		editorAIChange(t, left, "new first\nunchanged\nnew last\n"),
		editorAIChange(t, right, "new second\n"),
	}}
	m.ai.open, m.ai.turns = true, []*aiTurn{turn}
	session := openTestSession(t, m)
	click := func(label string) {
		t.Helper()
		if err := session.ClickLabel("button:" + label); err != nil {
			t.Fatal(err)
		}
	}
	click("审阅本轮修改 · 2 个文件")
	click("接受此块")
	click("下一块")
	click("拒绝此块")
	click("second.txt · 待审阅")
	click("接受整份")
	if left.source.text.String() != original || right.source.text.String() != "old\n" {
		t.Fatal("reviewing should not mutate the original documents")
	}
	click("应用已接受的修改")
	if got := left.source.text.String(); got != "new first\nunchanged\nlast\n" {
		t.Fatalf("selected blocks applied to first document: %q", got)
	}
	if got := right.source.text.String(); got != "new second\n" {
		t.Fatalf("accepted changes in second document: %q", got)
	}
	left.source.text.ReplaceRange(text.Range{Start: 0, End: 0}, "我的注释\n")
	left.source.text.ReplaceRange(text.Range{Start: left.source.text.RuneCount(), End: left.source.text.RuneCount()}, "我的结尾\n")
	click("撤销本轮改动")
	if got := left.source.text.String(); got != "我的注释\n"+original+"我的结尾\n" {
		t.Fatalf("undo should keep unrelated user edits: %q", got)
	}
	if m.ai.undoTurn != nil || right.source.text.String() != "old\n" {
		t.Fatal("undo did not restore the whole round")
	}
}

func TestAIReviewConflictsDoNotPartiallyApplyOrUndo(t *testing.T) {
	m := newEditorApp()
	left := m.addTab(document{saved: "old left"}, "left.txt")
	right := m.addTab(document{saved: "old right"}, "right.txt")
	turn := &aiTurn{changes: []aiChange{
		editorAIChange(t, left, "new left"),
		editorAIChange(t, right, "new right"),
	}}
	right.source.text.ReplaceRange(text.Range{Start: 0, End: 3}, "手改")
	if err := m.applyAIReview(turn, true); err == nil || left.source.text.String() != "old left" {
		t.Fatal("a changed file should prevent application to the other files")
	}
	if !right.source.text.Undo() {
		t.Fatal("restore original text before the second attempt")
	}
	if err := m.applyAIReview(turn, true); err != nil {
		t.Fatal(err)
	}
	right.source.text.ReplaceRange(text.Range{Start: 0, End: 3}, "手改")
	if err := m.undoAIReview(turn); err == nil || left.source.text.String() != "new left" || right.source.text.String() != "手改 right" {
		t.Fatal("a conflicting edit should prevent undo in every file")
	}
}

func TestAIHunksPreserveLineEndingsAndSelectionBoundaries(t *testing.T) {
	samples := []string{"", "\n", "a", "a\n", "\na", "a\n\n", "a\n\nb", "a\nb\na\n", "前\n后"}
	for _, before := range samples {
		for _, after := range samples {
			change := aiChange{target: aiTarget{file: aiFileContext{Text: before}, start: len("头")}, value: after}
			change.prepareReview()
			for i := range change.decisions {
				change.decisions[i] = aiReviewAccepted
			}
			patches, value := change.proposedPatches(false)
			editor := text.NewEditor("头" + before + "尾")
			replacements, err := aiTextReplacements(editor, patches)
			if err == nil {
				err = editor.ReplaceRanges(replacements)
			}
			if err != nil || value != after || editor.String() != "头"+after+"尾" {
				t.Fatalf("from %q to %q: patches=%+v, value=%q, target=%q, err=%v", before, after, patches, value, editor.String(), err)
			}
		}
	}
}

func TestAIReferenceEntriesPreviewBeforeSend(t *testing.T) {
	m := newIDEEditorApp()
	m.dataDirectory = t.TempDir()
	requests := serveAIContextTest(t, m)
	const original = "不要发送\n选区内容\n后面的正文"
	tab := m.addTab(document{saved: original}, "example.txt")
	session := openTestSession(t, m)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(session.ClickLabel("textfield:代码编辑区"))
	tab.source.text.SetSelection(text.Range{Start: len([]rune("不要发送\n")), End: len([]rune("不要发送\n选区内容"))})
	check(session.Frame())
	check(session.Keys("shift+f10"))
	check(session.ClickLabel("menuitem:将选区添加到 AI"))
	if len(m.ai.references) != 1 || m.ai.references[0].Text != "选区内容" || m.ai.references[0].Scope != "第 2 行" {
		t.Fatalf("unexpected selection reference: %+v", m.ai.references)
	}
	// Changing the live selection must not change the committed reference.
	tab.source.text.MoveTo(0, false)
	output := m.ide.build.activeOutput()
	output.output = &ideBuildRun{}
	output.diagnostics = []ideBuildDiagnostic{{path: "Example.java", message: "missing method", line: 13, column: 4}}
	m.showIDETool(ideProblems)
	check(session.Frame())
	check(session.ClickLabel("button:将此问题添加到 AI"))
	data := &gitReviewData{path: "service.go", staged: true, comparison: localHistoryComparison{
		old: document{saved: "return old\n"}, current: document{saved: "return new\n"},
	}}
	data.comparison.compareLines()
	m.tools.git.review = &gitReviewState{open: true, data: data}
	check(session.Frame())
	check(session.ClickLabel("button:将差异添加到 AI"))
	if m.tools.git.review != nil {
		t.Fatal("the Git dialog should hand focus back to the AI composer")
	}
	if len(m.ai.references) != 3 || len(m.ai.attachments) != 0 || len(requests) != 0 {
		t.Fatal("adding the references should neither send a request nor attach the full file")
	}
	check(session.ClickLabel("button:查看引用 · 3 项"))
	check(session.Frame())
	if m.ai.referencePreview == nil || !m.ai.referencePreviewOpen {
		t.Fatalf("the preview button did not open the modal (settings=%t blocked=%t)", m.appSettings.open, m.interactionBlocked())
	}
	check(session.ClickLabel("button:Git 差异 · service.go"))
	if m.ai.referencePreview == nil {
		t.Fatal("the difference cannot be previewed before sending")
	}
	if _, err := session.Locate("引用正文"); err != nil {
		t.Fatal("the preview did not render the reference contents", err)
	}
	if !strings.Contains(m.ai.referencePreview.Text, "-return old\n+return new\n") {
		t.Fatal("the preview did not retain the displayed difference")
	}
	check(session.Keys("escape"))
	if m.ai.referencePreview != nil {
		t.Fatal("Escape did not close the preview")
	}
	m.ai.mode = aiAsk
	m.ai.prompt.SetText("帮我看下这几个地方有什么关系")
	check(session.Frame())
	check(session.ClickLabel("button:发送给模型"))
	request := waitForAIContext(t, m, session, requests)
	if len(request.References) != 3 || len(request.Files) != 0 ||
		request.References[0].Text != "选区内容" || request.References[1].Text != "missing method" ||
		request.References[1].Scope != "13:4" || request.References[2].Text != m.ai.references[2].Text {
		t.Fatalf("request differs from the prepared references: %+v", request)
	}
}

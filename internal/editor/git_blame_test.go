package editor

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
)

func TestIDEGitLineHistory(t *testing.T) {
	root, git := gitReviewFixture(t)
	path := filepath.Join(root, "行 注释.txt")
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(os.WriteFile(path, []byte("first\nsecond\n"), 0600))
	git("add", ".")
	git("commit", "--author=First Author <one@example.invalid>", "--date=2024-01-02T03:04:00+08:00", "-m", "Initial line")
	check(os.WriteFile(path, []byte("changed\nsecond\n"), 0600))
	git("add", ".")
	git("commit", "--author=Second Author <two@example.invalid>", "--date=2024-02-03T04:05:00+08:00", "-m", "Changed one line")
	doc, err := readDocument(path)
	check(err)
	got, err := readGitBlame(context.Background(), doc, "changed\nnew local line\nsecond\n", gitBlameResult{})
	check(err)
	if len(got.lines) != 4 || !strings.Contains(got.lines[0], "Second Author  ·  Changed one line") ||
		got.lines[1] != "" || !strings.Contains(got.lines[2], "First Author  ·  Initial line") ||
		!strings.HasPrefix(got.lines[2], "2024-01-") {
		t.Fatalf("incorrect Git attribution after an unsaved insertion: %#v", got)
	}
	m := newIDEEditorApp()
	m.dataDirectory = t.TempDir()
	tab := m.addTab(doc, filepath.Base(path))
	session := openTestSession(t, m)
	check(session.WaitFor(func(app.Snapshot) bool {
		return len(tab.source.view.Snapshot.LineAnnotations) == 3
	}, 10*time.Second))
	if session.HasText("Changed one line") || session.HasText("Initial line") {
		t.Fatal("Git history was visible before clicking a source line")
	}
	rowPoint := func(offset int) (float32, float32) {
		tab.source.text.MoveTo(tab.source.text.RuneIndex(offset), false)
		check(session.Frame())
		rect, ok := tab.source.view.Code.CaretBounds()
		if !ok {
			t.Fatal("could not locate the code row")
		}
		return rect.X + 1, rect.Y + rect.Height/2
	}
	xFirst, yFirst := rowPoint(0)
	xSecond, ySecond := rowPoint(len("changed\n"))
	tab.source.text.MoveTo(0, false)
	check(session.Frame())
	check(session.Move(xFirst, yFirst))
	if session.HasText("Changed one line") {
		t.Fatal("hover alone displayed an annotation")
	}
	check(session.Driver().Click(xFirst, yFirst))
	check(session.WaitFor(func(app.Snapshot) bool {
		return session.HasText("Changed one line") && !session.HasText("Initial line")
	}, 2*time.Second))
	check(session.Move(xSecond, ySecond))
	if !session.HasText("Changed one line") || session.HasText("Initial line") {
		t.Fatal("moving the pointer changed the selected annotation")
	}
	check(session.Driver().Click(xSecond, ySecond))
	check(session.WaitFor(func(app.Snapshot) bool {
		return !session.HasText("Changed one line") && session.HasText("Initial line")
	}, 2*time.Second))
	check(session.Move(2, 2))
	if !session.HasText("Initial line") {
		t.Fatal("leaving the editor cleared the clicked line")
	}
	preferences := m.editorPrefs
	preferences.DisableGitLineHistory = true
	m.applyEditorPreferences(preferences)
	check(session.Frame())
	if tab.source.view.Snapshot.LineAnnotations != nil || session.HasText("Changed one line") {
		t.Fatal("disabling Git line history did not clear the annotations")
	}
}

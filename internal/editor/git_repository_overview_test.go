package editor

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
)

func TestIDEGitAggregatesChangesAndScopesActionsToTheirRepository(t *testing.T) {
	project := t.TempDir()
	first := filepath.Join(project, "api")
	second := filepath.Join(project, "worker")
	git, err := exec.LookPath(toolName("git.exe"))
	if err != nil {
		t.Fatal(err)
	}
	run := func(root string, args ...string) string {
		t.Helper()
		output, err := runGitCommand(context.Background(), git, root, args...)
		if err != nil {
			t.Fatal(err)
		}
		return output
	}
	write := func(root, name string) {
		t.Helper()
		file := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte("fixture\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	production := "api-module/src/main/java/Server.java"
	test := "worker-module/src/test/fixtures/src/worker-tests/src/java/WorkerTest.java"
	write(first, production)
	write(second, test)
	run(first, "init", "--initial-branch=main")
	run(second, "init", "--initial-branch=develop")
	m := newIDEEditorApp()
	m.dataDirectory = t.TempDir()
	m.addProjects(project)
	m.openProjectGit(first)
	s := openTestSession(t, m)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(s.Resize(1450, 1100))
	check(s.WaitFor(func(app.Snapshot) bool {
		return len(m.tools.gitOverview.repositories) == 2 && m.tools.git.request == nil
	}, 25*time.Second))
	if s.HasText("当前操作仓库") {
		t.Fatal("the combined Git panel still shows the redundant repository heading")
	}
	for _, label := range []string{"api · main", "worker · develop", "Server.java", "api-module", "worker-module"} {
		if !s.HasText(label) {
			t.Fatalf("missing repository or path info %q in %v", label, s.Texts())
		}
	}
	parentCheckbox, err := s.Locate("checkbox:选择提交 · src/java")
	check(err)
	childCheckbox, err := s.Locate("checkbox:选择提交 · " + test)
	check(err)
	if childCheckbox.Bounds.X <= parentCheckbox.Bounds.X {
		t.Fatal("deep file checkbox must stay to the right of its folder checkbox")
	}
	if s.HasText(filepath.ToSlash(filepath.Dir(test))) {
		t.Fatal("deep file path is rendered below the name")
	}
	if output := os.Getenv("VIVA_PREVIEW_DIR"); output != "" {
		check(s.Screenshot(filepath.Join(output, "git-multi-repository.png")))
	}
	for _, row := range m.gitCommitRows() {
		if row.node.change.path != "" && row.node.test != (row.node.change.path == test) {
			t.Fatalf("incorrect test marker for %s", row.node.change.path)
		}
	}
	check(s.ClickLabel("checkbox:选择提交 · " + production))
	m.tools.git.commit.SetText("API draft")
	check(s.ClickLabel("checkbox:选择提交 · " + test))
	if m.tools.git.snapshot.root != second || !s.HasText("Server.java") || m.tools.git.commit.Text() != "" {
		t.Fatal("selecting another repository hid changes or reused the prior commit draft")
	}
	check(s.ClickLabel("checkbox:选择提交 · " + production))
	if m.tools.git.snapshot.root != first || m.tools.git.commit.Text() != "API draft" {
		t.Fatal("returning to the first repository lost the commit scope or draft")
	}
	if strings.TrimSpace(run(first, "diff", "--cached", "--name-only")) != "" ||
		strings.TrimSpace(run(second, "diff", "--cached", "--name-only")) != "" {
		t.Fatal("selecting changes unexpectedly modified a repository index")
	}
	check(s.ClickLabel("button:暂存变更 · " + test))
	check(s.WaitFor(func(app.Snapshot) bool {
		return m.tools.git.request == nil && m.tools.git.snapshot.root == second && m.tools.git.snapshot.hasStaged()
	}, 15*time.Second))
	if strings.TrimSpace(run(first, "diff", "--cached", "--name-only")) != "" ||
		strings.TrimSpace(run(second, "diff", "--cached", "--name-only")) != test {
		t.Fatal("staging in the combined tree updated the wrong repository")
	}
	var workerFile *gitChangeNode
	for _, row := range m.gitCommitRows() {
		if row.node.change.path == test {
			workerFile = row.node
			break
		}
	}
	if workerFile == nil {
		t.Fatal("missing worker change")
	}
	m.openGitChange(workerFile)
	if m.tools.git.review == nil || m.tools.git.review.root != second || !m.tools.git.review.staged {
		t.Fatal("staged diff read from the wrong repository or source")
	}
}

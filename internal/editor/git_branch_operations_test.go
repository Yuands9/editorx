package editor

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestGitRemoteBranchCheckoutAndComparison(t *testing.T) {
	remote, remoteGit := gitReviewFixture(t)
	if err := os.WriteFile(filepath.Join(remote, "文本.txt"), []byte("main\n"), 0600); err != nil {
		t.Fatal(err)
	}
	remoteGit("add", ".")
	remoteGit("commit", "-m", "main")
	remoteGit("switch", "-c", "feature/table")
	if err := os.WriteFile(filepath.Join(remote, "文本.txt"), []byte("feature\n"), 0600); err != nil {
		t.Fatal(err)
	}
	remoteGit("commit", "-am", "feature")
	remoteGit("switch", "main")
	repo, repoGit := gitReviewFixture(t)
	repoGit("remote", "add", "origin", remote)
	repoGit("fetch", "origin")
	repoGit("remote", "set-head", "origin", "main")
	repoGit("switch", "-c", "main", "origin/main")
	git, _ := exec.LookPath(toolName("git.exe"))
	ctx := context.Background()
	branches, err := readGitBranches(ctx, git, repo)
	ref := gitBranchRef{name: "origin/feature/table", ref: "refs/remotes/origin/feature/table"}
	if err != nil || !slices.Contains(branches, ref) || slices.ContainsFunc(branches, func(item gitBranchRef) bool { return strings.HasSuffix(item.ref, "/HEAD") }) {
		t.Fatalf("remote refs = %+v, %v", branches, err)
	}
	diff, err := compareGitBranch(ctx, git, repo, ref)
	if err != nil || len(diff.changes) != 1 || diff.changes[0].path != "文本.txt" {
		t.Fatalf("comparison = %+v, %v", diff, err)
	}
	data, err := readGitReview(ctx, repo, diff.changes[0], false, diff.target, diff.base)
	if err != nil || data.comparison.current.saved != "feature\n" || data.comparison.old.saved != "main\n" {
		t.Fatalf("file diff = %+v, %v", data.comparison, err)
	}
	result := runProjectGit(ctx, repo, gitSwitchBranchRef, ref.ref, nil, nil)
	if result.fail != "" || result.status.branch != "feature/table" || !strings.HasPrefix(result.status.tracking, "origin/feature/table") {
		t.Fatalf("checkout = %+v", result)
	}
}

func TestGitSelectedBranchOperations(t *testing.T) {
	root, git := gitReviewFixture(t)
	ctx := context.Background()
	write := func(name, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, name), []byte(content+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	run := func(action gitAction, ref string, values ...string) gitResult {
		t.Helper()
		result := runProjectGit(ctx, root, action, ref, values, nil)
		if result.fail != "" {
			t.Fatalf("%s: %s", action, result.fail)
		}
		return result
	}

	write("shared.txt", "base")
	git("add", ".")
	git("commit", "-m", "base")
	git("switch", "-c", "feature")
	write("feature.txt", "feature")
	git("add", ".")
	git("commit", "-m", "feature")
	git("switch", "main")
	write("main.txt", "main")
	git("add", ".")
	git("commit", "-m", "main")

	const feature = "refs/heads/feature"
	if result := run(gitSwitchRebase, feature); result.status.branch != "feature" {
		t.Fatalf("wrong branch after checkout and rebase: %s", result.status.branch)
	}
	git("merge-base", "--is-ancestor", "main", "feature")
	run(gitSwitchBranch, "main")
	run(gitMergeBranch, feature)
	run(gitRenameBranch, feature, "merged")
	run(gitDeleteBranch, "refs/heads/merged")

	remote := t.TempDir()
	git("init", "--bare", remote)
	git("remote", "add", "origin", remote)
	git("branch", "publish")
	const publish = "refs/heads/publish"
	run(gitPushBranch, publish, "origin")
	git("commit", "--allow-empty", "-m", "remote fast-forward")
	git("push", "origin", "main:publish")
	if result := run(gitUpdateBranch, publish); result.status.branch != "main" {
		t.Fatalf("updating a noncurrent branch changed the checkout: %s", result.status.branch)
	}
	if got, want := git("rev-parse", "publish"), git("rev-parse", "main"); got != want {
		t.Fatalf("branch update kept an old revision: %s want %s", got, want)
	}
	if result := run(gitSwitchUpdate, publish); result.status.tracking != "origin/publish" {
		t.Fatalf("checkout and update lost upstream: %s", result.status.tracking)
	}
	write("shared.txt", "changed")
	write("untracked.txt", "untracked")
	if result := run(gitCompareWorking, publish); !result.branchComparison.working || len(result.branchComparison.changes) != 2 {
		t.Fatalf("working comparison did not include both edits: %+v", result.branchComparison)
	}
	git("add", ".")
	git("commit", "-m", "conflicting update")
	run(gitSwitchBranch, "main")
	write("shared.txt", "other change")
	git("commit", "-am", "other change")
	conflict := runProjectGit(ctx, root, gitRebaseBranch, publish, nil, nil)
	if conflict.fail == "" || conflict.status.operation != "rebase" {
		t.Fatalf("expected conflicted rebase: %+v", conflict)
	}
	if result := runProjectGit(ctx, root, gitContinueBranch, "", nil, nil); result.fail == "" {
		t.Fatal("continue accepted an unresolved conflict")
	}
	if result := run(gitAbortBranch, ""); result.status.operation != "" || result.status.branch != "main" {
		t.Fatalf("abort did not restore main: %+v", result)
	}
	for _, ref := range []string{"refs/heads/main", publish} {
		if result := runProjectGit(ctx, root, gitDeleteBranch, ref, nil, nil); result.fail == "" {
			t.Fatalf("accepted deletion of a checked-out or unmerged branch: %s", ref)
		}
		git("show-ref", "--verify", ref)
	}
}

func TestGitBatchBranchesPreflightBeforeSwitching(t *testing.T) {
	first, firstGit := gitReviewFixture(t)
	second, secondGit := gitReviewFixture(t)
	for _, git := range []func(...string) string{firstGit, secondGit} {
		git("commit", "--allow-empty", "-m", "base")
		git("branch", "shared")
	}
	dirty := filepath.Join(second, "temp.txt")
	if err := os.WriteFile(dirty, []byte("unsaved"), 0600); err != nil {
		t.Fatal(err)
	}
	roots := []string{first, second}
	ref := gitBranchRef{name: "shared", ref: "refs/heads/shared"}
	result := switchGitBranches(context.Background(), first, roots, ref, nil)
	if result.fail == "" || len(result.switched) > 0 || strings.TrimSpace(firstGit("branch", "--show-current")) != "main" {
		t.Fatalf("failed preflight modified a repository: %+v", result)
	}
	if err := os.Remove(dirty); err != nil {
		t.Fatal(err)
	}
	result = switchGitBranches(context.Background(), first, roots, ref, nil)
	if result.fail != "" || len(result.switched) != 2 || strings.TrimSpace(firstGit("branch", "--show-current")) != "shared" || strings.TrimSpace(secondGit("branch", "--show-current")) != "shared" {
		t.Fatalf("batch checkout = %+v", result)
	}
}

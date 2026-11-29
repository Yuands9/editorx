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
	git, _ := exec.LookPath("git.exe")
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

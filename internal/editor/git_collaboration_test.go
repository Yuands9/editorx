package editor

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vivaui/viva/ui"
)

func TestGitActivityHostingReview(t *testing.T) {
	for _, host := range []string{gitHubHost, gitCNBHost} {
		t.Run(host, func(t *testing.T) {
			client := gitHostingClient{host: host, repo: "group/repo", token: "test"}
			head := "a"
			var sent []gitReviewFeedback
			client.transport = updateTestTransport(func(r *http.Request) (*http.Response, error) {
				if r.URL.Host != "api."+host || r.Header.Get("Authorization") != "Bearer test" {
					t.Fatal(r.URL)
				}
				number := "42"
				if host == gitCNBHost {
					number = "\"42\""
				}
				detail := "{\"number\":" + number + ",\"title\":\"sample\",\"head\":{\"sha\":\"" + head + "\"},\"base\":{\"sha\":\"b\"}}"
				result := detail
				switch {
				case r.Method == http.MethodPost:
					if !strings.HasSuffix(r.URL.Path, "/42/reviews") {
						t.Fatal(r.URL)
					}
					var review gitReviewFeedback
					workflowCheck(t, json.NewDecoder(r.Body).Decode(&review))
					sent = append(sent, review)
					result = "{}"
				case strings.HasSuffix(r.URL.Path, "/pulls"):
					result = "[" + detail + "]"
				case strings.HasSuffix(r.URL.Path, "/files"):
					result = "[{\"filename\":\"file.go\",\"patch\":\"@@ -1,1 +1,1 @@\\n-old\\n+new\"}]"
				case strings.HasSuffix(r.URL.Path, "/user/repos"):
					result = "[{\"path\":\"group/repo\",\"full_name\":\"group/repo\"}]"
				}
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(result))}, nil
			})
			ctx := context.Background()
			list, err := client.load(ctx, "repos", "", 1)
			workflowCheck(t, err)
			if len(list.repos) != 1 {
				t.Fatal(list)
			}
			pulls, err := client.load(ctx, "pulls", "", 1)
			workflowCheck(t, err)
			pull := pulls.pulls[0]
			files, err := client.load(ctx, "files", pull.Number.String(), 1)
			workflowCheck(t, err)
			d := &gitHostingDialog{open: true, host: host, repo: client.repo, pull: pull, section: "files", data: files, token: ui.Field{Secure: true}, feedback: "comment"}
			d.selectFile(0)
			d.line = 2
			file, line := d.selectedLine()
			if line.number != 1 || line.side != "right" || d.rows[1].side != "left" {
				t.Fatal(d.rows)
			}
			m := newIDEEditorApp()
			m.gitActivity.hosting = d
			s := openTestSession(t, m)
			d.token.SetText("test")
			d.body.SetText("check")
			workflowCheck(t, s.Frame())
			clickGitWorkflow(t, s, "预览审阅意见")
			if !d.confirm || d.send != nil {
				t.Fatal("review confirmation bypassed")
			}
			clickGitWorkflow(t, s, "返回审阅")
			workflowCheck(t, client.submit(ctx, pull, "comment", "check", file, line))
			if len(sent) != 1 || len(sent[0].Comments) != 1 {
				t.Fatal(sent)
			}
			comment := sent[0].Comments[0]
			if host == gitHubHost && (sent[0].CommitID != "a" || comment.Line != 1 || comment.Side != "RIGHT") || host == gitCNBHost && (comment.EndSide != "right" || comment.StartLine != 1 || comment.EndLine != 1) {
				t.Fatal(sent)
			}
			head = "changed"
			if client.submit(ctx, pull, "approve", "ok", "", gitReviewLine{}) == nil || len(sent) != 1 {
				t.Fatal("accepted a new revision")
			}
		})
	}
}

func TestGitActivityBranchManagement(t *testing.T) {
	upstream, remote, root, run := gitPullRecoveryFixture(t)
	remote("branch", "topic")
	run(root, "fetch")
	ctx := context.Background()
	exe, err := exec.LookPath(toolName("git.exe"))
	workflowCheck(t, err)
	prepare := func(action gitAction, revision string) gitRepoPlan {
		p, err := prepareGitRepoPlan(ctx, gitRepoPlan{action: action, root: root, revision: revision})
		workflowCheck(t, err)
		return p
	}
	topic := "refs/remotes/origin/topic"
	workflowCheck(t, prepare(gitTrackRemote, topic).execute(ctx, exe))
	if run(root, "rev-parse", "--abbrev-ref", "@{upstream}") != "origin/topic" {
		t.Fatal("upstream not set")
	}
	remote("commit", "--allow-empty", "-m", "update")
	p := prepare(gitChoosePull, "refs/remotes/origin/main")
	workflowCheck(t, p.execute(ctx, exe))
	if run(root, "rev-parse", "HEAD") != run(upstream, "rev-parse", "HEAD") {
		t.Fatal("pull failed")
	}
	if _, err := prepareGitRepoPlan(ctx, gitRepoPlan{action: gitDeleteRemoteBranch, root: root, revision: "refs/remotes/origin/main"}); err == nil {
		t.Fatal("main is protected")
	}
	del := prepare(gitDeleteRemoteBranch, topic)
	remote("branch", "-f", "topic", "HEAD")
	if del.execute(ctx, exe) == nil {
		t.Fatal("removed updated target")
	}
	run(root, "fetch")
	workflowCheck(t, prepare(gitDeleteRemoteBranch, topic).execute(ctx, exe))
	if run(upstream, "branch", "--list", "topic") != "" {
		t.Fatal("branch retained")
	}
	tree := filepath.Join(t.TempDir(), "other")
	run(root, "worktree", "add", "-b", "other", tree)
	worktrees := prepare(gitWorktrees, "")
	worktrees.choice = tree
	workflowCheck(t, worktrees.execute(ctx, exe))
	if _, err := os.Stat(tree); !os.IsNotExist(err) {
		t.Fatal("worktree not removed")
	}
}

func TestGitActivityHistoryEdits(t *testing.T) {
	root, run := gitReviewFixture(t)
	ctx := context.Background()
	exe, err := exec.LookPath(toolName("git.exe"))
	workflowCheck(t, err)
	prepare := func(action gitAction, revision string) gitRepoPlan {
		p, err := prepareGitRepoPlan(ctx, gitRepoPlan{action: action, root: root, revision: revision})
		workflowCheck(t, err)
		return p
	}
	writeGitWorkflowFile(t, root, "a", "a\n")
	run("add", ".")
	run("commit", "-m", "base")
	writeGitWorkflowFile(t, root, "a", "target\n")
	run("commit", "-am", "target")
	target := strings.TrimSpace(run("rev-parse", "HEAD"))
	writeGitWorkflowFile(t, root, "b", "b\n")
	run("add", ".")
	run("commit", "-m", "keep")
	writeGitWorkflowFile(t, root, "a", "folded\n")
	run("add", "a")
	workflowCheck(t, prepare(gitFixup, target).execute(ctx, exe))
	if run("show", "HEAD^:a") != "folded\n" || run("log", "--format=%s", "-1") != "keep\n" {
		t.Fatal("wrong fixup")
	}
	prior := strings.TrimSpace(run("rev-parse", "HEAD^"))
	reset := prepare(gitResetTo, prior)
	reset.mode = "soft"
	workflowCheck(t, reset.execute(ctx, exe))
	if run("diff", "--cached", "--name-only") != "b\n" {
		t.Fatal("soft reset lost staged file")
	}
	run("stash", "push", "-m", "keep b")
	oid := strings.TrimSpace(run("rev-parse", "refs/stash"))
	p := prepare(gitFromStash, oid)
	p.name = "restore"
	workflowCheck(t, p.execute(ctx, exe))
	if run("branch", "--show-current") != "restore\n" || run("show", ":b") != "b\n" || strings.TrimSpace(run("rev-parse", "refs/stash")) != oid {
		t.Fatal("stash branch failed")
	}
}

func TestGitActivityBatchPushReview(t *testing.T) {
	repo, _, first, run := gitPullRecoveryFixture(t)
	root := filepath.Dir(first)
	second := filepath.Join(root, "second")
	run(root, "clone", "--", repo, second)
	for i, dir := range []string{first, second} {
		name := []string{"one", "two"}[i]
		run(dir, "switch", "-c", name)
		run(dir, "push", "-u", "origin", name)
		run(dir, "-c", "user.name=Fixture", "-c", "user.email=test@example.invalid", "commit", "--allow-empty", "-m", name)
	}
	m := newIDEEditorApp()
	m.dataDirectory = t.TempDir()
	m.addProjects(root)
	s := openTestSession(t, m)
	m.tools.repositories.byProject = map[string][]string{m.currentToolbarProject(): {first, second}}
	m.openGitPushBatch()
	waitGitWorkflow(t, s, func() bool { return m.gitActivity.pushBatch != nil && m.gitActivity.pushBatch.read == nil })
	b := m.gitActivity.pushBatch
	if len(b.rows) != 2 {
		t.Fatal(len(b.rows), b.problem)
	}
	for _, row := range b.rows {
		if row.checked || row.review.plan == nil || len(row.review.plan.commits) != 1 {
			t.Fatalf("unexpected review: %+v", row)
		}
		row.checked = true
	}
	workflowCheck(t, s.Frame())
	clickGitWorkflow(t, s, "确认推送 2 个仓库")
	waitGitWorkflow(t, s, func() bool { return len(b.queue) == 0 })
	for _, row := range b.rows {
		if !row.done || run(repo, "rev-parse", row.branch) != run(row.root, "rev-parse", "HEAD") {
			t.Fatal(row.branch, row.problem)
		}
	}
}

func TestGitActivitySubmodules(t *testing.T) {
	child, sub := gitReviewFixture(t)
	writeGitWorkflowFile(t, child, "file", "one\n")
	sub("add", ".")
	sub("commit", "-m", "first")
	writeGitWorkflowFile(t, child, "file", "two\n")
	sub("commit", "-am", "second")
	root, run := gitReviewFixture(t)
	run("-c", "protocol.file.allow=always", "submodule", "add", "--", child, "mod")
	run("commit", "-am", "add module")
	run("-C", "mod", "switch", "--detach", "HEAD^")
	ctx := context.Background()
	exe, err := exec.LookPath(toolName("git.exe"))
	workflowCheck(t, err)
	plan, err := prepareGitRepoPlan(ctx, gitRepoPlan{action: gitSubmodules, root: root})
	workflowCheck(t, err)
	workflowCheck(t, plan.execute(ctx, exe))
	if run("-C", "mod", "rev-parse", "HEAD") != sub("rev-parse", "HEAD") {
		t.Fatal("submodule not updated")
	}
}

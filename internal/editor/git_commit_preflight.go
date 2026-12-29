package editor

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/vivaui/viva/ui"
)

type gitCommitAttempt struct {
	lines                                        *gitPartialDialog
	identity                                     *gitIdentity
	test                                         string
	partial                                      string
	directory, root, branch, pushRemote, message string
	action                                       gitAction
	paths                                        []string
	warning                                      string
	open                                         bool
	reviewedVersion                              *[32]byte
}

type gitCommitFile struct {
	path string
	hash [32]byte
	info os.FileInfo
}

func (m *editorApp) startGitCommit(attempt *gitCommitAttempt, localOnly bool) {
	action, paths := attempt.action, attempt.paths
	git := &m.tools.git
	if git.request != nil || git.snapshot.root == "" || git.snapshot.hasConflicts() {
		return
	}
	git.commitProblem, git.commitAttempt = "", nil
	rules := m.gitActivity.preferences.Checks
	if err := rules.messageError(attempt.message, attempt.branch); err != nil {
		git.commitProblem = err.Error()
		m.notifyGitResult(string(action), git.commitProblem)
		return
	}
	var files []gitCommitFile
	if action == gitCommitSelected || action == gitAmendSelected {
		for _, tab := range m.tabs {
			if tab.doc.path == "" || !slices.ContainsFunc(paths, func(path string) bool {
				return strings.EqualFold(filepath.Join(git.snapshot.root, path), tab.doc.path)
			}) {
				continue
			}
			if tab.modified() || tab.hasResultDraft() || tab.savingText != nil || tab.source.text != nil && tab.source.text.CompositionActive() {
				git.commitProblem = fmt.Sprintf(uiText("「%s」有未保存的内容，请保存后再提交。"), tab.tabTitle())
				m.notifyGitResult(string(action), git.commitProblem)
				return
			}
			file := gitCommitFile{path: tab.doc.path, hash: tab.doc.diskHash}
			if file.hash == ([32]byte{}) && tab.largeText != nil {
				file.info = tab.largeText.file
			}
			if file.hash != ([32]byte{}) || file.info != nil {
				files = append(files, file)
			}
		}
	}
	git.commitAttempt, git.requestAction = attempt, action
	git.commitAI = gitCommitAIState{}
	git.issue, git.message = "", ""
	git.request = ui.NewEffect[gitResult, int](func(ctx context.Context) (gitResult, error) {
		ctx = m.gitCommandContext(ctx)
		executable, err := exec.LookPath(toolName("git.exe"))
		if err != nil {
			return gitResult{action: action, commitProblem: err.Error()}, nil
		}
		check, cancel := context.WithTimeout(ctx, 30*time.Second)
		location, problem, warning := checkGitCommit(check, executable, *attempt, files, localOnly)
		cancel()
		if problem != "" || warning != "" {
			return gitResult{action: action, commitProblem: problem, commitWarning: warning}, nil
		}
		if rules.TODO || attempt.test != "" || attempt.identity != nil {
			verify, cancel := context.WithTimeout(ctx, 5*time.Minute)
			defer cancel()
			if rules.TODO {
				err = checkGitTODO(verify, executable, *attempt)
			}
			if err == nil && attempt.test != "" {
				err = gitCommitTest(verify, attempt.root, attempt.test)
				if err == nil {
					location, problem, _ = checkGitCommit(verify, executable, *attempt, files, true)
					if problem != "" {
						return gitResult{action: action, commitProblem: problem}, nil
					}
				}
			}
			if err == nil && attempt.identity != nil {
				err = attempt.identity.save(verify, executable, attempt.root)
			}
			if err != nil {
				return gitResult{action: action, commitProblem: err.Error()}, nil
			}
		}
		commitCtx, stopCommit := context.WithTimeout(ctx, 2*time.Minute)
		defer stopCommit()
		return runSelectedGitCommit(commitCtx, executable, attempt.directory, location, action, attempt.message, attempt.paths), nil
	})
}

func checkGitCommit(ctx context.Context, git string, attempt gitCommitAttempt, files []gitCommitFile, localOnly bool) (location gitCommitLocation, problem, warning string) {
	branch := attempt.branch
	if strings.HasPrefix(branch, "HEAD ") {
		branch = ""
	}
	// Both checks read live repository state. Report a changed worktree first
	// if it no longer matches the one where this attempt was prepared.
	branchChecked := make(chan bool, 1)
	go func() {
		current, err := runGitCommand(ctx, git, attempt.root, "branch", "--show-current")
		branchChecked <- err == nil && strings.TrimSpace(current) == branch
	}()
	location, err := readGitCommitLocation(ctx, git, attempt.directory)
	if err != nil || !strings.EqualFold(location.root, attempt.root) {
		return gitCommitLocation{}, uiText("仓库已变化，请刷新后重新提交。"), ""
	}
	if !<-branchChecked {
		return gitCommitLocation{}, uiText("当前分支已变化，请刷新后重新提交。"), ""
	}
	if !localOnly && branch != "" {
		warning = checkGitUpstream(ctx, git, location.root, branch, attempt.pushRemote)
		current, err := runGitCommand(ctx, git, location.root, "branch", "--show-current")
		if err != nil || strings.TrimSpace(current) != branch {
			return gitCommitLocation{}, uiText("当前分支已变化，请刷新后重新提交。"), ""
		}
	}
	for _, file := range files {
		var changed bool
		var err error
		if file.info != nil {
			var current os.FileInfo
			current, err = os.Stat(file.path)
			changed = err == nil && !sameTextFile(file.info, current)
		} else {
			var current diskReadResult
			current, err = inspectDiskFile(ctx, file.path)
			changed = err == nil && (current.missing || current.digest != file.hash)
		}
		if changed || errors.Is(err, os.ErrNotExist) {
			return gitCommitLocation{}, fmt.Sprintf(uiText("「%s」的磁盘内容已变化，请先比对或重新读取后再提交。"), filepath.Base(file.path)), ""
		}
		if err != nil {
			return gitCommitLocation{}, fmt.Sprintf(uiText("无法检查「%s」的磁盘内容：%s"), filepath.Base(file.path), err.Error()), ""
		}
	}
	if attempt.reviewedVersion != nil {
		version, err := readGitCommitReviewVersion(ctx, git, attempt)
		if err != nil {
			return gitCommitLocation{}, err.Error(), ""
		}
		if version != *attempt.reviewedVersion {
			return gitCommitLocation{}, uiText("提交内容已变化，请重新审阅。"), ""
		}
	}
	location.partial = attempt.partial
	location.reviewed, location.branch = attempt.reviewedVersion, &branch
	location.staged = attempt.action == gitCommit || attempt.action == gitAmend
	return location, "", warning
}

func checkGitUpstream(ctx context.Context, git, root, branch, pushRemote string) string {
	compare, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	upstream, err := readGitUpstream(compare, git, root, "refs/heads/"+branch)
	unavailable := uiText("暂时无法确认远程分支是否最新。")
	if err != nil {
		return unavailable
	}
	remote, ref := upstream.remote, upstream.ref
	tracking := remote != "" && ref != ""
	if pushRemote != "" && (!tracking || remote != pushRemote) {
		remote, ref, tracking = pushRemote, "refs/heads/"+branch, false
	}
	if remote == "" || ref == "" {
		return ""
	}
	refs, err := runGitCommand(compare, git, root, "ls-remote", "--refs", "--", remote, ref)
	if err != nil {
		return unavailable
	}
	for line := range strings.SplitSeq(refs, "\n") {
		oid, name, ok := strings.Cut(strings.TrimSpace(line), "\t")
		if !ok || name != ref || (len(oid) != 40 && len(oid) != 64) || strings.Trim(oid, "0123456789abcdef") != "" {
			continue
		}
		// A remote commit absent from our object database cannot be in local HEAD.
		if _, err := runGitCommand(compare, git, root, "merge-base", "--is-ancestor", oid, "HEAD"); err != nil {
			if compare.Err() != nil {
				return unavailable
			}
			return uiText("本地分支尚未包含远程提交，请先拉取并处理差异。")
		}
		return ""
	}
	if tracking {
		return uiText("远程上游分支已不存在，请检查上游设置。")
	}
	return ""
}

func (m *editorApp) gitCommitCheckDialog(c ui.C) {
	git := &m.tools.git
	attempt := git.commitAttempt
	if attempt == nil || !attempt.open {
		return
	}
	closeDialog := func() {
		git.commitAttempt = nil
		if attempt.lines != nil {
			m.gitActivity.partial = attempt.lines
		}
	}
	dismissed := ui.Modal(c, &attempt.open, uiText("提交前检查"), func() {
		ui.Wrap(c, attempt.warning).FillWidth()
		ui.Wrap(c, uiText("可以返回处理，或只创建本地提交。")).FillWidth().Muted()
	}, func() {
		if ui.Button(c, uiText("返回")).Ghost().Clicked() {
			c.After(closeDialog)
		}
		if ui.Button(c, uiText("仅提交到本地")).Outline().Disabled(git.request != nil).Clicked() {
			c.After(func() {
				closeDialog()
				changed := git.directory != attempt.directory || git.snapshot.branch != attempt.branch
				if d := attempt.lines; d != nil {
					changed = changed || strings.TrimSpace(d.message.Text()) != attempt.message || d.data.selectedPatch() != attempt.partial
				} else {
					changed = changed || strings.TrimSpace(git.commit.Text()) != attempt.message ||
						(attempt.action == gitCommitSelected || attempt.action == gitAmendSelected) && !slices.Equal(git.selectedCommitPaths(), attempt.paths)
				}
				if changed {
					git.commitProblem = uiText("提交信息已变化，请确认后重新提交。")
					if attempt.lines != nil {
						attempt.lines.problem = git.commitProblem
					}
					return
				}
				retry := *attempt
				retry.pushRemote, retry.warning, retry.open = "", "", false
				m.startGitCommit(&retry, true)
				if retry.lines != nil {
					if git.commitAttempt == &retry {
						m.gitActivity.partial = nil
					} else {
						retry.lines.problem = git.commitProblem
					}
				}
			})
		}
	})
	if dismissed {
		c.After(closeDialog)
	}
}

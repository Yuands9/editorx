package editor

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/vivaui/viva/ui"
)

type gitCommitReview struct {
	open     bool
	attempt  gitCommitAttempt
	diff     gitReviewState
	snapshot *ui.EffectState[gitCommitReviewSnapshot, int]
	problem  string
}

type gitCommitReviewSnapshot struct {
	version [32]byte
	changes []gitChange
}

func (m *editorApp) openGitCommitReview(action gitAction, message string, paths []string, pushRemote string) {
	git := &m.tools.git
	root := git.snapshot.root
	attempt := gitCommitAttempt{directory: git.directory, root: root, branch: git.snapshot.branch,
		pushRemote: pushRemote, action: action, message: message, paths: slices.Clone(paths)}
	staged := action == gitCommit || action == gitAmend
	review := &gitCommitReview{open: true, attempt: attempt, diff: gitReviewState{root: root, staged: staged, wholeWorking: !staged, auditOnly: true}}
	review.snapshot = ui.NewEffect[gitCommitReviewSnapshot, int](func(ctx context.Context) (gitCommitReviewSnapshot, error) {
		ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		return readGitCommitReviewSnapshot(ctx, attempt)
	})
	git.commitProblem = ""
	git.commitReview = review
}

func readGitCommitReviewSnapshot(ctx context.Context, attempt gitCommitAttempt) (gitCommitReviewSnapshot, error) {
	var result gitCommitReviewSnapshot
	git, err := exec.LookPath(toolName("git.exe"))
	if err != nil {
		return result, err
	}
	result.version, err = readGitCommitReviewVersion(ctx, git, attempt)
	if err != nil {
		return result, err
	}
	status, err := readGitStatus(ctx, git, attempt.root)
	if err != nil {
		return result, err
	}
	if status.branch != attempt.branch || status.hasConflicts() {
		return result, errors.New(uiText("分支或变更状态已变化，请刷新后重新审阅。"))
	}
	stagedOnly := attempt.action == gitCommit || attempt.action == gitAmend
	changes := status.changes
	if !stagedOnly && status.hasCommit && len(attempt.paths) != 0 {
		// A selected-file commit uses the working tree, including a file recreated after a staged deletion.
		comparison, err := compareGitWorkingTree(ctx, git, attempt.root, gitBranchRef{ref: "HEAD"})
		if err != nil {
			return result, err
		}
		changes = comparison.changes
	}
	for _, change := range changes {
		if stagedOnly && change.staged() || !stagedOnly && slices.Contains(attempt.paths, change.path) {
			result.changes = append(result.changes, change)
		}
	}
	if len(result.changes) == 0 && attempt.action != gitAmend && attempt.action != gitAmendSelected {
		return result, errors.New(uiText("没有可提交的变更，请刷新后重新选择。"))
	}
	return result, nil
}

func readGitCommitReviewVersion(ctx context.Context, git string, attempt gitCommitAttempt) ([32]byte, error) {
	hash := sha256.New()
	head, err := runGitCommand(ctx, git, attempt.root, "rev-parse", "--verify", "--quiet", "HEAD")
	var exit *exec.ExitError
	if err != nil && (!errors.As(err, &exit) || exit.ExitCode() != 1) {
		return [32]byte{}, err
	}
	io.WriteString(hash, strings.TrimSpace(head)+"\x00")
	if attempt.action == gitCommit || attempt.action == gitAmend {
		index, err := runGitCommand(ctx, git, attempt.root, "diff", "--cached", "--raw", "--no-renames", "--no-abbrev", "-z", "--")
		if err != nil {
			return [32]byte{}, err
		}
		io.WriteString(hash, index)
	} else {
		for _, name := range attempt.paths {
			file := filepath.Join(attempt.root, name)
			io.WriteString(hash, name+"\x00")
			info, err := os.Lstat(file)
			if errors.Is(err, os.ErrNotExist) {
				io.WriteString(hash, "missing\x00")
				continue
			}
			if err != nil {
				return [32]byte{}, err
			}
			fmt.Fprintf(hash, "%v\x00", info.Mode())
			switch {
			case info.Mode()&os.ModeSymlink != 0:
				target, err := os.Readlink(file)
				if err != nil {
					return [32]byte{}, err
				}
				io.WriteString(hash, target+"\x00")
			case info.IsDir():
				revision, err := runGitCommand(ctx, git, file, "rev-parse", "--verify", "HEAD")
				if err != nil {
					return [32]byte{}, err
				}
				io.WriteString(hash, revision+"\x00")
			default:
				disk, err := inspectDiskFile(ctx, file)
				if err != nil {
					return [32]byte{}, err
				}
				hash.Write(disk.digest[:])
			}
		}
	}
	return [32]byte(hash.Sum(nil)), nil
}

func (m *editorApp) showGitCommitReview(c ui.C) {
	git := &m.tools.git
	review := git.commitReview
	if review == nil {
		return
	}
	if review.snapshot != nil {
		ui.Effect(c.Part("snapshot"), review.snapshot, 0)
		if snapshot, err, done := review.snapshot.Take(); done {
			review.snapshot = nil
			if err != nil {
				review.problem = err.Error()
			} else {
				review.attempt.reviewedVersion = &snapshot.version
				review.diff.changes = snapshot.changes
				if len(snapshot.changes) != 0 {
					review.diff.change = snapshot.changes[0]
					review.diff.reload()
				}
			}
		}
	}
	m.updateGitReview(c.Part("diff-update"), &review.diff, m.invalidator.Invalidate)
	attempt := &review.attempt
	dismiss := func() { git.commitReview = nil }
	title := uiText("审阅提交") + " · " + m.gitRepositoryLabel(attempt.root)
	spec := ui.ModalSpec{Width: min(1090, c.Bounds().Width-24), Height: min(760, c.Bounds().Height-24)}
	if ui.ModalWith(c, &review.open, title, spec, func() {
		ui.Column(c).Fill().MinHeight(0).Gap(7).Children(func() {
			scope := uiText("提交所选文件")
			if review.diff.staged {
				scope = uiText("仅提交暂存区")
			}
			if attempt.action == gitAmend || attempt.action == gitAmendSelected {
				scope += " · " + uiText("修改上次提交")
			}
			ui.Text(c, attempt.branch+" · "+scope).Bold().FillWidth().Ellipsis()
			ui.Scroll(c.Part("message")).FillWidth().MaxHeight(75).Scrollbars().Children(func() {
				ui.Wrap(c, attempt.message).FillWidth()
			})
			if review.problem != "" {
				ui.Wrap(c, review.problem).FillWidth().Color(m.theme.Danger)
			}
			if review.snapshot != nil {
				ui.Text(c, uiText("正在读取 Git…")).Muted()
			} else if attempt.reviewedVersion != nil {
				m.gitAuditFiles(c.Part("files"), &review.diff, 112)
			}
		})
	}, func() {
		if ui.Button(c.Part("cancel"), uiText("取消")).Ghost().Clicked() {
			c.After(dismiss)
		}
		if ui.Button(c.Part("commit"), uiText("确认提交")).Icon(gitCommitIcon).
			Disabled(attempt.reviewedVersion == nil || git.request != nil).Clicked() {
			c.After(func() {
				dismiss()
				if !strings.EqualFold(git.directory, attempt.directory) || git.snapshot.branch != attempt.branch {
					git.commitProblem = uiText("分支或变更状态已变化，请刷新后重新审阅。")
					return
				}
				m.startGitCommit(attempt, false)
			})
		}
	}) {
		c.After(dismiss)
	}
}

package editor

import (
	"context"
	"errors"
	"os/exec"
	"slices"
	"strings"
	"time"

	"github.com/vivaui/viva/ui"
)

func readGitCommitComparison(ctx context.Context, root string, pair [2]gitCommitRecord) (gitBranchComparison, error) {
	var comparison gitBranchComparison
	git, err := exec.LookPath(toolName("git.exe"))
	if err != nil {
		return comparison, err
	}
	comparison.base, err = gitBranchCommit(ctx, git, root, pair[0].hash)
	if err != nil {
		return comparison, err
	}
	comparison.target, err = gitBranchCommit(ctx, git, root, pair[1].hash)
	if err != nil {
		return comparison, err
	}
	if comparison.base == comparison.target {
		return comparison, errors.New(uiText("请选择两次不同的提交"))
	}
	output, err := runGitCommand(ctx, git, root, "diff", "--name-status", "-z", "--find-renames", comparison.base, comparison.target, "--")
	if err != nil {
		return comparison, err
	}
	fields := strings.Split(output, "\x00")
	for i := 0; i+1 < len(fields) && fields[i] != ""; {
		change := gitChange{status: fields[i][:1], path: fields[i+1]}
		i += 2
		if (change.status == "R" || change.status == "C") && i < len(fields) {
			change.original, change.path = change.path, fields[i]
			i++
		}
		comparison.changes = append(comparison.changes, change)
	}
	return comparison, nil
}

func (m *editorApp) openGitCommitComparison(log *gitReviewState, left, right gitCommitRecord) {
	if left.hash == "" || left.hash == right.hash {
		return
	}
	if log.docked && m.tools.git.review != nil && m.tools.git.review.apply != nil {
		return
	}
	s := &gitReviewState{open: true, auditOnly: true, root: log.root, commitPair: &[2]gitCommitRecord{left, right},
		wholeWorking: right.hash == "", logScope: log.logScope, logDirectory: log.logDirectory}
	s.readCommitComparison()
	if log.docked {
		m.tools.git.review = s
	} else {
		log.logComparison = s
	}
}

func (s *gitReviewState) readCommitComparison() {
	root, pair := s.root, *s.commitPair
	working, scope, directory := s.wholeWorking, s.logScope, s.logDirectory
	s.branch, s.data, s.read, s.problem = nil, nil, nil, ""
	s.compareRead = ui.NewEffect[gitBranchComparison, int](func(ctx context.Context) (gitBranchComparison, error) {
		ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		if !working {
			return readGitCommitComparison(ctx, root, pair)
		}
		git, err := exec.LookPath(toolName("git.exe"))
		if err != nil {
			return gitBranchComparison{}, err
		}
		comparison, err := compareGitWorkingTree(ctx, git, root, gitBranchRef{ref: pair[0].hash})
		if err == nil && scope != "" {
			comparison.changes = slices.DeleteFunc(comparison.changes, func(change gitChange) bool {
				return !gitChangeInScope(root, scope, directory, change)
			})
		}
		return comparison, err
	})
}

func (m *editorApp) gitCommitComparisonHeader(c ui.C, s *gitReviewState) {
	ui.Row(c).FillWidth().Items(ui.Center).Gap(8).Children(func() {
		for i, record := range s.commitPair {
			if i == 1 {
				ui.Text(c, "→").Muted()
			}
			if record.hash == "" {
				ui.Text(c, uiText("当前工作区（磁盘）")).Grow(1).MinWidth(0).Ellipsis()
				continue
			}
			short := record.hash[:min(8, len(record.hash))]
			ui.Text(c, short+" · "+record.subject).Grow(1).MinWidth(0).Ellipsis().
				Hit(ui.ID(c.Key(record.hash)), record.subject).Tooltip(record.hash + "\n" + record.subject)
		}
	})
}

func (s *gitReviewState) swapComparedCommits() {
	s.commitPair[0], s.commitPair[1] = s.commitPair[1], s.commitPair[0]
	s.readCommitComparison()
}

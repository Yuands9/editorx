package editor

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/vivaui/viva/ui"
)

type gitReplayPreview struct {
	branch, head string
	files        gitCommitFiles
}

type gitReplayDialog struct {
	open     bool
	root     string
	action   gitAction
	commit   gitCommitRecord
	mainline int
	preview  gitReplayPreview
	problem  string
	list     ui.ListState
	read     *ui.EffectState[gitReplayPreview, int]
}

func gitReplayHead(ctx context.Context, git, root string) (gitStatus, string, error) {
	status, err := readGitStatus(ctx, git, root)
	if err != nil {
		return status, "", err
	}
	if status.operation != "" || status.hasConflicts() {
		return status, "", errors.New(uiText("请先完成或中止当前 Git 操作"))
	}
	if status.branch == "" || strings.HasPrefix(status.branch, "HEAD ") || !status.hasCommit {
		return status, "", errors.New(uiText("请先切换到已有提交的本地分支"))
	}
	if slices.ContainsFunc(status.changes, func(change gitChange) bool { return change.status != "??" }) {
		return status, "", errors.New(uiText("请先提交或贮藏工作区变更"))
	}
	head, err := gitBranchCommit(ctx, git, root, "HEAD")
	return status, head, err
}

func gitReplayCommitArgs(ctx context.Context, git, root string, action gitAction, hash string, expected []string) ([]string, error) {
	if _, err := hex.DecodeString(hash); err != nil || len(hash) != 40 && len(hash) != 64 || len(expected) != 3 {
		return nil, errors.New(uiText("请重新选择要操作的提交"))
	}
	mainline, err := strconv.Atoi(expected[2])
	if err != nil || mainline < 0 {
		return nil, errors.New(uiText("请选择主线父提交"))
	}
	status, head, err := gitReplayHead(ctx, git, root)
	if err != nil {
		return nil, err
	}
	if status.branch != expected[0] || head != expected[1] {
		return nil, errors.New(uiText("当前分支或提交已变化，请重新审阅"))
	}
	args := []string{"cherry-pick"}
	if action == gitRevertCommit {
		args = []string{"revert", "--no-edit"}
	}
	if mainline > 0 {
		args = append(args, "--mainline", strconv.Itoa(mainline))
	}
	return append(args, "--", hash), nil
}

func (dialog *gitReplayDialog) load() {
	root, commit, mainline := dialog.root, dialog.commit, dialog.mainline
	dialog.preview, dialog.problem, dialog.list = gitReplayPreview{}, "", ui.ListState{}
	dialog.read = ui.NewEffect[gitReplayPreview, int](func(ctx context.Context) (gitReplayPreview, error) {
		ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
		defer cancel()
		var preview gitReplayPreview
		git, err := exec.LookPath(toolName("git.exe"))
		if err != nil {
			return preview, err
		}
		status, head, err := gitReplayHead(ctx, git, root)
		if err != nil {
			return preview, err
		}
		preview.branch, preview.head = status.branch, head
		parentCount := len(strings.Fields(commit.parents))
		if parentCount > 1 && mainline == 0 {
			return preview, nil
		}
		preview.files, err = readGitCommitFilesFrom(ctx, git, root, commit.hash, max(1, mainline))
		if dialog.action == gitRevertCommit {
			for i, change := range preview.files.changes {
				switch change.status {
				case "A":
					preview.files.changes[i].status = "D"
				case "D":
					preview.files.changes[i].status = "A"
				}
			}
		}
		return preview, err
	})
}

func (m *editorApp) openGitReplayDialog(history *gitReviewState, commit gitCommitRecord, action gitAction) {
	dialog := &gitReplayDialog{open: true, root: history.root, commit: commit, action: action}
	dialog.load()
	if m.tools.git.review == history {
		m.tools.git.review = nil
	}
	m.gitReplay = dialog
	if history.window != nil && m.nativeWindow != nil {
		m.nativeWindow.Show()
	}
	m.invalidator.Invalidate()
}

func (m *editorApp) gitReplayDialog(c ui.C) {
	dialog := m.gitReplay
	if dialog == nil {
		return
	}
	if dialog.read != nil {
		ui.Effect(c.Part("preview"), dialog.read, 0)
		if preview, err, done := dialog.read.Take(); done {
			dialog.preview, dialog.read = preview, nil
			if err != nil {
				dialog.problem = err.Error()
			}
		}
	}
	parents := strings.Fields(dialog.commit.parents)
	preview := dialog.preview
	busy := dialog.read != nil || m.tools.git.request != nil
	title := uiText(string(dialog.action))
	info := "拣选会在当前分支生成一个新提交。"
	if dialog.action == gitRevertCommit {
		info = "撤销会在当前分支生成一个反向提交。"
	}
	dismissed := ui.ModalWith(c, &dialog.open, title, ui.ModalSpec{Width: 650, Description: uiText(info)}, func() {
		ui.Wrap(c, dialog.commit.subject+" · "+dialog.commit.hash[:min(12, len(dialog.commit.hash))]).FillWidth().Bold()
		ui.Text(c, m.gitRepositoryLabel(dialog.root)+" · "+preview.branch).FillWidth().Muted().Ellipsis()
		if len(parents) > 1 {
			options := make([]int, len(parents)+1)
			for i := range options {
				options[i] = i
			}
			if ui.Select(c.Part("mainline"), &dialog.mainline, options, func(index int) string {
				if index == 0 {
					return uiText("请选择主线父提交")
				}
				parent := parents[index-1]
				return fmt.Sprintf(uiText("父提交 %d · %s"), index, parent[:min(12, len(parent))])
			}).Label(uiText("主线父提交")).FillWidth().Disabled(busy).Changed() {
				c.After(dialog.load)
			}
		}
		switch {
		case dialog.problem != "":
			ui.Wrap(c, dialog.problem).FillWidth().Color(m.theme.Danger)
		case dialog.read != nil:
			ui.Text(c, uiText("正在读取 Git…")).Muted()
		case len(parents) <= 1 || dialog.mainline != 0:
			files := preview.files.changes
			ui.Text(c, fmt.Sprintf(uiText("涉及 %d 个文件"), len(files))).Muted()
			ui.List(c.Part("files"), &dialog.list, len(files), func(row ui.ListRow) {
				change := files[row.Index]
				row.Element.Height(27).Children(func() {
					ui.Text(row.C, gitChangeLabel(change)+" · "+change.path).FillWidth().Ellipsis().FontSize(12)
				})
			}).FillWidth().Height(float32(min(len(files), 7) * 27)).Scrollbars().Label(uiText("受影响文件"))
		}
	}, func() {
		if ui.Button(c.Part("cancel"), uiText("取消")).Ghost().Clicked() {
			c.After(func() { m.gitReplay = nil })
		}
		ready := !busy && dialog.problem == "" && preview.head != "" && (len(parents) <= 1 || dialog.mainline > 0)
		if ui.Button(c.Part("submit"), title).Disabled(!ready).Clicked() {
			c.After(func() {
				if project := m.projectRoot(dialog.root); m.ide != nil && project != "" {
					m.chooseToolbarProject(project)
				}
				m.showProjectGitPanel()
				m.setGitDirectory(dialog.root)
				m.workspaceToolbar.git.selectRepository(dialog.root)
				m.tools.git.snapshot.root = dialog.root
				m.startGit(dialog.action, dialog.commit.hash, []string{preview.branch, preview.head, strconv.Itoa(dialog.mainline)})
				if m.tools.git.request != nil {
					m.gitReplay = nil
				}
			})
		}
	})
	if dismissed {
		m.gitReplay = nil
	}
}

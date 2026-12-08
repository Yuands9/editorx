package editor

import (
	"context"
	"errors"
	"os/exec"
	"strings"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/ui"
)

type gitReferenceDialog struct {
	open, focus, worktree  bool
	repo                   gitWorkspaceRepository
	revision, name, branch ui.Field
	parent, problem        string
	request                *ui.EffectState[string, int]
}

func (m *editorApp) openGitReferenceDialog(repo gitWorkspaceRepository, worktree bool) {
	state := &m.workspaceToolbar.git
	state.open = false
	state.task = &gitReferenceDialog{repo: repo, worktree: worktree, open: true, focus: true}
	if worktree {
		state.task.revision.SetText("HEAD")
	}
}

func createGitWorktree(ctx context.Context, root, parent, name, ref, branch string) (string, error) {
	target, err := newGitProjectTarget(parent, name)
	if err != nil {
		return "", err
	}
	git, err := exec.LookPath(toolName("git.exe"))
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	commit, err := gitBranchCommit(ctx, git, root, ref)
	if err != nil {
		return "", err
	}
	args := []string{"worktree", "add", "--detach", "--", target, commit}
	if branch != "" {
		if strings.HasPrefix(branch, "-") || strings.HasPrefix(branch, "@{") {
			return "", errors.New(uiText("请输入有效的新分支名称"))
		}
		args = []string{"worktree", "add", "-b", branch, "--", target, commit}
	}
	_, err = runGitCommand(ctx, git, root, args...)
	return target, err
}

func (m *editorApp) showGitReferenceDialog(c ui.C) {
	toolbar := &m.workspaceToolbar.git
	s := toolbar.task
	if s == nil {
		return
	}
	if s.request != nil {
		ui.Effect(c.Part("create"), s.request, 0)
		if path, err, done := s.request.Take(); done {
			s.request = nil
			if err == nil {
				m.notifyGitResult("新建工作树", "")
				c.After(func() { toolbar.task = nil; m.addProjects(path) })
				return
			}
			s.problem = err.Error()
			m.notifyGitResult("新建工作树", s.problem)
		}
	}
	git := &m.tools.git
	busy := s.request != nil || git.request != nil
	title, action := uiText("签出标签或提交"), uiText("签出版本")
	hint := uiText("输入标签或提交后，将以分离 HEAD 打开该版本。")
	if s.worktree {
		title, action = uiText("新建工作树"), uiText("创建并打开")
		hint = uiText("新目录将共享仓库历史。填写新分支名可在工作树中继续提交。")
	}
	dismissed := ui.ModalWith(c, &s.open, title, ui.ModalSpec{Width: 555, Description: hint, NoClose: busy}, func() {
		ui.Text(c, m.gitRepositoryLabel(s.repo.root)).Bold().FontSize(13)
		field := ui.TextField(c.Part("ref"), &s.revision, uiText("标签或提交"), uiText("输入标签名、提交哈希或 HEAD")).FillWidth().Disabled(busy)
		if s.focus {
			field.AutoFocus()
			s.focus = false
		}
		if s.worktree {
			ui.TextField(c.Part("name"), &s.name, uiText("目录名称"), uiText("新工作树的目录名称")).FillWidth().Disabled(busy)
			ui.TextField(c.Part("branch"), &s.branch, uiText("新分支名称"), uiText("留空时使用分离 HEAD")).FillWidth().Disabled(busy)
			ui.Row(c.Part("parent")).FillWidth().Items(ui.Center).Gap(6).Children(func() {
				label := s.parent
				if label == "" {
					label = uiText("尚未选择父目录")
				}
				ui.Text(c, label).FontSize(12).Grow(1).MinWidth(0).Ellipsis().Muted()
				if settingsAction(c.Part("pick"), uiText("选择父目录…")).Icon(folderOpenIcon).Disabled(busy).Clicked() {
					c.After(func() {
						dir, err := app.OpenDirectory(app.OpenDirectoryOptions{Title: uiText("选择工作树的父目录")})
						if err == nil {
							s.parent = dir
						} else if !errors.Is(err, app.ErrCanceled) {
							s.problem = err.Error()
						}
					})
				}
			})
		}
		problem := s.problem
		if !s.worktree && strings.EqualFold(s.repo.root, git.directory) && git.issue != "" {
			problem = git.issue
		}
		if problem != "" {
			ui.Wrap(c, problem).FillWidth().Color(m.theme.Danger).FontSize(12)
		}
		if busy {
			ui.Text(c, uiText("正在执行 Git 操作…")).Muted()
		}
	}, func() {
		if ui.Button(c.Part("cancel"), uiText("取消")).Outline().Disabled(git.request != nil).Clicked() {
			c.After(func() { toolbar.task = nil })
		}
		ref, name, branch := strings.TrimSpace(s.revision.Text()), strings.TrimSpace(s.name.Text()), strings.TrimSpace(s.branch.Text())
		if ui.Button(c.Part("apply"), action).Disabled(busy || ref == "" || s.worktree && (s.parent == "" || name == "")).Clicked() {
			c.After(func() {
				s.problem = ""
				if s.worktree {
					root, parent := s.repo.root, s.parent
					s.request = ui.NewEffect[string, int](func(ctx context.Context) (string, error) {
						return createGitWorktree(ctx, root, parent, name, ref, branch)
					})
					return
				}
				if m.bindToolbarGit(s.repo) {
					m.startGit(gitSwitchRevision, ref, nil)
				}
			})
		}
	})
	if dismissed {
		toolbar.task = nil
	}
}

package editor

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/vivaui/viva/ui"
)

type gitRemoteDetails struct {
	names, fetch, push []string
	name               string
}

type gitRemoteDialog struct {
	open, adding         bool
	root, name, problem  string
	fetch, push, newName ui.Field
	details              gitRemoteDetails
	action, managing     gitAction
	read                 *ui.EffectState[gitRemoteDetails, int]
}

func gitRemoteURLs(ctx context.Context, git, root, name, kind string) ([]string, error) {
	output, err := runGitCommand(ctx, git, root, "config", "--null", "--get-all", "remote."+name+"."+kind)
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return strings.Split(strings.TrimSuffix(output, "\x00"), "\x00"), nil
}

func (s *gitRemoteDialog) reload() {
	root, selected := s.root, s.name
	s.read = ui.NewEffect[gitRemoteDetails, int](func(ctx context.Context) (gitRemoteDetails, error) {
		ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
		defer cancel()
		var details gitRemoteDetails
		git, err := exec.LookPath(toolName("git.exe"))
		if err != nil {
			return details, err
		}
		output, err := runGitCommand(ctx, git, root, "remote")
		if err != nil {
			return details, err
		}
		details.names = strings.Fields(output)
		if len(details.names) == 0 {
			return details, nil
		}
		if !slices.Contains(details.names, selected) {
			selected = details.names[0]
		}
		details.name = selected
		details.fetch, err = gitRemoteURLs(ctx, git, root, selected, "url")
		if err == nil {
			details.push, err = gitRemoteURLs(ctx, git, root, selected, "pushurl")
		}
		return details, err
	})
}

func validGitRemoteAddress(address string) bool {
	return strings.TrimSpace(address) != "" && !strings.HasPrefix(address, "-") && !strings.ContainsAny(address, "\x00\r\n")
}

func gitRemoteEditArgs(ctx context.Context, git, root, name string, values []string) ([]string, error) {
	if len(values) != 3 || (values[0] != "url" && values[0] != "pushurl") || !validGitRemoteAddress(values[2]) {
		return nil, errors.New(uiText("请输入有效的远程仓库地址"))
	}
	remotes, err := runGitCommand(ctx, git, root, "remote")
	if err != nil {
		return nil, err
	}
	if !slices.Contains(strings.Fields(remotes), name) {
		return nil, errors.New(uiText("所选远程仓库已变化，请刷新后重试"))
	}
	kind, previous, address := values[0], values[1], values[2]
	urls, err := gitRemoteURLs(ctx, git, root, name, kind)
	if err != nil {
		return nil, err
	}
	if len(urls) > 1 || len(urls) == 1 && urls[0] != previous || len(urls) == 0 && previous != "" {
		return nil, errors.New(uiText("远程地址已变化，请重新打开后再编辑"))
	}
	args := []string{"remote", "set-url"}
	if kind == "pushurl" {
		args = append(args, "--push")
	}
	if previous == "" {
		return append(args, "--add", "--", name, address), nil
	}
	return append(args, "--", name, address, "^"+regexp.QuoteMeta(previous)+"$"), nil
}

func (d gitRemoteDetails) addressFingerprint() string {
	return fmt.Sprintf("%x", sha256.Sum256(fmt.Appendf(nil, "%q %q", d.fetch, d.push)))
}

func gitRemoteManageArgs(ctx context.Context, git, root string, action gitAction, name string, values []string) ([]string, error) {
	if len(values) != 2 {
		return nil, errors.New(uiText("请重新选择远程仓库"))
	}
	remotes, err := runGitCommand(ctx, git, root, "remote")
	if err != nil {
		return nil, err
	}
	names := strings.Fields(remotes)
	if !slices.Contains(names, name) {
		return nil, errors.New(uiText("所选远程仓库已变化，请刷新后重试"))
	}
	fetch, err := gitRemoteURLs(ctx, git, root, name, "url")
	if err != nil {
		return nil, err
	}
	push, err := gitRemoteURLs(ctx, git, root, name, "pushurl")
	if err != nil {
		return nil, err
	}
	if (gitRemoteDetails{fetch: fetch, push: push}).addressFingerprint() != values[0] {
		return nil, errors.New(uiText("远程地址已变化，请重新打开后再编辑"))
	}
	if action == gitRemoveRemote {
		return []string{"remote", "remove", "--", name}, nil
	}
	next := values[1]
	if next == "" || strings.HasPrefix(next, "-") {
		return nil, errors.New(uiText("请输入有效的远程名称"))
	}
	if slices.Contains(names, next) {
		return nil, errors.New(uiText("该远程名称已存在"))
	}
	if _, err := runGitCommand(ctx, git, root, "check-ref-format", "refs/remotes/"+next+"/HEAD"); err != nil {
		return nil, errors.New(uiText("请输入有效的远程名称"))
	}
	return []string{"remote", "rename", "--", name, next}, nil
}

func (m *editorApp) openGitRemotes(root string) {
	if root == "" || !m.tools.git.canChangeRepository() {
		return
	}
	m.workspaceToolbar.git.open = false
	m.setGitDirectory(root)
	git := &m.tools.git
	dialog := &gitRemoteDialog{open: true, root: root, name: git.remote}
	dialog.reload()
	git.remotesDialog = dialog
}

func (m *editorApp) showGitRemotes(c ui.C) {
	git := &m.tools.git
	s := git.remotesDialog
	if s == nil {
		return
	}
	if s.read != nil {
		ui.Effect(c.Part("load"), s.read, 0)
		if details, err, done := s.read.Take(); done {
			s.read = nil
			if err != nil {
				s.problem = err.Error()
			} else {
				s.details, s.name = details, details.name
				s.fetch.SetText(strings.Join(details.fetch, "\n"))
				s.push.SetText(strings.Join(details.push, "\n"))
				if len(details.names) == 0 {
					s.adding = true
					s.newName.SetText("origin")
				}
			}
		}
	}
	busy := git.request != nil || s.read != nil
	run := func(action gitAction, name string, values []string) {
		s.problem = ""
		m.startGit(action, name, values)
		if git.request != nil {
			s.action = action
		} else {
			s.problem = git.issue
		}
	}
	renameSubmitted := false
	title := "管理 Git 远程仓库"
	if s.managing != "" {
		title = string(s.managing)
	}
	if ui.ModalWith(c, &s.open, uiText(title), ui.ModalSpec{Width: 585, NoClose: git.request != nil}, func() {
		ui.Column(c).FillWidth().Gap(8).Children(func() {
			ui.Text(c, m.gitRepositoryLabel(s.root)).Bold().FillWidth().Ellipsis()
			if s.problem != "" {
				ui.Wrap(c, s.problem).FillWidth().Color(m.theme.Danger)
			}
			if s.read != nil {
				ui.Text(c, uiText("正在读取 Git…")).Muted()
			}
			switch s.managing {
			case gitRenameRemote:
				ui.Text(c, s.name).FillWidth().Ellipsis()
				renameSubmitted = ui.TextField(c.Part("rename"), &s.newName, uiText("新的远程名称"), uiText("远程名称")).FillWidth().AutoFocus().Disabled(busy).Submitted()
				return
			case gitRemoveRemote:
				ui.Text(c, s.name).Bold().FillWidth().Ellipsis()
				ui.Wrap(c, uiText("Git 将移除此仓库中的远程配置和对应的远程跟踪分支。")).FillWidth().Muted()
				return
			}
			if s.adding {
				ui.TextField(c.Part("name"), &s.newName, uiText("远程名称"), uiText("远程名称")).FillWidth().Disabled(busy)
				ui.TextField(c.Part("address"), &s.fetch, uiText("远程仓库地址"), uiText("远程仓库地址")).FillWidth().Disabled(busy)
				return
			}
			if len(s.details.names) == 0 {
				return
			}
			if ui.Select(c.Part("remote"), &s.name, s.details.names, func(name string) string { return name }).
				Label(uiText("Git 远程")).FillWidth().Disabled(busy).Changed() {
				c.After(func() { s.problem = ""; s.reload() })
			}
			if s.name != s.details.name {
				return
			}
			for _, address := range []struct {
				kind, label, placeholder, save string
				urls                           []string
				field                          *ui.Field
			}{
				{"url", "获取地址", "远程仓库地址", "保存获取地址", s.details.fetch, &s.fetch},
				{"pushurl", "推送地址", "默认使用获取地址", "保存推送地址", s.details.push, &s.push},
			} {
				ui.Column(c.Key(address.kind)).FillWidth().Gap(3).Children(func() {
					ui.Text(c, uiText(address.label)).Muted().FontSize(12)
					if len(address.urls) > 1 {
						ui.Wrap(c, strings.Join(address.urls, "\n")).FillWidth().Muted().FontSize(12)
						return
					}
					ui.Row(c).FillWidth().Gap(6).Items(ui.Center).Children(func() {
						field := ui.TextField(c, address.field, uiText(address.label), uiText(address.placeholder)).
							Grow(1).MinWidth(0).Disabled(busy)
						old := strings.Join(address.urls, "")
						value := strings.TrimSpace(address.field.Text())
						ready := !busy && validGitRemoteAddress(value) && value != old && s.name == s.details.name
						if ui.Button(c, uiText(address.save)).Outline().Disabled(!ready).Clicked() || ready && field.Submitted() {
							c.After(func() { run(gitEditRemote, s.name, []string{address.kind, old, value}) })
						}
					})
				})
			}
		})
	}, func() {
		if s.managing != "" {
			if ui.Button(c.Part("back"), uiText("取消")).Ghost().Disabled(busy).Clicked() {
				c.After(func() { s.managing, s.problem = "", "" })
			}
			next := strings.TrimSpace(s.newName.Text())
			save := func() { run(s.managing, s.details.name, []string{s.details.addressFingerprint(), next}) }
			if s.managing == gitRenameRemote {
				ready := !busy && next != "" && next != s.name
				if ui.Button(c.Part("save-name"), uiText("保存名称")).Disabled(!ready).Clicked() || ready && renameSubmitted {
					c.After(save)
				}
			} else if ui.Button(c.Part("remove"), uiText("移除远端")).Destructive().Disabled(busy).Clicked() {
				c.After(save)
			}
			return
		}
		if s.adding {
			if len(s.details.names) > 0 && ui.Button(c.Part("back"), uiText("取消")).Ghost().Disabled(busy).Clicked() {
				c.After(func() { s.adding = false; s.reload() })
			}
			name, address := strings.TrimSpace(s.newName.Text()), strings.TrimSpace(s.fetch.Text())
			if ui.Button(c.Part("add"), uiText("添加远程")).Disabled(busy || name == "" || !validGitRemoteAddress(address)).Clicked() {
				c.After(func() { run(gitAddRemote, address, []string{name}) })
			}
		} else {
			hasRemote := !busy && s.details.name != "" && s.name == s.details.name
			if ui.Button(c.Part("show-rename"), uiText("重命名远端…")).Ghost().Disabled(!hasRemote).Clicked() {
				c.After(func() { s.managing, s.problem = gitRenameRemote, ""; s.newName.SetText(s.name) })
			}
			if ui.Button(c.Part("show-remove"), uiText("移除远端…")).Ghost().Disabled(!hasRemote).Clicked() {
				c.After(func() { s.managing, s.problem = gitRemoveRemote, "" })
			}
			if ui.Button(c.Part("show-add"), uiText("添加远程…")).Icon(plusIcon).Outline().Disabled(busy).Clicked() {
				c.After(func() { s.adding = true; s.newName.SetText(""); s.fetch.SetText("") })
			}
		}
		if ui.Button(c.Part("close"), uiText("关闭")).Ghost().Disabled(git.request != nil).Clicked() {
			c.After(func() { git.remotesDialog = nil })
		}
	}) || !s.open {
		git.remotesDialog = nil
	}
}

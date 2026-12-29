package editor

import (
	"context"
	"errors"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/ui"
)

type cloneProjectDialog struct {
	open, focus     bool
	location, name  ui.Field
	parent, problem string
	request         *ui.EffectState[string, int]
}

func projectCloneAddress(value string) bool {
	if value == "" || strings.ContainsAny(value, "\x00\r\n") {
		return false
	}
	if filepath.IsAbs(value) {
		return true
	}
	if address, err := url.Parse(value); err == nil && address.Host != "" {
		switch address.Scheme {
		case "https", "http", "ssh", "git":
			return true
		}
	}
	host, path, ok := strings.Cut(value, ":")
	return ok && strings.Contains(host, "@") && path != "" && !strings.HasPrefix(path, ":") && !strings.ContainsAny(host, " /\\\t")
}

func cloneProject(ctx context.Context, address, parent, name string) (string, error) {
	if !projectCloneAddress(address) {
		return "", errors.New(uiText("请输入 HTTPS、SSH 地址或本地仓库的绝对路径"))
	}
	target, err := newGitProjectTarget(parent, name)
	if err != nil {
		return "", err
	}
	git, err := exec.LookPath(toolName("git.exe"))
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, 12*time.Minute)
	defer cancel()
	_, err = runGitCommand(ctx, git, parent, "-c", "protocol.ext.allow=never", "clone", "--", address, target)
	return target, err
}

func newGitProjectTarget(parent, name string) (string, error) {
	if !filepath.IsAbs(parent) || !validProjectEntryName(name) {
		return "", errors.New(uiText("请选择父目录并填写有效的项目名称"))
	}
	target := filepath.Join(parent, name)
	if _, err := os.Lstat(target); !errors.Is(err, os.ErrNotExist) {
		if err != nil {
			return "", err
		}
		return "", errors.New(uiText("目标已存在，请选择新的目录名称"))
	}
	return target, nil
}

func (m *editorApp) showCloneProjectDialog(c ui.C) {
	state := m.workspaceToolbar.clone
	if state == nil {
		return
	}
	if state.request != nil {
		ui.Effect(c.Part("clone"), state.request, 0)
		if path, err, done := state.request.Take(); done {
			state.request = nil
			if err == nil {
				m.notifyGitResult("克隆仓库", "")
				c.After(func() {
					m.workspaceToolbar.clone = nil
					m.chooseProjectWindow(path)
				})
				return
			}
			state.problem = err.Error()
			m.notifyGitResult("克隆仓库", state.problem)
		}
	}
	busy := state.request != nil
	dismissed := ui.ModalWith(c, &state.open, uiText("克隆仓库"), ui.ModalSpec{Width: 530, NoClose: busy}, func() {
		field := ui.TextField(c.Part("address"), &state.location, uiText("仓库地址"), uiText("输入要克隆的 Git 仓库地址")).FillWidth().Disabled(busy)
		if state.focus {
			field.AutoFocus()
			state.focus = false
		}
		if ui.Button(c.Part("account"), uiText("从账号仓库选择")+"…").Ghost().Disabled(busy).Clicked() {
			c.After(func() { m.openGitHosting("", state) })
		}
		ui.TextField(c.Part("name"), &state.name, uiText("目录名称"), uiText("新仓库的目录名称")).FillWidth().Disabled(busy)
		ui.Row(c.Part("destination")).FillWidth().Gap(8).Items(ui.Center).Children(func() {
			parent := state.parent
			if parent == "" {
				parent = uiText("尚未选择父目录")
			}
			ui.Text(c, parent).Grow(1).MinWidth(0).Ellipsis().Muted().
				Hit(ui.ID(c.Part("parent-path")), parent).Tooltip(parent)
			if settingsAction(c.Part("choose"), uiText("选择父目录…")).Icon(folderOpenIcon).Disabled(busy).Clicked() {
				c.After(func() {
					parent, err := app.OpenDirectory(app.OpenDirectoryOptions{Title: uiText("选择克隆仓库的父目录")})
					if err == nil {
						state.parent = parent
					} else if !errors.Is(err, app.ErrCanceled) {
						state.problem = err.Error()
					}
				})
			}
		})
		if busy {
			ui.Text(c, uiText("正在克隆仓库…")).Muted()
		}
		if state.problem != "" {
			ui.Wrap(c, state.problem).FillWidth().Color(m.theme.Danger).FontSize(12)
		}
	}, func() {
		if ui.Button(c.Part("cancel"), uiText("取消")).Outline().Clicked() {
			c.After(func() { m.workspaceToolbar.clone = nil })
		}
		address, name := strings.TrimSpace(state.location.Text()), strings.TrimSpace(state.name.Text())
		if ui.Button(c.Part("submit"), uiText("克隆并打开")).Disabled(busy || address == "" || state.parent == "" || name == "").Clicked() {
			c.After(func() {
				parent := state.parent
				state.problem = ""
				state.request = ui.NewEffect[string, int](func(ctx context.Context) (string, error) {
					return cloneProject(ctx, address, parent, name)
				})
			})
		}
	})
	if dismissed {
		m.workspaceToolbar.clone = nil
	}
}

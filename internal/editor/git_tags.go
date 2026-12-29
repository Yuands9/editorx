package editor

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"os/exec"
	"slices"
	"strings"
	"time"

	"github.com/vivaui/viva/ui"
)

type gitTag struct {
	name, object, commit string
}

type gitTagCatalog struct {
	tags    []gitTag
	remotes []string
}

type gitTagDialog struct {
	open, deleting                   bool
	root, selected, remote, problem  string
	name, target, search, annotation ui.Field
	read                             *ui.EffectState[gitTagCatalog, int]
	catalog                          gitTagCatalog
	action                           gitAction
}

func readGitTags(ctx context.Context, root string) (gitTagCatalog, error) {
	var catalog gitTagCatalog
	git, err := exec.LookPath(toolName("git.exe"))
	if err != nil {
		return catalog, err
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	result, err := runGitCommand(ctx, git, root, "for-each-ref", "--format=%(refname)%00%(objectname)%00%(*objectname)", "refs/tags")
	if err != nil {
		return catalog, err
	}
	for line := range strings.SplitSeq(strings.TrimRight(result, "\r\n"), "\n") {
		fields := strings.Split(strings.TrimSuffix(line, "\r"), "\x00")
		if len(fields) == 3 && strings.HasPrefix(fields[0], "refs/tags/") {
			object := fields[1]
			commit := fields[2]
			if commit == "" {
				commit = object
			}
			catalog.tags = append(catalog.tags, gitTag{strings.TrimPrefix(fields[0], "refs/tags/"), object, commit})
		}
	}
	remotes, err := runGitCommand(ctx, git, root, "remote")
	catalog.remotes = strings.Fields(remotes)
	return catalog, err
}

func gitTagArgs(ctx context.Context, git, root string, action gitAction, name string, values []string) ([]string, error) {
	if name == "" || strings.TrimSpace(name) != name {
		return nil, errors.New(uiText("请输入有效的标签名称"))
	}
	ref := "refs/tags/" + name
	if _, err := runGitCommand(ctx, git, root, "check-ref-format", ref); err != nil {
		return nil, errors.New(uiText("请输入有效的标签名称"))
	}
	if action == gitCreateTag && (len(values) == 1 || len(values) == 2) {
		commit, err := gitBranchCommit(ctx, git, root, values[0])
		if err != nil {
			return nil, err
		}
		if len(values) == 2 && values[1] != "" {
			return []string{"tag", "-a", "-m", values[1], "--", name, commit}, nil
		}
		return []string{"update-ref", ref, commit, ""}, nil
	}
	if len(values) == 0 {
		return nil, errors.New(uiText("请选择本地标签"))
	}
	object := values[0]
	if _, err := hex.DecodeString(object); err != nil || len(object) != 40 && len(object) != 64 {
		return nil, errors.New(uiText("请选择本地标签"))
	}
	switch action {
	case gitDeleteTag:
		return []string{"update-ref", "-d", ref, object}, nil
	case gitPushTag:
		if len(values) != 2 {
			return nil, errors.New(uiText("请先选择远程仓库"))
		}
		remotes, err := runGitCommand(ctx, git, root, "remote")
		if err != nil {
			return nil, err
		}
		if !slices.Contains(strings.Fields(remotes), values[1]) {
			return nil, errors.New(uiText("请先选择远程仓库"))
		}
		current, err := runGitCommand(ctx, git, root, "show-ref", "--hash", "--verify", ref)
		if err != nil || strings.TrimSpace(current) != object {
			return nil, errors.New(uiText("本地标签已变更，请刷新后重试"))
		}
		return []string{"push", "--", values[1], object + ":" + ref}, nil
	}
	return nil, errors.New(uiText("请选择本地标签"))
}

func (s *gitTagDialog) reload() {
	root := s.root
	s.read = ui.NewEffect[gitTagCatalog, int](func(ctx context.Context) (gitTagCatalog, error) {
		return readGitTags(ctx, root)
	})
}

func (m *editorApp) openGitTags(root, target string) {
	if root == "" || !m.tools.git.canChangeRepository() {
		return
	}
	m.workspaceToolbar.git.open = false
	m.setGitDirectory(root)
	s := &gitTagDialog{open: true, root: root}
	s.target.SetText(target)
	s.reload()
	m.tools.git.tags = s
}

func (m *editorApp) showGitTags(c ui.C) {
	git := &m.tools.git
	s := git.tags
	if s == nil {
		return
	}
	if s.read != nil {
		ui.Effect(c.Part("load"), s.read, 0)
		if catalog, err, done := s.read.Take(); done {
			s.read = nil
			if err != nil {
				s.problem = err.Error()
			} else {
				s.catalog = catalog
				if !slices.Contains(catalog.remotes, s.remote) {
					s.remote = ""
					if len(catalog.remotes) == 1 {
						s.remote = catalog.remotes[0]
					}
				}
			}
		}
	}
	busy := git.request != nil || s.read != nil
	query := strings.ToLower(strings.TrimSpace(s.search.Text()))
	var tags []gitTag
	for _, tag := range s.catalog.tags {
		if strings.Contains(strings.ToLower(tag.name), query) {
			tags = append(tags, tag)
		}
	}
	if !slices.ContainsFunc(tags, func(tag gitTag) bool { return tag.name == s.selected }) {
		s.selected = ""
		if len(tags) > 0 {
			s.selected = tags[0].name
		}
	}
	var selected gitTag
	for _, tag := range tags {
		if tag.name == s.selected {
			selected = tag
			break
		}
	}
	run := func(action gitAction, name string, args ...string) {
		s.problem = ""
		m.startGit(action, name, args)
		if git.request != nil {
			s.action, s.deleting = action, false
			if action == gitCreateTag {
				s.selected = name
				s.search.SetText("")
			}
		}
	}
	if ui.ModalWith(c, &s.open, uiText("管理 Git 标签"), ui.ModalSpec{Width: 570, NoClose: git.request != nil}, func() {
		ui.Column(c).FillWidth().Gap(8).Children(func() {
			ui.Text(c, m.gitRepositoryLabel(s.root)).Bold().FillWidth().Ellipsis()
			if s.problem != "" {
				ui.Wrap(c, s.problem).FillWidth().Color(m.theme.Danger)
			}
			if s.deleting {
				ui.Wrap(c, fmt.Sprintf(uiText("删除本地标签「%s」？"), s.selected)).FillWidth()
				return
			}
			ui.Row(c.Part("create")).FillWidth().Items(ui.Center).Gap(6).Children(func() {
				ui.TextField(c.Part("name"), &s.name, uiText("Git 标签名称"), uiText("Git 标签名称")).Grow(1).MinWidth(0).Disabled(busy)
				ui.TextField(c.Part("target"), &s.target, uiText("标签目标"), uiText("输入提交哈希或 HEAD")).Grow(1).MinWidth(0).Disabled(busy)
				if ui.Button(c.Part("add"), uiText(string(gitCreateTag))).Icon(plusIcon).
					Disabled(busy || strings.TrimSpace(s.name.Text()) == "" || strings.TrimSpace(s.target.Text()) == "").Clicked() {
					c.After(func() {
						run(gitCreateTag, strings.TrimSpace(s.name.Text()), strings.TrimSpace(s.target.Text()), strings.TrimSpace(s.annotation.Text()))
					})
				}
			})
			ui.TextField(c.Part("annotation"), &s.annotation, uiText("标签说明"), uiText("填写说明创建附注标签，留空创建轻量标签")).FillWidth().Disabled(busy)
			ui.Slot(c).FillWidth().Height(1).Background(m.workbenchEdge())
			if s.read != nil {
				ui.Text(c, uiText("正在读取 Git…")).Muted()
			}
			if len(s.catalog.tags) > 6 {
				ui.TextField(c.Part("search"), &s.search, uiText("筛选标签"), uiText("筛选标签")).FillWidth().Disabled(busy)
			}
			if len(tags) == 0 && s.read == nil {
				ui.Text(c, uiText("没有匹配的本地标签")).Muted()
			}
			if len(tags) > 0 {
				names := make([]string, 0, len(tags))
				for _, tag := range tags {
					names = append(names, tag.name)
				}
				ui.Select(c.Part("tags"), &s.selected, names, func(name string) string { return name }).
					Label(uiText("本地标签")).FillWidth().Disabled(busy)
				ui.Text(c, selected.commit).Muted().FontSize(12).Ellipsis().FillWidth()
				ui.Row(c.Part("actions")).FillWidth().Items(ui.Center).Gap(6).Children(func() {
					if len(s.catalog.remotes) > 0 {
						ui.Select(c.Part("remote"), &s.remote, s.catalog.remotes, func(remote string) string { return remote }).
							Label(uiText("Git 远程")).Grow(1).MinWidth(0).Disabled(busy)
					}
					if ui.Button(c.Part("push"), uiText(string(gitPushTag))).Icon(exportIcon).Outline().
						Disabled(busy || selected.name == "" || s.remote == "").Clicked() {
						c.After(func() { run(gitPushTag, selected.name, selected.object, s.remote) })
					}
					if ui.Button(c.Part("delete"), uiText("删除本地标签…")).Ghost().
						Disabled(busy || selected.name == "").Clicked() {
						c.After(func() { s.deleting = true })
					}
				})
			}
		})
	}, func() {
		if s.deleting {
			if ui.Button(c.Part("back"), uiText("取消")).Ghost().Clicked() {
				c.After(func() { s.deleting = false })
			}
			if ui.Button(c.Part("confirm-delete"), uiText(string(gitDeleteTag))).Destructive().Disabled(busy).Clicked() {
				c.After(func() { run(gitDeleteTag, selected.name, selected.object) })
			}
			return
		}
		if ui.Button(c.Part("reload"), uiText("刷新")).Icon(refreshIcon).Ghost().Disabled(busy).Clicked() {
			c.After(func() { s.problem = ""; s.reload() })
		}
		if ui.Button(c.Part("close"), uiText("关闭")).Ghost().Disabled(git.request != nil).Clicked() {
			c.After(func() { git.tags = nil })
		}
	}) || !s.open {
		git.tags = nil
	}
}

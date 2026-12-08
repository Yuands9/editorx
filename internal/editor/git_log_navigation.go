package editor

import (
	"context"
	"os/exec"
	"slices"
	"strings"
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

type gitLogPosition struct {
	commit   gitCommitRecord
	mainline int
	file     string
	preview  bool
}

const gitLogBackLimit = 40

type gitLogNavigation struct {
	open, children bool
	read           *ui.EffectState[[]gitCommitRecord, int]
	choices        []gitCommitRecord
	problem        string
	list           ui.ListState
}

func readGitLogRelatives(ctx context.Context, root string, commit gitCommitRecord, children bool) ([]gitCommitRecord, error) {
	git, err := exec.LookPath(toolName("git.exe"))
	if err != nil {
		return nil, err
	}
	ids := strings.Fields(commit.parents)
	if children {
		ids = nil
		ancestry, err := runGitCommandInput(ctx, git, root, "", 64<<20,
			"rev-list", "--all", "--parents", "--ancestry-path", "^"+commit.hash, "--")
		if err != nil {
			return nil, err
		}
		for line := range strings.SplitSeq(ancestry, "\n") {
			child, parents, _ := strings.Cut(line, " ")
			for parent := range strings.FieldsSeq(parents) {
				if parent == commit.hash {
					ids = append(ids, child)
					break
				}
			}
		}
	}
	if len(ids) == 0 {
		return nil, nil
	}
	// Use stdin for the hashes so even a commit with many direct relatives
	// fits the platform's command line.
	output, err := runGitCommandInput(ctx, git, root, strings.Join(ids, "\n")+"\n", 16<<20,
		"log", "--no-walk=unsorted", "--no-color", "--format="+gitLogRecordFormat, "--stdin", "--")
	if err != nil {
		return nil, err
	}
	return parseGitLogRecords(output), nil
}

func (m *editorApp) openGitLogNavigation(s *gitReviewState, commit gitCommitRecord, children bool) {
	if !children {
		parents := strings.Fields(commit.parents)
		if len(parents) == 1 {
			if i := slices.IndexFunc(s.commits, func(record gitCommitRecord) bool { return record.hash == parents[0] }); i >= 0 {
				m.navigateGitLog(s, s.commits[i])
				return
			}
		}
	}
	root := s.root
	s.logNavigation = &gitLogNavigation{open: true, children: children}
	s.logNavigation.read = ui.NewEffect[[]gitCommitRecord, int](func(ctx context.Context) ([]gitCommitRecord, error) {
		ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		return readGitLogRelatives(ctx, root, commit, children)
	})
}

func (m *editorApp) currentGitLogPosition(s *gitReviewState) gitLogPosition {
	position := gitLogPosition{commit: s.selectedLogCommit(), mainline: s.logMainline, file: s.change.path, preview: s.logDiff}
	if preview := m.tools.git.review; s.docked && preview != nil && preview.inline && preview.auditOnly &&
		preview.root == s.root && preview.revision == s.revision {
		position.file, position.preview = preview.change.path, true
	}
	return position
}

func (m *editorApp) navigateGitLog(s *gitReviewState, record gitCommitRecord) {
	s.logNavigation = nil
	previous := m.currentGitLogPosition(s)
	if previous.commit.hash == record.hash {
		return
	}
	if previous.commit.hash != "" {
		if len(s.logBack) == gitLogBackLimit {
			copy(s.logBack, s.logBack[1:])
			s.logBack = s.logBack[:gitLogBackLimit-1]
		}
		s.logBack = append(s.logBack, previous)
	}
	m.showGitLogPosition(s, gitLogPosition{commit: record})
}

func (m *editorApp) returnGitLog(s *gitReviewState) {
	if last := len(s.logBack) - 1; last >= 0 {
		previous := s.logBack[last]
		s.logBack = s.logBack[:last]
		m.showGitLogPosition(s, previous)
	}
}

func (m *editorApp) showGitLogPosition(s *gitReviewState, position gitLogPosition) {
	record := position.commit
	if current := m.currentGitLogPosition(s); s.docked && current.preview {
		m.closeGitInlineDiff()
	}
	s.logPinned = gitCommitRecord{}
	i := slices.IndexFunc(s.commits, func(item gitCommitRecord) bool { return item.hash == record.hash })
	if i >= 0 {
		s.logList.Select(i)
		s.logList.ScrollIntoView(i)
	} else {
		s.logPinned = record
	}
	s.selectGitLogPosition(position)
}

func (m *editorApp) gitLogNavigationItems(c ui.C, menu *ui.MenuItems, s *gitReviewState, record gitCommitRecord) {
	if menu.Item(uiText("跳到父提交")).Icon(historyDownIcon).Disabled(record.parents == "").Clicked() {
		c.After(func() { m.openGitLogNavigation(s, record, false) })
	}
	if menu.Item(uiText("跳到子提交")).Icon(historyUpIcon).Clicked() {
		c.After(func() { m.openGitLogNavigation(s, record, true) })
	}
}

func (m *editorApp) gitLogNavigationView(c ui.C, s *gitReviewState) {
	if jump := s.logNavigation; jump != nil {
		title, empty := "选择父提交", "此提交没有可定位的父提交"
		if jump.children {
			title, empty = "选择子提交", "已知分支中没有直接子提交"
		}
		if ui.ModalWith(c.Part("chooser"), &jump.open, uiText(title), ui.ModalSpec{Width: 500}, func() {
			if jump.read != nil {
				ui.Text(c, uiText("正在查找关联提交…")).Muted()
			} else if jump.problem != "" {
				ui.Wrap(c, jump.problem).FillWidth()
			} else if len(jump.choices) == 0 {
				ui.Text(c, uiText(empty)).Muted()
			} else {
				jump.list.Label = func(i int) string { return jump.choices[i].subject }
				ui.List(c.Part("list"), &jump.list, len(jump.choices), func(row ui.ListRow) {
					record := jump.choices[row.Index]
					row.Element.Height(29).Children(func() {
						title := record.hash[:min(8, len(record.hash))] + " · " + record.subject
						item := ui.Row(row.C).Fill().PadX(6).Items(ui.Center).Gap(6).Radius(5).
							HitWith(ui.ID(row.C.Part("target")), uiText("定位提交")+" "+record.hash, gfx.HitOptions{Role: gfx.RoleButton}).
							Tooltip(record.hash + "\n" + record.subject).Hover(ui.Look{}.Background(m.theme.Hover))
						item.Children(func() {
							ui.Text(row.C, title).Grow(1).MinWidth(0).Ellipsis()
							if record.refs != "" {
								ui.Text(row.C, record.refs).Width(120).FontSize(11).Muted().Ellipsis()
							}
						})
						if item.Clicked() {
							row.C.After(func() { m.navigateGitLog(s, record) })
						}
					})
				}).FillWidth().Height(float32(min(len(jump.choices), 6) * 29)).Scrollbars().Label(uiText(title))
				if i, submitted := jump.list.Submitted(); submitted && i >= 0 && i < len(jump.choices) {
					c.After(func() { m.navigateGitLog(s, jump.choices[i]) })
				}
			}
		}, func() {
			if ui.Button(c.Part("cancel"), uiText("取消跳转")).Ghost().Clicked() {
				c.After(func() { s.logNavigation = nil })
			}
		}) || !jump.open {
			s.logNavigation = nil
		}
	}
	if pinned := s.logPinned; pinned.hash != "" && s.revision == pinned.hash {
		ui.Row(c.Part("pinned")).FillWidth().Gap(5).Items(ui.Center).Children(func() {
			ui.Text(c, uiText("定位的提交")+" · "+pinned.hash[:min(8, len(pinned.hash))]+" "+pinned.subject).
				Bold().Grow(1).MinWidth(0).Ellipsis()
			if ui.Button(c.Part("parent"), uiText("跳到父提交")).Icon(historyDownIcon).IconOnly().Ghost().Size(27, 28).
				Tooltip(uiText("跳到父提交")).Disabled(pinned.parents == "").Clicked() {
				c.After(func() { m.openGitLogNavigation(s, pinned, false) })
			}
			if ui.Button(c.Part("child"), uiText("跳到子提交")).Icon(historyUpIcon).IconOnly().Ghost().Size(27, 28).
				Tooltip(uiText("跳到子提交")).Clicked() {
				c.After(func() { m.openGitLogNavigation(s, pinned, true) })
			}
		})
	}
}

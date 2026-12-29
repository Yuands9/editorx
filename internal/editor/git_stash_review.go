package editor

import (
	"context"
	"errors"
	"os/exec"
	"strings"
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

type gitStashReviewFile struct {
	change           gitChange
	revision, parent string
	untracked        bool
}

type gitStashReview struct {
	ref, oid, message string
	files             []gitStashReviewFile
	selected          int
	loaded            bool
	read              *ui.EffectState[[]gitStashReviewFile, int]
}

func readGitStashReview(ctx context.Context, root, ref, oid string) ([]gitStashReviewFile, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	git, err := exec.LookPath(toolName("git.exe"))
	if err != nil {
		return nil, err
	}
	current, err := runGitCommand(ctx, git, root, "rev-parse", "--verify", "--end-of-options", ref)
	if err != nil || strings.TrimSpace(current) != oid {
		return nil, errors.New(uiText("贮藏列表已变更，请刷新后重试"))
	}
	record, err := readGitCommitFiles(ctx, root, oid)
	if err != nil {
		return nil, err
	}
	files := make([]gitStashReviewFile, 0, len(record.changes))
	for _, change := range record.changes {
		files = append(files, gitStashReviewFile{change: change, revision: oid, parent: record.parent})
	}
	output, err := runGitCommand(ctx, git, root, "rev-list", "--parents", "-n", "1", oid, "--")
	if err != nil {
		return nil, err
	}
	if parents := strings.Fields(output); len(parents) > 3 {
		untracked := parents[3]
		output, err := runGitCommand(ctx, git, root, "ls-tree", "-r", "--name-only", "-z", untracked)
		if err != nil {
			return nil, err
		}
		for name := range strings.SplitSeq(output, "\x00") {
			if name != "" {
				files = append(files, gitStashReviewFile{change: gitChange{status: "A", path: name}, revision: untracked, untracked: true})
			}
		}
	}
	return files, nil
}

func (m *editorApp) openGitStashReview(ref, oid, message string) {
	git := &m.tools.git
	root := git.snapshot.root
	preview := &gitStashReview{ref: ref, oid: oid, message: message, selected: -1}
	preview.read = ui.NewEffect[[]gitStashReviewFile, int](func(ctx context.Context) ([]gitStashReviewFile, error) {
		return readGitStashReview(ctx, root, ref, oid)
	})
	git.review = &gitReviewState{open: true, auditOnly: true, root: root, stash: preview}
}

func (s *gitReviewState) selectGitStashFile(index int) {
	stash := s.stash
	if index == stash.selected {
		return
	}
	stash.selected = index
	file := stash.files[index]
	s.change, s.revision, s.parent = file.change, file.revision, file.parent
	s.reload()
}

func (m *editorApp) gitStashReviewFiles(c ui.C, s *gitReviewState, busy bool) {
	stash := s.stash
	ui.Column(c).Width(min(268, max(175, c.Bounds().Width*.26))).Shrink(0).FillHeight().Gap(5).Children(func() {
		ui.Text(c, stash.ref).Bold().FontSize(12)
		ui.Wrap(c, stash.message).FillWidth().Muted().FontSize(12)
		if stash.selected >= 0 && stash.selected < len(stash.files) && ui.Button(c.Part("restore-file"), uiText(string(gitShelfFile))+"…").Outline().Height(28).Disabled(busy || stash.files[stash.selected].change.original != "").Clicked() {
			file := stash.files[stash.selected]
			c.After(func() {
				m.tools.git.review = nil
				m.openGitRepoAction(gitShelfFile, s.root, file.revision, file.change.path)
			})
		}
		s.fileList.Label = func(index int) string { return stash.files[index].change.path }
		ui.List(c.Part("files"), &s.fileList, len(stash.files), func(row ui.ListRow) {
			file := stash.files[row.Index]
			status := gitChangeLabel(file.change)
			if file.untracked {
				status = uiText("未跟踪")
			}
			row.Element.Height(32).Children(func() {
				selected := row.Index == stash.selected
				item := ui.Row(row.C).Fill().PadX(7).Gap(6).Items(ui.Center).Radius(6)
				item.HitWith(ui.ID(row.C.Part("file")), uiText("查看贮藏文件")+" · "+file.change.path+" · "+status,
					gfx.HitOptions{Role: gfx.RoleButton, Disabled: busy, Selected: selected}).
					Tooltip(file.change.path).Hover(ui.Look{}.Background(m.theme.Hover))
				if selected {
					item.Background(m.theme.Selection)
				}
				item.Children(func() {
					icon, color := m.fileAppearance(file.change.path)
					ui.Icon(row.C, icon).Size(15, 15).Color(color).Shrink(0)
					ui.Text(row.C, file.change.path).Grow(1).MinWidth(0).Ellipsis()
					ui.Text(row.C, status).FontSize(11).Muted().Shrink(0)
				})
				if item.Clicked() {
					row.C.After(func() { s.selectGitStashFile(row.Index) })
				}
			})
		}).FillWidth().Grow(1).MinHeight(0).Scrollbars().Label(uiText("贮藏文件"))
		if index, submitted := s.fileList.Submitted(); !busy && submitted && index >= 0 && index < len(stash.files) {
			c.After(func() { s.selectGitStashFile(index) })
		}
	})
}

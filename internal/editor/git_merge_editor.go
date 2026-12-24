package editor

import (
	"context"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/vivaui/viva/ui"
)

type gitMergeSide struct {
	value, problem string
}

type gitMergeEditor struct {
	operation string
	sides     [2]gitMergeSide
	panes     [2]*editorPane
	read      *ui.EffectState[[2]gitMergeSide, int]
	problem   string
}

func newGitMergeEditor(root, path, operation string) *gitMergeEditor {
	state := &gitMergeEditor{operation: operation}
	state.read = ui.NewEffect[[2]gitMergeSide, int](func(ctx context.Context) ([2]gitMergeSide, error) {
		return readGitMergeSides(ctx, root, path)
	})
	return state
}

func readGitMergeSides(ctx context.Context, root, path string) ([2]gitMergeSide, error) {
	var sides [2]gitMergeSide
	git, err := exec.LookPath(toolName("git.exe"))
	if err != nil {
		return sides, err
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	path = filepath.ToSlash(path)
	entries, err := runGitCommand(ctx, git, root, "ls-files", "-u", "-z", "--", path)
	if err != nil {
		return sides, err
	}
	for i := range sides {
		sides[i].problem = "此版本没有该文件"
	}
	for entry := range strings.SplitSeq(entries, "\x00") {
		metadata, name, _ := strings.Cut(entry, "\t")
		fields := strings.Fields(metadata)
		if name != path || len(fields) != 3 || fields[2] != "2" && fields[2] != "3" {
			continue
		}
		index := int(fields[2][0] - '2')
		if fields[0] != "100644" && fields[0] != "100755" {
			sides[index].problem = "此版本无法作为文本显示"
			continue
		}
		value, err := runGitCommandInput(ctx, git, root, "", 4<<20, "show", ":"+fields[2]+":"+path)
		if err == nil {
			var decoded document
			decoded, err = decodeHistoryComparison(path, []byte(value))
			sides[index].value = decoded.saved
		}
		sides[index].problem = ""
		if err != nil || strings.ContainsRune(sides[index].value, 0) {
			sides[index].problem, sides[index].value = "此版本无法作为文本显示", ""
		}
	}
	return sides, nil
}

func (m *editorApp) gitMergeEditorView(c ui.C, tab *editorTab, blocked bool) {
	git := &m.tools.git
	state := git.mergeEditor
	if state.read != nil {
		ui.Effect(c.Part("sides"), state.read, 0)
		if sides, err, done := state.read.Take(); done {
			state.read = nil
			if err != nil {
				state.problem = err.Error()
			} else {
				state.sides = sides
				for i, side := range sides {
					if side.problem == "" {
						pane := newEditorPane(side.value, true)
						pane.view.Snapshot.Language = tab.format()
						pane.view.Snapshot.FontSize = tab.source.view.Snapshot.FontSize
						state.panes[i] = pane
					}
				}
			}
		}
	}
	busy := blocked || git.request != nil || tab.savingText != nil
	ours, theirs := "当前版本", "传入版本"
	if state.operation == "rebase" {
		ours, theirs = "变基目标", "正在重放的提交"
	}
	relative, _ := filepath.Rel(git.snapshot.root, tab.doc.path)
	relative = filepath.ToSlash(relative)
	var conflicts []gitChange
	for _, change := range git.snapshot.changes {
		if change.conflicted() {
			conflicts = append(conflicts, change)
		}
	}
	index := slices.IndexFunc(conflicts, func(change gitChange) bool { return change.path == relative })
	ui.Column(c).Fill().MinWidth(0).MinHeight(0).Pad(5).Gap(4).Children(func() {
		ui.Flow(c.Part("navigation")).FillWidth().Gap(6).Children(func() {
			if ui.Button(c.Part("list"), uiText("返回冲突文件")).Ghost().Height(27).Disabled(busy).Clicked() {
				c.After(func() { git.conflicts.open = true })
			}
			if ui.Button(c.Part("next"), uiText("下一个冲突文件")).Ghost().Height(27).Disabled(busy || len(conflicts) < 2).Clicked() {
				c.After(func() {
					next := (index + 1) % len(conflicts)
					git.conflicts.selected = conflicts[next].path
					git.conflicts.list.ScrollIntoView(next)
					git.conflicts.open = true
				})
			}
			ui.Text(c, relative).FontSize(12).Muted().PadY(5).Ellipsis()
		})
		m.gitConflictToolbar(c.Part("choices"), blocked)
		tab.source.view.Snapshot.Language = tab.format()
		ui.Row(c.Part("versions")).FillWidth().Grow(1).MinHeight(0).Gap(5).Children(func() {
			m.gitMergeSideView(c.Part("current"), state, 0, uiText(ours))
			ui.Column(c.Part("result")).Grow(2).MinWidth(0).FillHeight().Clip().Children(func() {
				ui.Text(c, uiText("合并结果")).Bold().Height(24)
				m.sourceEditor(c.Part("editable"), tab, blocked).FillWidth().Grow(1).MinHeight(0)
			})
			m.gitMergeSideView(c.Part("incoming"), state, 1, uiText(theirs))
		})
	})
}

func (m *editorApp) gitMergeSideView(c ui.C, state *gitMergeEditor, index int, label string) {
	ui.Column(c).Grow(1).MinWidth(0).FillHeight().Background(m.theme.Card).Clip().Children(func() {
		ui.Text(c, label).Bold().Height(24).Ellipsis().PadX(4)
		switch {
		case state.read != nil:
			ui.Wrap(c, uiText("正在读取 Git…")).FillWidth().Muted()
		case state.problem != "":
			ui.Wrap(c, state.problem).FillWidth().Color(m.theme.Danger)
		case state.panes[index] != nil:
			state.panes[index].declare(c.Part("version"), label, false).FillWidth().Grow(1).MinHeight(0)
		default:
			ui.Wrap(c, uiText(state.sides[index].problem)).FillWidth().Muted().Pad(4)
		}
	})
}

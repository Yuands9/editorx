package editor

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"
)

type gitConflictBlock struct {
	start, end   int // Byte offsets in the unchanged buffer snapshot.
	ours, theirs string
}

func gitMetadataPath(root, path string) string {
	if filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(root, path)
}

func gitConflictBlocks(value string) []gitConflictBlock {
	var blocks []gitConflictBlock
	start, ours, base, theirs, offset := -1, 0, -1, -1, 0
	for _, line := range strings.SplitAfter(value, "\n") {
		switch {
		case strings.HasPrefix(line, "<<<<<<< "):
			start, ours, base, theirs = offset, offset+len(line), -1, -1
		case start >= 0 && theirs < 0 && strings.HasPrefix(line, "||||||| "):
			base = offset
		case start >= 0 && strings.TrimRight(line, "\r\n") == "=======":
			if base < 0 {
				base = offset
			}
			theirs = offset + len(line)
		case start >= 0 && theirs >= 0 && strings.HasPrefix(line, ">>>>>>> "):
			blocks = append(blocks, gitConflictBlock{start: start, end: offset + len(line), ours: value[ours:base], theirs: value[theirs:offset]})
			start = -1
		}
		offset += len(line)
	}
	return blocks
}

func unresolvedGitMarkers(value string) bool {
	for _, line := range strings.Split(value, "\n") {
		if strings.HasPrefix(line, "<<<<<<< ") || strings.HasPrefix(line, ">>>>>>> ") || strings.HasPrefix(line, "||||||| ") || strings.TrimSuffix(line, "\r") == "=======" {
			return true
		}
	}
	return false
}

func (m *editorApp) openGitConflict(change gitChange) {
	m.closeGitInlineDiff()
	git := &m.tools.git
	root := git.snapshot.root
	path := filepath.Join(root, change.path)
	if _, err := os.Stat(path); err != nil {
		m.cannotOpenGitConflict(err.Error())
		return
	}
	m.loadTextFile(path, "", func(tab *editorTab) {
		if tab == nil || !strings.EqualFold(root, git.snapshot.root) {
			return
		}
		// Conflict separators resemble Markdown headings; preserve the file's
		// editing mode while resolving instead of showing a format suggestion.
		tab.formatPromptOpen, tab.suggestedFormat = false, ""
		if !historyEditableTab(tab) {
			m.cannotOpenGitConflict(uiText("请在普通文本编辑模式处理冲突"))
			return
		}
		git.conflict = tab
		git.mergeEditor = newGitMergeEditor(root, change.path, git.snapshot.operation)
		m.status = uiText("处理冲突：可采用任一侧或手动编辑，Ctrl+Z 可撤销")
	})
}

func (m *editorApp) cannotOpenGitConflict(problem string) {
	git := &m.tools.git
	git.issue = problem
	m.notifyGitResult("解决冲突", problem)
	if git.conflicts.returnAfterEdit {
		git.conflicts.open, git.conflicts.returnAfterEdit = true, false
	}
}

func gitConflictStep(blocks []gitConflictBlock, caret, step int) int {
	if step > 0 {
		for _, block := range blocks {
			if block.start > caret {
				return block.start
			}
		}
		return blocks[0].start
	}
	for i := len(blocks) - 1; i >= 0; i-- {
		if blocks[i].start < caret {
			return blocks[i].start
		}
	}
	return blocks[len(blocks)-1].start
}

func (m *editorApp) gitConflictToolbar(c ui.C, blocked bool) {
	git := &m.tools.git
	tab := git.conflict
	if tab == nil || m.tabAtPath(tab.doc.path) != tab {
		git.conflict, git.mergeEditor = nil, nil
		return
	}
	if m.active != tab {
		return
	}
	value := tab.source.text.String()
	blocks := gitConflictBlocks(value)
	current := 0
	caret := tab.source.text.ByteOffset(tab.source.text.Caret())
	for i, block := range blocks {
		if caret >= block.start {
			current = i
		}
	}
	busy := blocked || tab.savingText != nil || tab.source.text.CompositionActive()
	editingBlocked := busy || git.request != nil && git.requestAction != gitRefresh
	ui.Flow(c).FillWidth().Gap(4).LineGap(4).Children(func() {
		ui.Text(c, fmt.Sprintf(uiText("冲突处理 · 剩余 %d 块"), len(blocks))).FontSize(12).Muted()
		ours, theirs := "采用当前分支", "采用传入分支"
		if git.snapshot.operation == "rebase" {
			ours, theirs = "采用变基目标", "采用正在重放的提交"
		}
		for _, choice := range []string{ours, theirs, "保留双方"} {
			if ui.Button(c.Key(choice), uiText(choice)).Ghost().Height(27).Disabled(editingBlocked || len(blocks) == 0).Clicked() {
				c.After(func() {
					if tab.source.text.String() != value {
						return
					}
					block := blocks[current]
					replacement := block.ours
					if choice == theirs {
						replacement = block.theirs
					} else if choice == "保留双方" {
						replacement += block.theirs
					}
					start, end, replacement := trimHistoryReplacement(value, block.start, block.end, replacement)
					if utf8.RuneCountInString(value[start:end])+utf8.RuneCountInString(replacement) > historyMergeUndoRunes {
						git.issue = uiText("这块冲突超过可撤销上限，请分段编辑")
						m.notifyGitResult("解决冲突", git.issue)
						return
					}
					tab.source.text.ReplaceRange(text.Range{Start: tab.source.text.RuneIndex(start), End: tab.source.text.RuneIndex(end)}, replacement)
					tab.source.text.MoveTo(utf8.RuneCountInString(value[:block.start]), false)
					m.focusActiveSource()
				})
			}
		}
		for _, move := range []struct {
			label string
			icon  gfx.Icon
			step  int
		}{{"上一个冲突", historyUpIcon, -1}, {"下一个冲突", historyDownIcon, 1}} {
			label := uiText(move.label)
			if ui.Button(c.Key(move.label), label).Icon(move.icon).IconOnly().Ghost().Size(27, 27).
				Tooltip(label).Disabled(len(blocks) == 0 || editingBlocked).Clicked() {
				c.After(func() {
					if tab.source.text.String() == value {
						next := gitConflictStep(blocks, caret, move.step)
						tab.source.text.MoveTo(utf8.RuneCountInString(value[:next]), false)
						m.focusActiveSource()
					}
				})
			}
		}
		if ui.Button(c, uiText("保存并标记已解决")).Height(27).Disabled(busy || git.request != nil || unresolvedGitMarkers(value)).Clicked() {
			c.After(func() { m.saveGitResolution(tab) })
		}
	})
}

func (m *editorApp) saveGitResolution(tab *editorTab) {
	git := &m.tools.git
	if tab == nil || tab.source.text.CompositionActive() || unresolvedGitMarkers(tab.source.text.String()) {
		return
	}
	root, path := git.snapshot.root, tab.doc.path
	if !gitPathWithin(root, path) {
		return
	}
	m.saveTextTabWithCallback(tab, false, func(ok bool) {
		if !ok || tab.modified() || unresolvedGitMarkers(tab.source.text.String()) || git.snapshot.root != root {
			return
		}
		relative, err := filepath.Rel(root, path)
		if err != nil {
			git.issue = err.Error()
			return
		}
		m.startGit(gitResolveConflict, "", []string{relative})
	})
}

func gitConflictCommands(ctx context.Context, git, root, side string, paths []string) (args, follow []string, err error) {
	if len(paths) != 1 || filepath.IsAbs(paths[0]) || !gitPathWithin(root, filepath.Join(root, paths[0])) {
		return nil, nil, errors.New(uiText("Git 路径不属于当前仓库"))
	}
	path := filepath.ToSlash(paths[0])
	output, err := runGitCommand(ctx, git, root, "ls-files", "-u", "-z", "--", path)
	if err != nil {
		return nil, nil, err
	}
	stage := []string{"add", "-A", "--", path}
	indexStage := "2"
	switch side {
	case "", "ours":
	case "theirs":
		indexStage = "3"
	default:
		return nil, nil, errors.New(uiText("请选择要采用的冲突版本"))
	}
	found, submodule := false, false
	for entry := range strings.SplitSeq(output, "\x00") {
		metadata, name, _ := strings.Cut(entry, "\t")
		fields := strings.Fields(metadata)
		if name != path || len(fields) != 3 {
			continue
		}
		if side == "" {
			return stage, nil, nil
		}
		found = true
		submodule = submodule || fields[0] == "160000"
		if fields[2] == indexStage {
			if fields[0] == "160000" {
				// Resolve the gitlink without modifying the submodule working tree.
				return []string{"update-index", "--cacheinfo", strings.Join([]string{fields[0], fields[1], name}, ",")}, nil, nil
			}
			return []string{"checkout", "--" + side, "--", path}, stage, nil
		}
	}
	if !found {
		return nil, nil, errors.New(uiText("此文件已不在冲突列表中"))
	}
	if submodule {
		return []string{"update-index", "--force-remove", "--", path}, nil, nil
	}
	// The chosen stage is absent for a deletion.
	return []string{"rm", "-f", "--", path}, nil, nil
}

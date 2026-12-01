package editor

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/vivaui/viva/ui"
)

const projectExpansionBatch = 64

type projectFolderExpansion struct {
	pending []*fileNode
	request *ui.EffectState[[]expandedProjectDirectory, int]
	visited int
	failed  int
}

type expandedProjectDirectory struct {
	children []*fileNode
	err      error
}

func (m *editorApp) expandProjectFolders() {
	tree := m.workspace
	if tree == nil || tree.expansion != nil || len(tree.roots) == 0 {
		return
	}
	roots := tree.visibleRoots()
	tree.expansion = &projectFolderExpansion{pending: slices.Clone(roots)}
	for _, root := range roots {
		root.expanded = true
	}
	tree.flatten()
	m.status = uiText("正在展开项目目录…")
	m.invalidator.Invalidate()
}

func (m *editorApp) stopProjectExpansion() {
	if m.workspace != nil && m.workspace.expansion != nil {
		m.workspace.expansion = nil
		m.status = uiText("已停止展开项目目录")
		m.invalidator.Invalidate()
	}
}

func (m *editorApp) updateProjectExpansion(c ui.C) {
	tree := m.workspace
	if tree == nil || tree.expansion == nil || len(tree.loads) != 0 {
		return
	}
	expansion := tree.expansion
	if expansion.request == nil {
		paths := make([]string, min(len(expansion.pending), projectExpansionBatch))
		for i, node := range expansion.pending[:len(paths)] {
			if !node.loaded {
				paths[i] = node.path
			}
		}
		showHidden := tree.showHidden
		expansion.request = ui.NewEffect[[]expandedProjectDirectory, int](func(ctx context.Context) ([]expandedProjectDirectory, error) {
			reader := newFolderTree()
			reader.showHidden = showHidden
			batch := make([]expandedProjectDirectory, 0, len(paths))
			start := time.Now()
			for _, path := range paths {
				if err := ctx.Err(); err != nil {
					return nil, err
				}
				if len(batch) > 0 && time.Since(start) >= 14*time.Millisecond {
					break
				}
				var result expandedProjectDirectory
				if path != "" {
					detached := &fileNode{path: path}
					result.err = reader.readChildren(detached)
					result.children = detached.children
				}
				batch = append(batch, result)
			}
			return batch, nil
		})
	}
	ui.Effect(c, expansion.request, 0)
	batch, err, done := expansion.request.Take()
	if !done {
		return
	}
	if err != nil {
		m.stopProjectExpansion()
		return
	}
	expansion.request = nil
	nodes := expansion.pending[:len(batch)]
	expansion.pending = expansion.pending[len(batch):]
	for i, result := range batch {
		node := nodes[i]
		if result.err != nil {
			node.loadError = result.err.Error()
			expansion.failed++
			continue
		}
		if !node.loaded {
			for _, child := range result.children {
				tree.nextID++
				child.id = tree.nextID
			}
			node.children, node.loaded, node.loadError = result.children, true, ""
		}
		node.expanded = true
		for _, child := range node.children {
			// Ordinary directories only. Junctions and links may leave the project or loop.
			if child.compactable {
				expansion.pending = append(expansion.pending, child)
			}
		}
	}
	clear(nodes)
	expansion.visited += len(batch)
	first, last := tree.state.Visible()
	var anchor *fileNode
	scroll := tree.state.Scroll
	if scroll != nil && scroll.Offset > 0 && first >= 0 && first <= last && first < len(tree.rows) {
		anchor = tree.rows[first].start
	}
	tree.flatten()
	if anchor != nil {
		index := slices.IndexFunc(tree.rows, func(row fileRow) bool { return row.start == anchor })
		if index >= 0 && index != first {
			// The added rows are descendants; project roots keep their existing heights.
			scroll.ScrollTo(scroll.Offset + float32(index-first)*tree.state.RowHeight)
		}
	}
	if len(expansion.pending) == 0 {
		tree.expansion = nil
		m.status = uiText("已展开项目目录")
		if expansion.failed > 0 {
			m.status = fmt.Sprintf(uiText("已展开项目目录，%d 个目录无法读取"), expansion.failed)
		}
	}
	// Paint this batch before scheduling another. UI actions can stop expansion between batches.
	m.invalidator.Invalidate()
}

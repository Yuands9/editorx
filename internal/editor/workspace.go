package editor

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

type fileNode struct {
	id                          int
	path                        string
	name                        string
	directory                   bool
	hiddenDirectory             bool
	compactable, compactChecked bool
	expanded                    bool
	loaded                      bool
	children                    []*fileNode
	menuOpen                    bool
	loadError                   string
	pendingExpanded             []string
}

type fileRow struct {
	start, node *fileNode
	label       string
	depth       int
	kind        projectFolderKind
}

type projectFolderKind uint8

const (
	ordinaryProjectFolder projectFolderKind = iota
	sourceProjectFolder
	resourceProjectFolder
	testProjectFolder
	buildProjectFolder
)

func (node *fileNode) folderKind() projectFolderKind {
	switch strings.ToLower(node.name) {
	case "resource", "resources", "assets", "static", "public", "res":
		return resourceProjectFolder
	case "tests", "test", "testfixtures":
		return testProjectFolder
	case "target", "build", "dist", "out":
		return buildProjectFolder
	case "main", "src", "source", "sources":
		return sourceProjectFolder
	case "java", "kotlin", "groovy", "scala":
		switch strings.ToLower(filepath.Base(filepath.Dir(node.path))) {
		case "main", "src":
			return sourceProjectFolder
		case "test", "tests", "testfixtures":
			return testProjectFolder
		}
		return ordinaryProjectFolder
	default:
		return ordinaryProjectFolder
	}
}

type folderTree struct {
	roots        []*fileNode
	visibleRoot  *fileNode
	nextID       int
	rows         []fileRow
	state        ui.TreeState
	activePath   string
	selectedPath string
	showHidden   bool
	blocked      bool
	loads        []*projectDirectoryJob
	expansion    *projectFolderExpansion
}

func (tree *folderTree) visibleRoots() []*fileNode {
	if tree.visibleRoot != nil {
		return []*fileNode{tree.visibleRoot}
	}
	return tree.roots
}

func newFolderTree() *folderTree {
	tree := &folderTree{}
	tree.state.RowHeight = 30
	tree.state.Indent = 14
	tree.state.Key = func(i int) int { return tree.rows[i].start.id }
	tree.state.Node = func(i int) ui.TreeNode {
		row := tree.rows[i]
		selected := tree.selectedPath
		if selected == "" {
			selected = tree.activePath
		}
		node := ui.TreeNode{Depth: row.depth, Branch: row.node.directory, Expanded: row.node.expanded,
			Selected: editorPathsEqual(row.node.path, selected), Disabled: tree.blocked}
		if row.depth == 0 {
			node.Height = 34
		}
		return node
	}
	tree.state.Label = func(i int) string { return tree.rows[i].label }
	tree.state.CanDrag = tree.canDragEntry
	tree.state.CanDrop = tree.canMoveEntry
	return tree
}

func (tree *folderTree) canDragEntry(index int) bool {
	if tree.blocked || index < 0 || index >= len(tree.rows) {
		return false
	}
	row := tree.rows[index]
	return row.depth > 0 && tree.project(row.start.path) == nil
}

func (tree *folderTree) canMoveEntry(from, to int, where ui.TreeDrop) bool {
	if where != ui.TreeDropInside || to < 0 || to >= len(tree.rows) || !tree.canDragEntry(from) {
		return false
	}
	source, target := tree.rows[from], tree.rows[to]
	return target.node.directory &&
		!strings.EqualFold(filepath.Dir(source.start.path), target.node.path) && !gitPathWithin(source.start.path, target.node.path)
}

func (tree *folderTree) project(path string) *fileNode {
	for _, root := range tree.roots {
		if editorPathsEqual(root.path, path) {
			return root
		}
	}
	return nil
}

func (tree *folderTree) newProject(path string) *fileNode {
	tree.nextID++
	name := filepath.Base(path)
	if filepath.Dir(path) == path {
		name = path
	}
	return &fileNode{id: tree.nextID, path: path, name: name, directory: true}
}

func (tree *folderTree) readChildren(node *fileNode) error {
	if node.loaded {
		return nil
	}
	entries, err := os.ReadDir(node.path)
	if err != nil {
		node.loadError = err.Error()
		return err
	}
	for _, entry := range entries {
		if child := tree.newVisibleFileNode(node, entry); child != nil {
			node.children = append(node.children, child)
		}
	}
	sort.SliceStable(node.children, func(i, j int) bool {
		a, b := node.children[i], node.children[j]
		if a.directory != b.directory {
			return a.directory
		}
		return strings.ToLower(a.name) < strings.ToLower(b.name)
	})
	node.loaded, node.loadError = true, ""
	return nil
}

func (tree *folderTree) newVisibleFileNode(parent *fileNode, entry os.DirEntry) *fileNode {
	name, directory := entry.Name(), entry.IsDir()
	hidden := false
	if directory || !tree.showHidden {
		hidden = strings.HasPrefix(name, ".") || projectEntryHidden(entry)
	}
	if hidden && !tree.showHidden {
		return nil
	}
	tree.nextID++
	return &fileNode{id: tree.nextID, name: name, path: filepath.Join(parent.path, name),
		directory: directory, hiddenDirectory: hidden, compactable: entry.Type() == os.ModeDir}
}

func (tree *folderTree) discoverCompactChild(node *fileNode) *fileNode {
	if !node.compactable || node.folderKind() != ordinaryProjectFolder {
		return nil
	}
	if !node.loaded && !node.compactChecked {
		node.compactChecked = true
		// Discover single-directory chains without loading wide, collapsed branches.
		if directory, err := os.Open(node.path); err == nil {
			entries, err := directory.ReadDir(2)
			directory.Close()
			if (err == nil || errors.Is(err, io.EOF)) && len(entries) == 1 && entries[0].Type() == os.ModeDir {
				if child := tree.newVisibleFileNode(node, entries[0]); child != nil {
					node.children = []*fileNode{child}
					node.loaded = true
				}
			}
		}
	}
	return tree.compactChild(node)
}

func (tree *folderTree) compactChild(node *fileNode) *fileNode {
	if !node.compactable || len(node.children) != 1 || !node.children[0].compactable {
		return nil
	}
	child := node.children[0]
	// Keep conventional directories separate and preserve hidden-directory styling in mixed paths.
	if node.folderKind() != ordinaryProjectFolder || child.folderKind() != ordinaryProjectFolder ||
		node.hiddenDirectory != child.hiddenDirectory {
		return nil
	}
	return child
}

func (tree *folderTree) toggle(node *fileNode) error {
	if !node.directory {
		return nil
	}
	if err := tree.readChildren(node); err != nil {
		return err
	}
	node.expanded = !node.expanded
	tree.flatten()
	return nil
}

func (tree *folderTree) mergeProjects(source *folderTree) {
	var rekey func(*fileNode)
	rekey = func(node *fileNode) {
		tree.nextID++
		node.id = tree.nextID
		for _, child := range node.children {
			rekey(child)
		}
	}
	for _, root := range source.roots {
		if tree.project(root.path) != nil {
			continue
		}
		rekey(root)
		tree.roots = append(tree.roots, root)
	}
	tree.flatten()
}

func (tree *folderTree) flatten() {
	clear(tree.rows)
	tree.rows = tree.rows[:0]
	var visit func(*fileNode, int)
	visit = func(node *fileNode, depth int) {
		start, label := node, node.name
		kind := ordinaryProjectFolder
		if depth > 0 && node.directory {
			kind = node.folderKind()
			for child := tree.compactChild(node); child != nil; child = tree.compactChild(node) {
				label += "." + child.name
				kind = max(kind, child.folderKind())
				node = child
			}
		}
		tree.rows = append(tree.rows, fileRow{start: start, node: node, label: label, depth: depth, kind: kind})
		if node.expanded {
			for _, child := range node.children {
				visit(child, depth+1)
			}
		}
	}
	for _, root := range tree.visibleRoots() {
		visit(root, 0)
	}
}

func expandedProjectFolders(root *fileNode) []string {
	var folders []string
	var collect func(*fileNode)
	collect = func(node *fileNode) {
		for _, folder := range node.pendingExpanded {
			if !editorPathsEqual(folder, node.path) {
				folders = append(folders, folder)
			}
		}
		if node.expanded {
			folders = append(folders, node.path)
		}
		for _, child := range node.children {
			if child.directory {
				collect(child)
			}
		}
	}
	collect(root)
	return folders
}

// Read only the saved branches and any collapsed ancestors of those branches.
func (tree *folderTree) restoreExpanded(root *fileNode, folders []string) error {
	wanted := make(map[string]bool, len(folders))
	for _, folder := range folders {
		relative, err := filepath.Rel(root.path, folder)
		if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
			continue
		}
		folder = filepath.Join(root.path, relative)
		wanted[strings.ToLower(folder)] = true
		for !editorPathsEqual(folder, root.path) {
			folder = filepath.Dir(folder)
			key := strings.ToLower(folder)
			if _, known := wanted[key]; known {
				break
			}
			wanted[key] = false
		}
	}
	var failures []error
	var restore func(*fileNode)
	restore = func(node *fileNode) {
		expanded, needed := wanted[strings.ToLower(node.path)]
		if !needed {
			return
		}
		if err := tree.readChildren(node); err != nil {
			failures = append(failures, err)
			return
		}
		node.expanded = expanded
		for _, child := range node.children {
			if child.directory {
				restore(child)
			}
		}
	}
	restore(root)
	return errors.Join(failures...)
}

func (m *editorApp) addProjects(paths ...string) {
	tree := m.workspace
	if tree == nil {
		tree = newFolderTree()
		tree.showHidden = m.sidebarPrefs.ShowHiddenProjectFiles
	}
	var failures []error
	var firstAdded, firstExisting *fileNode
	added := 0
	lastName := ""
	for _, selected := range paths {
		path, err := filepath.Abs(selected)
		if err != nil {
			failures = append(failures, err)
			continue
		}
		root := tree.project(path)
		if root == nil {
			m.stopProjectExpansion()
			root = tree.newProject(path)
			root.expanded = true
			tree.roots = append(tree.roots, root)
			tree.queueDirectory(root, []string{root.path}, "").newProject = true
			added++
			lastName = root.name
			if firstAdded == nil {
				firstAdded = root
			}
		} else if firstExisting == nil {
			firstExisting = root
		}
		if root.loaded {
			m.rememberPath(root.path, true)
		}
	}
	reveal := firstAdded
	if reveal == nil {
		reveal = firstExisting
	}
	if reveal != nil {
		m.workspace, m.showFiles = tree, true
		if m.onlyProjectFileTabs() {
			m.focusToolbarProject(reveal.path)
		} else {
			m.chooseToolbarProject(reveal.path)
		}
		if added > 0 {
			tree.flatten()
		}
		row := slices.IndexFunc(tree.rows, func(row fileRow) bool { return row.node == reveal })
		if row >= 0 {
			tree.state.ScrollIntoView(row)
		}
		switch added {
		case 0:
			m.status = uiText("项目已在列表中")
		case 1:
			m.status = uiText("已添加项目 ") + lastName
		default:
			m.status = fmt.Sprintf(uiText("已添加 %d 个项目"), added)
		}
	}
	if err := errors.Join(failures...); err != nil {
		m.fail(fmt.Errorf(uiText("以下项目添加失败。\n%w"), err))
	}
}

func (m *editorApp) refreshProject(root *fileNode, reveal string) *projectDirectoryJob {
	tree := m.workspace
	if tree == nil || !slices.Contains(tree.roots, root) {
		return nil
	}
	m.stopProjectExpansion()
	folders := expandedProjectFolders(root)
	if _, inside := aiRelativeTo(root.path, reveal); reveal != "" && inside {
		for directory := filepath.Dir(reveal); ; directory = filepath.Dir(directory) {
			folders = append(folders, directory)
			if editorPathsEqual(directory, root.path) {
				break
			}
		}
	}
	m.tools.repositories.refresh = true
	job := tree.queueDirectory(root, folders, reveal)
	m.invalidator.Invalidate()
	return job
}

func (m *editorApp) removeProject(root *fileNode) {
	tree := m.workspace
	if tree == nil {
		return
	}
	index := slices.Index(tree.roots, root)
	if index < 0 {
		return
	}
	if git := &m.tools.git; strings.EqualFold(m.projectRoot(git.directory), root.path) {
		git.watch.close()
		*git = gitPanelState{}
	}
	state := &m.workspaceToolbar.git
	state.data = slices.DeleteFunc(state.data, func(repo gitWorkspaceRepository) bool { return gitPathWithin(root.path, repo.root) })
	for path := range m.tools.gitStatuses {
		if gitPathWithin(strings.ToLower(root.path), path) {
			delete(m.tools.gitStatuses, path)
		}
	}
	for path := range m.tools.gitDrafts {
		if gitPathWithin(strings.ToLower(root.path), path) {
			delete(m.tools.gitDrafts, path)
		}
	}
	if m.ide != nil {
		m.releaseRemovedIDEProject(root.path)
	}
	m.dropProjectWatch(root.path)
	tree.loads = slices.DeleteFunc(tree.loads, func(job *projectDirectoryJob) bool {
		return strings.EqualFold(m.projectRoot(job.node.path), root.path)
	})
	m.stopProjectExpansion()
	tree.roots = slices.Delete(tree.roots, index, index+1)
	m.syncProjectTreeScope()
	tree.flatten()
	if len(tree.roots) == 0 {
		m.workspace = nil
	}
	m.status = uiText("已移除项目 ") + root.name
	if m.nativeWindow != nil {
		releaseUnusedEditorMemory()
	}
}

var projectActionsIcon = gfx.Icon{ViewBox: 24, Stroke: 2.4, Cap: gfx.CapRound, Commands: []gfx.PathCommand{
	gfx.MoveTo(5, 12), gfx.LineTo(5.25, 12), gfx.MoveTo(11.8, 12), gfx.LineTo(12.05, 12), gfx.MoveTo(18.55, 12), gfx.LineTo(18.8, 12),
}}

func (m *editorApp) filePanel(c ui.C, blocked bool) {
	tree := m.workspace
	if tree == nil {
		ui.Column(c.Part("empty")).FillWidth().Pad(16).Gap(10).Children(func() {
			label := m.menuText("添加项目")
			if ui.Button(c.Part("add"), label).Icon(folderOpenIcon).Secondary().Height(32).Disabled(blocked).Clicked() {
				c.After(m.openFolder)
			}
		})
		return
	}
	ui.Row(c.Part("tree-controls")).FillWidth().Height(34).PadX(14).Gap(2).Items(ui.Center).Children(func() {
		label := m.menuText("项目文件")
		if tree.expansion != nil {
			label = fmt.Sprintf(uiText("已展开 %d 个目录"), tree.expansion.visited-tree.expansion.failed)
		}
		ui.Text(c, label).FontSize(12).Color(m.glassChromeSecondaryColor()).Grow(1).MinWidth(0).Ellipsis()
		if ui.Button(c, m.menuText("定位当前文件")).Icon(revealFileIcon).IconOnly().Ghost().Size(24, 24).Tooltip(m.shortcutHint(uiText("定位当前文件"), shortcutRevealProjectFile)).Disabled(blocked || m.active == nil || m.active.doc.path == "" || m.projectRoot(m.active.doc.path) == "").Clicked() {
			path := m.active.doc.path
			c.After(func() { m.revealProjectFile(path) })
		}
		expand, icon, action := uiText("全部展开"), expandAllIcon, m.expandProjectFolders
		if tree.expansion != nil {
			expand, icon, action = uiText("停止展开"), stopExpandingIcon, m.stopProjectExpansion
		}
		initialLoad := slices.ContainsFunc(tree.loads, func(job *projectDirectoryJob) bool { return job.newProject })
		if ui.Button(c.Part("expand"), expand).Icon(icon).IconOnly().Ghost().Size(24, 24).Tooltip(expand).Disabled(blocked || initialLoad).Clicked() {
			c.After(action)
		}
		collapse := uiText("全部收起")
		if ui.Button(c.Part("collapse"), collapse).Icon(collapseAllIcon).IconOnly().Ghost().Size(24, 24).Tooltip(collapse).Disabled(blocked).Clicked() {
			c.After(m.collapseProjectFolders)
		}
	})
	tree.activePath, tree.blocked = "", blocked
	if m.active != nil {
		tree.activePath = m.active.doc.path
	} else if m.ide != nil {
		tree.activePath = m.currentToolbarProject()
	}
	ui.Tree(c, &tree.state, len(tree.rows), tree.state.Label, func(i int) {
		row := tree.rows[i]
		node := row.node
		if row.depth == 0 {
			m.projectRow(c.KeyInt(node.id), tree.state.RowID(i), node, blocked)
			return
		}
		place := c.KeyInt(row.start.id)
		entry := ui.Row(place).Fill().Gap(8).Items(ui.Center).PadRight(8)
		if !node.directory {
			// Tree reserves this space for the chevron on directory rows.
			entry.PadLeft(24)
		}
		entry.Children(func() {
			icon, color := m.fileAppearance(node.name)
			if node.directory {
				icon, color = m.projectFolderAppearance(row)
			}
			ui.Icon(place, icon).Size(m.projectTreeIconSize(), m.projectTreeIconSize()).Color(color)
			name := ui.Text(place, row.label).FontSize(13).Grow(1).MinWidth(0).Ellipsis().LabelFor(tree.state.RowID(i))
			if node.hiddenDirectory {
				name.Color(m.glassChromeSecondaryColor())
			}
			if node.directory && m.ide != nil {
				name.ClippedTooltip(row.label).TooltipOn(ui.TooltipRight)
				if repo := m.workspaceToolbar.git.repository(node.path); repo.head != "" {
					name.Grow(0).Shrink(1)
					m.projectTreeBranch(place.Part("branch"), tree.state.RowID(i), row.label, repo)
				}
			}
			if !blocked {
				ui.ContextMenu(place, name, func(menu *ui.MenuItems) {
					m.projectPathActions(place, menu, node.path)
					m.projectGitActions(place, menu, node.path, node.directory)
					menu.Separator()
					if node.directory {
						m.projectCreateActions(place, menu, node.path)
						if node != row.start {
							menu.Sub(m.menuText("上级目录"), func(ancestors *ui.MenuItems) {
								for path := filepath.Dir(node.path); ; path = filepath.Dir(path) {
									ancestors.Sub(filepath.Base(path), func(items *ui.MenuItems) {
										m.projectCreateActions(place, items, path)
										items.Separator()
										m.projectRenameAction(place, items, path, true)
										m.projectDeleteAction(place, items, path, true)
									}).Icon(folderIcon)
									if path == row.start.path {
										break
									}
								}
							}).Icon(folderIcon)
						}
						menu.Separator()
					}
					if node.directory && menu.Item(m.menuText("在此目录中查找…")).Icon(searchIcon).Clicked() {
						place.After(func() { m.openDirectorySearch(node.path) })
					}
					if (node.directory || aiTextPath(node.path)) && menu.Item(m.menuText("在 AI 助手中打开")).Icon(aiIcon).Clicked() {
						place.After(func() { m.openAIAt(nil, node.path, node.directory) })
					}
					if !node.directory && menu.Item(m.menuText("比对历史…")).Icon(historyCompareIcon).Clicked() {
						place.After(func() { m.openHistoryComparison(node.path, localHistoryVersion{}) })
					}
					if menu.Item(m.menuText("打开所在文件夹")).Icon(folderOpenIcon).Clicked() {
						path := node.path
						if !node.directory {
							path = filepath.Dir(path)
						}
						place.After(func() { m.openExplorerFolder(path) })
					}
					menu.Separator()
					m.projectRenameAction(place, menu, node.path, node.directory)
					m.projectDeleteAction(place, menu, node.path, node.directory)
				})
			}
		})
	}).FillWidth().Grow(1).MinHeight(0).MarginX(8).DrawOver(func(d *ui.DrawContext) {
		m.paintProjectDrag(d, tree)
	})

	if blocked {
		return
	}
	if move, ok := tree.state.Dropped(); ok {
		if tree.canMoveEntry(move.From, move.To, move.Where) {
			source, directory := tree.rows[move.From].start.path, tree.rows[move.To].node.path
			c.After(func() {
				if err := m.moveProjectEntry(source, directory); err != nil {
					m.fail(err)
				}
			})
		}
		return
	}
	if index, ok := tree.state.Toggled(); ok {
		node := tree.rows[index].node
		c.After(func() {
			m.toggleProjectFolder(node)
		})
	}
	if index, ok := tree.state.Chosen(); ok {
		row := tree.rows[index]
		node := row.node
		double := m.sidebarPrefs.projectDoubleClick(m.ide != nil)
		tree.selectedPath = node.path
		m.invalidator.Invalidate()
		if row.depth == 0 && m.projectPanelEdge() == "right" {
			c.After(func() {
				m.focusToolbarProject(node.path)
				if !node.expanded {
					m.toggleProjectFolder(node)
				}
			})
			return
		}
		if double {
			if click, ok := c.Canvas().ClickInfo(); ok && click.Clicks < 2 {
				return
			}
		}
		c.After(func() {
			if node.directory {
				if row.depth == 0 && m.ide == nil {
					m.chooseToolbarProject(node.path)
				}
				m.toggleProjectFolder(node)
			} else if double {
				m.loadTextFile(node.path, "", func(tab *editorTab) {
					if tab != nil {
						tab.projectPreview = false
					}
				})
			} else {
				m.previewProjectFile(node.path)
			}
		})
	}
}

var projectDropUnavailableIcon = gfx.Icon{ViewBox: 24, Stroke: 2, Cap: gfx.CapRound, Commands: []gfx.PathCommand{
	gfx.MoveTo(21, 12), gfx.CubicTo(21, 17, 17, 21, 12, 21), gfx.CubicTo(7, 21, 3, 17, 3, 12),
	gfx.CubicTo(3, 7, 7, 3, 12, 3), gfx.CubicTo(17, 3, 21, 7, 21, 12), gfx.ClosePath(),
	gfx.MoveTo(6, 6), gfx.LineTo(18, 18),
}}

func (m *editorApp) paintProjectDrag(d *ui.DrawContext, tree *folderTree) {
	index, pointer, dragging := tree.state.DragSource()
	if !dragging || !tree.canDragEntry(index) {
		return
	}
	row := tree.rows[index]
	source := row.start
	icon, iconColor := m.fileAppearance(source.name)
	if source.directory {
		icon, iconColor = m.projectFolderAppearance(row)
	}

	const margin, height, iconSize, textLeft, padding = 6, 25, 14, 26, 8
	_, validTarget := tree.state.DragTarget()
	trailing := float32(padding)
	if !validTarget {
		trailing += iconSize + 6
	}
	viewport := d.Frame.GetBounds()
	canvas := d.Canvas
	style := gfx.TextStyle{Size: 13, Color: m.theme.Foreground}
	if source.hiddenDirectory {
		style.Color = m.glassChromeSecondaryColor()
	}
	width := min(canvas.TextWidthStyle(source.name, style)+textLeft+trailing, 280, viewport.Width-2*margin)
	if width <= textLeft+trailing || viewport.Height < height+2*margin {
		return
	}

	x, y := pointer.X+13, pointer.Y+10
	if x+width > viewport.X+viewport.Width-margin {
		x = max(viewport.X+margin, pointer.X-13-width)
	}
	if y+height > viewport.Y+viewport.Height-margin {
		y = max(viewport.Y+margin, pointer.Y-10-height)
	}
	bounds := gfx.Rect{X: x, Y: y, Width: width, Height: height}
	canvas.PushLayer(gfx.TooltipLayer)
	canvas.PushOverlayClip(viewport)
	canvas.Rounded(bounds, 5, m.theme.CardElevated.WithAlpha(0.96))
	canvas.RoundedOutline(bounds, 5, 1, m.theme.Border)
	iconY := y + (height-iconSize)/2.0
	canvas.DrawIcon(icon, gfx.Rect{X: x + 7, Y: iconY, Width: iconSize, Height: iconSize}, iconColor)
	textBounds := gfx.Rect{X: x + textLeft, Y: y, Width: width - textLeft - trailing, Height: height}
	canvas.Label(canvas.FitLineMiddle(source.name, style.Size, style.Weight, textBounds.Width), textBounds, style)
	if !validTarget {
		canvas.DrawIcon(projectDropUnavailableIcon, gfx.Rect{X: x + width - padding - iconSize, Y: iconY, Width: iconSize, Height: iconSize}, m.theme.MutedForeground)
	}
	canvas.PopOverlayClip()
	canvas.PopLayer()
}

func (m *editorApp) projectFolderAppearance(row fileRow) (gfx.Icon, gfx.Color) {
	icon, color := folderIcon, m.theme.MutedForeground
	if row.node.expanded {
		icon = folderOpenIcon
	}
	if customIcon, ok := m.plugins.appearance.icons["/"]; ok {
		icon, color = customIcon, m.theme.Foreground.WithAlpha(1)
	} else {
		switch row.kind {
		case testProjectFolder:
			icon, color = testFolderIcon, gfx.RGB(189, 153, 235)
			if m.light {
				color = gfx.RGB(103, 65, 153)
			}
		case resourceProjectFolder:
			icon, color = resourceFolderIcon, m.theme.Success
		case sourceProjectFolder:
			icon, color = sourceFolderIcon, m.theme.Ring
		case buildProjectFolder:
			icon = ideBuildIcon
		}
	}
	if row.node.hiddenDirectory {
		color = m.glassChromeSecondaryColor().WithAlpha(0.75)
	}
	return icon, color
}

func (m *editorApp) projectRow(c ui.C, rowID gfx.ID, root *fileNode, blocked bool) {
	color := m.theme.Ring
	if root.loadError != "" {
		color = m.theme.Danger
	}
	ui.Row(c).Fill().Items(ui.Center).PadRight(4).Gap(8).Children(func() {
		ui.Icon(c, folderIcon).Size(m.projectTreeIconSize(), m.projectTreeIconSize()).Shrink(0).Color(color)
		name := ui.Text(c, root.name).FontSize(13).Grow(1).MinWidth(0).Ellipsis().LabelFor(rowID)
		if m.ide != nil {
			name.Grow(0).Shrink(1).MaxWidth(145).ClippedTooltip(root.name).TooltipOn(ui.TooltipRight)
			if repo := m.workspaceToolbar.git.repository(root.path); repo.head != "" {
				m.projectTreeBranch(c.Part("branch"), rowID, root.name, repo)
			}
			ui.Text(c.Part("root-path"), root.path).LabelFor(rowID).Label(root.name).Color(m.glassChromeSecondaryColor()).FontSize(11).
				Basis(0).Grow(1).MinWidth(28).Ellipsis()
		}
		if root.loadError != "" {
			name.Tooltip(root.loadError).TooltipOn(ui.TooltipRight)
		}
		actions := ui.Button(c, uiText("项目操作 ")+root.path).Icon(projectActionsIcon).IconOnly().Ghost().Size(24, 24).Shrink(0).
			Tooltip(uiText("项目操作")).Disabled(blocked)
		if actions.Clicked() {
			root.menuOpen = !root.menuOpen
		}
		if !blocked {
			ui.Menu(c, actions, &root.menuOpen, func(menu *ui.MenuItems) { m.projectActions(c, menu, root, false) })
			ui.ContextMenu(c, name, func(menu *ui.MenuItems) { m.projectActions(c, menu, root, false) })
		}
	})
}

func (m *editorApp) projectTreeBranch(c ui.C, rowID gfx.ID, rowLabel string, repo gitWorkspaceRepository) {
	label := repo.head
	color := m.theme.Ring
	switch {
	case repo.detached:
		label = "HEAD · " + label
	case repo.aheadBehind == "<>":
		label += " ↕"
		color = m.theme.Danger
	case repo.aheadBehind == "<":
		label += " ↓"
	case repo.aheadBehind == ">":
		label += " ↑"
	}
	ui.Text(c, label).LabelFor(rowID).Label(rowLabel).FontSize(11).Color(color).MaxWidth(125).
		MinWidth(0).Shrink(0).Ellipsis().ClippedTooltip(label).TooltipOn(ui.TooltipRight)
}

func (m *editorApp) projectActions(c ui.C, menu *ui.MenuItems, root *fileNode, fromTab bool) {
	m.projectPathActions(c, menu, root.path)
	menu.Separator()
	menu.WidthRange(180, 290)
	menu.Label(root.name)
	if m.shortcutMenu(menu.Item(m.menuText("在此目录中查找…")).Icon(searchIcon), shortcutDirectorySearch).Clicked() {
		c.After(func() { m.openDirectorySearch(root.path) })
	}
	m.projectCreateActions(c, menu, root.path)
	menu.Separator()
	if menu.Item(m.menuText("在 AI 助手中打开")).Icon(aiIcon).Clicked() {
		c.After(func() { m.openAIAt(nil, root.path, true) })
	}
	if menu.Item(m.menuText("打开项目文件夹")).Icon(folderOpenIcon).Clicked() {
		c.After(func() { m.openExplorerFolder(root.path) })
	}
	m.projectGitActions(c, menu, root.path, true)
	if menu.Item(m.menuText("在终端中打开")).Icon(shellIcon).Clicked() {
		c.After(func() { m.openLocalShell(root.path) })
	}
	if menu.Item(m.menuText("显示隐藏文件")).Icon(hiddenFileIcon).Checked(m.sidebarPrefs.ShowHiddenProjectFiles).Clicked() {
		c.After(func() {
			preferences, err := m.applicationPreferences()
			if err != nil {
				m.fail(err)
				return
			}
			preferences.Sidebar.ShowHiddenProjectFiles = !m.sidebarPrefs.ShowHiddenProjectFiles
			m.persistApplicationSettings(preferences)
		})
	}
	if menu.Item(m.menuText("刷新项目")).Icon(refreshIcon).Clicked() {
		c.After(func() {
			if job := m.refreshProject(root, ""); job != nil {
				job.notice = uiText("已刷新项目 ") + root.name
				m.status = uiText("正在刷新项目 ") + root.name
			}
		})
	}
	closeLabel := "移除项目"
	if fromTab {
		closeLabel = "关闭项目"
	}
	if menu.Item(uiText(closeLabel)).Icon(closeIcon).Clicked() {
		c.After(func() {
			if fromTab {
				m.closeProjectTabsAndRemove(root)
			} else {
				m.projectRemoval = root
			}
		})
	}
	if !fromTab {
		menu.Separator()
		m.projectRenameAction(c, menu, root.path, true)
		m.projectDeleteAction(c, menu, root.path, true)
	}
}

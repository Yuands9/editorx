package editor

import (
	"fmt"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/vivaui/viva/ui"
)

type gitChangeGroup struct {
	id, label string
	action    gitAction
	changes   []gitChange
}

func gitChangeGroups(changes []gitChange, ignored []string) []gitChangeGroup {
	groups := []gitChangeGroup{
		{id: "conflicts", label: "冲突"},
		{id: "staged", label: "已暂存", action: gitUnstage},
		{id: "modified", label: "未暂存", action: gitStage},
		{id: "untracked", label: "未加入 Git", action: gitStage},
		{id: "ignored", label: "已忽略"},
	}
	for _, change := range changes {
		switch {
		case change.conflicted():
			groups[0].changes = append(groups[0].changes, change)
		case change.status == "??":
			groups[3].changes = append(groups[3].changes, change)
		default:
			if change.staged() {
				groups[1].changes = append(groups[1].changes, change)
			}
			if change.unstaged() {
				groups[2].changes = append(groups[2].changes, change)
			}
		}
	}
	for _, name := range ignored {
		groups[4].changes = append(groups[4].changes, gitChange{status: "!!", path: name})
	}
	return slices.DeleteFunc(groups, func(group gitChangeGroup) bool { return len(group.changes) == 0 })
}

func gitChangeLabel(change gitChange) string {
	switch {
	case change.conflicted():
		return uiText("冲突")
	case change.status == "??":
		return uiText("未跟踪")
	case change.status == "!!":
		return uiText("已忽略")
	case strings.ContainsRune(change.status, 'D'):
		return uiText("已删除")
	case strings.ContainsRune(change.status, 'R'):
		return uiText("已重命名")
	case strings.ContainsRune(change.status, 'A'):
		return uiText("已添加")
	default:
		return uiText("已修改")
	}
}

func (git *gitPanelState) commitSelected(change gitChange) bool {
	if change.conflicted() || change.status == "!!" || git.tasks.selected != "" && git.tasks.book.taskFor(change) != git.tasks.selected {
		return false
	}
	if selected, exists := git.commitSelection[change.path]; exists {
		return selected
	}
	return false
}

func (git *gitPanelState) selectedCommitPaths() []string {
	var paths []string
	for _, change := range git.snapshot.changes {
		if git.commitSelected(change) {
			paths = append(paths, change.paths()...)
		}
	}
	slices.Sort(paths)
	return slices.Compact(paths)
}

type gitChangeNode struct {
	key, label         string
	root               string
	action             gitAction
	change             gitChange
	files              []gitChange
	children           []*gitChangeNode
	repository, module bool
	test               bool
}

type gitChangeRow struct {
	node  *gitChangeNode
	depth int
	open  bool
}

func (m *editorApp) gitCommitRows() []gitChangeRow {
	git, overview := &m.tools.git, &m.tools.gitOverview
	statuses := []gitStatus{git.snapshot}
	if overview.project != "" {
		statuses = slices.Clone(overview.repositories)
		if i := slices.IndexFunc(statuses, func(status gitStatus) bool { return strings.EqualFold(status.root, git.snapshot.root) }); i >= 0 {
			statuses[i] = git.snapshot
		} else if git.snapshot.root != "" {
			statuses = append(statuses, git.snapshot)
		}
	}
	if git.tasks.selected != "" {
		status := git.snapshot
		status.changes = git.visibleTaskChanges()
		statuses = []gitStatus{status}
	}
	return git.changeRows(overview.project, statuses)
}

func (git *gitPanelState) matchesChange(change gitChange) bool {
	return strings.Contains(strings.ToLower(change.path), git.changeQuery) ||
		change.original != "" && strings.Contains(strings.ToLower(change.original), git.changeQuery)
}

func (git *gitPanelState) changeRows(project string, statuses []gitStatus) []gitChangeRow {
	if git.rows != nil && git.rowsEnglish == englishInterface.Load() {
		return git.rows
	}
	rows := make([]gitChangeRow, 0)
	var visit func(*gitChangeNode, int)
	visit = func(node *gitChangeNode, depth int) {
		// Compact single-directory chains without hiding category or module boundaries.
		for depth > 0 && node.change.path == "" && !node.repository && !node.module && len(node.children) == 1 {
			child := node.children[0]
			if child.change.path != "" || child.repository || child.module || node.test != child.test && !strings.EqualFold(node.label, "src") {
				break
			}
			node.label += "/" + child.label
			node.key, node.children, node.test = child.key, child.children, child.test
		}
		closed, chosen := git.collapsed[node.key]
		open := len(node.children) > 0 && (git.changeQuery != "" || chosen && !closed || !chosen && !git.collapseAll)
		rows = append(rows, gitChangeRow{node, depth, open})
		if open {
			for _, child := range node.children {
				visit(child, depth+1)
			}
		}
	}
	groupNodes := make(map[string]*gitChangeNode)
	for _, status := range statuses {
		var ignored []string
		if git.showIgnored && git.tasks.selected == "" && status.root == git.snapshot.root {
			ignored = git.ignored
		}
		changes := status.changes
		if git.changeQuery != "" {
			changes = slices.DeleteFunc(slices.Clone(changes), func(change gitChange) bool { return !git.matchesChange(change) })
			ignored = slices.DeleteFunc(slices.Clone(ignored), func(name string) bool {
				return !strings.Contains(strings.ToLower(name), git.changeQuery)
			})
		}
		for _, group := range gitChangeGroups(changes, ignored) {
			category := groupNodes[group.id]
			if category == nil {
				category = &gitChangeNode{key: group.id, label: uiText(group.label), root: status.root, action: group.action}
				if project != "" {
					category.root, category.action = "", ""
				}
				groupNodes[group.id] = category
			}
			category.files = append(category.files, group.changes...)
			parent := category
			if project != "" || git.groupRepository {
				label := filepath.Base(status.root)
				if project != "" && project != status.root {
					if relative, err := filepath.Rel(project, status.root); err == nil {
						label = filepath.ToSlash(relative)
					}
				}
				if status.branch != "" {
					label += " · " + status.branch
				}
				parent = &gitChangeNode{key: group.id + "\x00repo/" + status.root, label: label, root: status.root,
					action: group.action, files: group.changes, repository: true}
				category.children = append(category.children, parent)
			}
			git.appendGitChangeFolders(parent, status.root, group)
		}
	}
	for _, id := range []string{"conflicts", "staged", "modified", "untracked", "ignored"} {
		if node := groupNodes[id]; node != nil {
			visit(node, 0)
		}
	}
	git.rows, git.rowsEnglish = rows, englishInterface.Load()
	return rows
}

func (git *gitPanelState) appendGitChangeFolders(parent *gitChangeNode, root string, group gitChangeGroup) {
	folders := map[string]*gitChangeNode{}
	for _, change := range group.changes {
		dir, _ := path.Split(change.path)
		node := parent
		parts := strings.FieldsFunc(dir, func(r rune) bool { return r == '/' })
		if git.flatChanges && git.groupModule && len(parts) > 1 {
			parts = parts[:1]
		}
		if git.flatChanges && !git.groupModule {
			parts = nil
		}
		prefix := parent.key + "\x00folder"
		for i, folder := range parts {
			prefix += "/" + folder
			child := folders[prefix]
			if child == nil {
				test := gitTestFolder(folder)
				module := git.groupModule && i == 0 || i+1 < len(parts) && strings.EqualFold(parts[i+1], "src")
				child = &gitChangeNode{key: prefix, label: folder, root: root, action: group.action, module: module,
					test: node.test || test}
				folders[prefix] = child
				node.children = append(node.children, child)
			}
			child.files = append(child.files, change)
			node = child
		}
		test := false
		for _, folder := range strings.Split(strings.TrimSuffix(dir, "/"), "/") {
			test = test || gitTestFolder(folder)
		}
		node.children = append(node.children, &gitChangeNode{key: parent.key + "\x00file/" + change.path, label: path.Base(change.path),
			root: root, action: group.action, change: change, files: []gitChange{change}, test: test})
	}
}

func gitTestFolder(name string) bool {
	switch strings.ToLower(name) {
	case "test", "tests", "__tests__", "testfixtures", "integration-tests":
		return true
	}
	return false
}

func (m *editorApp) gitChangesView(c ui.C, busy bool) {
	git := &m.tools.git
	rows := m.gitCommitRows()
	if overview := &m.tools.gitOverview; overview.project != "" {
		label := overview.problem
		if label == "" && overview.repositories == nil {
			label = uiText("正在汇总 Git 仓库…")
		}
		if label != "" {
			ui.Text(c, label).FillWidth().Ellipsis().Muted().FontSize(11)
		}
	}
	if len(rows) == 0 {
		label := "工作区无变更"
		if git.changeQuery != "" {
			label = "没有匹配的变更文件"
		}
		ui.Text(c, uiText(label)).Muted().FontSize(12).PadY(8)
		ui.Slot(c).Grow(1)
		return
	}
	tree := &git.tree
	const maxFolderIndent = 5
	tree.RowHeight, tree.Indent = 27, 13
	if m.gitSidebarCompact(c) {
		tree.RowHeight = 24
	}
	tree.DisplayDepth = func(depth int) int { return min(depth, maxFolderIndent) }
	tree.Node = func(index int) ui.TreeNode {
		row := rows[index]
		return ui.TreeNode{Depth: row.depth, Branch: len(row.node.children) > 0, Expanded: row.open,
			Selected: row.node.change.path != "" && row.node.change.path == git.selectedFile && row.node.root == git.snapshot.root && (row.node.action == gitUnstage) == git.selectedStaged, Disabled: busy}
	}
	ui.Tree(c, tree, len(rows), func(index int) string { return rows[index].node.label }, func(i int) {
		row := rows[i]
		node := row.node
		place := c.Part("change").Key(node.key)
		content := ui.Row(place).Fill().Items(ui.Center).Gap(5).PadRight(4)
		if row.depth == 0 {
			content.Radius(4).Background(m.theme.Card)
		}
		if node.change.path != "" {
			// Viva reserves a 24 px disclosure slot on folder rows only.
			padding := float32(24)
			if row.depth > maxFolderIndent {
				padding += tree.Indent
			}
			content.PadLeft(padding)
		}
		content.Children(func() {
			commitFiles := node.files
			if node.action == gitUnstage {
				// A mixed file's checkbox belongs to the working version, as selected-file commits use that version.
				commitFiles = slices.DeleteFunc(slices.Clone(commitFiles), gitChange.unstaged)
			}
			if node.action != "" && len(commitFiles) != 0 {
				selected := 0
				selection := git.commitSelection
				if node.root != git.snapshot.root {
					selection = m.tools.gitDrafts[strings.ToLower(node.root)].selection
				}
				for _, change := range commitFiles {
					if selection[change.path] {
						selected++
					}
				}
				checked := selected == len(commitFiles)
				label := uiText("选择提交 · ") + node.label
				if node.change.path != "" {
					label = uiText("选择提交 · ") + node.change.path
				}
				if ui.Checkbox(place.Part("select"), &checked, "").Label(label).Tooltip(label).Mixed(selected > 0 && !checked).Disabled(busy || node.root != git.snapshot.root && !git.canChangeRepository()).Changed() {
					place.After(func() {
						if !m.activateGitChangeRepository(node.root) {
							return
						}
						if git.commitSelection == nil {
							git.commitSelection = make(map[string]bool)
						}
						for _, change := range commitFiles {
							git.commitSelection[change.path] = checked
						}
					})
				}
			} else {
				ui.Slot(place).Width(18).Shrink(0)
			}
			if node.change.path == "" {
				if row.depth > 0 {
					icon, color := folderIcon, m.theme.MutedForeground
					if node.repository {
						icon, color = gitBranchIcon, m.theme.Ring
					} else if node.module {
						icon, color = codeIcon, m.theme.Ring
					}
					ui.Icon(place, icon).Size(15, 15).Color(color).Shrink(0)
				}
				label := ui.Text(place, node.label).FontSize(13).Bold().MinWidth(0).MaxWidthPercent(75).Ellipsis().LabelFor(tree.RowID(i))
				if node.test {
					label.Color(m.theme.Success)
				} else if node.repository && strings.EqualFold(node.root, git.snapshot.root) {
					label.Color(m.theme.Ring)
				}
				ui.Slot(place).Grow(1)
				ui.Text(place, fmt.Sprint(len(node.files))).Muted().FontSize(11).Shrink(0)
				m.gitStageButton(place.Part("index"), node, busy || git.request != nil)
				return
			}
			icon, color := m.fileAppearance(node.change.path)
			ui.Icon(place, icon).Size(15, 15).Color(color).Shrink(0)
			hint := filepath.Join(node.root, node.change.path)
			if node.change.original != "" {
				hint = node.change.original + " → " + hint
			}
			statusColor := m.theme.Ring
			if node.change.conflicted() || strings.ContainsRune(node.change.status, 'D') {
				statusColor = m.theme.Danger
			} else if node.change.status == "??" || strings.ContainsRune(node.change.status, 'A') {
				statusColor = m.theme.Success
			} else if node.change.status == "!!" {
				statusColor = m.theme.MutedForeground
			}
			name := ui.Row(place).Grow(1).MinWidth(0).Items(ui.Center).LabelFor(tree.RowID(i)).Tooltip(hint)
			name.Children(func() {
				ui.Text(place, node.label).FontSize(12).FillWidth().Ellipsis()
			})
			status := node.change
			if node.action == gitUnstage {
				status.status = status.status[:1] + " "
			} else if node.action == gitStage && status.staged() {
				status.status = " " + status.status[1:]
			}
			if node.test {
				ui.Text(place.Part("test-type"), uiText("测试")).Color(m.theme.Success).FontSize(11).Shrink(0)
			}
			ui.Text(place, gitChangeLabel(status)).Color(statusColor).FontSize(10).Shrink(0)
			m.gitStageButton(place.Part("index"), node, busy || git.request != nil)
			if !busy {
				ui.ContextMenu(place, name, func(menu *ui.MenuItems) {
					if node.change.status == " M" && menu.Item(uiText("按行提交")+"…").Clicked() {
						place.After(func() { m.openGitPartial(filepath.Join(node.root, node.change.path), 0, 0) })
					}
					if node.change.status == "??" && menu.Item(uiText(string(gitIgnorePath))+"…").Clicked() {
						place.After(func() { m.openGitRepoAction(gitIgnorePath, node.root, "", node.change.path) })
					}
					if node.change.status != "??" && menu.Item(uiText(string(gitHosting))+"…").Clicked() {
						place.After(func() { m.openGitRepoAction(gitHosting, node.root, "", node.change.path) })
					}
					if node.change.status != "!!" && menu.Item(uiText("查看差异")).Icon(historyCompareIcon).Clicked() {
						place.After(func() { m.openGitChange(node) })
					}
					if node.change.staged() && !node.change.conflicted() && menu.Item(uiText("查看暂存区差异")).Icon(historyCompareIcon).Clicked() {
						place.After(func() {
							if m.activateGitChangeRepository(node.root) {
								m.openGitReview(node.change, true)
							}
						})
					}
					if node.change.unstaged() && !node.change.conflicted() && node.change.status != "??" && menu.Item(uiText("查看未暂存差异")).Icon(historyCompareIcon).Clicked() {
						place.After(func() {
							if m.activateGitChangeRepository(node.root) {
								m.openGitReview(node.change, false)
							}
						})
					}
					if node.action == gitStage && node.change.canRestoreWorktree() &&
						menu.Item(uiText(string(gitRestoreWorktree))+"…").Destructive().Clicked() {
						place.After(func() { m.openGitRestoreDialog(node.root, node.change) })
					}
					if !strings.Contains(node.change.status, "D") && menu.Item(uiText("打开文件")).Icon(fileIcon).Clicked() {
						place.After(func() { m.load(filepath.Join(node.root, node.change.path)) })
					}
					if !node.change.conflicted() && node.change.status != "!!" && menu.Item(uiText("移动到任务列表")).Clicked() {
						place.After(func() {
							if m.activateGitChangeRepository(node.root) {
								m.openGitTaskManager([]gitChange{node.change})
							}
						})
					}
					if menu.Item(uiText("在项目中定位")).Icon(revealFileIcon).Clicked() {
						place.After(func() { m.revealProjectFile(filepath.Join(node.root, node.change.path)) })
					}
				})
			}
		})
	}).FillWidth().Grow(1).MinHeight(0).Label(uiText("Git 变更"))
	if index, ok := tree.Toggled(); ok && !busy {
		row := rows[index]
		c.After(func() {
			if git.collapsed == nil {
				git.collapsed = map[string]bool{}
			}
			git.collapsed[row.node.key] = row.open
			git.rows = nil
		})
	}
	if index, ok := tree.Chosen(); ok && !busy {
		node := rows[index].node
		if node.repository {
			c.After(func() { m.activateGitChangeRepository(node.root) })
		} else if node.change.path != "" && node.change.status != "!!" {
			c.After(func() { m.openGitChange(node) })
		}
	}
}

func (m *editorApp) openGitChange(node *gitChangeNode) {
	if review := m.tools.git.review; review != nil && review.apply != nil {
		return
	}
	if !m.activateGitChangeRepository(node.root) {
		return
	}
	m.tools.git.selectedFile, m.tools.git.selectedStaged = node.change.path, node.action == gitUnstage
	if review := m.tools.git.review; review != nil && review.inline && review.revision == "" && review.problem == "" &&
		strings.EqualFold(review.root, m.tools.git.snapshot.root) && review.change == node.change && review.staged == m.tools.git.selectedStaged {
		return
	}
	if node.change.conflicted() {
		m.openGitConflict(node.change)
		return
	}
	if node.change.status == "??" {
		m.openGitWorkingReview(node.change)
	} else {
		m.openGitReview(node.change, node.action == gitUnstage)
	}
	m.tools.git.review.inline = true
}

func (m *editorApp) gitStageButton(c ui.C, node *gitChangeNode, busy bool) {
	if node.action == "" {
		return
	}
	label, icon := uiText("暂存变更"), plusIcon
	if node.action == gitUnstage {
		label, icon = uiText("取消暂存"), minusIcon
	}
	name := node.label
	if node.change.path != "" {
		name = node.change.path
	}
	caption := label + " · " + name
	if ui.Button(c, caption).Icon(icon).IconOnly().Ghost().Size(24, 24).Shrink(0).Tooltip(caption).Disabled(busy).Clicked() {
		paths := make([]string, 0, len(node.files))
		for _, change := range node.files {
			paths = append(paths, change.path)
			if change.original != "" && (node.action == gitUnstage || !change.staged()) {
				paths = append(paths, change.original)
			}
		}
		slices.Sort(paths)
		paths = slices.Compact(paths)
		c.After(func() {
			if m.activateGitChangeRepository(node.root) {
				m.startGit(node.action, "", paths)
			}
		})
	}
}

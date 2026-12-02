package editor

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"unicode/utf8"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"golang.org/x/sys/windows"
)

type projectRenameDialog struct {
	open, directory bool
	path, problem   string
	name            ui.Field
}

func (m *editorApp) projectRenameAction(c ui.C, menu *ui.MenuItems, path string, directory bool) {
	if m.shortcutMenu(menu.Item(m.menuText("重命名")).Icon(modelEditIcon).Disabled(filepath.Dir(path) == path), shortcutRenameProjectEntry).Clicked() {
		c.After(func() { m.openProjectRename(path, directory) })
	}
}

func projectRenameStem(name string, directory bool) string {
	if extension := filepath.Ext(name); !directory && extension != name {
		return strings.TrimSuffix(name, extension)
	}
	return name
}

func (m *editorApp) projectEntryToRename(target gfx.ID) *fileNode {
	tree := m.workspace
	if tree == nil {
		return nil
	}
	for i, row := range tree.rows {
		if row.depth == 0 {
			continue
		}
		if target.IsZero() && strings.EqualFold(row.node.path, tree.selectedPath) ||
			!target.IsZero() && (target == tree.state.RowID(i) || target == tree.state.DisclosureID(i)) {
			return row.node
		}
	}
	return nil
}

func (m *editorApp) openProjectRename(path string, directory bool) {
	state := &projectRenameDialog{open: true, path: path, directory: directory}
	name := filepath.Base(path)
	state.name.SetText(name)
	state.name.Select(0, utf8.RuneCountInString(projectRenameStem(name, directory)))
	m.projectRename = state
}

func (m *editorApp) showProjectRenameDialog(c ui.C) {
	state := m.projectRename
	if state == nil || m.docTool != nil && m.docTool.rename == state {
		return
	}
	kind := "文件"
	if state.directory {
		kind = "文件夹"
	}
	closeDialog := func() {
		if m.caseCycle != nil && m.caseCycle.editor == state.name.GetEditor() {
			m.caseCycle = nil
		}
		m.projectRename = nil
	}
	submitted := false
	dismissed := ui.ModalWith(c, &state.open, uiText("重命名")+kind, ui.ModalSpec{Width: 460}, func() {
		ui.Column(c).FillWidth().Gap(8).Children(func() {
			ui.Wrap(c, filepath.Dir(state.path)).FillWidth().FontSize(12).Muted()
			field := ui.TextField(c.Part("name"), &state.name, kind+uiText("名称"), uiText("输入新名称")).FillWidth().Height(36).AutoFocus()
			submitted = field.Submitted()
			label := m.shortcutHint(uiText("大小写与命名格式"), shortcutNamingFormat)
			if ui.Button(c.Part("naming-format"), label).Ghost().Clicked() {
				c.After(func() { m.openDocumentTool(shortcutNamingFormat, nil, state) })
			}
			if state.problem != "" {
				ui.Wrap(c, state.problem).FillWidth().FontSize(12).Color(m.theme.Danger)
			}
		})
	}, func() {
		if ui.Button(c, uiText("取消")).Ghost().Clicked() {
			c.After(closeDialog)
		}
		name := strings.TrimSpace(state.name.Text())
		_, composing := state.name.GetEditor().Composition()
		ready := name != "" && !composing
		if ui.Button(c, uiText("重命名")).Disabled(!ready).Clicked() || ready && submitted {
			c.After(func() {
				if err := m.renameProjectEntry(state.path, name); err != nil {
					state.problem = err.Error()
					return
				}
				closeDialog()
			})
		}
	})
	if dismissed {
		closeDialog()
	}
}

func (m *editorApp) renameProjectEntry(path, name string) error {
	parent := filepath.Dir(path)
	if m.projectRoot(path) == "" || parent == path {
		return errors.New(uiText("请选择项目中的文件或文件夹"))
	}
	if !validWindowsEntryName(name) {
		return errors.New(uiText("请输入有效的 Windows 文件或文件夹名称"))
	}
	if name == filepath.Base(path) {
		return nil
	}
	return m.relocateProjectEntry(path, filepath.Join(parent, name))
}

func (m *editorApp) moveProjectEntry(path, directory string) error {
	if m.projectRoot(path) == "" || m.workspace.project(path) != nil || m.projectRoot(directory) == "" {
		return errors.New(uiText("请选择项目中的文件或文件夹"))
	}
	if gitPathWithin(path, directory) {
		return errors.New(uiText("不能将文件夹移入自身或子文件夹"))
	}
	if strings.EqualFold(filepath.Dir(path), directory) {
		return nil
	}
	destination := filepath.Join(directory, filepath.Base(path))
	if err := m.relocateProjectEntry(path, destination); err != nil {
		return err
	}
	m.workspace.selectedPath = destination
	return nil
}

func (m *editorApp) relocateProjectEntry(path, destination string) error {
	parent, targetParent := filepath.Dir(path), filepath.Dir(destination)
	moving := !strings.EqualFold(parent, targetParent)
	resolvedParent, err := filepath.EvalSymlinks(parent)
	if err != nil {
		return fmt.Errorf(uiText("无法访问所在文件夹：%w"), err)
	}
	resolved := filepath.Join(resolvedParent, filepath.Base(path))
	resolvedTargetParent := resolvedParent
	if moving {
		resolvedTargetParent, err = filepath.EvalSymlinks(targetParent)
		if err != nil {
			return fmt.Errorf(uiText("无法访问目标文件夹：%w"), err)
		}
		for _, location := range []struct{ root, directory string }{
			{m.projectRoot(path), resolvedParent},
			{m.projectRoot(targetParent), resolvedTargetParent},
		} {
			root, err := filepath.EvalSymlinks(location.root)
			if err != nil || !gitPathWithin(root, location.directory) {
				return errors.New(uiText("拖拽移动限于已打开的项目目录"))
			}
		}
		if gitPathWithin(resolved, resolvedTargetParent) {
			return errors.New(uiText("不能将文件夹移入自身或子文件夹"))
		}
		if strings.EqualFold(resolvedParent, resolvedTargetParent) {
			return errors.New(uiText("文件或文件夹已在目标位置"))
		}
	}
	if gitPathWithin(path, m.dataDirectory) {
		return errors.New(uiText("这个目录包含 EditorX 正在使用的数据"))
	}
	if data, err := filepath.EvalSymlinks(m.dataDirectory); m.dataDirectory != "" && err == nil && gitPathWithin(resolved, data) {
		return errors.New(uiText("这个目录包含 EditorX 正在使用的数据"))
	}

	store := m.store
	if m.desktop != nil && m.desktop.store != nil {
		store = m.desktop.store
	}
	appWindows := []*editorApp{m}
	if store != nil && slices.Contains(store.windows, m) {
		appWindows = store.windows
	}
	affected := func(openPath string) bool {
		return gitPathWithin(path, openPath) || gitPathWithin(destination, openPath)
	}
	for _, window := range appWindows {
		for _, job := range window.textOpens {
			if affected(job.path) {
				return errors.New(uiText("请等待文件打开完成"))
			}
		}
		for _, tab := range window.tabs {
			if state := tab.largeText; state != nil && state.saving != nil &&
				(affected(tab.doc.path) || affected(state.savePath)) {
				return errors.New(uiText("请等待大文件保存完成"))
			}
			if tab.savingText != nil && affected(tab.savingText.path) || tab.office != nil && tab.office.pending != nil && affected(tab.doc.path) {
				return errors.New(uiText("请等待文件保存完成"))
			}
			if tab.preview != nil && tab.preview.pdf != nil && gitPathWithin(path, tab.doc.path) {
				tab.preview.close()
				if window.active == tab {
					defer window.openDocumentPreview(tab)
				}
			}
		}
	}
	// syscall.Rename uses MoveFileW, which refuses to overwrite an existing entry.
	err = syscall.Rename(resolved, filepath.Join(resolvedTargetParent, filepath.Base(destination)))
	if moving {
		switch {
		case errors.Is(err, os.ErrExist):
			return errors.New(uiText("目标文件夹中已有同名文件或文件夹"))
		case errors.Is(err, windows.ERROR_NOT_SAME_DEVICE):
			return errors.New(uiText("文件夹只能移动到同一磁盘卷上的目录"))
		case err != nil:
			return fmt.Errorf(uiText("无法移动 %s：%w"), filepath.Base(path), err)
		}
	} else if errors.Is(err, os.ErrExist) {
		return errors.New(uiText("目录中已有同名文件或文件夹，请换一个名称"))
	} else if err != nil {
		return fmt.Errorf(uiText("无法重命名 %s：%w"), filepath.Base(path), err)
	}

	renamePath := func(original string) string {
		if gitPathWithin(path, original) {
			relative, _ := filepath.Rel(path, original)
			return filepath.Join(destination, relative)
		}
		return original
	}
	updatedStores := make(map[*sessionStore]bool)
	for _, window := range appWindows {
		if store := window.store; store != nil && !updatedStores[store] {
			updatedStores[store] = true
			for i := range store.history {
				item := &store.history[i]
				item.Path = renamePath(item.Path)
			}
		}
		window.applyProjectRelocation(path, destination, renamePath)
	}
	if moving {
		m.status = fmt.Sprintf(uiText("已移动 %s 到 %s"), filepath.Base(path), targetParent)
	} else {
		m.status = uiText("已重命名为 ") + filepath.Base(destination)
	}
	return nil
}

func (m *editorApp) applyProjectRelocation(original, destination string, renamePath func(string) string) {
	if m.ide != nil {
		for _, debug := range []*ideDebugState{&m.ide.java.debug, &m.ide.python.debug.state, &m.ide.browser.state} {
			m.syncOpenDebugBreakpoints(debug)
			debug.relocateBreakpoints(renamePath)
		}
	}
	for _, tab := range m.tabs {
		if state := tab.largeText; state != nil {
			if state.editing != nil && state.editing.basePath != "" {
				state.editing.basePath = renamePath(state.editing.basePath)
			}
			if state.editSession != nil && state.editSession.BasePath != "" {
				state.editSession.BasePath = renamePath(state.editSession.BasePath)
			}
		}
		path := renamePath(tab.doc.path)
		if path == tab.doc.path {
			continue
		}
		tab.doc.path, tab.diskChange = path, nil
		if tab.html.view != nil {
			m.refreshHTML(tab)
		}
	}
	git := &m.tools.git
	if git.directory != "" && renamePath(git.directory) != git.directory {
		git.watch.close()
		*git = gitPanelState{}
	}
	if m.workspace != nil {
		m.workspace.selectedPath = renamePath(m.workspace.selectedPath)
		m.workspaceToolbar.project = renamePath(m.workspaceToolbar.project)
		var updatePaths func(*fileNode)
		updatePaths = func(node *fileNode) {
			if path := renamePath(node.path); path != node.path {
				node.path, node.name = path, filepath.Base(path)
			}
			for i, path := range node.pendingExpanded {
				node.pendingExpanded[i] = renamePath(path)
			}
			for _, child := range node.children {
				updatePaths(child)
			}
		}
		for _, root := range m.workspace.roots {
			if !gitPathWithin(original, root.path) && !gitPathWithin(root.path, original) && !gitPathWithin(root.path, destination) {
				continue
			}
			updatePaths(root)
			reveal := ""
			if !strings.EqualFold(root.path, destination) && gitPathWithin(root.path, destination) {
				reveal = destination
			}
			m.refreshProject(root, reveal)
		}
		m.syncActiveFileTabScope()
	}
	m.invalidator.Invalidate()
}

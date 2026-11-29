package editor

import (
	"errors"
	"path/filepath"
	"strings"

	"github.com/vivaui/viva/ui"
)

func (m *editorApp) chooseProjectWindow(paths ...string) {
	if m.ide == nil || m.desktop == nil {
		m.addProjects(paths...)
		return
	}
	projects := m.projectDirectories()
	if len(projects) == 0 {
		m.addProjects(paths...)
		return
	}
	var additions []string
	for _, path := range paths {
		if root := matchingProjectPath(projects, path); root != "" {
			m.focusToolbarProject(root)
			if node := m.workspace.project(root); node != nil && node.loaded {
				m.rememberIDEProject(root)
			}
			continue
		}
		additions = append(additions, path)
	}
	if len(additions) == 0 {
		return
	}
	switch m.desktop.preferences.forMode(true).ProjectWindow {
	case "current":
		m.addIDEProjectsHere(additions)
	case "new":
		if err := m.openProjectInNewIDE(additions); err != nil {
			m.fail(err)
		}
	default:
		m.ide.openProjects = additions
	}
}

func (m *editorApp) addIDEProjectsHere(paths []string) {
	m.addProjects(paths...)
	if root := matchingProjectPath(m.projectDirectories(), paths[0]); root != "" {
		m.focusToolbarProject(root)
	}
}

func matchingProjectPath(projects []string, path string) string {
	for _, root := range projects {
		if strings.EqualFold(filepath.Clean(path), root) {
			return root
		}
	}
	return ""
}

func (m *editorApp) ideOpenProjectDialog(c ui.C) {
	if len(m.ide.openProjects) == 0 {
		return
	}
	paths := m.ide.openProjects
	open := true
	closeDialog := func() { m.ide.openProjects = nil }
	if ui.ModalWith(c, &open, uiText("选择项目窗口"), ui.ModalSpec{
		Width: 570, Description: uiText("将项目添加到当前工作区，或在独立的 EditorX IDE 窗口中打开。"),
	}, func() {
		ui.Text(c, strings.Join(paths, " · ")).FillWidth().FontSize(12).Muted().Ellipsis()
	}, func() {
		if ui.Button(c.Part("cancel"), uiText("取消")).Outline().Clicked() {
			c.After(closeDialog)
		}
		if ui.Button(c.Part("current"), uiText("在当前窗口添加")).Secondary().Clicked() {
			c.After(func() {
				closeDialog()
				m.addIDEProjectsHere(paths)
			})
		}
		if ui.Button(c.Part("new"), uiText("在新窗口打开")).Clicked() {
			c.After(func() {
				closeDialog()
				if err := m.openProjectInNewIDE(paths); err != nil {
					m.fail(err)
				}
			})
		}
	}) {
		closeDialog()
	}
}

func (m *editorApp) openProjectInNewIDE(paths []string) error {
	d := m.desktop
	if m.store == nil || d.exiting {
		return errors.New(uiText("EditorX IDE 会话尚未就绪"))
	}
	next := newIDEEditorApp()
	d.configureWindow(next)
	next.store = m.store
	next.addProjects(paths...)
	if next.workspace == nil {
		return errors.New(next.status)
	}
	if err := openEditorWindow(d.application, next); err != nil {
		return err
	}
	m.store.attach(next)
	d.store.windows = append(d.store.windows, next)
	d.lastActive = next
	return nil
}

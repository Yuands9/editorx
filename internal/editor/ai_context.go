package editor

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
)

type aiAttachment struct {
	tabID                int
	path                 string
	directory, automatic bool
}

type aiRequestContext struct {
	mcp                 aiMCPRequestContext
	approval            aiApprovalMode
	project, activeFile string
	projectCatalog      *projectFileCatalog
	projectRepositories string
	references          []aiReference
	files               []aiTarget
	folders             []string
	drafts              map[string]aiTarget
}

var errAINonTextFile = errors.New("AI 助手支持 UTF-8 文本文件")

func aiTextPath(path string) bool {
	extension := strings.ToLower(filepath.Ext(path))
	return !isImageFile(path) && officeKind(path) == "" && extension != ".doc" && extension != ".xls"
}

func aiPathName(path string) string {
	if filepath.Dir(path) == path {
		return path
	}
	return filepath.Base(path)
}

func aiRelativeTo(folder, path string) (string, bool) {
	if path == "" {
		return "", false
	}
	relative, err := filepath.Rel(folder, path)
	return relative, err == nil && filepath.IsLocal(relative)
}

func (m *editorApp) aiAttachmentPath(item aiAttachment) string {
	if tab := m.aiTab(item.tabID); tab != nil {
		return tab.doc.path
	}
	return item.path
}

func (m *editorApp) aiAttachmentIndex(item aiAttachment) int {
	path := m.aiAttachmentPath(item)
	return slices.IndexFunc(m.ai.attachments, func(other aiAttachment) bool {
		if item.directory != other.directory {
			return false
		}
		if item.tabID != 0 && item.tabID == other.tabID {
			return true
		}
		return path != "" && strings.EqualFold(path, m.aiAttachmentPath(other))
	})
}

func (m *editorApp) addAIAttachment(item aiAttachment) {
	if index := m.aiAttachmentIndex(item); index >= 0 {
		if !item.automatic {
			m.ai.attachments[index] = item
		}
		return
	}
	m.ai.attachments = append(m.ai.attachments, item)
}

func (m *editorApp) removeAIAttachment(item aiAttachment) {
	if index := m.aiAttachmentIndex(item); index >= 0 {
		m.ai.attachments = slices.Delete(m.ai.attachments, index, index+1)
	}
}

// Resolve the application's current project at send time in both window modes.
func (m *editorApp) aiCurrentProject() string {
	return m.currentToolbarProject()
}

func (m *editorApp) aiAttachmentInScope(item aiAttachment, project string) bool {
	if !item.automatic || project == "" {
		return true
	}
	_, inside := aiRelativeTo(project, m.aiAttachmentPath(item))
	return inside
}

func (m *editorApp) setAIDefaultContext(tab *editorTab, path string, directory bool) {
	m.ai.attachments = slices.DeleteFunc(m.ai.attachments, func(item aiAttachment) bool { return item.automatic })
	if directory {
		if m.workspace != nil && m.workspace.project(path) != nil {
			m.chooseToolbarProject(path)
		} else {
			m.addAIAttachment(aiAttachment{path: path, directory: true, automatic: true})
		}
		return
	}
	if tab == nil && path != "" {
		tab = m.tabAtPath(path)
	}
	if tab != nil {
		if aiTextTab(tab) {
			m.addAIAttachment(aiAttachment{tabID: tab.id, automatic: true})
		}
	} else if path != "" && aiTextPath(path) {
		m.addAIAttachment(aiAttachment{path: path, automatic: true})
	}
}

func aiTabTarget(tab *editorTab, useSelection bool) (aiTarget, error) {
	editor := tab.source.text
	if _, composing := editor.Composition(); composing {
		return aiTarget{}, fmt.Errorf(uiText("请先完成 %s 中的中文选词"), tab.title())
	}
	base := editor.String()
	start, end, scope := 0, len(base), "整份文件"
	selected := editor.Selection()
	if useSelection && selected.Start != selected.End {
		if editor.SelectionCount() > 1 {
			return aiTarget{}, errors.New(uiText("请保留一个正文选区，或添加整份文件"))
		}
		start = editor.ByteOffset(min(selected.Start, selected.End))
		end = editor.ByteOffset(max(selected.Start, selected.End))
		scope = "选区"
	}
	return aiTarget{
		file: aiFileContext{ID: tab.id, Name: tab.title(), Format: tab.format(), Scope: scope, Text: base[start:end]},
		path: tab.doc.path, base: base, start: start, end: end,
	}, nil
}

func (snapshot aiRequestContext) contentFolders() []string {
	if snapshot.project == "" || slices.ContainsFunc(snapshot.folders, func(folder string) bool {
		return strings.EqualFold(folder, snapshot.project)
	}) {
		return snapshot.folders
	}
	return append(slices.Clone(snapshot.folders), snapshot.project)
}

// Capture open editors on the UI thread. Folder traversal and disk reads run with the model request.
func (m *editorApp) captureAIContext() (aiRequestContext, error) {
	snapshot := aiRequestContext{
		approval: m.ai.approval, references: slices.Clone(m.ai.references), project: m.aiCurrentProject(),
	}
	if snapshot.project != "" {
		snapshot.projectCatalog = m.watchedProjectCatalog(snapshot.project)
		snapshot.projectRepositories = strings.Join(m.tools.repositories.byProject[snapshot.project], "\x00")
	}
	if snapshot.project != "" && m.active != nil {
		if relative, inside := aiRelativeTo(snapshot.project, m.active.doc.path); inside && aiWorkspaceFile(relative) {
			snapshot.activeFile = filepath.ToSlash(relative)
		}
	}
	for _, item := range m.ai.attachments {
		if !m.aiAttachmentInScope(item, snapshot.project) {
			continue
		}
		if item.directory {
			snapshot.folders = append(snapshot.folders, item.path)
			continue
		}
		var tab *editorTab
		if item.tabID != 0 {
			tab = m.aiTab(item.tabID)
		} else {
			tab = m.tabAtPath(item.path)
		}
		m.loadRestoredTextTab(tab)
		if aiTextTab(tab) {
			target, err := aiTabTarget(tab, item.automatic)
			if err != nil {
				return aiRequestContext{}, err
			}
			snapshot.files = append(snapshot.files, target)
		} else if tab == nil && item.path != "" {
			snapshot.files = append(snapshot.files, aiTarget{path: item.path})
		}
	}
	folders := snapshot.contentFolders()
	if len(folders) == 0 {
		return snapshot, nil
	}
	snapshot.drafts = make(map[string]aiTarget)
	for _, tab := range m.tabs {
		if tab.pendingText != nil || !aiTextTab(tab) || tab.doc.path == "" {
			continue
		}
		for _, folder := range folders {
			relative, inside := aiRelativeTo(folder, tab.doc.path)
			if !inside {
				continue
			}
			selected := tab.source.text.Selection()
			useSelection := folder == snapshot.project && tab == m.active && selected.Start != selected.End &&
				tab.source.text.SelectionCount() == 1
			if folder == snapshot.project && (!aiWorkspaceFile(relative) || tab.source.text.CompositionActive() ||
				!tab.modified() && !useSelection) {
				continue
			}
			target, err := aiTabTarget(tab, useSelection)
			if err != nil {
				return aiRequestContext{}, err
			}
			snapshot.drafts[strings.ToLower(tab.doc.path)] = target
			break
		}
	}
	return snapshot, nil
}

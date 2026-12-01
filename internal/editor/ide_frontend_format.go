package editor

import (
	"context"
	"errors"
	"path/filepath"

	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"
)

type frontendFormatJob struct {
	tab      *editorTab
	editor   *text.Editor
	revision uint64
	path     string
	request  *ui.EffectState[string, int]
}

func (m *editorApp) frontendFormatRoot(tab *editorTab, path, value string) string {
	if m.ide == nil || !m.editorPrefs.FrontendFormatOnSave || frontendLanguageID(path) == "" ||
		len(value) > 4<<20 || !editableTextSource(tab) || tab.largeText != nil || tab.office != nil ||
		tab.source.text.CompositionActive() || value == tab.doc.saved {
		return ""
	}
	return m.projectRoot(path)
}

func putFrontendFormatting(tab *editorTab, value string) {
	editor := tab.source.text
	before := editor.CommittedString()
	if value == before {
		return
	}
	caret := editor.ByteOffset(editor.Caret())
	position := lspPositionAt(before, caret)
	tab.source.replace(value)
	offset, ok := lspPositionOffset(value, position)
	if !ok {
		offset = min(caret, len(value))
	}
	editor.MoveTo(editor.RuneIndex(offset), false)
}

func (m *editorApp) requestFrontendFormat() {
	tab := m.active
	if !m.frontendTab(tab) || tab.savingText != nil || m.ide.frontend.format != nil ||
		tab.source.text.CompositionActive() || m.editorSplit != nil {
		return
	}
	path, source := tab.doc.path, tab.source.text.CommittedString()
	root := m.projectRoot(path)
	if root == "" {
		root = filepath.Dir(path)
	}
	job := &frontendFormatJob{tab: tab, editor: tab.source.text, revision: tab.source.text.TrackEdits(), path: path}
	data := m.dataDirectory
	job.request = ui.NewEffect[string, int](func(ctx context.Context) (string, error) {
		return formatFrontend(ctx, root, path, source, readIDERuntimeToolPaths(data, root))
	})
	m.ide.frontend.format = job
	m.status = uiText("Prettier 正在格式化…")
	m.invalidator.Invalidate()
}

func (m *editorApp) updateFrontendFormatting(c ui.C) {
	job := m.ide.frontend.format
	if job == nil {
		return
	}
	if m.tabAtPath(job.path) != job.tab || job.tab.source.text != job.editor {
		m.ide.frontend.format = nil
		return
	}
	ui.Effect(c, job.request, 0)
	value, err, done := job.request.Take()
	if !done {
		return
	}
	m.ide.frontend.format = nil
	if errors.Is(err, errFrontendToolMissing) {
		m.status = uiText("项目未安装 Prettier。")
		return
	}
	if err != nil {
		m.status = uiText("Prettier 格式化失败") + " · " + err.Error()
		return
	}
	if job.tab.source.text.TrackEdits() != job.revision || job.tab.source.text.CompositionActive() {
		m.status = uiText("文件在格式化期间有新改动，请重新格式化。")
		return
	}
	putFrontendFormatting(job.tab, value)
	if m.active == job.tab {
		m.focusActiveSource()
	}
	m.status = uiText("Prettier 格式化完成")
}

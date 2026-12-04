package editor

import (
	"errors"
	"path/filepath"
	"time"

	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"
)

const (
	textAutoSaveDelay        = 2 * time.Second
	automaticHistoryInterval = time.Minute
)

func (tab *editorTab) autoSaveDocument() bool {
	return tab.doc.path != "" && aiTextTab(tab) && !tab.source.readOnly && !tab.comparingJSON()
}

func (m *editorApp) flushIDETextBeforeClose(done func(error)) {
	if m.ide == nil || !m.textAutoSaveEnabled() {
		done(nil)
		return
	}
	finish := func(err error) {
		if err != nil {
			done(err)
			return
		}
		m.flushIDETextBeforeClose(done)
	}
	for _, tab := range m.tabs {
		if save := tab.savingText; save != nil {
			save.finished = finish
			m.resumeWindowForSave()
			return
		}
	}
	for _, tab := range m.tabs {
		if !tab.autoSaveDocument() || !tab.modified() {
			continue
		}
		if tab.jsonComposing() || !m.commitTableCell(tab) {
			done(errors.New(uiText("请先完成当前输入，再关闭窗口。")))
			return
		}
		if tab.format() == "JSON" {
			tab.updateResult()
		}
		doc, value := tab.doc, tab.source.text.CommittedString()
		if value == doc.saved && !doc.formatDirty {
			continue
		}
		m.queueTextSave(tab, doc.path, value, doc, m.documentHistory(), nil, true)
		tab.savingText.finished = finish
		m.resumeWindowForSave()
		return
	}
	done(nil)
}

func (m *editorApp) resumeWindowForSave() {
	if window := m.nativeWindow; window != nil && (window.Hidden() || window.Minimized()) {
		window.Show()
	}
}

type textAutoSaveState struct {
	editor    *text.Editor
	path, eol string
	encoding  textEncoding
	bom       bool
	revision  uint64
	due       time.Time
}

func (m *editorApp) textAutoSaveEnabled() bool {
	if m.ide != nil {
		return !m.editorPrefs.DisableIDEAutoSave
	}
	return m.editorPrefs.AutoSaveText
}

func (m *editorApp) quietTextAutoSave(tab *editorTab) bool {
	return m.textAutoSaveEnabled() && tab.autoSaveDocument()
}

func (m *editorApp) updateTextAutoSave(c ui.C) {
	if !m.textAutoSaveEnabled() || m.interactionBlocked() || m.macro != nil {
		return
	}
	now := time.Now()
	var wake time.Time
	activeWrites := false
	for _, tab := range m.tabs {
		if tab.savingText != nil {
			activeWrites = true
			break
		}
	}
	for _, tab := range m.tabs {
		if !tab.autoSaveDocument() || tab.jsonComposing() || tab.table != nil && tab.table.editing {
			continue
		}
		if !tab.modified() {
			tab.autoSave = textAutoSaveState{}
			continue
		}
		if tab.diskChange != nil && (tab.diskChange.changed || tab.diskChange.missing) {
			continue
		}
		doc := tab.doc
		pending := textAutoSaveState{editor: tab.source.text, revision: tab.source.text.TrackEdits(), path: doc.path,
			eol: doc.eol, encoding: doc.encoding, bom: doc.bom, due: tab.autoSave.due}
		if pending != tab.autoSave {
			pending.due = now.Add(textAutoSaveDelay)
			tab.autoSave = pending
		}
		if pending.due.IsZero() {
			continue
		}
		if now.Before(pending.due) {
			if wake.IsZero() || pending.due.Before(wake) {
				wake = pending.due
			}
		} else if !activeWrites {
			// An unchanged revision is attempted once. Save conflicts and other
			// errors cannot trigger repeated writes or steal focus.
			tab.autoSave.due = time.Time{}
			m.queueTextSave(tab, doc.path, tab.source.text.CommittedString(), doc, m.documentHistory(), nil, true)
			activeWrites = true
		}
	}
	if !wake.IsZero() && c.Canvas() != nil {
		c.Canvas().RequestFrameIn(wake.Sub(now))
	}
}

func (m *editorApp) reportAutoSaveError(tab *editorTab, path string, err error) {
	m.recordDiagnostic("document.autosave", err)
	if errors.Is(err, errDocumentChanged) {
		m.status = uiText("磁盘文件已变化，自动保存已暂停")
		m.startDiskRead(tab, "check")
		return
	}
	m.status = uiText("自动保存失败 · ") + filepath.Base(path) + " · " + err.Error()
}

package editor

import (
	"context"
	"crypto/sha256"
	"errors"
	"os"
	"slices"
	"time"

	"github.com/vivaui/viva/ui"
)

func (m *editorApp) protectionWindows() []*editorApp {
	if m.desktop != nil {
		return m.desktop.store.windows
	}
	return []*editorApp{m}
}

func (m *editorApp) protectedTabInUse(tab *editorTab, includeLocked bool) bool {
	info, _ := os.Stat(tab.doc.path)
	for _, window := range m.protectionWindows() {
		for _, other := range window.tabs {
			if other == tab || other.doc.path == "" || !includeLocked && (other.protection == nil || other.protection.pane == nil) {
				continue
			}
			if protectedPathID(tab.doc.path) == protectedPathID(other.doc.path) {
				return true
			}
			if otherInfo, err := os.Stat(other.doc.path); err == nil && info != nil && os.SameFile(info, otherInfo) {
				return true
			}
		}
	}
	return false
}

func (m *editorApp) checkProtectionConversion(tab *editorTab) error {
	if !canProtectFile(tab) {
		return errProtectedFormat
	}
	if m.protectedTabInUse(tab, true) {
		return errors.New(uiText("请先关闭此文件在其他窗口中的标签。"))
	}
	if _, composing := tab.source.text.Composition(); composing || tab.savingText != nil {
		return errors.New(uiText("请等待当前输入或保存完成。"))
	}
	info, err := os.Lstat(tab.doc.path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return errors.New(uiText("加密仅支持普通文件。"))
	}
	if info.Size() > protectedTextLimit ||
		len(tab.source.text.CommittedString()) > protectedTextLimit {
		return errProtectedSize
	}
	return verifyProtectedFileLinks(tab.doc.path)
}

func (m *editorApp) encryptOpenFile(tab *editorTab, key *protectedKey) error {
	if err := m.checkProtectionConversion(tab); err != nil {
		return err
	}
	path := tab.doc.path
	lock := documentWriteLock(path)
	lock.Lock()
	defer lock.Unlock()
	if err := verifyProtectedVersion(path, tab.doc.diskHash); err != nil {
		return err
	}
	value := tab.source.text.CommittedString()
	var raw []byte
	var err error
	if value == tab.doc.saved && !tab.doc.formatDirty {
		raw, err = readProtectedBytes(tab.doc.path)
	} else {
		raw, err = tab.doc.fileBytes(value)
	}
	if err != nil {
		return err
	}
	defer clear(raw)
	if len(raw) > protectedTextLimit {
		return errProtectedSize
	}
	data, err := key.seal(raw, tab.doc.encoding, [32]byte{})
	if err != nil {
		return err
	}
	// Keep session writers from persisting an earlier snapshot during conversion.
	protectedSessionPaths.Store(protectedPathID(path), true)
	if err := m.purgeProtectedSessions(path); err != nil {
		protectedSessionPaths.Delete(protectedPathID(path))
		return err
	}
	if history := m.documentHistory(); history != nil {
		versions, err := history.versionsFor(localHistoryFileID(path))
		if err == nil && len(versions) > 0 {
			_, err = history.remove(versions)
		}
		if err != nil {
			protectedSessionPaths.Delete(protectedPathID(path))
			return err
		}
	}
	if err := replaceProtectedFileLocked(path, tab.doc.diskHash, data); err != nil {
		protectedSessionPaths.Delete(protectedPathID(path))
		return err
	}
	for _, window := range m.protectionWindows() {
		window.redactProtectedAI(path, tab.id, window == m)
		window.closedTabs = slices.DeleteFunc(window.closedTabs, func(item closedEditorTab) bool {
			return protectedPathID(item.doc.path) == protectedPathID(path)
		})
		if window.directorySearch != nil && !window.directorySearch.replacing && window.directorySearch.replaceJob == nil {
			window.directorySearch = nil
		}
		window.closeHistoryComparison()
	}
	m.installProtectedTab(tab, document{path: path, diskHash: sha256.Sum256(data)})
	m.noteSavedProjectFile(path)
	m.status = uiText("文件已加密并锁定")
	releaseUnusedEditorMemory()
	return nil
}

func (m *editorApp) installProtectedTab(tab *editorTab, doc document) {
	if split := m.editorSplit; split != nil && (split.left == tab || split.right == tab) {
		m.editorSplit = nil
	}
	tab.html.close()
	tab.office.close()
	tab.preview.close()
	tab.largeText.close()
	m.results.removeTab(tab)
	if m.searchBatch != nil && m.searchBatch.origin == tab {
		m.searchBatch = nil
	}
	m.ai.attachments = slices.DeleteFunc(m.ai.attachments, func(item aiAttachment) bool {
		return item.tabID == tab.id || item.path != "" && protectedPathID(item.path) == protectedPathID(doc.path)
	})
	// Retain just the visual identity of the tab. Ordinary editor pipelines
	// never hold the decrypted buffer or its undo stack.
	id, name, displayName, group, pinned, hit, bounds := tab.id, tab.name, tab.displayName, tab.group, tab.pinned, tab.tabHit, tab.tabBounds
	m.initializeTab(tab, doc, name, id)
	tab.displayName, tab.group, tab.pinned, tab.tabHit, tab.tabBounds = displayName, group, pinned, hit, bounds
	tab.protection = &protectedFileState{}
	tab.source.readOnly, tab.source.view.Snapshot.ReadOnly = true, true
}

func (m *editorApp) saveProtectedFile(tab *editorTab, saveAs bool) bool {
	s := tab.protection
	if s == nil || s.pane == nil {
		return false
	}
	if s.composing() {
		m.fail(errors.New(uiText("请先完成当前输入，再保存文件。")))
		return false
	}
	if !saveAs && !s.dirty() {
		return true
	}
	if saveAs {
		path, ok := m.textSavePath(tab, true)
		if !ok {
			return false
		}
		raw, err := s.fileBytes()
		if err == nil {
			defer clear(raw)
			var data []byte
			data, err = s.key.seal(raw, s.format.encoding, [32]byte{})
			if err == nil {
				err = writeNewProtectedFile(path, data)
			}
		}
		if err != nil {
			m.fail(err)
			return false
		}
		m.rememberPath(path, false)
		m.noteSavedProjectFile(path)
		m.status = uiText("已保存加密副本")
		return true
	}
	if err := m.persistProtectedFile(tab, false); err != nil {
		m.fail(err)
		return false
	}
	return true
}

// When leaving or autosaving, retain encrypted edits independently if the
// original is unavailable or has changed. No plaintext temporary file is used.
func (m *editorApp) persistProtectedFile(tab *editorTab, recoverEdits bool) error {
	s := tab.protection
	raw, err := s.fileBytes()
	encoding := s.format.encoding
	if err == nil {
		data, sealErr := s.key.seal(raw, encoding, [32]byte{})
		if sealErr == nil {
			sealErr = replaceProtectedFile(tab.doc.path, tab.doc.diskHash, data)
		}
		if sealErr == nil {
			tab.doc.diskHash = sha256.Sum256(data)
			s.saved = s.pane.text.TrackEdits()
			s.restored = false
			clear(s.original)
			s.original = raw
			s.pending = nil
			s.message = ""
			m.removeProtectedDraft(tab)
			m.noteSavedProjectFile(tab.doc.path)
			return nil
		}
		err = sealErr
	}
	if !recoverEdits {
		clear(raw)
		return err
	}
	if raw == nil {
		clear(raw)
		raw, encoding = []byte(s.pane.text.CommittedString()), utf8Encoding
	}
	defer clear(raw)
	draft, draftErr := s.key.seal(raw, encoding, tab.doc.diskHash)
	if draftErr != nil {
		return errors.Join(err, draftErr)
	}
	s.pending = draft
	if draftErr = writeProtectedDraft(protectedDraftPath(m.dataDirectory, tab.doc.path), draft); draftErr != nil {
		s.message = uiText("加密草稿暂存于内存，关闭前请重试保存")
		return errors.Join(err, draftErr)
	}
	s.pending = nil
	s.message = uiText("原文件保存失败，已保留加密草稿")
	return nil
}

func (m *editorApp) lockProtectedFile(tab *editorTab) error {
	s := tab.protection
	if s == nil {
		return nil
	}
	if s.pane == nil {
		if len(s.pending) == 0 {
			return nil
		}
		err := writeProtectedDraft(protectedDraftPath(m.dataDirectory, tab.doc.path), s.pending)
		if err == nil {
			s.pending = nil
			s.message = uiText("已保留加密草稿")
		}
		return err
	}
	var err error
	if s.dirty() {
		err = m.persistProtectedFile(tab, true)
	}
	largeBuffer := len(s.original) >= closedTextCollectionThreshold
	tab.initSearch(m)
	s.dropPlaintext()
	if largeBuffer {
		releaseUnusedEditorMemory()
	}
	if err != nil && len(s.pending) > 0 {
		if draftErr := m.lockProtectedFile(tab); draftErr == nil {
			err = nil
		}
	}
	if err != nil {
		s.message = uiText("加密草稿保存失败")
	}
	if m.protectedDialog != nil && m.protectedDialog.tab == tab {
		m.protectedDialog = nil
	}
	return err
}

func (m *editorApp) lockProtectedDocuments() error {
	m.protectedDialog = nil
	var problem error
	for _, tab := range m.tabs {
		problem = errors.Join(problem, m.lockProtectedFile(tab))
	}
	return problem
}

func (m *editorApp) updateProtectedFiles(c ui.C) {
	now := time.Now()
	var wake time.Time
	for _, tab := range m.tabs {
		s := tab.protection
		if s == nil || s.pane == nil {
			continue
		}
		if s.observed != s.pane.text.TrackEdits() {
			s.observed = s.pane.text.TrackEdits()
			s.deadline = now.Add(protectedIdleTimeout)
			s.autosave = now.Add(textAutoSaveDelay)
		}
		if !now.Before(s.deadline) {
			_ = m.lockProtectedFile(tab)
			continue
		}
		if wake.IsZero() || s.deadline.Before(wake) {
			wake = s.deadline
		}
		if !s.dirty() || s.autosave.IsZero() || s.composing() || m.protectedDialog != nil {
			continue
		}
		if now.Before(s.autosave) {
			if s.autosave.Before(wake) {
				wake = s.autosave
			}
			continue
		}
		s.autosave = time.Time{}
		if m.textAutoSaveEnabled() {
			_ = m.persistProtectedFile(tab, true)
		} else {
			// Periodic recovery only. The original still follows the user's save preference.
			raw, err := s.fileBytes()
			encoding := s.format.encoding
			if err != nil {
				raw, encoding = []byte(s.pane.text.CommittedString()), utf8Encoding
			}
			draft, err := s.key.seal(raw, encoding, tab.doc.diskHash)
			clear(raw)
			if err == nil {
				_ = writeProtectedDraft(protectedDraftPath(m.dataDirectory, tab.doc.path), draft)
			}
		}
	}
	if !wake.IsZero() && c.Canvas() != nil {
		c.Canvas().RequestFrameIn(wake.Sub(now))
	}
}

func verifyProtectedVersion(path string, digest [32]byte) error {
	version, err := inspectDiskFile(context.Background(), path)
	if err != nil {
		return err
	}
	if version.missing || version.digest != digest {
		return errDocumentChanged
	}
	return nil
}

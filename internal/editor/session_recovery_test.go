package editor

import (
	"archive/zip"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSessionOnlyDraftSurvivesLostBaseAndOlderBackup(t *testing.T) {
	dir := t.TempDir()
	store, err := openSessionStore(dir)
	workflowCheck(t, err)
	m := newEditorApp()
	store.attach(m)
	path := filepath.Join(dir, "notes.md")
	workflowCheck(t, os.WriteFile(path, []byte("old"), 0600))
	m.load(path)
	m.active.source.replace("old draft")
	workflowCheck(t, store.save())
	workflowCheck(t, os.WriteFile(path, []byte(strings.Repeat("较大的原文\n", 25000)), 0600))
	m.active.doc, err = readDocument(path)
	workflowCheck(t, err)
	const latest = "仅在会话中存在的最新修改"
	m.active.source.replace(latest)
	workflowCheck(t, store.save())
	if len(store.textFiles) != 1 {
		t.Fatal("expected a separate base")
	}
	for name := range store.textFiles {
		workflowCheck(t, os.WriteFile(filepath.Join(dir, "session.json.texts", name), []byte("damaged"), 0600))
	}
	workflowCheck(t, os.WriteFile(path, []byte("external"), 0600))
	for range 2 {
		restored, err := openSessionStore(dir)
		workflowCheck(t, err)
		tab := restored.windows[0].active
		if tab.doc.path != "" || !tab.modified() || tab.source.text.String() != latest {
			t.Fatal("the old backup displaced the only intact draft")
		}
		workflowCheck(t, restored.save())
	}
	disk, err := os.ReadFile(path)
	workflowCheck(t, err)
	if string(disk) != "external" {
		t.Fatal("overwrote external changes")
	}
	scan, err := scanEditorStorageDirectory(context.Background(), dir, true, "")
	workflowCheck(t, err)
	if len(scan.recoveries) != 1 {
		t.Fatalf("expected a recoverable record, got %d", len(scan.recoveries))
	}
	record := scan.recoveries[0]
	dest := filepath.Join(dir, "recovery.zip")
	workflowCheck(t, record.export(dest))
	archive, err := zip.OpenReader(dest)
	workflowCheck(t, err)
	defer archive.Close()
	draft, err := archive.Open("draft.txt")
	workflowCheck(t, err)
	defer draft.Close()
	content, err := io.ReadAll(draft)
	workflowCheck(t, err)
	if string(content) != latest {
		t.Fatal("export lost the latest text")
	}
	workflowCheck(t, os.WriteFile(record.path, []byte("replaced"), 0600))
	if _, _, err := record.read(); err == nil {
		t.Fatal("stale cleanup target accepted")
	}
}

func TestSessionPartialRecoveryRetainsHealthyLayout(t *testing.T) {
	dir := t.TempDir()
	store, err := openSessionStore(dir)
	workflowCheck(t, err)
	m := newEditorApp()
	store.attach(m)
	m.newDocument()
	a := m.active
	a.source.replace("保留这份草稿和光标位置")
	m.newDocument()
	m.active.source.replace(strings.Repeat("正文", 50000))
	workflowCheck(t, store.save())
	m.activate(a)
	a.source.text.MoveTo(6, false)
	m.filesSplit.Pos = 315
	workflowCheck(t, store.save())
	for name := range store.textFiles {
		workflowCheck(t, os.Remove(filepath.Join(dir, "session.json.texts", name)))
	}
	for range 2 {
		restored, err := openSessionStore(dir)
		workflowCheck(t, err)
		w := restored.windows[0]
		if w.active != w.tabs[0] || w.active.source.text.Caret() != 6 || w.filesSplit.Pos != 315 {
			t.Fatal("healthy tab lost its layout")
		}
		notice := w.tabs[1]
		if !notice.recoveryNotice || notice.canSaveDocument() || notice.modified() || !notice.source.readOnly {
			t.Fatal("recovery notice must not become an editable draft")
		}
		workflowCheck(t, restored.save())
	}
}

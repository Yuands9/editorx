package editor

import (
	"crypto/sha256"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
)

func TestTextAutoSaveModeDefaultsAndOptions(t *testing.T) {
	textApp, ide := newEditorApp(), newIDEEditorApp()
	if textApp.textAutoSaveEnabled() || !ide.textAutoSaveEnabled() {
		t.Fatal("expected text off and IDE on by default")
	}
	preferences, err := decodeApplicationPreferences([]byte("{\"editor\":{\"autoSaveText\":true,\"disableIDEAutoSave\":true}}"))
	if err != nil {
		t.Fatal(err)
	}
	textApp.applyEditorPreferences(preferences.Editor)
	ide.applyEditorPreferences(preferences.Editor)
	if !textApp.textAutoSaveEnabled() || ide.textAutoSaveEnabled() {
		t.Fatal("saved preferences did not override mode defaults")
	}
}

func TestIDEAutoSaveWritesNamedFilesButKeepsConflictingDraft(t *testing.T) {
	root := t.TempDir()
	path, changed := filepath.Join(root, "code.java"), filepath.Join(root, "changed.txt")
	for _, file := range []string{path, changed} {
		if err := os.WriteFile(file, []byte("initial"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	m := newIDEEditorApp()
	m.dataDirectory = t.TempDir()
	m.load(path)
	normal := m.active
	m.load(changed)
	conflict := m.active
	normal.source.replace("user edit")
	conflict.source.replace("keep this draft")
	m.newDocument()
	unnamed := m.active
	unnamed.source.replace("leave this draft unnamed")
	check(os.WriteFile(changed, []byte("external edit"), 0600))
	s := openTestSession(t, m)
	m.activate(normal)
	check(s.Frame())
	if !normal.modified() {
		t.Fatal("test requires a pending auto-save")
	}
	if _, err := s.Locate("button:● code.java"); err == nil || s.HasText("未保存") {
		t.Fatal("auto-saved file exposed its pending save through the tab or status")
	}
	m.activate(unnamed)
	check(s.WaitFor(func(app.Snapshot) bool {
		return !normal.modified() && conflict.diskChange != nil && conflict.diskChange.changed
	}, 8*time.Second))
	data, err := os.ReadFile(path)
	check(err)
	if string(data) != "user edit" {
		t.Fatalf("auto-save content: %q", data)
	}
	data, err = os.ReadFile(changed)
	check(err)
	if string(data) != "external edit" || conflict.source.text.CommittedString() != "keep this draft" ||
		!conflict.modified() || m.active != unnamed || unnamed.doc.path != "" || m.saveConflict != nil {
		t.Fatal("auto-save replaced external data, dropped a draft or stole focus")
	}
}

func TestIDEAutoSaveFlushesLatestEditBeforeClose(t *testing.T) {
	for _, conflict := range []bool{false, true} {
		path := filepath.Join(t.TempDir(), "code.js")
		if err := os.WriteFile(path, []byte("const initial = 0"), 0600); err != nil {
			t.Fatal(err)
		}
		m := newIDEEditorApp()
		m.dataDirectory = t.TempDir()
		m.load(path)
		tab := m.active
		s := openTestSession(t, m)
		tab.source.replace("const pending = 1")
		m.queueTextSave(tab, path, tab.source.text.CommittedString(), tab.doc, m.documentHistory(), nil, true)
		tab.source.replace("const saved = 2")
		if conflict {
			if err := os.WriteFile(path, []byte("const external = 3"), 0600); err != nil {
				t.Fatal(err)
			}
		}
		closed := false
		m.requestClose(func() { closed = true })
		if err := s.WaitFor(func(app.Snapshot) bool { return closed || m.showError }, 5*time.Second); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if conflict {
			if closed || string(data) != "const external = 3" || tab.source.text.CommittedString() != "const saved = 2" {
				t.Fatal("conflicting close did not preserve the on-disk file and the local draft")
			}
			continue
		}
		if !closed || string(data) != "const saved = 2" {
			t.Fatalf("close happened before saving the newest revision: %q", data)
		}
		versions, err := m.documentHistory().versionsFor(localHistoryFileID(path))
		if err != nil || len(versions) != 1 {
			t.Fatalf("two rapid writes created multiple snapshots: %v, %v", versions, err)
		}
	}
}

func TestIDEAutoSaveReloadsExternalCodeWithHistory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "source.java")
	if err := os.WriteFile(path, []byte("class Before {}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	m := newIDEEditorApp()
	m.watchFiles, m.dataDirectory = true, t.TempDir()
	m.load(path)
	tab := m.active
	s := openTestSession(t, m)
	if err := s.WaitFor(func(app.Snapshot) bool {
		return tab.diskChange != nil && !tab.diskChange.pending && tab.diskChange.request == nil
	}, 5*time.Second); err != nil {
		t.Fatal(err)
	}
	for _, source := range []string{"class AgentEdit {}\n", "class AgentEditAgain {}\n"} {
		if err := os.WriteFile(path, []byte(source), 0600); err != nil {
			t.Fatal(err)
		}
		if err := s.WaitFor(func(app.Snapshot) bool {
			return tab.source.text.CommittedString() == source
		}, 5*time.Second); err != nil {
			t.Fatal(err)
		}
		if tab.modified() || tab.diskChange.changed {
			t.Fatal("external edit showed a dirty state")
		}
	}
	versions, err := m.documentHistory().versionsFor(localHistoryFileID(path))
	if err != nil || len(versions) != 1 || versions[0].digest != sha256.Sum256([]byte("class Before {}\n")) {
		t.Fatalf("external edits did not retain a single recoverable before-image: %v, %v", versions, err)
	}
}

func TestConcurrentAutoSaveKeepsTheOtherWindowDraft(t *testing.T) {
	path := filepath.Join(t.TempDir(), "same.txt")
	if err := os.WriteFile(path, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	first, err := readDocument(path)
	if err != nil {
		t.Fatal(err)
	}
	second := first
	type result struct {
		value string
		err   error
	}
	results := make(chan result, 2)
	start := make(chan struct{})
	for i, doc := range []document{first, second} {
		value := []string{"one", "two"}[i]
		go func() {
			<-start
			results <- result{value, doc.save(path, value, nil)}
		}()
	}
	close(start)
	var written string
	conflicts := 0
	for range 2 {
		reply := <-results
		switch {
		case reply.err == nil:
			written = reply.value
		case errors.Is(reply.err, errDocumentChanged):
			conflicts++
		default:
			t.Fatal(reply.err)
		}
	}
	onDisk, err := os.ReadFile(path)
	if err != nil || conflicts != 1 || written == "" || string(onDisk) != written {
		t.Fatalf("concurrent writes yielded %d conflicts and %q on disk: %v", conflicts, onDisk, err)
	}
}

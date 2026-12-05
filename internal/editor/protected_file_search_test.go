package editor

import (
	"bytes"
	"context"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

func TestProtectedFileSearchAndReplace(t *testing.T) {
	for _, ide := range []bool{false, true} {
		name := "EditorX"
		if ide {
			name = "EditorX IDE"
		}
		t.Run(name, func(t *testing.T) {
			const password = "file-search-password"
			const query = "private-needle"
			const replacement = "private-match"
			source := query + "\nline two\n" + query + "\n"
			check := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			m := newEditorApp()
			if ide {
				m = newIDEEditorApp()
			}
			m.dataDirectory = t.TempDir()
			ordinary := m.addTab(document{saved: query}, "ordinary.txt")
			path := filepath.Join(m.dataDirectory, "protected.txt")
			header, err := newProtectedHeader()
			check(err)
			key, err := deriveProtectedKey(context.Background(), header[:], []byte(password))
			check(err)
			disk, err := key.seal([]byte(source), utf8Encoding, [32]byte{})
			clear(key.key[:])
			check(err)
			check(writeNewProtectedFile(path, disk))
			loaded, err := readEditorFile(path, "")
			check(err)
			tab := m.openLoadedFile(loaded)
			s := openTestSession(t, m)
			shortcut := func(key rune) {
				t.Helper()
				_, err := s.Driver().ShortcutChord(testPrimary, key)
				check(err)
			}
			shortcut('f')
			if tab.search.open {
				t.Fatal("the locked file opened the search controls")
			}
			check(s.ClickLabel("button:解锁"))
			check(s.Type(password))
			check(s.ClickLabel("button:解锁"))
			check(s.WaitFor(func(app.Snapshot) bool { return tab.protection.pane != nil }, 5*time.Second))
			pane := tab.protection.pane
			shortcut('f')
			check(s.Type(query))
			if !tab.search.open || tab.search.target != pane || len(tab.search.matches) != 2 || tab.search.current != 0 {
				t.Fatal("Ctrl+F did not search the decrypted pane")
			}
			check(s.Driver().Key(gfx.KeyF3, 0))
			if tab.search.current != 1 {
				t.Fatal("F3 did not select the next match")
			}
			check(s.Driver().Key(gfx.KeyF3, gfx.ModifierShift))
			if tab.search.current != 0 {
				t.Fatal("Shift+F3 did not select the previous match")
			}
			for _, forbidden := range []string{"查找当前文档全部", "查找全部已打开文档"} {
				if _, err := s.Locate("button:" + forbidden); err == nil {
					t.Fatalf("private search exposed %s", forbidden)
				}
			}
			s.Driver().SetClipboard("existing clipboard")
			shortcut('a')
			shortcut('c')
			if s.Driver().Clipboard() != "existing clipboard" {
				t.Fatal("the private query reached the clipboard")
			}
			replaceKey := 'h'
			if ide {
				replaceKey = 'r'
			}
			shortcut(replaceKey)
			if !tab.search.replacing {
				t.Fatal("the local shortcut did not open replace")
			}
			check(s.ClickLabel("textfield:替换为"))
			check(s.Type(replacement))
			m.replaceAll(tab, true)
			if ordinary.source.text.CommittedString() != query || pane.text.CommittedString() != source {
				t.Fatal("a private query escaped into all-open replacement")
			}
			check(s.ClickLabel("button:替换当前文件全部"))
			if got := pane.text.CommittedString(); got != replacement+"\nline two\n"+replacement+"\n" {
				t.Fatalf("private replacement changed the wrong text: %q", got)
			}
			metadata, err := json.Marshal(m.snapshotSession().Tabs[1])
			check(err)
			if bytes.Contains(metadata, []byte(query)) || bytes.Contains(metadata, []byte(replacement)) {
				t.Fatal("private query or replacement was captured in the session")
			}
			check(s.ClickLabel("button:关闭搜索"))
			shortcut('g')
			check(s.Type("2"))
			check(s.ClickLabel("button:跳转"))
			if pane.text.Caret() != len(replacement)+1 {
				t.Fatal("go to line did not target the decrypted pane")
			}
			shortcut('d')
			if got := pane.text.CommittedString(); got != replacement+"\nline two\nline two\n"+replacement+"\n" {
				t.Fatalf("duplicate line did not edit the decrypted pane: %q", got)
			}
			shortcut('z')
			if got := pane.text.CommittedString(); got != replacement+"\nline two\n"+replacement+"\n" {
				t.Fatalf("undo did not restore the decrypted pane: %q", got)
			}
			check(s.ClickLabel("button:锁定文件"))
			if tab.protection.pane != nil || tab.search.target == pane || tab.search.query.String() != "" ||
				tab.search.replacement.String() != "" || tab.search.source != "" || tab.search.open {
				t.Fatal("locking retained private search state")
			}
			saved, err := readProtectedBytes(path)
			check(err)
			if !hasProtectedMagic(saved) || bytes.Contains(saved, []byte(replacement)) {
				t.Fatal("replacing text saved unencrypted content")
			}
		})
	}
}

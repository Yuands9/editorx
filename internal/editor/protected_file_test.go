package editor

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
)

func TestProtectedFileWorkflow(t *testing.T) {
	const (
		private      = "protect-this-test-content"
		edited       = "edited-protected-content"
		recovery     = "recover-this-protected-edit"
		password     = "密钥示例甲乙丙丁"
		nextPassword = "editorx-second-passphrase"
	)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	read := func(path string) []byte {
		t.Helper()
		data, err := os.ReadFile(path)
		check(err)
		return data
	}
	m := newEditorApp()
	m.menuLanguage, m.dataDirectory = menuChinese, t.TempDir()
	path := filepath.Join(t.TempDir(), "notes.txt")
	check(os.WriteFile(path, []byte(private+"\r\n"), 0600))
	file, err := readEditorFile(path, "")
	check(err)
	tab := m.openLoadedFile(file)
	yesterday := time.Now().Add(-time.Hour)
	history := m.documentHistory()
	draft, _, err := history.stage(context.Background(), path, yesterday)
	check(err)
	if draft == nil {
		t.Fatal("could not create initial local history")
	}
	check(history.commit(draft))
	state := savedSession{Version: editorSessionVersion, Windows: []windowSession{m.snapshotSession()}}
	stale, err := json.Marshal(state)
	check(err)
	for _, name := range []string{"session.json", "session.json.bak", ideSessionFile, ideSessionFile + ".bak"} {
		check(os.WriteFile(filepath.Join(m.dataDirectory, name), stale, 0600))
	}
	s := openTestSession(t, m)
	check(s.Frame())
	finish := func() {
		t.Helper()
		check(s.WaitFor(func(app.Snapshot) bool {
			return m.protectedDialog == nil || m.protectedDialog.problem != ""
		}, 8*time.Second))
		if d := m.protectedDialog; d != nil {
			t.Fatalf("protection action failed: %s", d.problem)
		}
	}
	check(s.RightClickLabel("button:notes.txt"))
	_, err = s.Locate("menuitem:加密并锁定…")
	check(err)
	check(s.Driver().Key(gfx.KeyEscape, 0))
	check(s.RightClickLabel("textfield:代码编辑区"))
	check(s.ClickLabel("menuitem:加密并锁定…"))
	check(s.Frame())
	if m.protectedDialog == nil {
		t.Fatal("editor context menu did not open encryption")
	}
	check(s.ClickLabel("button:显示新密码"))
	if m.protectedDialog.next.Secure {
		t.Fatal("password was not revealed")
	}
	check(s.ClickLabel("button:隐藏新密码"))
	if !m.protectedDialog.next.Secure {
		t.Fatal("password was not masked")
	}
	m.protectedDialog.next.SetText("1234567")
	m.protectedDialog.confirm.SetText("1234567")
	check(s.ClickLabel("button:加密并锁定"))
	if m.protectedDialog.problem == "" || m.protectedDialog.job != nil {
		t.Fatal("seven-character password was not rejected")
	}
	m.protectedDialog.next.SetText(password)
	m.protectedDialog.confirm.SetText(nextPassword)
	check(s.ClickLabel("button:加密并锁定"))
	if !s.HasText("两次输入的密码不同") {
		t.Fatal("password mismatch was not shown")
	}
	check(s.ClickLabel("textfield:确认密码"))
	_, err = s.Driver().ShortcutChord(testPrimary, 'a')
	check(err)
	check(s.Type(password))
	if s.HasText("两次输入的密码不同") || m.protectedDialog.problem != "" {
		t.Fatal("editing confirmation left the mismatch visible")
	}
	check(s.ClickLabel("button:加密并锁定"))
	finish()
	first := read(path)
	if !hasProtectedMagic(first) || bytes.Contains(first, []byte(private)) || tab.protection.pane != nil || s.HasText(private) {
		t.Fatal("first encryption did not lock the file in place")
	}
	for _, name := range []string{"session.json", "session.json.bak", ideSessionFile, ideSessionFile + ".bak"} {
		if bytes.Contains(read(filepath.Join(m.dataDirectory, name)), []byte(private)) {
			t.Fatalf("plaintext remained in %s", name)
		}
	}
	versions, err := history.versionsFor(localHistoryFileID(path))
	check(err)
	if len(versions) != 0 {
		t.Fatal("plaintext local history survived encryption")
	}
	if _, err := writeDocumentBytes(path, []byte("overwrite"), nil, nil); !errors.Is(err, errFileProtected) {
		t.Fatalf("ordinary save could replace encrypted file: %v", err)
	}
	if _, err := readDocument(path); !errors.Is(err, errFileProtected) {
		t.Fatalf("ordinary read parser did not exclude encrypted file: %v", err)
	}
	check(s.ClickLabel("button:解锁"))
	m.protectedDialog.password.SetText("incorrect-password")
	check(s.ClickLabel("button:解锁"))
	check(s.WaitFor(func(app.Snapshot) bool {
		return m.protectedDialog != nil && m.protectedDialog.problem != ""
	}, 8*time.Second))
	if tab.protection.pane != nil {
		t.Fatal("incorrect password unlocked the file")
	}
	m.protectedDialog.password.SetText(password)
	check(s.ClickLabel("button:解锁"))
	finish()
	if tab.protection.pane.text.CommittedString() != private+"\n" || tab.source.text.String() != "" || aiTextTab(tab) {
		t.Fatal("unlocked text was missing or reachable by ordinary editor pipelines")
	}
	check(s.ClickLabel("textfield:加密文件内容"))
	editor := tab.protection.pane.text
	editor.SetSelection(text.Range{End: editor.RuneCount()})
	check(s.Frame())
	check(s.Type(edited))
	check(s.Keys(testPrimaryKeys("Ctrl+S")))
	if tab.protection.pane.text.CommittedString() != edited || tab.modified() {
		t.Fatal("native typing and Ctrl+S did not save the protected buffer")
	}
	current := read(path)
	if bytes.Equal(current, first) || !hasProtectedMagic(current) || bytes.Contains(current, []byte(edited)) {
		t.Fatal("protected editing did not produce fresh ciphertext")
	}
	copyPath := filepath.Join(t.TempDir(), "copied.txt")
	check(writeNewProtectedFile(copyPath, current))
	if err := writeNewProtectedFile(copyPath, first); err == nil {
		t.Fatal("encrypted copy was allowed to overwrite another file")
	}
	copied, err := readEditorFile(copyPath, "")
	check(err)
	if !copied.protected {
		t.Fatal("a copied encrypted file did not reopen locked")
	}
	tab.protection.pane.replace(recovery)
	check(s.Frame())
	check(os.Remove(path))
	tab.protection.deadline = time.Now().Add(-time.Second)
	check(s.Frame())
	if tab.protection.pane != nil {
		t.Fatal("idle timer did not lock the file")
	}
	draftFile := protectedDraftPath(m.dataDirectory, path)
	if raw := read(draftFile); !hasProtectedMagic(raw) || bytes.Contains(raw, []byte(recovery)) {
		t.Fatal("recovery draft exposed plaintext")
	}
	next := newEditorApp()
	next.dataDirectory = m.dataDirectory
	next.restoreSession(m.snapshotSession())
	reopened := next.active
	if reopened.protection == nil || reopened.protection.pane != nil {
		t.Fatal("session restore did not start locked")
	}
	check(os.WriteFile(path, current, 0600))
	key, err := deriveProtectedKey(context.Background(), current, []byte(password))
	check(err)
	check(next.unlockProtectedFile(reopened, key, current, false))
	if reopened.protection.pane.text.CommittedString() != recovery || !reopened.modified() {
		t.Fatal("encrypted draft did not restore the unsaved changes")
	}
	newHeader, err := newProtectedHeader()
	check(err)
	newKey, err := deriveProtectedKey(context.Background(), newHeader[:], []byte(nextPassword))
	check(err)
	check(next.finishFileProtection(&protectedFileDialog{tab: reopened, action: "password", disk: current}, newKey))
	changed := read(path)
	if reopened.protection.pane != nil || bytes.Equal(changed, current) || bytes.Contains(changed, []byte(recovery)) {
		t.Fatal("changing password did not leave the file locked and reencrypted")
	}
	bad, err := deriveProtectedKey(context.Background(), changed, []byte(password))
	check(err)
	if _, _, _, err := bad.open(changed); err == nil {
		t.Fatal("old password decrypted the changed file")
	}
	tampered := bytes.Clone(changed)
	tampered[len(tampered)-1] ^= 1
	valid, err := deriveProtectedKey(context.Background(), changed, []byte(nextPassword))
	check(err)
	if _, _, _, err := valid.open(tampered); err == nil {
		t.Fatal("modified ciphertext passed authentication")
	}
	recoveredEdit := recovery + "-after-rotation"
	protectedDraft, err := valid.seal([]byte(recoveredEdit), utf8Encoding, sha256.Sum256(changed))
	check(err)
	check(writeProtectedDraft(draftFile, protectedDraft))
	clear(valid.key[:])
	s.Close()
	s = openTestSession(t, next)
	m = next
	check(s.RightClickLabel("button:notes.txt"))
	check(s.ClickLabel("menuitem:移除文件加密…"))
	m.protectedDialog.password.SetText(nextPassword)
	m.protectedDialog.confirm.SetText(password)
	check(s.ClickLabel("button:移除加密"))
	if !s.HasText("两次输入的密码不同") || !bytes.Equal(read(path), changed) {
		t.Fatal("mismatched confirmation modified the encrypted file")
	}
	m.protectedDialog.password.SetText(password)
	check(s.ClickLabel("button:移除加密"))
	check(s.WaitFor(func(app.Snapshot) bool {
		return m.protectedDialog.problem != ""
	}, 8*time.Second))
	if reopened.protection == nil || reopened.protection.pane != nil || !bytes.Equal(read(path), changed) {
		t.Fatal("a matching but incorrect password modified the encrypted file")
	}
	m.protectedDialog.password.SetText(nextPassword)
	m.protectedDialog.confirm.SetText(nextPassword)
	check(s.ClickLabel("button:移除加密"))
	finish()
	if reopened.protection != nil || string(read(path)) != recoveredEdit {
		t.Fatal("removing encryption did not preserve the newer encrypted draft")
	}
	if _, err := os.Stat(draftFile); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the converted draft was not removed: %v", err)
	}
}

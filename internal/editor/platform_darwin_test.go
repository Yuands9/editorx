package editor

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func TestMacEncryptionPurgesAliasHistoryAndSessions(t *testing.T) {
	m := newEditorApp()
	m.dataDirectory = t.TempDir()
	root := t.TempDir()
	path := filepath.Join(root, "Notes.txt")
	aliasDirectory := filepath.Join(root, "alias")
	alias := filepath.Join(aliasDirectory, "Notes.txt")
	const private = "plaintext recorded under an alias"
	if err := os.WriteFile(path, []byte(private), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(root, aliasDirectory); err != nil {
		t.Fatal(err)
	}
	history := m.documentHistory()
	draft, _, err := history.stage(context.Background(), alias, time.Now().Add(-time.Hour))
	if err != nil || draft == nil {
		t.Fatal(draft, err)
	}
	if err := history.commit(draft); err != nil {
		t.Fatal(err)
	}
	file, err := readEditorFile(path, "")
	if err != nil {
		t.Fatal(err)
	}
	tab := m.openLoadedFile(file)
	if m.tabAtPath(alias) != tab || !m.savePathInUse(&editorTab{}, alias) {
		t.Error("a second tab could overwrite the open file through an alias")
	}
	stale := tab.doc
	stale.diskHash = [32]byte{}
	if _, err := stale.checkDisk(context.Background(), alias); !errors.Is(err, errDocumentChanged) {
		t.Error("save through an alias skipped the external-change check", err)
	}
	state := savedSession{Version: editorSessionVersion, Windows: []windowSession{m.snapshotSession()}}
	state.Windows[0].Tabs[0].Path = alias
	state.Windows[0].Tabs[0].Saved = private
	data, err := json.Marshal(state)
	if err != nil {
		t.Fatal(err)
	}
	session := filepath.Join(m.dataDirectory, "session.json")
	if err := os.WriteFile(session, data, 0600); err != nil {
		t.Fatal(err)
	}
	header, err := newProtectedHeader()
	if err != nil {
		t.Fatal(err)
	}
	if err := m.encryptOpenFile(tab, &protectedKey{header: header}); err != nil {
		t.Fatal(err)
	}
	defer protectedSessionPaths.Delete(protectedPathID(path))
	if versions, err := history.versionsFor(localHistoryFileID(alias)); err != nil || len(versions) != 0 {
		t.Error("alias plaintext history survived", err)
	}
	if data, err := os.ReadFile(session); err != nil || bytes.Contains(data, []byte(private)) {
		t.Error("alias plaintext session survived", err)
	}
	if !registeredProtectedPath(alias) {
		t.Error("a queued session save could restore the plaintext")
	}
}

func TestMacSavePreservesFileMetadata(t *testing.T) {
	path := filepath.Join(t.TempDir(), "note.txt")
	if err := os.WriteFile(path, []byte("before"), 0640); err != nil {
		t.Fatal(err)
	}
	run := func(name string, args ...string) []byte {
		t.Helper()
		out, err := exec.Command(name, args...).CombinedOutput()
		if err != nil {
			t.Fatalf("%s: %s (%v)", name, out, err)
		}
		return out
	}
	tag := "com.apple.metadata:_kMDItemUserTags"
	before, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	gid := int(before.Sys().(*syscall.Stat_t).Gid)
	groups, err := os.Getgroups()
	if err != nil {
		t.Fatal(err)
	}
	for _, group := range groups {
		if group != gid && os.Chown(path, -1, group) == nil {
			gid = group
			break
		}
	}
	run("/usr/bin/xattr", "-w", tag, "<array><string>Project</string></array>", path)
	run("/bin/chmod", "+a", "everyone deny execute", path)
	fork := filepath.Join(path, "..namedfork", "rsrc")
	if err := os.WriteFile(fork, []byte("resource"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := verifyProtectedFileLinks(path); err == nil {
		t.Error("encryption would leave the resource fork in plaintext")
	}
	if err := writeFile(path, []byte("after")); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "after" {
		t.Fatal(string(data), err)
	}
	if data, err := os.ReadFile(fork); err != nil || string(data) != "resource" {
		t.Error("resource fork:", string(data), err)
	}
	if !bytes.Contains(run("/bin/ls", "-le", path), []byte("deny execute")) {
		t.Error("ACL lost")
	}
	if !bytes.Contains(run("/usr/bin/xattr", "-p", tag, path), []byte("Project")) {
		t.Error("Finder tag lost")
	}
	after, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	stat := after.Sys().(*syscall.Stat_t)
	if stat.Uid != before.Sys().(*syscall.Stat_t).Uid || int(stat.Gid) != gid || after.Mode() != before.Mode() {
		t.Error("owner, group or mode changed")
	}
	run("/bin/chmod", "+a", "everyone deny write", path)
	if err := writeFile(path, []byte("forbidden")); err == nil {
		t.Error("replaced a file with a write-denying ACL")
	}
}

func TestMacDataMigrationRejectsNestedDirectoryWithDifferentCase(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "Data")
	if err := os.MkdirAll(filepath.Join(source, "destination"), 0700); err != nil {
		t.Fatal(err)
	}
	nested := filepath.Join(root, "DATA", "destination")
	if _, err := os.Stat(nested); errors.Is(err, os.ErrNotExist) {
		t.Skip("case-sensitive filesystem")
	}
	if dest, err := editorDataDestination(source, nested); err == nil {
		t.Fatalf("migration would stage files inside its source: %s", dest)
	}
}

func TestMacSavePreservesExecutableAndSymlink(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "script.sh")
	if err := os.WriteFile(path, []byte("before"), 0755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "alias")
	if err := os.Symlink(path, link); err != nil {
		t.Fatal(err)
	}
	if err := writeFile(link, []byte("after")); err != nil {
		t.Fatal(err)
	}
	stat, err := os.Stat(path)
	if err != nil || stat.Mode().Perm() != 0755 {
		t.Fatal(stat, err)
	}
	if target, err := os.Readlink(link); err != nil || target != path {
		t.Fatal(target, err)
	}
	target := filepath.Join(dir, "target")
	if err := os.WriteFile(target, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := renameExclusive(path, target); !errors.Is(err, syscall.EEXIST) {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(target); err != nil || string(data) != "keep" {
		t.Fatal(string(data), err)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "after" {
		t.Fatal(string(data), err)
	}
	hardlink := filepath.Join(dir, "hardlink")
	if err := os.Link(path, hardlink); err != nil {
		t.Fatal(err)
	}
	if err := writeFile(path, []byte("detached")); err == nil {
		t.Fatal("silently detached a hard link")
	}
	for _, name := range []string{hardlink, path} {
		if data, err := os.ReadFile(name); err != nil || string(data) != "after" {
			t.Fatal(string(data), err)
		}
	}
}

func TestMacForwardsToLockedDataDirectory(t *testing.T) {
	dir := t.TempDir()
	release, err := claimEditorInstance(dir, nil)
	if err != nil || release == nil {
		t.Fatal(err)
	}
	defer release()
	received := make(chan []string, 1)
	stop, _, err := listenForEditorActivation(dir, func(paths []string) bool { received <- paths; return true }, func() {})
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	second, err := claimEditorInstance(dir, []string{"测试.txt"})
	if err != nil || second != nil {
		t.Fatal("expected to forward launch", err)
	}
	absolute, err := filepath.Abs("测试.txt")
	if err != nil {
		t.Fatal(err)
	}
	select {
	case paths := <-received:
		if len(paths) != 1 || paths[0] != absolute {
			t.Fatal(paths)
		}
	case <-time.After(time.Second):
		t.Fatal("second launch was not delivered")
	}
}

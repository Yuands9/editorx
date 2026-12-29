package editor

import (
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
)

func recoverySafetyFixture(t *testing.T, tabs ...tabSession) *editorApp {
	t.Helper()
	store, err := openSessionStore(t.TempDir())
	workflowCheck(t, err)
	m := newEditorApp()
	store.attach(m)
	store.damagedTabs = tabs
	workflowCheck(t, store.save())
	return m
}

func TestRecoveryExportsCompleteThroughFileDialog(t *testing.T) {
	const draft = "恢复正文\n"
	for _, choice := range []struct{ action, name string }{
		{"另存恢复正文", "draft.md"},
		{"导出恢复 ZIP", "draft.zip"},
	} {
		t.Run(choice.name, func(t *testing.T) {
			m := recoverySafetyFixture(t, tabSession{Name: "original.md", EOL: "LF", Source: paneSession{Content: draft}})
			m.openRecoveryCenter()
			s := openTestSession(t, m)
			state := &m.appSettings.history.overview
			workflowCheck(t, s.Resize(900, 560))
			workflowCheck(t, s.WaitFor(func(app.Snapshot) bool {
				return state.request == nil && len(state.recoveries) == 1
			}, 3*time.Second))
			target := filepath.Join(t.TempDir(), choice.name)
			workflowCheck(t, s.Driver().QueueSaveFile(target, nil))
			workflowCheck(t, s.ClickLabel("button:更多"))
			workflowCheck(t, s.ClickLabel("menuitem:"+choice.action))
			workflowCheck(t, s.WaitFor(func(app.Snapshot) bool {
				return state.exportRecovery == nil && (state.notice != "" || state.problem != "")
			}, 3*time.Second))
			if state.problem != "" || state.notice != uiText("已导出恢复记录") {
				t.Fatalf("recovery export status: notice=%q, problem=%q", state.notice, state.problem)
			}
			if choice.name == "draft.zip" {
				if value := archivedRecoveryBody(t, target, "draft.txt"); string(value) != draft {
					t.Fatalf("archived draft = %q", value)
				}
				return
			}
			value, err := os.ReadFile(target)
			workflowCheck(t, err)
			if string(value) != draft {
				t.Fatalf("exported draft = %q", value)
			}
		})
	}
}

func TestRecoveryExportsProtectOriginalAndRecoveryDirectory(t *testing.T) {
	dir := t.TempDir()
	original := filepath.Join(dir, "original.md")
	const originalText = "original contents"
	workflowCheck(t, os.WriteFile(original, []byte(originalText), 0600))
	m := recoverySafetyFixture(t, tabSession{Name: "original.md", Path: original, Source: paneSession{Content: "draft"}})
	scan, err := scanEditorStorageDirectory(context.Background(), m.store.directory, false, "")
	workflowCheck(t, err)
	if len(scan.recoveries) != 1 {
		t.Fatalf("found %d recovery records", len(scan.recoveries))
	}
	record := scan.recoveries[0]
	checkRefused := func(t *testing.T, destination string) {
		t.Helper()
		if record.export(destination) == nil || record.exportText(context.Background(), destination) == nil {
			t.Fatalf("export accepted %s", destination)
		}
	}
	checkRefused(t, original)
	checkRefused(t, filepath.Join(filepath.Dir(record.path), "new-export.zip"))
	t.Run("hard-link", func(t *testing.T) {
		alias := filepath.Join(dir, "alias.md")
		if err := os.Link(original, alias); err != nil {
			t.Skip(err)
		}
		checkRefused(t, alias)
	})
	t.Run("linked-directory", func(t *testing.T) {
		alias := filepath.Join(dir, "recovery-link")
		if err := os.Symlink(filepath.Dir(record.path), alias); err != nil {
			t.Skip(err)
		}
		checkRefused(t, filepath.Join(alias, "new-export.zip"))
	})
	workflowCheck(t, os.WriteFile(record.path, []byte("{invalid"), 0600))
	scan, err = scanEditorStorageDirectory(context.Background(), m.store.directory, false, "")
	workflowCheck(t, err)
	if len(scan.recoveries) != 1 || !scan.recoveries[0].damaged || scan.recoveries[0].export(original) == nil {
		t.Fatal("raw ZIP export did not protect the original path from the damaged receipt")
	}
	value, err := os.ReadFile(original)
	workflowCheck(t, err)
	if string(value) != originalText {
		t.Fatalf("original changed: %q", value)
	}
}

func TestRecoveryCenterSeparatesCorruptCompressedDrafts(t *testing.T) {
	value := strings.Repeat("draft", sessionTextThreshold/5+1)
	encode := func(text string) []byte {
		var data bytes.Buffer
		writer := gzip.NewWriter(&data)
		_, err := io.WriteString(writer, text)
		workflowCheck(t, err)
		workflowCheck(t, writer.Close())
		return data.Bytes()
	}
	type sample struct {
		name string
		body []byte
	}
	samples := []sample{
		{"healthy.md", encode(value)},
		{"bad-gzip.md", []byte("invalid gzip header")},
		{"bad-digest.md", encode("!" + value[1:])},
		{"bad-size.md", encode(value[:len(value)-1])},
	}
	var tabs []tabSession
	for _, sample := range samples {
		path := filepath.Join(t.TempDir(), sample.name)
		ref := &sessionTextRef{Size: len(value), Digest: fmt.Sprintf("%x", sha256.Sum256([]byte(value)))}
		tabs = append(tabs, tabSession{Name: sample.name, Path: path, SourceText: ref})
	}
	m := recoverySafetyFixture(t, tabs...)
	folder := filepath.Join(m.store.directory, "session.json"+sessionTextSuffix)
	for i, tab := range tabs {
		workflowCheck(t, os.WriteFile(filepath.Join(folder, tab.SourceText.filename(tab.Path)), samples[i].body, 0600))
	}
	m.openRecoveryCenter()
	s := openTestSession(t, m)
	state := &m.appSettings.history.overview
	workflowCheck(t, s.Resize(900, 560))
	workflowCheck(t, s.WaitFor(func(app.Snapshot) bool {
		return state.request == nil && len(state.recoveries) == len(samples)
	}, 3*time.Second))
	if !s.HasText("0 个正在编辑的草稿 · 1 条可用记录 · 3 条异常记录") {
		t.Fatal("corrupt compressed drafts appeared as available")
	}
	for _, record := range state.recoveries {
		if record.damaged || record.unavailableText != (filepath.Base(record.label) != "healthy.md") {
			t.Fatalf("wrong classification for %s", record.label)
		}
		if filepath.Base(record.label) == "bad-gzip.md" {
			target := filepath.Join(t.TempDir(), "corrupt.zip")
			workflowCheck(t, record.export(target))
			filename := tabs[1].SourceText.filename(tabs[1].Path)
			if body := archivedRecoveryBody(t, target, filename); !bytes.Equal(body, samples[1].body) {
				t.Fatalf("corrupt body was not retained: %q", body)
			}
		}
	}
	state.recoveryFilter = "ready"
	workflowCheck(t, s.Frame())
	if !s.HasText("healthy.md") || s.HasText("bad-gzip.md") || s.HasText("bad-digest.md") || s.HasText("bad-size.md") {
		t.Fatal("ready filter did not isolate the intact record")
	}
}

func archivedRecoveryBody(t *testing.T, archive, name string) []byte {
	t.Helper()
	reader, err := zip.OpenReader(archive)
	workflowCheck(t, err)
	defer reader.Close()
	input, err := reader.Open(name)
	workflowCheck(t, err)
	defer input.Close()
	value, err := io.ReadAll(input)
	workflowCheck(t, err)
	return value
}

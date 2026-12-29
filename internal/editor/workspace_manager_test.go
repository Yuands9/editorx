package editor

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
)

func TestTabManagerMovesOnlyCheckedVisibleTabs(t *testing.T) {
	m := newEditorApp()
	first := m.addTab(document{saved: "one", eol: "LF"}, "alpha.txt")
	second := m.addTab(document{saved: "two", eol: "LF"}, "beta.txt")
	current := m.addTab(document{saved: "current", eol: "LF"}, "current.txt")
	s := openTestSession(t, m)
	workflowCheck(t, s.Resize(900, 560))
	workflowCheck(t, s.Keys(testPrimaryKeys("ctrl+alt+p")))
	workflowCheck(t, s.ClickLabel("checkbox:选择标签 alpha.txt"))
	workflowCheck(t, s.ClickLabel("checkbox:选择标签 beta.txt"))
	if len(m.palette.tabSelection) != 2 || m.active != current {
		t.Fatal("checking a row changed the active tab or lost the selection")
	}
	m.palette.query.SetText("alpha")
	workflowCheck(t, s.Frame())
	workflowCheck(t, s.ClickLabel("新建分组"))
	if first.group == nil || second.group != nil || current.group != nil || !m.palette.tabSelection[second.id] {
		t.Fatal("moving to a new group touched a filtered-out row")
	}
	m.palette.query.SetText("")
	m.palette.tabMoveGroup = first.group.ID
	workflowCheck(t, s.Frame())
	workflowCheck(t, s.ClickLabel("移动勾选项"))
	if first.group != second.group || m.active != current {
		t.Fatal("selected tabs were not moved into the same group")
	}
	if preview := os.Getenv("VIVA_PREVIEW_DIR"); preview != "" {
		workflowCheck(t, s.Screenshot(filepath.Join(preview, "tab-manager.png")))
	}
}

func TestTabManagerReconfirmsWhenCloseScopeChanges(t *testing.T) {
	m := newEditorApp()
	root := t.TempDir()
	addTab := func(name string) *editorTab {
		return m.addTab(document{path: filepath.Join(root, name), saved: name, eol: "LF"}, name)
	}
	first := addTab("target-zzzzzzzzzz.txt")
	second := addTab("second.txt")
	current := addTab("current.txt")
	s := openTestSession(t, m)
	workflowCheck(t, s.Keys(testPrimaryKeys("ctrl+alt+p")))
	state := m.palette
	state.query.SetText("zzzzzzzzzz")
	workflowCheck(t, s.Frame())
	workflowCheck(t, s.ClickLabel("关闭已保存…"))
	if len(state.closeSavedTargets) != 1 || state.closeSavedTargets[0] != first {
		t.Fatal("confirmation did not capture the filtered target")
	}
	state.query.SetText("")
	workflowCheck(t, s.Frame())
	if len(state.closeSavedTargets) != 0 || len(m.tabs) != 3 {
		t.Fatal("widening the search did not revoke the original confirmation")
	}
	workflowCheck(t, s.ClickLabel("关闭已保存…"))
	if len(state.closeSavedTargets) != 2 {
		t.Fatal("new confirmation did not reflect the wider filter")
	}
	second.source.replace("unsaved changes during confirmation")
	workflowCheck(t, s.Frame())
	if len(state.closeSavedTargets) != 0 {
		t.Fatal("changing the eligible targets did not revoke confirmation")
	}
	workflowCheck(t, s.ClickLabel("关闭已保存…"))
	workflowCheck(t, s.ClickLabel("确认关闭已保存标签"))
	if m.hasTab(first) || !m.hasTab(second) || m.active != current {
		t.Fatal("closing affected tabs outside the confirmed scope")
	}
}

func TestWorkspaceManagerKeepsIdentityAndActualSplit(t *testing.T) {
	dir := t.TempDir()
	store, err := openSessionStore(dir)
	workflowCheck(t, err)
	m := newEditorApp()
	store.attach(m)
	left, right := filepath.Join(dir, "left.txt"), filepath.Join(dir, "right.txt")
	workflowCheck(t, os.WriteFile(left, []byte("left on disk"), 0600))
	workflowCheck(t, os.WriteFile(right, []byte("right on disk"), 0600))
	m.load(left)
	m.load(right)
	m.openEditorSplit(m.tabAtPath(left))
	m.editorSplit.divider.Pos = 390
	m.activate(m.tabAtPath(right))
	m.active.source.replace("patient unsaved draft")
	saved := m.workspaceSnapshot("初版")
	workflowCheck(t, m.writeNamedWorkspaces([]namedWorkspace{saved}))
	m.openNamedWorkspaces()
	dialog := m.workspaces
	dialog.editKey = saved.key()
	dialog.name.SetText("常用工作区")
	m.applyWorkspaceEdit(dialog, "rename")
	if len(dialog.items) != 1 || dialog.items[0].Name != "常用工作区" || dialog.items[0].key() != saved.key() {
		t.Fatal("rename changed the workspace identity")
	}
	dialog.editKey = saved.key()
	m.editorSplit.divider.Pos = 410
	m.applyWorkspaceEdit(dialog, "update")
	plan, err := prepareWorkspaceOpen(context.Background(), dialog.items[0])
	workflowCheck(t, err)
	restored := newEditorApp()
	workflowCheck(t, restored.restoreNamedWorkspace(plan.item))
	if len(plan.missing) != 0 || restored.editorSplit == nil || restored.editorSplit.left.doc.path != left ||
		restored.editorSplit.right.doc.path != right || restored.editorSplit.divider.Pos != 410 ||
		restored.active.doc.path != right || restored.active.source.text.CommittedString() != "right on disk" ||
		m.active.source.text.CommittedString() != "patient unsaved draft" {
		t.Fatal("workspace update did not preserve the split or left unsaved data in the snapshot")
	}
	workflowCheck(t, os.Remove(right))
	plan, err = prepareWorkspaceOpen(context.Background(), dialog.items[0])
	workflowCheck(t, err)
	if len(plan.missing) != 1 || plan.missing[0] != right || len(plan.item.State.Tabs) != 1 || len(dialog.items[0].State.Tabs) != 2 {
		t.Fatal("path check changed the saved snapshot or hid a missing file")
	}
}

func TestRecoveryCenterFiltersAndExportsWithoutOverwritingOriginal(t *testing.T) {
	dir := t.TempDir()
	store, err := openSessionStore(dir)
	workflowCheck(t, err)
	m := newEditorApp()
	store.attach(m)
	path := filepath.Join(dir, "原文.md")
	workflowCheck(t, os.WriteFile(path, []byte("原文件"), 0600))
	m.addTab(document{eol: "LF"}, "在编辑的草稿.md").source.replace("still editing")
	store.damagedTabs = []tabSession{
		{Name: "原文.md", Path: path, Source: paneSession{Content: "恢复的草稿正文"}, EOL: "LF"},
		{Name: "缺失.md", SourceText: &sessionTextRef{Digest: strings.Repeat("a", 64), Size: 1 << 18}},
	}
	m.openRecoveryCenter()
	s := openTestSession(t, m)
	workflowCheck(t, s.Resize(900, 560))
	state := &m.appSettings.history.overview
	workflowCheck(t, s.WaitFor(func(app.Snapshot) bool { return state.request == nil && state.ready }, 3*time.Second))
	if !s.HasText("在编辑的草稿.md") || !s.HasText("1 个正在编辑的草稿 · 1 条可用记录 · 1 条异常记录") {
		t.Fatal("recovery center did not show live drafts and separate missing records")
	}
	var available recoveryRecord
	for _, record := range state.recoveries {
		if !record.unavailableText {
			available = record
		}
	}
	target := filepath.Join(dir, "恢复副本.md")
	workflowCheck(t, available.exportText(context.Background(), target))
	if available.exportText(context.Background(), path) == nil {
		t.Fatal("export accepted the original file as the destination")
	}
	for name, want := range map[string]string{target: "恢复的草稿正文", path: "原文件"} {
		content, err := os.ReadFile(name)
		workflowCheck(t, err)
		if string(content) != want {
			t.Fatal("recovery export changed the original or the reported draft")
		}
	}
	state.recoveryFilter = "problem"
	workflowCheck(t, s.Frame())
	if !s.HasText("缺失.md") || s.HasText("在编辑的草稿.md") {
		t.Fatal("abnormal-only filter did not isolate the missing body")
	}
	if preview := os.Getenv("VIVA_PREVIEW_DIR"); preview != "" {
		workflowCheck(t, s.Screenshot(filepath.Join(preview, "recovery-center.png")))
	}
}

func TestNativeNamedWorkspaceWindow(t *testing.T) {
	if os.Getenv("VIVA_NATIVE_SMOKE") != "1" {
		t.Skip("native workspace check is opt-in")
	}
	root := t.TempDir()
	store, err := openSessionStore(filepath.Join(root, "data"))
	workflowCheck(t, err)
	preferences, err := readApplicationPreferences(store.directory)
	workflowCheck(t, err)
	m := newEditorApp()
	store.attach(m)
	desktop := &editorDesktop{store: store, preferences: preferences}
	desktop.configureWindow(m)
	left, right := filepath.Join(root, "left.txt"), filepath.Join(root, "right.txt")
	workflowCheck(t, os.WriteFile(left, []byte("left"), 0600))
	workflowCheck(t, os.WriteFile(right, []byte("right"), 0600))
	m.load(left)
	m.load(right)
	m.openEditorSplit(m.tabAtPath(left))
	m.editorSplit.divider.Pos = 360
	m.activate(m.tabAtPath(right))
	m.active.source.replace("retained unsaved draft")
	item := m.workspaceSnapshot("native")
	var failure error
	err = runNativeTestApplication(func(application *app.Application) error {
		desktop.application = application
		if err := openEditorWindow(application, m); err != nil {
			return err
		}
		application.Post(func() {
			defer application.Quit()
			m.openNamedWorkspace(item)
			if len(store.windows) != 2 {
				failure = fmt.Errorf("expected a separate workspace window, got %d windows", len(store.windows))
				return
			}
			next := store.windows[1]
			m.openNamedWorkspace(item)
			if next.nativeWindow == nil || next.nativeWindow == m.nativeWindow || len(store.windows) != 2 ||
				next.editorSplit == nil || next.editorSplit.right.doc.path != right ||
				next.snapshotSession().NamedWorkspaceID != item.key() || m.active.source.text.String() != "retained unsaved draft" {
				failure = fmt.Errorf("workspace did not restore and reuse its window independently of the draft")
			}
		})
		return nil
	})
	workflowCheck(t, err)
	workflowCheck(t, failure)
}

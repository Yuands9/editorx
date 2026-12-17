package editor

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

func TestIDEProjectHistoryAndTree(t *testing.T) {
	directory := t.TempDir()
	cache := filepath.Join(directory, "cache")
	t.Setenv("EDITORX_INDEX_CACHE", cache)
	project := filepath.Join(directory, "workspace")
	for _, folder := range []string{"src", "test", "resources", ".private"} {
		if err := os.MkdirAll(filepath.Join(project, folder), 0700); err != nil {
			t.Fatal(err)
		}
	}
	for _, file := range []string{".env", "hidden.txt", "src/Main.java", "test/MainTest.java", "resources/app.yml"} {
		if err := os.WriteFile(filepath.Join(project, file), []byte("sample"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := markFixtureHidden(filepath.Join(project, "hidden.txt")); err != nil {
		t.Fatal(err)
	}
	store, err := openWindowSessionStore(context.Background(), filepath.Join(directory, "data"), ideSessionFile)
	if err != nil {
		t.Fatal(err)
	}
	m := newIDEEditorApp()
	store.attach(m)
	m.desktop = &editorDesktop{}
	m.chooseProjectWindow(project)
	m.desktop = nil
	if len(m.ide.openProjects) != 0 || m.currentToolbarProject() != project {
		t.Fatal("first project should open in place")
	}
	s := openTestSession(t, m)
	waitProjectLoads(t, m, s)
	if len(store.recentProjects) != 1 || store.recentProjects[0].Path != project {
		t.Fatal("opened project was not recorded")
	}
	if err := s.WaitFor(func(app.Snapshot) bool {
		return m.ide.java.index != nil && m.ide.java.warm == nil
	}, 5*time.Second); err != nil {
		t.Fatal("project opening did not schedule a background index", err)
	}
	if err := s.WaitFor(func(app.Snapshot) bool {
		_, statErr := os.Stat(javaIndexCachePath(cache, project))
		return statErr == nil && m.ide.java.cacheJob == nil && m.ide.java.cacheNext == nil
	}, 5*time.Second); err != nil {
		t.Fatal("automatic indexing did not persist to the external cache", err)
	}
	if _, err := os.Stat(javaIndexCachePath(store.directory, project)); !os.IsNotExist(err) {
		t.Fatal("project index was written to application data", err)
	}
	for _, hidden := range []string{".private", ".env", "hidden.txt"} {
		if s.HasText(hidden) || slices.ContainsFunc(m.workspace.rows, func(row fileRow) bool { return row.label == hidden }) {
			t.Fatalf("hidden item is visible: %s", hidden)
		}
	}
	for _, want := range []struct {
		name string
		kind projectFolderKind
	}{{"src", sourceProjectFolder}, {"test", testProjectFolder}, {"resources", resourceProjectFolder}} {
		node := m.workspace.findNode(filepath.Join(project, want.name))
		if node == nil || node.folderKind() != want.kind {
			t.Fatalf("missing folder type for %s", want.name)
		}
	}
	if err := s.ClickLabel("src"); err != nil {
		t.Fatal(err)
	}
	node := m.workspace.findNode(filepath.Join(project, "src"))
	if node.expanded {
		t.Fatal("single click expanded the directory")
	}
	if err := s.DoubleClickLabel("src"); err != nil {
		t.Fatal(err)
	}
	waitProjectLoads(t, m, s)
	if !node.expanded || !s.HasText("Main.java") {
		t.Fatal("double click did not expand directory")
	}
	m.removeProject(m.workspace.project(project))
	if m.ide.java.index != nil || m.ide.java.warm != nil {
		t.Fatal("closing the project retained its live index")
	}
	m.openIDERecentProjects()
	if err := s.Frame(); err != nil {
		t.Fatal(err)
	}
	if err := s.ClickLabel("button:置顶项目"); err != nil {
		t.Fatal(err)
	}
	if err := store.save(); err != nil {
		t.Fatal(err)
	}
	reopened, err := openWindowSessionStore(context.Background(), store.directory, ideSessionFile)
	if err != nil || len(reopened.recentProjects) != 1 || !reopened.recentProjects[0].Pinned {
		t.Fatalf("pin failed to persist: %v", err)
	}
	if err := s.ClickLabel("button:移除项目记录"); err != nil {
		t.Fatal(err)
	}
	if err := store.save(); err != nil {
		t.Fatal(err)
	}
	reopened, err = openWindowSessionStore(context.Background(), store.directory, ideSessionFile)
	if err != nil || len(reopened.recentProjects) != 0 {
		t.Fatalf("removed project history returned after reopening: %v", err)
	}
	if _, err := os.Stat(project); err != nil {
		t.Fatal("removing a history entry affected the project", err)
	}
}

func TestProjectTreeOpenModeAndHiddenVisibility(t *testing.T) {
	for _, ide := range []bool{false, true} {
		name := applicationName
		if ide {
			name = applicationIDEName
		}
		t.Run(name, func(t *testing.T) {
			root := filepath.Join(t.TempDir(), "project")
			for _, directory := range []string{"docs", ".private", "hidden-dir"} {
				if err := os.MkdirAll(filepath.Join(root, directory), 0700); err != nil {
					t.Fatal(err)
				}
			}
			for _, file := range []string{"docs/notes.txt", ".env", "hidden.txt"} {
				if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(file)), []byte("notes"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			for _, name := range []string{"hidden.txt", "hidden-dir"} {
				if err := markFixtureHidden(filepath.Join(root, name)); err != nil {
					t.Fatal(err)
				}
			}
			m := newEditorApp()
			if ide {
				m = newIDEEditorApp()
			}
			m.dataDirectory = t.TempDir()
			m.addProjects(root)
			s := openTestSession(t, m)
			waitProjectLoads(t, m, s)
			check := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			testHidden := func(want bool) {
				t.Helper()
				waitProjectLoads(t, m, s)
				for _, name := range []string{".private", ".env", "hidden-dir", "hidden.txt"} {
					if (m.workspace.findNode(filepath.Join(root, name)) != nil) != want {
						t.Fatalf("%s visibility did not change to %v", name, want)
					}
				}
			}
			testHidden(false)
			check(s.RightClickLabel("project"))
			check(s.ClickLabel("显示隐藏文件"))
			testHidden(true)
			for _, entry := range []struct {
				name  string
				color gfx.Color
			}{
				{".private", m.glassChromeSecondaryColor()},
				{"hidden-dir", m.glassChromeSecondaryColor()},
				{"docs", m.theme.Foreground},
			} {
				if !slices.ContainsFunc(s.Snapshot().Texts, func(label gfx.Text) bool {
					return label.Value == entry.name && label.Style.Color == entry.color
				}) {
					t.Fatalf("missing project tree label %q with color %v", entry.name, entry.color)
				}
			}

			check(s.ClickLabel("docs"))
			directory := m.workspace.findNode(filepath.Join(root, "docs"))
			at := slices.IndexFunc(m.workspace.rows, func(row fileRow) bool { return row.node == directory })
			if directory.expanded == ide || at < 0 || !m.workspace.state.Node(at).Selected {
				t.Fatal("single click did not select the row or used the wrong opening mode")
			}
			if ide {
				check(s.DoubleClickLabel("docs"))
			}
			waitProjectLoads(t, m, s)
			check(s.ClickLabel("notes.txt"))
			file := filepath.Join(root, "docs", "notes.txt")
			if (m.tabAtPath(file) != nil) == ide || m.workspace.selectedPath != file {
				t.Fatal("single click applied the wrong file action")
			}
			if ide {
				check(s.DoubleClickLabel("notes.txt"))
				if tab := m.tabAtPath(file); tab == nil || tab.projectPreview {
					t.Fatal("double click did not open the file as a regular tab")
				}
			}

			m.showSettings(settingsSidebar)
			check(s.Resize(1350, 1050))
			m.appSettings.query.SetText("显示隐藏文件")
			check(s.Frame())
			check(s.ClickLabel("button:打开 通用"))
			if m.appSettings.section != settingsGeneral {
				t.Fatal("project tree settings should be found under General")
			}
			sections := m.settingsSections()
			storage := slices.IndexFunc(sections, func(section settingSection) bool { return section.label == settingsStorage })
			if storage < 1 || sections[storage-1].label != settingsTodoXBall {
				t.Fatal("floating ball settings should immediately precede storage")
			}
			check(s.ClickLabel("switch:显示隐藏文件"))
			check(s.ClickLabel("combobox:项目树打开方式"))
			option := "双击打开"
			if ide {
				option = "单击打开"
			}
			check(s.ClickLabel("option:" + option))
			if m.sidebarPrefs.projectDoubleClick(ide) == ide {
				t.Fatal("the explicit open mode was not applied")
			}
			m.closeSettings()
			check(s.Frame())
			testHidden(false)
		})
	}
}

func TestProjectTreeKeepsConventionalDirectoriesSeparate(t *testing.T) {
	root := t.TempDir()
	for _, directory := range []string{"src/main/java/example/impl", "src/main/resources/config",
		"src/test/java/example/testsuite", "target/classes/generated", "ordinary/compact",
		"visible-parent/.hidden-child", ".hidden-parent/visible-child"} {
		if err := os.MkdirAll(filepath.Join(root, filepath.FromSlash(directory)), 0700); err != nil {
			t.Fatal(err)
		}
	}
	tree := newFolderTree()
	tree.showHidden = true
	tree.roots = []*fileNode{tree.newProject(root)}
	var walk func(*fileNode)
	walk = func(node *fileNode) {
		t.Helper()
		if err := tree.readChildren(node); err != nil {
			t.Fatal(err)
		}
		node.expanded = true
		for _, child := range node.children {
			walk(child)
		}
	}
	walk(tree.roots[0])
	tree.flatten()
	labels := make(map[string]bool)
	for _, row := range tree.rows {
		labels[row.label] = true
	}
	for _, label := range []string{"src", "main", "test", "target", "resources", "java", "ordinary.compact", "example.impl",
		"visible-parent", ".hidden-child", ".hidden-parent", "visible-child"} {
		if !labels[label] {
			t.Fatalf("missing directory row %q in %v", label, labels)
		}
	}
}

func TestEditorFileAppearanceReusesIcons(t *testing.T) {
	m := newEditorApp()
	names := []string{"notes.txt", "pom.xml", "application.yml", "file.properties", "Main.java", "README.md", "index.html", "App.tsx", "style.css"}
	if allocations := testing.AllocsPerRun(50, func() {
		for _, name := range names {
			m.fileAppearance(name)
		}
	}); allocations != 0 {
		t.Fatalf("file icon lookup allocated %.2f objects per pass", allocations)
	}
}

func TestIDEJavaDiskIndexLifecycle(t *testing.T) {
	root, files := javaSourceFixture(t)
	data, cache := t.TempDir(), t.TempDir()
	t.Setenv("EDITORX_INDEX_CACHE", cache)
	ctx := context.Background()
	source := files["web/Controller.java"]
	path := filepath.Join(root, "web", "Controller.java")
	caret := strings.Index(source, "service.fetch") + len("service.fe")
	build := func(previous *javaSourceIndex, drafts map[string]string) *javaSourceIndex {
		t.Helper()
		index, cacheErr, err := refreshIDEJavaIndex(ctx, ideIndexCacheDirectory(data), root, previous, drafts, nil)
		if err != nil || cacheErr != nil {
			t.Fatal(err, cacheErr)
		}
		return index
	}
	cold := build(nil, nil)
	cachePath := javaIndexCachePath(cache, root)
	initial, err := os.ReadFile(cachePath)
	if err != nil {
		t.Fatal(err)
	}
	uncompressed, err := unpackEditorAsset(initial)
	if err != nil {
		t.Fatal("new Java cache should be gzip-compressed", err)
	}
	if err := os.WriteFile(cachePath, uncompressed, 0600); err != nil {
		t.Fatal(err)
	}
	if index := loadJavaDiskIndex(ctx, cachePath, root); index != nil {
		t.Fatal("accepted an obsolete uncompressed Java cache")
	}
	build(nil, nil)
	warm := build(nil, nil)
	initial, err = os.ReadFile(cachePath)
	if err != nil || !bytes.HasPrefix(initial, []byte{0x1f, 0x8b}) {
		t.Fatal("obsolete cache was not rebuilt after reopening", err)
	}
	for _, index := range []*javaSourceIndex{cold, warm} {
		locations, err := index.navigate(ctx, path, source, caret, "implementation", nil)
		if err != nil || len(locations) != 1 || !strings.HasSuffix(lspURIPath(locations[0].URI), "ServiceImpl.java") || len(index.sourceRoutes()) != 2 {
			t.Fatalf("index failed to retain routes and navigation: %v %v", locations, err)
		}
	}
	draft := build(warm, map[string]string{warm.paths.key(path): strings.ReplaceAll(source, "Controller", "UnsavedController")})
	if len(draft.types["web.UnsavedController"]) != 1 {
		t.Fatal("navigation index ignored open edits")
	}
	stored, err := os.ReadFile(cachePath)
	if err != nil || string(stored) != string(initial) {
		t.Fatal("unsaved source overlay modified disk cache", err)
	}
	if err := os.WriteFile(path, []byte(source+"\nclass Added {}"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(root, "other", "Service.java")); err != nil {
		t.Fatal(err)
	}
	updated := build(nil, nil)
	if len(updated.types["web.Added"]) != 1 || len(updated.types["other.Service"]) != 0 {
		t.Fatal("index did not reconcile updated and removed files")
	}
	damaged, err := os.ReadFile(cachePath)
	if err != nil {
		t.Fatal(err)
	}
	damaged[len(damaged)-1] ^= 1
	if err := os.WriteFile(cachePath, damaged, 0600); err != nil {
		t.Fatal(err)
	}
	if index := loadJavaDiskIndex(ctx, cachePath, root); index != nil {
		t.Fatal("accepted Java cache with a damaged gzip trailer")
	}
	if index := build(nil, nil); len(index.types["web.Added"]) != 1 {
		t.Fatal("corrupt cache was not rebuilt")
	}

	otherPath := filepath.Join(cache, javaIndexDirectory, "other.gob")
	if err := os.WriteFile(otherPath, []byte("unreadable index"), 0600); err != nil {
		t.Fatal(err)
	}
	writeStorageFixture := func(path string, size int64) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, bytes.Repeat([]byte{'x'}, int(size)), 0600); err != nil {
			t.Fatal(err)
		}
	}
	const dataBytes, historyBytes, workspaceBytes, legacyBytes = 2 << 10, 7 << 10, 13 << 10, 23 << 10
	legacyPath := filepath.Join(data, javaIndexDirectory, "legacy.gob")
	writeStorageFixture(filepath.Join(data, "fixture.dat"), dataBytes)
	writeStorageFixture(filepath.Join(data, localHistoryDirectory, "fixture.gz"), historyBytes)
	writeStorageFixture(filepath.Join(cache, javaWorkspaceCacheDirectory, "session", "cache.dat"), workspaceBytes)
	writeStorageFixture(legacyPath, legacyBytes)
	unrelated := filepath.Join(cache, "other", "unrelated.dat")
	writeStorageFixture(unrelated, 100<<10)
	indexInfo, err := os.Stat(cachePath)
	if err != nil {
		t.Fatal(err)
	}
	indexBytes := legacyBytes + indexInfo.Size() + int64(len("unreadable index"))
	m := newIDEEditorApp()
	m.dataDirectory = data
	m.store = &sessionStore{recentProjects: []ideRecentProject{{Path: root}}}
	m.showSettings(settingsStorage)
	s := openTestSession(t, m)
	if err := s.WaitFor(func(app.Snapshot) bool { return m.appSettings.history.overview.ready }, 5*time.Second); err != nil {
		t.Fatal(err)
	}
	state := &m.appSettings.history.overview
	want := editorStorageUsage{data: dataBytes, history: historyBytes, indexes: indexBytes, ideCache: workspaceBytes}
	if len(state.indexes) != 3 || state.usage != want || s.HasText(root) || !s.HasText("Java 项目索引") || !s.HasText("IDE 缓存") ||
		!s.HasText(historySize(dataBytes+historyBytes+workspaceBytes+indexBytes)) {
		t.Fatalf("incorrect storage overview: usage = %+v, indexes = %+v", state.usage, state.indexes)
	}
	if preview := os.Getenv("VIVA_PREVIEW_DIR"); preview != "" {
		if err := s.Screenshot(filepath.Join(preview, "storage-overview-indexes.png")); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.ClickLabel("button:管理项目索引"); err != nil {
		t.Fatal(err)
	}
	if !s.HasText(root) || !s.HasText("其他索引") || s.HasText("other.gob") {
		t.Fatal("the index page did not group open, recent or other indexes")
	}
	if err := s.ClickLabel("button:清理索引"); err != nil {
		t.Fatal(err)
	}
	if err := s.WaitFor(func(app.Snapshot) bool { return state.request == nil && len(state.indexes) == 2 }, 5*time.Second); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(otherPath); err != nil {
		t.Fatal("clearing a project also cleared other indexes", err)
	}
	if err := s.ClickLabel("button:清理其他索引"); err != nil {
		t.Fatal(err)
	}
	if err := s.WaitFor(func(app.Snapshot) bool { return state.request == nil && len(state.indexes) == 0 }, 5*time.Second); err != nil {
		t.Fatal(err)
	}
	if err := s.ClickLabel("button:返回上一页"); err != nil || state.manageIndexes {
		t.Fatal("returning to storage overview failed", err)
	}
	if !s.HasText(historySize(dataBytes+historyBytes+workspaceBytes)) || state.usage.indexes != 0 {
		t.Fatal("index cleanup did not update total usage", state.usage)
	}
	for _, file := range []string{cachePath, legacyPath} {
		if _, err := os.Stat(file); !os.IsNotExist(err) {
			t.Fatal("index cache file was not removed", file, err)
		}
	}
	if _, err := os.Stat(unrelated); err != nil {
		t.Fatal("unrelated cache directory content was changed", err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal("clearing cache affected source", err)
	}
}

package editor

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
)

func TestIDEProjectToolsFollowSelectedWorkspace(t *testing.T) {
	root := t.TempDir()
	java, python, mixed := filepath.Join(root, "java"), filepath.Join(root, "python"), filepath.Join(root, "mixed")
	for _, fixture := range []string{
		filepath.Join(java, "module", "pom.xml"), filepath.Join(python, "pyproject.toml"),
		filepath.Join(mixed, "gradle", "build.gradle"), filepath.Join(mixed, "scripts", "tool.py"),
	} {
		if err := os.MkdirAll(filepath.Dir(fixture), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(fixture, []byte("fixture"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	m := newIDEEditorApp()
	m.addProjects(java, python, mixed)
	s := openTestSession(t, m)
	for _, test := range []struct {
		root         string
		java, python bool
	}{{java, true, false}, {python, false, true}, {mixed, true, true}} {
		m.focusToolbarProject(test.root)
		if err := s.Frame(); err != nil {
			t.Fatal(err)
		}
		if err := s.WaitFor(func(app.Snapshot) bool {
			return m.ide.projectType.root == test.root && m.ide.projectType.request == nil
		}, 4*time.Second); err != nil {
			t.Fatal(err)
		}
		if err := s.ClickLabel("button:主菜单"); err != nil {
			t.Fatal(err)
		}
		if err := s.ClickLabel("menuitem:代码"); err != nil {
			t.Fatal(err)
		}
		_, javaErr := s.Locate("menuitem:Java")
		_, pythonErr := s.Locate("menuitem:Python")
		if (javaErr == nil) != test.java || (pythonErr == nil) != test.python {
			t.Fatalf("%s has unexpected code actions: %v, %v", test.root, javaErr, pythonErr)
		}
		if err := s.Keys("Escape"); err != nil {
			t.Fatal(err)
		}
	}
	if m.ide.java.cancel != nil || m.ide.python.cancel != nil {
		t.Fatal("project detection started a language server")
	}
}

func TestIDEProjectOpenDialogAddsToCurrentWorkspace(t *testing.T) {
	root := t.TempDir()
	first, second := filepath.Join(root, "A"), filepath.Join(root, "B")
	for _, path := range []string{first, second} {
		if err := os.Mkdir(path, 0700); err != nil {
			t.Fatal(err)
		}
	}
	m := newIDEEditorApp()
	m.addProjects(first)
	m.desktop = &editorDesktop{}
	m.chooseProjectWindow(second)
	s := openTestSession(t, m)
	if _, err := s.Locate("button:在新窗口打开"); err != nil {
		t.Fatal(err)
	}
	if err := s.ClickLabel("button:在当前窗口添加"); err != nil {
		t.Fatal(err)
	}
	if m.workspace.project(first) == nil || m.workspace.project(second) == nil || m.currentToolbarProject() != second || len(m.ide.openProjects) != 0 {
		t.Fatal("choosing the current window did not add and select the project")
	}
}

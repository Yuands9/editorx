package editor

import (
	"os"
	"path/filepath"
	"testing"
)

func TestWorkbenchPanelMaximizeAndRestore(t *testing.T) {
	for _, tool := range []string{"translation", "project", "templates", "assistant", "git", "directory", "terminal", "ide-problems", "ide-terminal"} {
		t.Run(tool, func(t *testing.T) {
			m := newEditorApp()
			if tool == "ide-problems" || tool == "ide-terminal" {
				m = newIDEEditorApp()
			}
			m.dataDirectory = t.TempDir()
			m.addTab(document{saved: "test document", eol: "LF"}, "panels.txt")
			m.showFiles = tool == "project"
			session := openTestSession(t, m)
			check := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			check(session.Resize(1200, 760))
			switch tool {
			case "translation":
				m.translationEnabled = true
				check(session.Frame())
				check(session.ClickLabel("button:翻译"))
				m.translation.query.SetText("keep this draft")
				check(session.Frame())
			case "templates":
				m.openTemplatePicker("", false)
			case "assistant":
				m.ai.open = true
			case "git":
				m.showProjectGitPanel()
				m.tools.git.directory = m.dataDirectory
				m.tools.git.snapshot.root = m.dataDirectory
			case "directory":
				m.directorySearch = &directorySearchState{panelOpen: true}
			case "terminal":
				m.tools.terminalOpen = true
			case "ide-problems":
				check(session.ClickLabel("button:问题"))
			case "ide-terminal":
				m.showIDETool(ideTerminal)
			}
			check(session.Frame())
			before, err := session.Locate("textfield:代码编辑区")
			check(err)
			check(session.ClickLabel("button:全屏显示面板"))
			if _, err := session.Locate("textfield:代码编辑区"); err == nil {
				t.Fatal("the maximized panel should occupy the document area")
			}
			if dir := os.Getenv("VIVA_PREVIEW_DIR"); dir != "" {
				check(session.Screenshot(filepath.Join(dir, "maximized-"+tool+".png")))
			}
			if tool == "templates" {
				if _, err := session.Locate("button:创建草稿"); err != nil {
					t.Fatal("the maximized template list should show the selected template's actions", err)
				}
			}
			if tool == "translation" && !session.HasText("译文") {
				t.Fatal("the maximized translator is missing the result pane")
			}
			check(session.ClickLabel("button:还原面板大小"))
			after, err := session.Locate("textfield:代码编辑区")
			check(err)
			if before.Bounds != after.Bounds {
				t.Fatalf("the previous layout did not return: before %v, after %v", before.Bounds, after.Bounds)
			}
			if tool == "translation" {
				if m.translation.query.Text() != "keep this draft" {
					t.Fatal("maximizing or restoring the tool lost the draft")
				}
				check(session.ClickLabel("button:全屏显示面板"))
				check(session.ClickLabel("button:查找内容"))
				if m.maximizedPanel != panelNone || !m.active.search.open {
					t.Fatal("invoking document search should reveal it in the editor")
				}
			}
		})
	}
}

func TestCompanionModeSettingsControlLaunchEntrypoints(t *testing.T) {
	for _, test := range []struct {
		name, toggle, openLabel, defaultMode string
		ide                                  bool
	}{
		{"editor", "启用 IDE 模式", "打开 EditorX IDE", textOpenMode, false},
		{"ide", "启用编辑器模式", "打开 EditorX", ideOpenMode, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			m := newEditorApp()
			if test.ide {
				m = newIDEEditorApp()
			}
			m.dataDirectory = t.TempDir()
			desktop := &editorDesktop{store: &sessionStore{directory: m.dataDirectory}, preferences: defaultApplicationPreferences()}
			if !test.ide {
				desktop.preferences.OpenMode = ideOpenMode
			}
			desktop.store.windows = []*editorApp{m}
			m.desktop = desktop
			m.showFiles = false
			session := openTestSession(t, m)
			check := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			check(session.Resize(1250, 820))
			_, err := session.Locate("button:" + test.openLabel)
			check(err)
			check(session.ClickLabel("button:设置"))
			check(session.ClickLabel("button:通用"))
			_, err = session.Locate("button:" + test.openLabel)
			check(err)
			check(session.ClickLabel("switch:" + test.toggle))
			preferences, err := readApplicationPreferences(m.dataDirectory)
			check(err)
			if preferences.modeEnabled(!test.ide) || !preferences.modeEnabled(test.ide) || preferences.OpenMode != test.defaultMode {
				t.Fatalf("disabled mode still participates in startup: %+v", preferences)
			}
			check(session.ClickLabel("button:关闭设置页"))
			if _, err := session.Locate("button:" + test.openLabel); err == nil {
				t.Fatal("disabled mode still has a toolbar launch action")
			}
			check(session.ClickLabel("button:设置"))
			check(session.ClickLabel("button:通用"))
			check(session.ClickLabel("switch:" + test.toggle))
			check(session.ClickLabel("button:关闭设置页"))
			_, err = session.Locate("button:" + test.openLabel)
			check(err)
		})
	}
}

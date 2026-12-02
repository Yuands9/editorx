package editor

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
)

func TestTextWindowLeavesIDEWorkspaceDormant(t *testing.T) {
	dir := t.TempDir()
	project := filepath.Join(dir, "workspace")
	if err := os.MkdirAll(filepath.Join(project, ".git"), 0700); err != nil {
		t.Fatal(err)
	}
	m := newEditorApp()
	m.desktop = &editorDesktop{}
	m.addProjects(project)
	s := openTestSession(t, m)
	if _, err := s.Locate("button:打开 EditorX IDE"); err != nil {
		t.Fatal("text window should expose its IDE entry")
	}
	for _, hit := range s.Snapshot().Hits {
		switch hit.Label {
		case "切换项目", "Git 分支", "构建任务":
			t.Fatalf("text window exposes IDE control %s", hit.Label)
		}
	}
	if m.ide != nil || m.desktop.ide != nil || m.tools.repositories.scan != nil || len(m.tools.repositories.roots) != 0 {
		t.Fatal("opening a text folder started IDE services")
	}
	if output := os.Getenv("VIVA_PREVIEW_DIR"); output != "" {
		if err := s.Screenshot(filepath.Join(output, "text-editor-ide-entry.png")); err != nil {
			t.Fatal(err)
		}
	}
}

func TestWindowModeSwitchStaysCompact(t *testing.T) {
	for _, sample := range []struct {
		name, label string
		model       *editorApp
		language    menuLanguage
	}{
		{"editor", "打开 EditorX IDE", newEditorApp(), menuChinese},
		{"ide", "Open EditorX", newIDEEditorApp(), menuEnglish},
	} {
		t.Run(sample.name, func(t *testing.T) {
			m := sample.model
			m.menuLanguage = sample.language
			m.desktop = &editorDesktop{}
			m.newDocument()
			s := openTestSession(t, m)
			check := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			for _, width := range []int{1440, 690} {
				check(s.Resize(width, 620))
				button, err := s.Locate("button:" + sample.label)
				check(err)
				wantWidth := float32(30)
				if m.ide == nil {
					wantWidth = 52
					if !slices.Contains(s.Texts(), "IDE") {
						t.Fatal("open IDE button did not render its label")
					}
				}
				if bounds := button.Bounds; bounds.Width != wantWidth || bounds.Height != 30 || bounds.X < float32(width)*.5 || bounds.X+bounds.Width > float32(width) {
					t.Fatalf("mode switch at width %d: %v", width, bounds)
				}
			}
			check(s.ClickLabel("button:" + m.menuText("主菜单")))
			_, err := s.Locate("menuitem:" + sample.label)
			check(err)
			check(s.Keys("Escape"))
			if output := os.Getenv("VIVA_PREVIEW_DIR"); output != "" {
				check(s.Screenshot(filepath.Join(output, sample.name+"-compact-mode-switch.png")))
			}
		})
	}
}

func TestIDEBuildDiscoversAndRunsMavenWrapper(t *testing.T) {
	root := filepath.Join(t.TempDir(), "build fixture")
	worker := filepath.Join(root, "service")
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(os.MkdirAll(worker, 0700))
	check(os.WriteFile(filepath.Join(worker, "pom.xml"), []byte("<project/>"), 0600))
	check(os.WriteFile(filepath.Join(worker, toolName("mvnw.cmd")), []byte(fixtureScript("@echo off\r\necho wrapper-goal %*\r\necho wrapper-from-%CD%\r\nexit /b 0\r\n", `echo "wrapper-goal $*"; echo "wrapper-from-$PWD"`)), 0700))
	m := newIDEEditorApp()
	m.addProjects(root)
	s := openTestSession(t, m)
	check(s.Resize(900, 560))
	check(s.WaitFor(func(app.Snapshot) bool { return m.ide.projectType.found&ideProjectBuild != 0 }, 8*time.Second))
	check(s.ClickLabel("button:主菜单"))
	check(s.ClickLabel("menuitem:构建"))
	check(s.ClickLabel("menuitem:构建任务…"))
	state := &m.ide.build
	check(s.WaitFor(func(app.Snapshot) bool {
		return state.discovery == nil && state.selected.directory == worker
	}, 8*time.Second))
	check(s.ClickLabel("button:打包"))
	check(s.WaitFor(func(app.Snapshot) bool { return state.mavenActive != nil && state.mavenActive.run == nil }, 12*time.Second))
	result := state.mavenActive
	if result.status != "构建任务完成" || !strings.Contains(result.field.Text(), " package") || !strings.Contains(result.field.Text(), worker) {
		t.Fatalf("unexpected build result %q: %q", result.status, result.field.Text())
	}
	if output := os.Getenv("VIVA_PREVIEW_DIR"); output != "" {
		check(s.Screenshot(filepath.Join(output, "ide-build-panel.png")))
	}
	check(os.WriteFile(filepath.Join(worker, toolName("mvnw.cmd")), []byte(fixtureScript("@echo off\r\necho slow-wrapper-started\r\nping -n 30 127.0.0.1 >nul\r\n", "echo slow-wrapper-started; sleep 30")), 0700))
	buildGesture := m.sidebarPrefs
	buildGesture.BuildAction = "double"
	m.applySidebarPreferences(buildGesture)
	check(s.Frame())
	check(s.ClickLabel("button:构建任务"))
	check(s.ClickLabel("button:测试"))
	if len(state.mavenTabs) != 1 {
		t.Fatal("single click executed a build task in double-click mode")
	}
	check(s.DoubleClickLabel("button:测试"))
	result = state.mavenActive
	if err := s.WaitFor(func(app.Snapshot) bool {
		return result.run != nil && strings.Contains(result.field.Text(), "slow-wrapper-started")
	}, 8*time.Second); err != nil {
		t.Fatalf("waiting for the slow wrapper: %v, running=%t, status=%q, output=%q", err, result.run != nil, result.status, result.field.Text())
	}
	check(s.ClickLabel("button:停止构建"))
	check(s.WaitFor(func(app.Snapshot) bool { return result.run == nil }, 8*time.Second))
	if result.status != "构建任务已停止" {
		t.Fatalf("build cancellation returned %q", result.status)
	}
}

func TestIDEBuildBoundedOutputAndSeparatedSession(t *testing.T) {
	task := &ideBuildRun{}
	data := bytes.Repeat([]byte("o"), ideBuildOutputLimit+30)
	if wrote, err := task.Write(data); wrote != len(data) || err != nil {
		t.Fatalf("output writer reported %d, %v", wrote, err)
	}
	task.Write([]byte("end"))
	value, _, cut := task.snapshot(0, ideBuildOutputLimit)
	if !cut || len(value) != ideBuildOutputLimit || !strings.HasSuffix(value, "end") {
		t.Fatal("build output did not retain a bounded tail")
	}

	directory := t.TempDir()
	main, err := openSessionStore(directory)
	if err != nil {
		t.Fatal(err)
	}
	ideStore, err := openWindowSessionStore(context.Background(), directory, ideSessionFile)
	if err != nil {
		t.Fatal(err)
	}
	text, ide := newEditorApp(), newIDEEditorApp()
	main.attach(text)
	ideStore.attach(ide)
	main.windows = append(main.windows, ide)
	text.addTab(document{saved: "text-window"}, "text.txt")
	ide.addTab(document{saved: "ide-window"}, "code.txt")
	if err := main.save(); err != nil {
		t.Fatal(err)
	}
	if err := ideStore.save(); err != nil {
		t.Fatal(err)
	}
	for filename, wanted := range map[string]string{"session.json": "text-window", ideSessionFile: "ide-window"} {
		restored, err := openWindowSessionStore(context.Background(), directory, filename)
		if err != nil {
			t.Fatal(err)
		}
		if len(restored.windows) != 1 || restored.windows[0].active.source.text.String() != wanted {
			t.Fatalf("unexpected restored session in %s", filename)
		}
	}
}

func fixtureScript(windows, unix string) string {
	if runtime.GOOS == "windows" {
		return windows
	}
	return "#!/bin/sh\n" + unix + "\n"
}

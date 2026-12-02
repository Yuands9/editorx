package editor

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
)

func TestIDEFrontendWorkspaceAndSyntax(t *testing.T) {
	root := t.TempDir()
	vue, react := filepath.Join(root, "apps", "vue"), filepath.Join(root, "apps", "React 客户端")
	for _, directory := range []string{vue, react} {
		if err := os.MkdirAll(directory, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(directory, "package.json"), []byte(`{"scripts":{"dev":"vite","build":"vite build"}}`), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "pnpm-lock.yaml"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	manifest, err := readIDENodePackage(vue)
	if err != nil || ideNodePackageManager(vue, root, manifest) != "pnpm" {
		t.Fatal("workspace lockfile was not inherited", err)
	}
	manifest.PackageManager = "yarn@4.0.0"
	if ideNodePackageManager(vue, root, manifest) != "yarn" {
		t.Fatal("explicit packageManager did not override a parent lockfile")
	}
	kind, err := detectIDEProject(context.Background(), root)
	if err != nil || kind&ideProjectFrontend == 0 || kind&ideProjectBuild == 0 {
		t.Fatal("frontend workspace was not detected", kind, err)
	}
	targets, err := scanIDEBuildTargets(context.Background(), root, []string{root})
	for _, directory := range []string{vue, react} {
		if err != nil || !slices.Contains(targets, ideBuildTarget{directory, ideNodeTool}) {
			t.Fatal("nested frontend package was not found", directory, targets, err)
		}
	}
	workspace := filepath.Join(root, "client.code-workspace")
	config := fmt.Sprintf(`{
	  // Local folders
	  "folders": [{"path": "./apps/vue",}, /* Client */ {"uri": %q}, {"uri":"vscode-remote://ssh-remote+server/work"}],
	  "settings": {"note": "https://example.test/with/*literal*/"},
	}`, lspFileURI(react))
	if err := os.WriteFile(workspace, []byte(config), 0600); err != nil {
		t.Fatal(err)
	}
	m := newIDEEditorApp()
	m.dataDirectory = root
	s := openTestSession(t, m)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(s.ClickLabel("button:切换项目"))
	if _, err := s.Locate("menuitem:打开 VS Code 工作区…"); err == nil {
		t.Fatal("the project menu still has a VS Code-specific entry")
	}
	check(s.Keys("Escape"))
	check(s.Driver().QueueOpenFiles([]string{workspace}, nil))
	check(s.Keys(testPrimaryKeys("Ctrl+O")))
	check(s.Frame())
	if got := m.projectDirectories(); !slices.Equal(got, []string{vue, react}) || m.ide.build.run != nil {
		t.Fatal("opening the workspace did not add both local projects or started a task", got)
	}

	if documentFormat("App.vue") != "Vue" || documentFormat("App.tsx") != "TypeScript" || documentFormat("App.jsx") != "JavaScript" {
		t.Fatal("front-end source formats were not recognized")
	}
	highlight := syntaxLine{syntaxPalette: syntaxColors(false)}
	state := highlight.scan("Vue", "<script setup", configLexState{})
	state = highlight.scan("Vue", `  lang="ts">`, state)
	if !state.vueTypeScript || state.xmlMode != htmlHighlightRawText {
		t.Fatal("multi-line Vue SFC script tag did not switch to TypeScript")
	}
	highlight.runs = nil
	state = highlight.scan("Vue", "interface Props { name: string }", state)
	if len(highlight.runs) == 0 || highlight.runs[0].Color != highlight.keyword {
		t.Fatal("embedded TypeScript keyword did not highlight")
	}
	state = highlight.scan("Vue", "</script><template><h1>Hello</h1></template>", state)
	if state.xmlMode != xmlHighlightText || state.vueTypeScript {
		t.Fatal("TypeScript state leaked into the template")
	}
	for _, sample := range []string{"src/App.tsx(12,3): error TS2322: bad", "src/App.tsx:12:3 - error TS2322: bad", "file: src/App.tsx:12:3"} {
		diagnostic, ok := parseIDEBuildDiagnostic(react, sample)
		if !ok || diagnostic.path != filepath.Join(react, "src", "App.tsx") || diagnostic.line != 12 || diagnostic.column != 3 {
			t.Fatalf("frontend diagnostic %q parsed as %#v", sample, diagnostic)
		}
	}
}

func TestIDEFrontendVSCodeProjectSettings(t *testing.T) {
	root := t.TempDir()
	files := map[string]string{
		"package.json": `{"scripts":{"dev":"vite"}}`,
		".vscode/settings.json": `{
			// Custom SDK used by the project.
			"js/ts.tsdk.path": "${workspaceFolder}/vendor-typescript/lib",
		}`,
		"vendor-typescript/lib/tsserver.js": "",
		".vscode/tasks.json": `{"tasks":[
			{"label":"pre-build","type":"npm","script":"dev","path":"${workspaceFolder}"},
			{"label":"custom","type":"shell","command":"not-run"},
		]}`,
		".vscode/launch.json": `{
			"configurations": [
				{"type":"pwa-chrome","request":"launch","name":"Vue · Chrome","url":"http://localhost:4173/","webRoot":"${workspaceFolder}/src"},
				{"type":"msedge","request":"launch","name":"React · Edge","url":"http://127.0.0.1:3000/","preLaunchTask":"npm: dev"},
				{"type":"node","request":"launch","name":"API","url":"http://localhost:3000"},
				{"type":"chrome","request":"attach","name":"Attach","url":"http://localhost:3000"},
				{"type":"chrome","request":"launch","name":"Remote","url":"https://example.test"},
				{"type":"chrome","request":"launch","name":"Outside","url":"http://localhost","webRoot":"../outside"},
			],
		}`,
	}
	for name, body := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if sdk := vsCodeTypeScriptSDK(root); sdk != filepath.Join(root, "vendor-typescript", "lib") {
		t.Fatal("configured TypeScript SDK not resolved", sdk)
	}
	profiles := readVSCodeBrowserProfiles(root)
	if len(profiles) != 2 || profiles[0].WebRoot != filepath.Join(root, "src") ||
		profiles[1].WebRoot != root || profiles[1].Type != "pwa-msedge" || profiles[1].taskScript != "dev" {
		t.Fatalf("unexpected browser profiles: %+v", profiles)
	}
	if taskDirectory, script := vsCodePackageTask(root, "pre-build"); taskDirectory != root || script != "dev" {
		t.Fatal("named npm task was not resolved", taskDirectory, script)
	}
	if _, script := vsCodePackageTask(root, "custom"); script != "" {
		t.Fatal("a shell task should not appear as a package script", script)
	}

	m := newIDEEditorApp()
	m.dataDirectory = t.TempDir()
	m.addProjects(root)
	m.showBrowserDebug()
	session := openTestSession(t, m)
	if m.ide.browser.url.Text() != profiles[0].URL {
		t.Fatal("browser pane did not use the first profile")
	}
	if err := session.ClickLabel("combobox:浏览器启动配置"); err != nil {
		t.Fatal(err)
	}
	if err := session.ClickLabel("option:React · Edge"); err != nil {
		t.Fatal(err)
	}
	if m.ide.browser.url.Text() != profiles[1].URL ||
		!session.HasText("运行前置任务 npm: dev") ||
		m.ide.browser.launch != nil || m.ide.build.run != nil || m.ide.frontend.cancel != nil {
		t.Fatal("selecting a profile did not show its settings, or started a process")
	}
}

func TestIDEFrontendRunsAndStopsProjectScripts(t *testing.T) {
	if _, err := exec.LookPath(toolName("npm.cmd")); err != nil {
		t.Skip("npm is required for the frontend integration check")
	}
	root := t.TempDir()
	files := map[string]string{
		"package.json": `{"name":"editorx-fixture","private":true,"scripts":{"dev":"node dev.cjs","build":"node build.cjs"}}`,
		"dev.cjs":      "console.log('development process ready'); setInterval(() => {}, 1000);",
		"build.cjs":    "console.log('App.tsx(2,3): error TS2322: datatype mismatch'); process.exitCode = 1;",
		"App.tsx":      "export function App() {\n  return null;\n}\n",
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(root, name), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	m := newIDEEditorApp()
	m.dataDirectory = t.TempDir()
	m.addProjects(root)
	s := openTestSession(t, m)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(s.WaitFor(func(app.Snapshot) bool { return m.ide.projectType.found&ideProjectFrontend != 0 }, 4*time.Second))
	if m.ide.build.run != nil || m.ide.build.open {
		t.Fatal("opening a frontend project started a task")
	}
	check(s.ClickLabel("button:运行"))
	check(s.ClickLabel("menuitem:运行项目脚本…"))
	check(s.WaitFor(func(app.Snapshot) bool { return len(m.ide.build.nodeScripts.names) == 2 }, 4*time.Second))
	check(s.ClickLabel("button:运行脚本"))
	check(s.WaitFor(func(app.Snapshot) bool {
		return m.ide.build.run != nil && strings.Contains(m.ide.build.field.Text(), "development process ready")
	}, 15*time.Second))
	check(s.ClickLabel("button:停止任务"))
	check(s.WaitFor(func(app.Snapshot) bool { return m.ide.build.run == nil }, 7*time.Second))

	check(s.ClickLabel("combobox:package.json 脚本"))
	check(s.ClickLabel("option:build"))
	check(s.ClickLabel("button:运行脚本"))
	check(s.WaitFor(func(app.Snapshot) bool {
		return m.ide.build.run == nil && len(m.ide.build.diagnostics) == 1 && m.ideToolVisible(ideProblems)
	}, 12*time.Second))
	check(s.ClickLabel("button:App.tsx:2:3  error TS2322: datatype mismatch"))
	check(s.WaitFor(func(app.Snapshot) bool {
		return m.active != nil && m.active.doc.path == filepath.Join(root, "App.tsx")
	}, 3*time.Second))
	if got := lspPositionAt(m.active.source.text.CommittedString(), m.active.source.text.ByteOffset(m.active.source.text.Caret())); got != (lspPosition{Line: 1, Character: 2}) {
		t.Fatal("frontend diagnostic did not jump to the requested position", got)
	}
}

func TestIDEFrontendViteProjects(t *testing.T) {
	root := os.Getenv("EDITORX_FRONTEND_QA_DIR")
	if root == "" {
		t.Skip("set EDITORX_FRONTEND_QA_DIR to a workspace with installed Vue and React Vite fixtures")
	}
	urlPattern := regexp.MustCompile(`http://127\.0\.0\.1:[0-9]+/`)
	for _, fixture := range []struct{ name, source, content string }{
		{"vue", "src/App.vue", "EditorX Vue verified"},
		{"react", "src/App.tsx", "EditorX React verified"},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			directory := filepath.Join(root, "apps", fixture.name)
			m := newIDEEditorApp()
			m.dataDirectory = t.TempDir()
			m.addProjects(root)
			m.load(filepath.Join(directory, filepath.FromSlash(fixture.source)))
			s := openTestSession(t, m)
			t.Cleanup(m.ide.cancelBuilds)
			check := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			check(s.WaitFor(func(app.Snapshot) bool { return m.active != nil && m.ide.projectType.found&ideProjectFrontend != 0 }, 4*time.Second))
			check(s.ClickLabel("button:运行"))
			check(s.ClickLabel("menuitem:运行项目脚本…"))
			check(s.WaitFor(func(app.Snapshot) bool { return len(m.ide.build.nodeScripts.names) != 0 }, 5*time.Second))
			if m.ide.build.selected.directory != directory {
				t.Fatal("script picker chose the wrong workspace member", m.ide.build.selected.directory)
			}
			check(s.ClickLabel("combobox:package.json 脚本"))
			check(s.ClickLabel("option:build"))
			check(s.ClickLabel("button:运行脚本"))
			check(s.WaitFor(func(app.Snapshot) bool {
				return m.ide.build.run == nil && strings.Contains(m.ide.build.field.Text(), "built in")
			}, 25*time.Second))
			if _, err := os.Stat(filepath.Join(directory, "dist", "index.html")); err != nil {
				t.Fatal(err)
			}
			check(s.ClickLabel("combobox:package.json 脚本"))
			check(s.ClickLabel("option:dev"))
			check(s.ClickLabel("button:运行脚本"))
			check(s.WaitFor(func(app.Snapshot) bool { return urlPattern.MatchString(m.ide.build.field.Text()) }, 20*time.Second))
			address := urlPattern.FindString(m.ide.build.field.Text())
			client := &http.Client{Timeout: 8 * time.Second}
			response, err := client.Get(address + fixture.source)
			check(err)
			body, err := io.ReadAll(response.Body)
			response.Body.Close()
			check(err)
			if response.StatusCode != http.StatusOK || !strings.Contains(string(body), fixture.content) {
				t.Fatalf("Vite did not serve the compiled component: %d", response.StatusCode)
			}
			check(s.ClickLabel("button:停止任务"))
			check(s.WaitFor(func(app.Snapshot) bool { return m.ide.build.run == nil }, 7*time.Second))
			t.Logf("%s build output and Vite development server verified", fixture.name)
		})
	}
}

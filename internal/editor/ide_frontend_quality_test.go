package editor

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
)

func TestIDEFrontendLiveQuality(t *testing.T) {
	root := os.Getenv("EDITORX_FRONTEND_QUALITY_QA_DIR")
	if root == "" || os.Getenv("EDITORX_FRONTEND_TOOLS") == "" {
		t.Skip("requires installed Vue and React projects with project-owned quality tools")
	}
	for _, sample := range []struct {
		name, ext, broken, fixed, formatted string
	}{
		{"react", ".tsx",
			"const answer: number = \"broken\"\ndebugger\nexport const Quality = () => <p>{answer}</p>\n",
			"const answer:number=42\nconst message=\"EditorX\"; export const Quality=()=> <p>{message}{answer}</p>\n",
			"const message = 'EditorX'\n"},
		{"vue", ".vue",
			"<script setup lang=\"ts\">\nconst answer: number = \"broken\"\nconst message = \"EditorX\"\ndebugger\n</script>\n<template><p>{{ message.nonexistentMember() }} {{ answer }}</p></template>\n",
			"<script setup lang=\"ts\">\nconst answer:number=42\nconst message='EditorX'\n</script>\n<template><p>{{ message }} {{ answer }}</p></template>\n",
			"const message = \"EditorX\";\n"},
	} {
		t.Run(sample.name, func(t *testing.T) {
			start := time.Now()
			check := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			project := filepath.Join(root, "apps", sample.name)
			sampleFile, err := os.CreateTemp(filepath.Join(project, "src"), "EditorXQuality-*"+sample.ext)
			check(err)
			path := sampleFile.Name()
			t.Cleanup(func() { _ = os.Remove(path) })
			_, writeErr := sampleFile.WriteString(sample.fixed)
			check(sampleFile.Close())
			check(writeErr)
			m := newIDEEditorApp()
			m.dataDirectory = t.TempDir()
			m.editorPrefs.DisableIDEAutoSave = true
			m.addProjects(project)
			s := openTestSession(t, m)
			t.Cleanup(m.ide.frontend.stop)
			check(s.WaitFor(func(app.Snapshot) bool { return m.ide.projectType.found&ideProjectFrontend != 0 }, 5*time.Second))
			if m.ide.frontend.cancel != nil || m.ide.frontend.lint != nil {
				t.Fatal("opening a workspace started quality tools")
			}
			m.load(path)
			tab := m.active
			check(s.Frame())
			if m.ide.frontend.cancel != nil || m.ide.frontend.lint != nil {
				t.Fatal("opening a source file started tools before the quiet interval")
			}
			tab.source.replace(sample.broken)
			err = s.WaitFor(func(app.Snapshot) bool {
				issues := tab.frontendProblems
				return issues.current(tab) && len(issues.types) != 0 && len(issues.lint) != 0
			}, 20*time.Second)
			if err != nil {
				t.Fatalf("waiting for diagnostics: %v, %+v, language %s", err, tab.frontendProblems, m.ide.frontend.status)
			}
			issues := tab.frontendProblems
			if !m.ide.frontend.diagnosticsOnly || m.ide.frontend.servers.vue != nil {
				t.Fatal("automatic checks started a separate Vue service")
			}
			if !slices.ContainsFunc(issues.types, func(issue frontendDiagnostic) bool { return strings.Contains(issue.message, "not assignable") }) ||
				!slices.ContainsFunc(issues.lint, func(issue frontendDiagnostic) bool { return issue.code == "no-debugger" }) {
				t.Fatalf("expected project type and ESLint rules: %+v", issues)
			}
			if sample.name == "vue" && !slices.ContainsFunc(issues.types, func(issue frontendDiagnostic) bool {
				return strings.Contains(issue.message, "nonexistentMember") && issue.location.Range.Start.Line == 5
			}) {
				t.Fatalf("template diagnostics did not map to Vue source: %+v", issues.types)
			}
			check(s.Keys("Alt+6"))
			issue := issues.types[0]
			pos := issue.location.Range.Start
			button := fmt.Sprintf("button:%s:%d:%d  TypeScript %s · %s", filepath.Base(path), pos.Line+1, pos.Character+1,
				issue.code, strings.Join(strings.Fields(issue.message), " "))
			check(s.ClickLabel(button))
			got := lspPositionAt(tab.source.text.CommittedString(), tab.source.text.ByteOffset(tab.source.text.Caret()))
			if got != pos || len(tab.source.view.Snapshot.MarkLayers) == 0 {
				t.Fatalf("diagnostic did not reveal source: got %+v, want %+v", got, pos)
			}
			tab.source.replace(sample.fixed)
			check(s.WaitFor(func(app.Snapshot) bool {
				x := tab.frontendProblems
				return x.current(tab) && x != issues && x.count() == 0
			}, 8*time.Second))
			if !m.ideToolVisible(ideProblems) {
				t.Fatal("editing unexpectedly dismissed the Problems window")
			}
			diagnosticServer := m.ide.frontend.servers.ts
			if diagnosticServer == nil || !diagnosticServer.rpc.tsserver {
				t.Fatal("automatic checks did not use the direct TypeScript server")
			}
			m.hideIDETools()
			use, definition := strings.LastIndex(sample.fixed, "answer"), strings.Index(sample.fixed, "answer")
			tab.source.text.MoveTo(tab.source.text.RuneIndex(use+1), false)
			check(s.Frame())
			m.requestFrontend("definition")
			check(s.WaitFor(func(app.Snapshot) bool {
				return tab.source.text.ByteOffset(tab.source.text.Caret()) == definition
			}, 12*time.Second))
			select {
			case <-diagnosticServer.exited:
			default:
				t.Fatal("automatic TypeScript process was retained after switching to navigation")
			}
			if m.ide.frontend.servers.ts == nil || m.ide.frontend.servers.ts.rpc.tsserver {
				t.Fatal("definition did not switch to the interactive language server")
			}
			check(s.Keys("Alt+Shift+F"))
			check(s.WaitFor(func(app.Snapshot) bool { return strings.Contains(tab.source.text.CommittedString(), sample.formatted) }, 10*time.Second))
			if !tab.source.text.Undo() || tab.source.text.CommittedString() != sample.fixed {
				t.Fatal("manual formatting was not a single undo step")
			}
			m.editorPrefs.FrontendFormatOnSave = true
			tab.source.replace(sample.fixed + "\n")
			check(s.Keys(testPrimaryKeys("Ctrl+S")))
			check(s.WaitFor(func(app.Snapshot) bool { return tab.savingText == nil && !tab.modified() }, 10*time.Second))
			gotDisk, err := os.ReadFile(path)
			check(err)
			if !strings.Contains(string(gotDisk), sample.formatted) {
				t.Fatalf("save did not use project Prettier config: %s", gotDisk)
			}
			m.editorPrefs.DisableIDEAutoSave = false
			tab.source.replace(sample.fixed)
			check(s.WaitFor(func(app.Snapshot) bool { return !tab.modified() }, 12*time.Second))
			gotDisk, err = os.ReadFile(path)
			check(err)
			if !strings.Contains(string(gotDisk), sample.formatted) {
				t.Fatal("automatic save did not use project Prettier config")
			}
			m.editorPrefs.DisableIDEAutoSave = true
			invalid := "export const =\n"
			if sample.name == "vue" {
				invalid = "<template><div></span></template>\n"
			}
			tab.source.replace(invalid)
			check(s.Keys(testPrimaryKeys("Ctrl+S")))
			check(s.WaitFor(func(app.Snapshot) bool { return tab.savingText == nil && !tab.modified() }, 10*time.Second))
			gotDisk, err = os.ReadFile(path)
			check(err)
			if string(gotDisk) != invalid || !strings.Contains(m.status, "Prettier 格式化失败") {
				t.Fatalf("format error did not preserve the saved source: %q, %s", gotDisk, m.status)
			}
			server := m.ide.frontend.servers.ts
			if server == nil {
				t.Fatal("frontend service was not reused across changes")
			}
			m.closeTab(tab)
			check(s.WaitFor(func(app.Snapshot) bool { return m.ide.frontend.cancel == nil && m.ide.frontend.lint == nil }, 5*time.Second))
			select {
			case <-server.exited:
			case <-time.After(5 * time.Second):
				t.Fatal("TypeScript server remained after its last source tab closed")
			}
			t.Logf("%s live type checking, ESLint, jump, manual format, save and tool shutdown verified in %s", sample.name, time.Since(start).Round(time.Millisecond))
		})
	}
}

package editor

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
)

func TestAIFollowsCurrentProjectWithLazyFiles(t *testing.T) {
	t.Run("editor", func(t *testing.T) { testAIFollowsCurrentProject(t, newEditorApp()) })
	t.Run("IDE", func(t *testing.T) { testAIFollowsCurrentProject(t, newIDEEditorApp()) })
}

func testAIFollowsCurrentProject(t *testing.T, m *editorApp) {
	t.Helper()
	parent := t.TempDir()
	first, second := filepath.Join(parent, "alpha"), filepath.Join(parent, "beta")
	firstFile, secondFile := filepath.Join(first, "service.txt"), filepath.Join(second, "controller.txt")
	for name, value := range map[string]string{
		firstFile: "ALPHA content", secondFile: "BETA content",
		filepath.Join(second, ".env"):             "TEST_SECRET=excluded",
		filepath.Join(second, "credentials.json"): "TEST_CREDENTIALS",
		filepath.Join(second, "secret.key"):       "TEST_KEY",
	} {
		if err := os.MkdirAll(filepath.Dir(name), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, []byte(value), 0600); err != nil {
			t.Fatal(err)
		}
	}
	m.dataDirectory = t.TempDir()
	m.addProjects(first, second)
	m.load(firstFile)

	inputs := make(chan aiTaskInput, 8)
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload struct{ Messages []aiMessage }
		if json.NewDecoder(r.Body).Decode(&payload) != nil || len(payload.Messages) == 0 {
			http.Error(w, "missing request", http.StatusBadRequest)
			return
		}
		var input aiTaskInput
		if json.Unmarshal([]byte(payload.Messages[len(payload.Messages)-1].Content), &input) != nil {
			http.Error(w, "missing input", http.StatusBadRequest)
			return
		}
		inputs <- input
		switch {
		case strings.HasPrefix(payload.Messages[0].Content, aiTaskRouter):
			writeTestAIResponse(w, "answer")
		case len(input.Observations) == 1 && input.Observations[0].Call.Tool == "list":
			writeTestAIResponse(w, `{"calls":[{"tool":"read","id":-1}]}`)
		case len(input.Observations) > 0 && strings.Contains(payload.Messages[0].Content, "只返回 JSON 对象"):
			writeTestAIResponse(w, `{"calls":[{"tool":"finish"}]}`)
		default:
			writeTestAIResponse(w, "已查阅当前项目。")
		}
	}))
	defer model.Close()
	profiles := aiProfiles{DefaultID: 1, Profiles: []aiSettings{{
		ID: 1, Name: "local", Provider: "compatible", BaseURL: model.URL, Model: "fixture", Protocol: aiChat,
	}}}
	if err := profiles.save(m.dataDirectory); err != nil {
		t.Fatal(err)
	}

	s := openTestSession(t, m)
	if err := s.ClickLabel("AI 助手"); err != nil {
		t.Fatal(err)
	}
	m.load(secondFile)
	if m.aiCurrentProject() != second || len(m.ai.attachments) != 0 {
		t.Fatal("the assistant did not follow the active project without attaching it")
	}
	m.ai.prompt.SetText("这个项目的当前文件负责什么")
	m.startAI()
	if err := s.WaitFor(func(_ app.Snapshot) bool { return len(m.ai.turns) != 0 && !m.ai.responding() }, 8*time.Second); err != nil {
		t.Fatal(err)
	}
	close(inputs)
	var requests []aiTaskInput
	for input := range inputs {
		requests = append(requests, input)
	}
	if len(requests) != 4 || m.ai.turns[0].failed || m.ai.turns[0].workspace != second {
		t.Fatalf("unexpected project messages: %d, %s", len(requests), m.ai.turns[0].notice)
	}
	routing, initial := requests[0], requests[1]
	if routing.Project != "beta" || routing.ActiveFile != "controller.txt" || len(routing.Files) != 0 {
		t.Fatalf("routing did not receive only the project and file names: %+v", routing)
	}
	listing := initial.Observations[0].Result
	if initial.Project != "beta" || initial.ActiveFile != "controller.txt" || len(initial.Files) != 0 ||
		!strings.Contains(listing, "beta/controller.txt") || strings.Contains(listing, ".env") ||
		strings.Contains(listing, "credentials") || strings.Contains(listing, "secret.key") {
		t.Fatalf("unexpected project scope or eager file content: %+v", initial)
	}
	final := requests[len(requests)-1]
	if len(final.Files) != 1 || final.Files[0].Text != "BETA content" ||
		len(m.ai.conversationMessages(first)) != 0 {
		t.Fatal("assistant read the wrong project or carried old project history into another project")
	}
	if _, err := s.Locate("switch:查阅当前项目"); err == nil || s.HasText("beta · 任务完成") {
		t.Fatal("the assistant still shows a project scope control or a project label in task activity")
	}
	m.focusToolbarProject(first)
	firstScope, err := m.captureAIContext()
	if err != nil || firstScope.project != first || len(firstScope.contentFolders()) != 1 {
		t.Fatalf("assistant did not follow the new project: %+v, %v", firstScope, err)
	}
	m.activate(m.tabAtPath(secondFile))
	m.active.source.text.SetSelection(text.Range{Start: 0, End: 4})
	scope, err := m.captureAIContext()
	if err != nil {
		t.Fatal(err)
	}
	selected := scope.drafts[strings.ToLower(secondFile)]
	if selected.file.Text != "BETA" || selected.file.Scope != "选区" || len(scope.files) != 0 {
		t.Fatalf("the active selection was not captured for on-demand reading: %+v", selected.file)
	}

	if preview := os.Getenv("VIVA_PREVIEW_DIR"); preview != "" && m.ide != nil {
		m.focusToolbarProject(second)
		m.ai.turns[0].activityOpen = true
		if err := s.Resize(1250, 780); err != nil {
			t.Fatal(err)
		}
		if err := s.Screenshot(filepath.Join(preview, "ide-ai-workbench.png")); err != nil {
			t.Fatal(err)
		}
	}
}

func TestEditorDebugLogFollowsIDEAndKeepsPrivateDataOut(t *testing.T) {
	desktop := &editorDesktop{}
	editor, ide := newEditorApp(), newIDEEditorApp()
	editor.desktop, ide.desktop = desktop, desktop
	editor.diagnosticLog().enabled = true
	ide.recordDiagnostic("terminal.process.start", os.ErrPermission)
	ide.recordDiagnostic("ai.request.complete", aiHTTPError{status: http.StatusUnauthorized})
	ide.recordDiagnostic("document.open", &os.PathError{Op: "open", Path: "private-path", Err: os.ErrNotExist})
	ide.runEditorShortcut(shortcutGitUpdate)
	ide.windowShortcut(gfx.KeyEvent{Modifiers: testPrimary, Text: "t"})
	editor.diagnosticLog().enabled = false
	ide.recordDiagnostic("after-stop", nil)
	report := editor.diagnosticReport()
	for _, expected := range []string{"ide.terminal.process.start", "permission-denied", "ide.ai.request.complete", "HTTP 401", "ide.shortcut.gitUpdate", "blocked-or-unavailable", "ide.key.gitUpdate"} {
		if !strings.Contains(report, expected) {
			t.Fatalf("missing %q from %s", expected, report)
		}
	}
	if strings.Contains(report, "private-path") || strings.Contains(report, "after-stop") {
		t.Fatal("the diagnostic report included private data or logged after stopping")
	}
}

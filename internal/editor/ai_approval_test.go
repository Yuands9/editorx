package editor

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/text"
)

func TestAIAssistedApprovalInConversation(t *testing.T) {
	for _, scenario := range []string{"active", "selection", "manual", "folder only", "other tab", "other conversation", "edited meanwhile", "draft", "agent edit", "agent draft", "agent answer"} {
		t.Run(scenario, func(t *testing.T) {
			m := newEditorApp()
			m.dataDirectory = t.TempDir()
			const source = "host=old\n"
			path := filepath.Join(t.TempDir(), "config.txt")
			if err := os.WriteFile(path, []byte(source), 0600); err != nil {
				t.Fatal(err)
			}
			m.load(path)
			tab := m.active
			reply := fmt.Sprintf(`{"changes":[{"id":%d,"text":"host=new\n"}]}`, tab.id)
			if scenario == "selection" {
				tab.source.text.SetSelection(text.Range{Start: 5, End: 8})
				reply = fmt.Sprintf(`{"changes":[{"id":%d,"text":"new"}]}`, tab.id)
			}
			if scenario == "draft" || scenario == "agent draft" {
				reply = `{"changes":[{"id":0,"text":"# 会议纪要"}]}`
			}
			action := "edit"
			switch scenario {
			case "draft", "agent draft":
				action = "draft"
			case "agent answer":
				action = "answer"
			}
			service := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var request struct {
					Messages []aiMessage
					Stream   bool
				}
				if err := json.NewDecoder(r.Body).Decode(&request); err != nil || len(request.Messages) < 2 {
					http.Error(w, "invalid request", http.StatusBadRequest)
					return
				}
				if writeAITestRoute(w, request.Messages, action) {
					if request.Stream || strings.Contains(request.Messages[1].Content, "host=old") {
						t.Error("routing streamed or sent the attached file")
					}
					return
				}
				if request.Stream != (action == "answer") {
					t.Errorf("unexpected streaming for %s", scenario)
				}
				writeTestAIResponse(w, reply)
			}))
			defer service.Close()
			profiles := aiProfiles{DefaultID: 1, Profiles: []aiSettings{{
				ID: 1, Provider: "ollama", Name: "test", BaseURL: service.URL, Model: "test", Protocol: aiChat,
			}}}
			if err := profiles.save(m.dataDirectory); err != nil {
				t.Fatal(err)
			}
			s := openTestSession(t, m)
			if err := s.ClickLabel("AI 助手"); err != nil {
				t.Fatal(err)
			}
			if scenario == "folder only" {
				m.ai.attachments = []aiAttachment{{path: filepath.Dir(path), directory: true}}
			}
			if scenario == "agent draft" {
				m.ai.attachments = nil
			}
			if scenario == "manual" {
				m.ai.approval = aiApprovalReview
			}
			m.ai.prompt.SetText("调整配置")
			m.startAI()
			turn := aiPendingTurn(m.ai.turns)
			if turn == nil {
				t.Fatal("task did not start: " + m.ai.message)
			}
			var other *editorTab
			switch scenario {
			case "active":
				// Existing auto-save settings do not disable assisted approval.
				m.editorPrefs.AutoSaveText = true
			case "manual":
				m.ai.approval = aiApprovalAssist
			case "other tab":
				m.newDocument()
				other = m.active
			case "other conversation":
				m.ai.newConversation()
			case "edited meanwhile":
				tab.source.replace("user edit")
			}
			deadline := time.Now().Add(5 * time.Second)
			for turn.request != nil && time.Now().Before(deadline) {
				if err := s.Frame(); err != nil {
					t.Fatal(err)
				}
				time.Sleep(5 * time.Millisecond)
			}
			if turn.request != nil || turn.failed {
				t.Fatalf("task failed: %s", turn.notice)
			}
			switch scenario {
			case "active", "selection", "agent edit":
				if len(turn.changes) != 0 || tab.source.text.String() != "host=new\n" || !tab.source.text.Undo() || tab.source.text.String() != source {
					t.Fatal("current file change was not automatically applied as one undoable edit")
				}
			case "draft", "agent draft":
				if len(turn.changes) != 0 || m.active == tab || m.active.doc.path != "" || m.active.source.text.String() != "# 会议纪要" || !m.active.source.text.Undo() {
					t.Fatal("draft was not created as an undoable unsaved tab")
				}
			case "agent answer":
				if turn.reply != reply || len(turn.changes) != 0 || tab.source.text.String() != source {
					t.Fatal("JSON in an answer became an edit")
				}
			default:
				before := source
				if scenario == "edited meanwhile" {
					before = "user edit"
				}
				if len(turn.changes) != 1 || tab.source.text.String() != before || other != nil && m.active != other {
					t.Fatal("expected a retained proposal without a buffer or tab change")
				}
			}
			if data, err := os.ReadFile(path); err != nil || string(data) != source {
				t.Fatalf("approval itself wrote the file: %v", err)
			}
		})
	}
}

func TestAIApprovalRetainsRiskyProposals(t *testing.T) {
	for _, scenario := range []string{"disk", "multiple", "deletion", "large", "wholesale", "conflict", "read-only"} {
		t.Run(scenario, func(t *testing.T) {
			m := newEditorApp()
			source := "port=8080\n"
			tab := m.addTab(document{saved: source}, "config.txt")
			target, err := aiTabTarget(tab, true)
			if err != nil {
				t.Fatal(err)
			}
			value := "port=8090\n"
			switch scenario {
			case "disk":
				target.file.ID = -1
			case "deletion":
				value = "port=\n"
			case "large":
				value = strings.Repeat("a", 2100)
			case "wholesale":
				value = "ZZZZ"
			case "conflict":
				tab.diskChange = &diskChangeState{changed: true}
			case "read-only":
				tab.source.readOnly = true
			}
			reply := fmt.Sprintf(`{"changes":[{"id":%d,"text":%q}]}`, target.file.ID, value)
			result, err := parseAIChanges(reply, aiEdit, []aiTarget{target})
			if err != nil || len(result.changes) != 1 {
				t.Fatalf("bad fixture: %v", err)
			}
			turn := &aiTurn{originTab: tab.id, originAttached: true, changes: result.changes}
			if scenario == "multiple" {
				turn.changes = append(turn.changes, result.changes[0])
			}
			m.ai.open = true
			if m.autoApplyAIChange(turn) || tab.source.text.String() != source || len(turn.changes) == 0 {
				t.Fatal("risky change bypassed review")
			}
		})
	}
}

func TestAIReadOnlyPermissionKeepsProjectAndPreventsChanges(t *testing.T) {
	project := t.TempDir()
	path := filepath.Join(project, "app.txt")
	if err := os.WriteFile(path, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	settings := aiSettings{Provider: "compatible", Protocol: aiChat, Model: "test"}
	type request struct {
		input  aiTaskInput
		system string
	}
	requests := make(chan request, aiTaskMaxSteps+2)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct{ Messages []aiMessage }
		if json.NewDecoder(r.Body).Decode(&body) != nil || len(body.Messages) < 2 {
			http.Error(w, "invalid request", http.StatusBadRequest)
			return
		}
		var input aiTaskInput
		if json.Unmarshal([]byte(body.Messages[len(body.Messages)-1].Content), &input) != nil {
			http.Error(w, "invalid task", http.StatusBadRequest)
			return
		}
		requests <- request{input: input, system: body.Messages[0].Content}
		if strings.HasPrefix(body.Messages[0].Content, aiTaskPlanner) {
			if len(input.Observations) == 1 {
				writeTestAIResponse(w, `{"calls":[{"tool":"read","id":-1}]}`)
			} else {
				writeTestAIResponse(w, `{"calls":[{"tool":"finish"}]}`)
			}
			return
		}
		writeTestAIResponse(w, `{"changes":[{"id":-1,"text":"overwrite"}]}`)
	}))
	defer server.Close()
	settings.BaseURL = server.URL
	for _, mode := range []int{aiAgentAuto, aiEdit, aiDraft, aiProject} {
		result, err := runAITask(t.Context(), settings, mode, "创建或修改文件",
			aiRequestContext{approval: aiApprovalReadOnly, project: project, activeFile: "app.txt"}, nil, "", nil, nil, nil)
		if err != nil || len(result.changes) != 0 || result.projectDirectory != "" {
			t.Fatalf("mode %d escaped read-only policy: %+v, %v", mode, result, err)
		}
		if len(requests) < 2 {
			t.Fatalf("mode %d did not read the project", mode)
		}
		first := <-requests
		last := first
		for len(requests) > 0 {
			last = <-requests
		}
		if first.input.Project != aiPathName(project) || !strings.Contains(last.system, "仅可查看") ||
			len(last.input.Files) != 1 || last.input.Files[0].Text != "original" {
			t.Fatalf("mode %d did not keep readable project context and read-only task instructions", mode)
		}
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "original" {
		t.Fatalf("read-only task changed the project: %q, %v", data, err)
	}
}

func TestAIApprovalSurvivesSessionRestore(t *testing.T) {
	for _, mode := range []aiApprovalMode{aiApprovalAssist, aiApprovalReview, aiApprovalReadOnly} {
		original := aiConversation{approval: mode}
		data, err := json.Marshal(original.snapshot(nil))
		if err != nil {
			t.Fatal(err)
		}
		var session aiConversationSession
		if err := json.Unmarshal(data, &session); err != nil || session.restore(nil).approval != mode {
			t.Fatalf("could not restore approval %q: %v", mode, err)
		}
		if mode == aiApprovalAssist && strings.Contains(string(data), "Approval") {
			t.Fatal("missing approval in a legacy session must select the default")
		}
	}
}

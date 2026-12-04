package editor

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func aiTaskProjectFixture(t *testing.T) aiRequestContext {
	t.Helper()
	root := t.TempDir()
	for name, source := range map[string]string{
		"settings.txt": "setting = old-name\n", "usage.md": "# How to use old-name\n",
		"notes.txt": "unrelated-private-text", "a.txt": "a", "b.txt": "b", "c.txt": "c",
	} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(source), 0600); err != nil {
			t.Fatal(err)
		}
	}
	return aiRequestContext{folders: []string{root}}
}

func TestAITaskProjectEditsOnlyReadFiles(t *testing.T) {
	snapshot := aiTaskProjectFixture(t)
	var calls atomic.Int32
	var settingsID, usageID, unreadID int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request struct{ Messages []aiMessage }
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil || len(request.Messages) < 2 {
			t.Errorf("invalid task request: %v", err)
			http.Error(w, "invalid request", http.StatusBadRequest)
			return
		}
		for _, message := range request.Messages {
			if strings.Contains(message.Content, "unrelated-private-text") {
				t.Error("unrelated file contents were sent to the model")
			}
		}
		var input aiTaskInput
		if err := json.Unmarshal([]byte(request.Messages[1].Content), &input); err != nil || input.Instruction != "Rename old-name to new-name" || len(input.Observations) == 0 {
			t.Errorf("lost the task or its observations: %+v, %v", input, err)
			http.Error(w, "missing task context", http.StatusBadRequest)
			return
		}
		switch calls.Add(1) {
		case 1:
			var catalog aiTaskFilePage
			if len(input.Files) != 0 || json.Unmarshal([]byte(input.Observations[0].Result), &catalog) != nil || len(catalog.Files) != 6 {
				t.Error("initial request should contain the six catalog entries")
			}
			for _, file := range catalog.Files {
				if filepath.Base(file.Path) == "notes.txt" {
					unreadID = file.ID
				}
			}
			writeTestAIResponse(w, `{"calls":[{"tool":"search","query":"old-name"}]}`)
		case 2:
			last := input.Observations[len(input.Observations)-1]
			var hits aiTaskFilePage
			if last.Call.Tool != "search" || len(input.Files) != 0 || json.Unmarshal([]byte(last.Result), &hits) != nil || len(hits.Files) != 2 {
				t.Errorf("unexpected search observation: %+v", last)
			}
			for _, file := range hits.Files {
				switch filepath.Base(file.Path) {
				case "settings.txt":
					settingsID = file.ID
				case "usage.md":
					usageID = file.ID
				}
			}
			if settingsID == 0 || usageID == 0 || unreadID == 0 {
				t.Error("the tools did not return stable IDs for the project files")
			}
			writeTestAIResponse(w, fmt.Sprintf(`{"calls":[{"tool":"read","id":%d},{"tool":"read","id":%d}]}`, settingsID, usageID))
		case 3:
			if len(input.Files) != 2 || input.Files[0].Text != "setting = old-name\n" || input.Files[1].Text != "# How to use old-name\n" {
				t.Errorf("read calls did not supply both complete sources: %+v", input.Files)
			}
			writeTestAIResponse(w, `{"calls":[{"tool":"finish"}]}`)
		case 4:
			writeTestAIResponse(w, fmt.Sprintf(`{"changes":[{"id":%d,"text":"rejected"},{"id":%d,"text":"forbidden"}]}`, settingsID, unreadID))
		case 5:
			last := request.Messages[len(request.Messages)-1]
			if last.Role != "user" || !strings.Contains(last.Content, "validation_error") {
				t.Errorf("model did not receive a rejection for editing an unread file: %+v", last)
			}
			writeTestAIResponse(w, fmt.Sprintf(`{"changes":[{"id":%d,"text":"setting = new-name\n"},{"id":%d,"text":"# How to use new-name\n"}]}`, settingsID, usageID))
		default:
			http.Error(w, "unexpected step", http.StatusBadRequest)
		}
	}))
	defer server.Close()
	result, err := runAITask(context.Background(), aiSettings{BaseURL: server.URL, Model: "test"}, aiEdit,
		"Rename old-name to new-name", snapshot, nil, "", nil, nil, nil)
	if err != nil || len(result.changes) != 2 || calls.Load() != 5 {
		t.Fatalf("changes=%+v calls=%d err=%v", result.changes, calls.Load(), err)
	}
	for _, change := range result.changes {
		original, err := os.ReadFile(change.target.path)
		if err != nil || !change.target.matchesSource(string(original)) || !strings.Contains(string(original), "old-name") ||
			change.value != strings.ReplaceAll(string(original), "old-name", "new-name") || change.error != "" {
			t.Fatalf("change did not preserve the original for review: %+v, %v", change, err)
		}
	}
}

func TestAITaskProjectStopsAtStepBudget(t *testing.T) {
	snapshot := aiTaskProjectFixture(t)
	for _, test := range []struct{ name, reply string }{
		{"invalid", "not a decision"},
		{"repeat", `{"calls":[{"tool":"list"}]}`},
	} {
		t.Run(test.name, func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				writeTestAIResponse(w, test.reply)
			}))
			defer server.Close()
			result, err := runAITask(context.Background(), aiSettings{BaseURL: server.URL, Model: "test"}, aiEdit,
				"edit", snapshot, nil, "", nil, nil, nil)
			if err == nil || len(result.changes) != 0 || calls.Load() == 0 || calls.Load() > aiTaskMaxSteps {
				t.Fatalf("changes=%+v calls=%d err=%v", result.changes, calls.Load(), err)
			}
		})
	}
}

func TestAITaskProjectStopDuringPlanning(t *testing.T) {
	snapshot := aiTaskProjectFixture(t)
	started, stopped, release := make(chan struct{}), make(chan struct{}), make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request struct{ Messages []aiMessage }
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil || len(request.Messages) != 2 {
			t.Errorf("invalid task request: %+v, %v", request, err)
			http.Error(w, "invalid request", http.StatusBadRequest)
			return
		}
		if writeAITestRoute(w, request.Messages, "answer") {
			return
		}
		if !strings.Contains(request.Messages[0].Content, "calls") {
			t.Error("assistant did not enter the task planner")
		}
		close(started)
		select {
		case <-r.Context().Done():
			close(stopped)
		case <-release:
		}
	}))
	defer server.Close()
	defer close(release)
	m := newEditorApp()
	m.dataDirectory = t.TempDir()
	m.addProjects(snapshot.folders[0])
	m.load(filepath.Join(snapshot.folders[0], "settings.txt"))
	profiles := aiProfiles{DefaultID: 1, Profiles: []aiSettings{{ID: 1, Provider: "ollama", Name: "test", BaseURL: server.URL, Model: "test", Protocol: aiChat}}}
	if err := profiles.save(m.dataDirectory); err != nil {
		t.Fatal(err)
	}
	s := openTestSession(t, m)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(s.Resize(1280, 800))
	check(s.ClickLabel("AI 助手"))
	check(s.ClickLabel("AI 指令"))
	check(s.Type("解释项目中的名称"))
	check(s.ClickLabel("发送给模型"))
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("no project task reached the local model")
	}
	check(s.Frame())
	check(s.ClickLabel("停止请求"))
	check(s.Frame())
	select {
	case <-stopped:
	case <-time.After(5 * time.Second):
		t.Fatal("the running planner request was not canceled by Stop")
	}
	if m.ai.responding() || len(m.ai.turns) != 1 || !m.ai.turns[0].stopped || len(m.ai.turns[0].changes) != 0 {
		t.Fatal("the stopped project task produced a proposal or remained active")
	}
}

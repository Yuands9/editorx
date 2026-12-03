package editor

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

// Drive the public Chat Completions transport with the messages a Qwen gateway sees.
func aiProjectTestModel(t *testing.T, respond func(string, aiProjectStep, http.ResponseWriter)) aiSettings {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Messages []aiMessage
			Stream   bool
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil || !request.Stream || len(request.Messages) < 2 {
			http.Error(w, "bad request", http.StatusBadRequest)
			t.Errorf("project messages: %v", err)
			return
		}
		var step aiProjectStep
		if err := json.Unmarshal([]byte(request.Messages[len(request.Messages)-1].Content), &step); err != nil {
			http.Error(w, "bad input", http.StatusBadRequest)
			t.Errorf("project input: %v", err)
			return
		}
		respond(request.Messages[0].Content, step, w)
	}))
	t.Cleanup(server.Close)
	return aiSettings{BaseURL: server.URL, Model: "qwen-test"}
}

func TestAIProjectGenerationUsesPlanAndEarlierFiles(t *testing.T) {
	parent := t.TempDir()
	const (
		prompt = "创建一个 Maven 项目"
		pom    = "<project><name>user-name</name></project>\n"
		main   = "package demo;\nclass Main {}\n"
		design = "The Java package is demo."
	)
	var count atomic.Int32
	settings := aiProjectTestModel(t, func(system string, step aiProjectStep, w http.ResponseWriter) {
		if step.Instruction != prompt {
			t.Errorf("lost original user request: %+v", step)
		}
		if _, err := os.Stat(filepath.Join(parent, "user-name")); !errors.Is(err, os.ErrNotExist) {
			t.Error("project became visible before all files were ready")
		}
		switch count.Add(1) {
		case 1:
			if system != aiProjectPlanner || step.Name != "user-name" {
				t.Errorf("unexpected plan request: %+v", step)
			}
			writeTestAIResponse(w, `{"name":"other","files":["../pom.xml"]}`)
		case 2:
			if step.ValidationError == "" {
				t.Error("invalid plan had no validation feedback")
			}
			plan := aiProjectPlan{Name: "other", Design: design, Files: []string{"pom.xml", "src/demo/Main.java"}}
			body, _ := json.Marshal(plan)
			writeTestAIResponse(w, "<think>...</think>\n```JSON\n"+string(body)+"\n```")
		case 3:
			if system != aiProjectWriter || step.Path != "pom.xml" || step.Plan == nil || step.Plan.Name != "user-name" || step.ValidationError != "" {
				t.Errorf("unexpected first file input: %+v", step)
			}
			writeTestAIResponse(w, `{"path":"pom.xml","content":"<project>"}`)
		case 4:
			if step.Path != "pom.xml" || step.ValidationError == "" || len(step.Written) != 0 {
				t.Errorf("invalid XML was not repaired in place: %+v", step)
			}
			body, _ := json.Marshal(aiProjectFile{Path: "pom.xml", Content: pom})
			writeTestAIResponse(w, string(body))
		case 5:
			if step.Plan == nil || step.Plan.Design != design || len(step.Written) != 1 || step.Written[0].Content != pom || step.ValidationError != "" {
				t.Errorf("package contract or actual contents missing: %+v", step)
			}
			body, _ := json.Marshal(aiProjectFile{Path: "src/demo/Main.java", Content: main})
			writeTestAIResponse(w, string(body))
		default:
			http.Error(w, "unexpected step", http.StatusBadRequest)
		}
	})
	var stages []string
	result, err := runAIProject(context.Background(), settings, prompt, parent, "user-name", nil, nil, "", func(s string) { stages = append(stages, s) })
	root := filepath.Join(parent, "user-name")
	if err != nil || count.Load() != 5 || len(stages) < 4 || !strings.Contains(result.answer, root) {
		t.Fatalf("result=%+v stages=%v requests=%d err=%v", result, stages, count.Load(), err)
	}
	for name, want := range map[string]string{"pom.xml": pom, "src/demo/Main.java": main} {
		got, err := os.ReadFile(filepath.Join(root, name))
		if err != nil || string(got) != want || !strings.Contains(result.answer, name) {
			t.Fatalf("%s: contents=%q err=%v answer=%q", name, got, err, result.answer)
		}
	}
}

func TestAIProjectGeneratedSourceMustContainImplementation(t *testing.T) {
	for _, path := range []string{"src/App.java", "pom.xml", "build.gradle.kts", "go.mod"} {
		if err := validateAIGeneratedFile(aiProjectFile{Path: path, Content: "\n"}); err == nil {
			t.Errorf("empty source accepted: %s", path)
		}
	}
	for _, path := range []string{"lib/__init__.py", "var/.gitkeep", "lib/py.typed"} {
		if err := validateAIGeneratedFile(aiProjectFile{Path: path}); err != nil {
			t.Errorf("empty package marker %s: %v", path, err)
		}
	}
}

func TestAIProjectGenerationFailureLeavesParentUntouched(t *testing.T) {
	for _, scenario := range []string{"cancel", "wrong-path", "truncated", "exists"} {
		t.Run(scenario, func(t *testing.T) {
			parent := t.TempDir()
			target := filepath.Join(parent, "demo")
			if scenario == "exists" {
				if err := os.WriteFile(target, []byte("keep"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			var requests atomic.Int32
			settings := aiProjectTestModel(t, func(system string, step aiProjectStep, w http.ResponseWriter) {
				requests.Add(1)
				if system == aiProjectPlanner {
					writeTestAIResponse(w, `{"name":"demo","files":["one.txt","two.txt"]}`)
					return
				}
				if step.Path == "one.txt" {
					writeTestAIResponse(w, `{"path":"one.txt","content":"one"}`)
					return
				}
				if requests.Load() == 4 && step.ValidationError == "" {
					t.Error("retry omitted previous failure")
				}
				if scenario == "truncated" {
					w.Header().Set("Content-Type", "application/json")
					_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"{"},"finish_reason":"length"}]}`))
					return
				}
				writeTestAIResponse(w, `{"path":"../../outside.txt","content":"wrong path"}`)
			})
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			result, err := runAIProject(ctx, settings, "创建新项目", parent, "", nil, nil, "", func(stage string) {
				if scenario == "cancel" && strings.Contains(stage, "two.txt") {
					cancel()
				}
			})
			if err == nil || result.answer != "" {
				t.Fatalf("reported success on incomplete project: result=%+v err=%v", result, err)
			}
			switch scenario {
			case "exists":
				bytes, readErr := os.ReadFile(target)
				if requests.Load() != 1 || readErr != nil || string(bytes) != "keep" {
					t.Fatalf("existing destination changed: requests=%d text=%q err=%v", requests.Load(), bytes, readErr)
				}
				return
			case "cancel":
				if !errors.Is(err, context.Canceled) || requests.Load() != 2 {
					t.Fatalf("cancel failed: requests=%d err=%v", requests.Load(), err)
				}
			default:
				if requests.Load() != 4 || !strings.Contains(err.Error(), "two.txt") {
					t.Fatalf("unexpected retry count or file error: requests=%d err=%v", requests.Load(), err)
				}
			}
			entries, readErr := os.ReadDir(parent)
			if readErr != nil || len(entries) != 0 {
				t.Fatalf("incomplete generation wrote to parent: %v, %v", entries, readErr)
			}
		})
	}
}

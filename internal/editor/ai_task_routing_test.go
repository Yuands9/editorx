package editor

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
)

func TestAIAutoRoutesSpokenInstructions(t *testing.T) {
	target := aiTarget{file: aiFileContext{ID: 1, Name: "说明.txt", Text: "旧的说明"}, base: "旧的说明", end: len("旧的说明")}
	attached := aiRequestContext{files: []aiTarget{target}}
	diagnostic := aiReference{Kind: "项目报错", Path: "Service.java", Scope: "21:3", Text: "找不到方法 find"}
	diff := aiReference{Kind: "Git 差异", Path: "Service.java", Scope: "工作区", Text: "-return oldValue;\n+return newValue;\n"}
	parent := t.TempDir()
	projectPath := filepath.Join(parent, "demo")
	projectRoute, err := json.Marshal(aiTaskRoute{Action: " Project ", Destination: parent, Kind: " Parent "})
	if err != nil {
		t.Fatal(err)
	}
	type modelStep struct{ system, reply string }
	for _, test := range []struct {
		prompt       string
		route        string
		snapshot     aiRequestContext
		steps        []modelStep
		answer       string
		change       string
		project      string
		wantFallback bool
	}{
		{
			prompt: "看看这段在干嘛，跟我讲讲", route: " answer ", snapshot: attached,
			steps: []modelStep{{aiTaskSystem(aiAsk, false), "这是配置说明。"}}, answer: "这是配置说明。",
		},
		{
			prompt: "帮我看看哪儿可以改，给些建议", route: `{"action":"answer"}`, snapshot: attached,
			steps: []modelStep{{aiTaskSystem(aiAsk, false), "可以简化开场。"}}, answer: "可以简化开场。",
		},
		{
			prompt: "这个报错咋回事，先跟我说原因", route: "answer", snapshot: aiRequestContext{references: []aiReference{diagnostic}},
			steps: []modelStep{{aiTaskSystem(aiAsk, false), "调用的方法未找到。"}}, answer: "调用的方法未找到。",
		},
		{
			prompt: "这次改动有没有坑，先过一眼", route: "answer", snapshot: aiRequestContext{references: []aiReference{diff}},
			steps: []modelStep{{aiTaskSystem(aiAsk, false), "检查返回值变化。"}}, answer: "检查返回值变化。",
		},
		{
			prompt: "把这段话写顺一点", route: "edit", snapshot: attached,
			steps:  []modelStep{{aiTaskSystem(aiEdit, false), `{"changes":[{"id":1,"text":"更清楚的说明"}]}`}},
			change: "更清楚的说明",
		},
		{
			prompt: "给我起草个周报，主要写接口联调", route: "\x60\x60\x60json\n{\"action\":\"draft\"}\n\x60\x60\x60",
			steps:  []modelStep{{aiTaskSystem(aiDraft, false), `{"changes":[{"id":0,"text":"# 接口联调周报"}]}`}},
			change: "# 接口联调周报",
		},
		{
			prompt: fmt.Sprintf("帮我在「%s」下面搭个 Spring Boot 项目", parent), route: string(projectRoute),
			steps: []modelStep{
				{aiProjectPlanner, `{"name":"demo","files":["pom.xml"]}`},
				{aiProjectWriter, `{"path":"pom.xml","content":"<project><name>demo</name></project>"}`},
			},
			project: projectPath,
		},
		{
			prompt: "这个配置什么意思", route: `{"action":`, snapshot: attached,
			steps: []modelStep{{aiTaskSystem(aiAsk, false), "这是配置说明。"}}, answer: "这是配置说明。",
			wantFallback: true,
		},
	} {
		t.Run(test.prompt, func(t *testing.T) {
			steps := append([]modelStep{{aiTaskRouter, test.route}}, test.steps...)
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				index := int(calls.Add(1)) - 1
				var request struct{ Messages []aiMessage }
				if err := json.NewDecoder(r.Body).Decode(&request); err != nil || len(request.Messages) < 2 || index >= len(steps) {
					t.Errorf("unexpected model request at step %d: %v", index, err)
					http.Error(w, "unexpected request", http.StatusBadRequest)
					return
				}
				if request.Messages[0].Content != steps[index].system {
					t.Errorf("wrong instructions at step %d", index)
				}
				var input aiTaskInput
				if err := json.Unmarshal([]byte(request.Messages[len(request.Messages)-1].Content), &input); err != nil || input.Instruction != test.prompt {
					t.Errorf("the spoken instruction did not reach step %d: %q, %v", index, input.Instruction, err)
				}
				if index == 0 && (len(input.Files) != 0 || len(input.References) != 0) {
					t.Error("classification should not include attached contents")
				}
				if index > 0 && !slices.Equal(input.References, test.snapshot.references) {
					t.Error("the task should receive the references shown in the composer")
				}
				writeTestAIResponse(w, steps[index].reply)
			}))
			defer server.Close()
			result, err := runAITask(t.Context(), aiSettings{BaseURL: server.URL, Model: "test"}, aiAgentAuto,
				test.prompt, test.snapshot, nil, "", nil, nil, nil)
			if err != nil || int(calls.Load()) != len(steps) || result.projectDirectory != test.project {
				t.Fatalf("result=%+v, model requests=%d, err=%v", result, calls.Load(), err)
			}
			if test.wantFallback != strings.Contains(result.notice, "只读问答") {
				t.Fatalf("unexpected classification notice: %q", result.notice)
			}
			if test.change != "" {
				if len(result.changes) != 1 || result.changes[0].value != test.change {
					t.Fatalf("unexpected proposed changes: %+v", result.changes)
				}
				return
			}
			if len(result.changes) != 0 {
				t.Fatal("unexpected edits")
			}
			if test.project != "" {
				if _, err := os.Stat(filepath.Join(test.project, "pom.xml")); err != nil {
					t.Fatalf("project did not publish to the named folder: %v", err)
				}
			} else if result.answer != test.answer {
				t.Fatalf("answer %q, want %q", result.answer, test.answer)
			}
		})
	}
}

func TestAIAutoExplainsMissingTaskInputs(t *testing.T) {
	emptyFolder := t.TempDir()
	for _, test := range []struct {
		prompt   string
		reply    string
		snapshot aiRequestContext
		want     []string
	}{
		{"这个帮我弄一下", "clarify", aiRequestContext{}, []string{"暂未识别任务类型", "选择模式"}},
		{"这个改一下，别只给我意见", `{"action":"edit","needs_details":true}`, aiRequestContext{references: []aiReference{{Kind: "Git 差异", Text: "+changed"}}},
			[]string{"已识别任务为「修改文件」", "添加要修改的文件或文件夹", "说明想改什么"}},
		{"把这段话精简一下", "edit", aiRequestContext{}, []string{"已识别任务为「修改文件」", "添加要修改的文件或文件夹"}},
		{"这个文件帮我改一下", `{"action":"edit","needs_details":true}`, aiRequestContext{}, []string{"修改文件", "添加要修改的文件或文件夹", "说明想改什么"}},
		{"把目录里的说明改短一点", "edit", aiRequestContext{folders: []string{emptyFolder}}, []string{"修改文件", "没有可修改的 UTF-8 文本文件"}},
		{"帮我写个草稿", `{"action":"draft","needs_details":true}`, aiRequestContext{}, []string{"已识别任务为「新建草稿」", "补充草稿主题"}},
		{"帮我搭个 Spring Boot 接口项目", `{"action":"project","kind":"parent"}`, aiRequestContext{}, []string{"已识别任务为「创建项目」", "目标文件夹"}},
		{"给我搞个项目", `{"action":"project","needs_details":true}`, aiRequestContext{}, []string{"创建项目", "补充项目用途或技术栈", "目标文件夹"}},
		{"帮我建个 Spring Boot 项目", `{"action":"project","kind":"parent"}`, aiRequestContext{folders: []string{emptyFolder, t.TempDir()}}, []string{"创建项目", "目标文件夹"}},
	} {
		t.Run(test.prompt, func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				writeTestAIResponse(w, test.reply)
			}))
			defer server.Close()
			result, err := runAITask(t.Context(), aiSettings{BaseURL: server.URL, Model: "test"}, aiAgentAuto,
				test.prompt, test.snapshot, nil, "", nil, nil, nil)
			if err == nil || calls.Load() != 1 || result.answer != "" || len(result.changes) != 0 || result.projectDirectory != "" {
				t.Fatalf("incomplete task advanced: result=%+v, calls=%d, err=%v", result, calls.Load(), err)
			}
			for _, want := range test.want {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("message %q should contain %q", err.Error(), want)
				}
			}
		})
	}
}

func TestAIProjectMissingLocationIsShownInConversation(t *testing.T) {
	const prompt = "帮我弄个 Spring Boot 项目"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeTestAIResponse(w, `{"action":"project","kind":"parent"}`)
	}))
	defer server.Close()
	m := newEditorApp()
	m.dataDirectory = t.TempDir()
	profiles := aiProfiles{DefaultID: 1, DefaultMode: aiAgentAuto, Profiles: []aiSettings{{
		ID: 1, Provider: "ollama", Name: "test", BaseURL: server.URL, Model: "test", Protocol: aiChat,
	}}}
	if err := profiles.save(m.dataDirectory); err != nil {
		t.Fatal(err)
	}
	session := openTestSession(t, m)
	if err := session.ClickLabel("AI 助手"); err != nil {
		t.Fatal(err)
	}
	m.ai.prompt.SetText(prompt)
	m.startAI()
	if err := session.WaitFor(func(app.Snapshot) bool {
		text := strings.Join(strings.Fields(strings.Join(session.Texts(), "")), "")
		return strings.Contains(text, "已识别任务为") && strings.Contains(text, "目标文件夹")
	}, 5*time.Second); err != nil {
		t.Fatalf("missing visible task and destination hint: %v (%v)", err, session.Texts())
	}
	if got := m.ai.prompt.Text(); got != prompt {
		t.Fatalf("original request was lost: %q", got)
	}
}

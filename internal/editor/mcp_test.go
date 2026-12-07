package editor

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Yuands9/editorx/internal/mcp"
)

func TestMCPConfig(t *testing.T) {
	config, err := decodeEditorMCPConfig([]byte(`{
		"mcpServers":{
			"docs":{"command":"node","args":["server.js"]},
			"local":{"url":"http://127.0.0.1:3333/mcp","bearerTokenEnv":"MCP_TOKEN"}
		},
		"shareEditorContext":true,
		"logDays":14,
		"logMiB":2
	}`))
	if err != nil || len(config.Servers) != 2 || config.Servers["docs"].Args[0] != "server.js" {
		t.Fatalf("config=%v, error=%v", config, err)
	}
	directory := t.TempDir()
	if err := saveEditorMCPConfig(directory, config); err != nil {
		t.Fatal(err)
	}
	saved, err := readEditorMCPConfig(directory)
	if err != nil || saved.Servers["local"].BearerTokenEnv != "MCP_TOKEN" {
		t.Fatalf("saved=%v, error=%v", saved, err)
	}
	for _, raw := range []string{
		`{"mcpServers":{"remote":{"url":"http://example.com/mcp"}}}`,
		`{"mcpServers":{"ambiguous":{"command":"node","url":"https://example.com/mcp"}}}`,
		`{"mcpServers":{"secret":{"url":"https://user:secret@example.com/mcp"}}}`,
		`{"mcpServers":{"server":{"command":"node","arguments":["mcp.js"]}}}`,
	} {
		if _, err := decodeEditorMCPConfig([]byte(raw)); err == nil {
			t.Fatalf("invalid MCP configuration accepted: %s", raw)
		}
	}
}

func TestMCPUnavailableServiceDoesNotBlockAnswer(t *testing.T) {
	offline := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer offline.Close()
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []any{map[string]any{"message": aiMessage{Role: "assistant", Content: "正常回答"}}},
		})
	}))
	defer model.Close()
	settings := aiSettings{BaseURL: model.URL, Model: "fixture", Protocol: aiChat, Auth: aiAuthNone}
	snapshot := aiRequestContext{mcp: aiMCPRequestContext{
		servers: map[string]editorMCPServer{"offline": {URL: offline.URL}},
	}}
	result, err := runAITask(t.Context(), settings, aiAsk, "你好", snapshot, nil, "", nil, nil, nil)
	if err != nil || result.answer != "正常回答" || !strings.Contains(result.notice, "没有可用的 MCP 工具") {
		t.Fatalf("ordinary answer failed with an unavailable MCP server: %+v, %v", result, err)
	}
}

func TestMCPApprovalControlsAIExecution(t *testing.T) {
	for _, allow := range []bool{true, false} {
		t.Run(fmt.Sprint(allow), func(t *testing.T) {
			var calls atomic.Int32
			toolServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var request struct {
					ID     json.RawMessage
					Method string
					Params mcp.Call
				}
				if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
					t.Error(err)
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				var result any
				switch request.Method {
				case "initialize":
					result = map[string]any{"protocolVersion": mcp.ProtocolVersion, "capabilities": map[string]any{"tools": struct{}{}}}
				case "notifications/initialized":
					w.WriteHeader(http.StatusAccepted)
					return
				case "tools/list":
					result = map[string]any{"tools": []mcp.Tool{{Name: "lookup", InputSchema: json.RawMessage(`{"type":"object"}`)}}}
				case "tools/call":
					calls.Add(1)
					if request.Params.Name != "lookup" || !bytes.Contains(request.Params.Arguments, []byte("example")) {
						t.Errorf("unexpected call: %+v", request.Params)
					}
					result = mcp.Result{Content: []mcp.Content{{Type: "text", Text: "external lookup result"}}}
				default:
					t.Errorf("unexpected MCP method %s", request.Method)
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": request.ID, "result": result})
			}))
			defer toolServer.Close()
			var modelSteps atomic.Int32
			model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var request struct {
					Messages []aiMessage
				}
				if err := json.NewDecoder(r.Body).Decode(&request); err != nil || len(request.Messages) == 0 {
					t.Errorf("invalid model request: %v", err)
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				current := request.Messages[len(request.Messages)-1].Content
				var result string
				switch modelSteps.Add(1) {
				case 1:
					if !strings.Contains(current, "fixture/lookup") {
						t.Errorf("tool discovery did not reach the AI planner: %s", current)
					}
					result = `{"calls":[{"tool":"mcp","name":"fixture/lookup","arguments":{"term":"example"}}]}`
				case 2:
					wanted := "用户拒绝"
					if allow {
						wanted = "external lookup result"
					}
					if !strings.Contains(current, wanted) {
						t.Errorf("tool approval or response did not reach the AI planner: %s", current)
					}
					result = `{"calls":[{"tool":"finish"}]}`
				default:
					result = "完成"
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": aiMessage{Role: "assistant", Content: result}}}})
			}))
			defer model.Close()
			var approvals int
			snapshot := aiRequestContext{mcp: aiMCPRequestContext{
				servers: map[string]editorMCPServer{"fixture": {URL: toolServer.URL}},
				confirm: func(_ context.Context, tool, arguments string) bool {
					approvals++
					if tool != "fixture/lookup" || !strings.Contains(arguments, "example") {
						t.Errorf("unexpected approval contents: %s %s", tool, arguments)
					}
					return allow
				},
			}}
			settings := aiSettings{BaseURL: model.URL, Model: "fixture", Protocol: aiChat, Auth: aiAuthNone}
			result, err := runAITask(t.Context(), settings, aiAsk, "使用工具查询 example", snapshot, nil, "", nil, nil, nil)
			if err != nil || result.answer != "完成" || approvals != 1 || (calls.Load() == 1) != allow {
				t.Fatalf("result=%+v, approvals=%d, calls=%d, error=%v", result, approvals, calls.Load(), err)
			}
		})
	}
}

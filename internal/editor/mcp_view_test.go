package editor

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
)

func TestMCPConfigurationAndApprovalDialog(t *testing.T) {
	t.Setenv("MCP_TEST_TOKEN", "fixture-token")
	var listed atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer fixture-token" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		var request struct {
			ID     json.RawMessage
			Method string
		}
		if json.NewDecoder(r.Body).Decode(&request) != nil || len(request.ID) == 0 {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		var body string
		switch request.Method {
		case "initialize":
			body = `{"protocolVersion":"2025-11-25","capabilities":{"tools":{}},"serverInfo":{"name":"fixture","version":"1"}}`
		case "tools/list":
			listed.Add(1)
			body = `{"tools":[{"name":"search","inputSchema":{"type":"object"}}]}`
		default:
			t.Errorf("testing a connection must not call tools, got %s", request.Method)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": request.ID, "result": json.RawMessage(body)})
	}))
	defer server.Close()
	window := newEditorApp()
	window.dataDirectory = t.TempDir()
	session := openTestSession(t, window)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	click := func(label string) {
		t.Helper()
		check(session.ClickLabel(label))
	}
	click("设置")
	if _, err := session.Locate("button:MCP 设置"); err == nil {
		t.Fatal("MCP should not appear in application settings")
	}
	click("button:AI")
	click("button:管理外部工具")
	if window.appSettings.section != settingsAIExternalTools || !session.HasText("外部工具") {
		t.Fatal("the external tools entry did not open the AI settings subpage")
	}
	click("button:添加 MCP 服务")
	click("textfield:服务名称")
	check(session.Type("fixture"))
	click("textfield:启动命令")
	check(session.Type("local-fixture"))
	click("button:保存服务")
	config, err := readEditorMCPConfig(window.dataDirectory)
	check(err)
	if config.Servers["fixture"].Command != "local-fixture" {
		t.Fatalf("the MCP configuration was not saved: %+v", config)
	}

	click("switch:启用服务 fixture")
	config, err = readEditorMCPConfig(window.dataDirectory)
	check(err)
	if !config.Servers["fixture"].Disabled {
		t.Fatalf("disabling the last MCP service left it available: %+v", config)
	}
	click("switch:启用服务 fixture")
	click("button:编辑 fixture")
	if window.appSettings.mcp.service.command.Text() != "local-fixture" {
		t.Fatal("editing did not load the persisted service")
	}
	click("combobox:连接方式")
	click("Streamable HTTP")
	click("textfield:URL")
	check(session.Type(server.URL + "/mcp"))
	click("textfield:令牌环境变量")
	check(session.Type("MCP_TEST_TOKEN"))
	click("button:保存服务")
	config, err = readEditorMCPConfig(window.dataDirectory)
	check(err)
	if service := config.Servers["fixture"]; service.Command != "" || service.URL != server.URL+"/mcp" ||
		service.BearerTokenEnv != "MCP_TEST_TOKEN" || service.Disabled {
		t.Fatalf("changing transport did not save the HTTP configuration: %+v", service)
	}
	click("button:测试连接 fixture")
	check(session.WaitFor(func(app.Snapshot) bool { return len(window.appSettings.mcp.tools) == 1 }, 3*time.Second))
	if listed.Load() != 1 || !session.HasText("fixture 已连接 · 1 个工具") {
		t.Fatal("the connection test did not discover tools")
	}
	click("switch:允许 AI 使用 search")
	config, err = readEditorMCPConfig(window.dataDirectory)
	check(err)
	if config.Servers["fixture"].allowsTool("search") || config.Servers["fixture"].allowsTool("new-tool") {
		t.Fatal("the tool selection did not persist the explicit allowlist")
	}
	click("button:移除 fixture")
	config, err = readEditorMCPConfig(window.dataDirectory)
	check(err)
	if len(config.Servers) != 0 {
		t.Fatalf("removing the MCP service failed: %+v", config)
	}
	click("button:编辑 JSON")
	window.appSettings.mcp.raw.SetText(`{"mcpServers":{"fixture":{"command":"local-fixture"}}}`)
	check(session.Frame())
	click("button:保存配置")
	click("button:返回上一页")
	if window.appSettings.section != settingsAI {
		t.Fatal("Back did not return to AI settings")
	}
	click("关闭设置页")
	window.ai.open = true
	check(session.Frame())
	for _, label := range []string{"button:管理外部工具", "button:MCP"} {
		if _, err := session.Locate(label); err == nil {
			t.Fatalf("%s is still present in the AI composer", label)
		}
	}
	var snapshot aiRequestContext
	check(window.attachMCPRequest(&snapshot))
	if snapshot.mcp.servers["fixture"].Command != "local-fixture" || snapshot.mcp.confirm == nil {
		t.Fatal("the saved service was not made available automatically")
	}
	readOnly := aiRequestContext{approval: aiApprovalReadOnly}
	check(window.attachMCPRequest(&readOnly))
	if len(readOnly.mcp.servers) != 0 {
		t.Fatal("read-only AI mode attached an external service")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	for _, allow := range []bool{false, true} {
		result := make(chan bool, 1)
		go func() { result <- snapshot.mcp.confirm(ctx, "fixture/test", `{"value":"sample"}`) }()
		check(session.WaitFor(func(app.Snapshot) bool { return window.mcp.confirming }, time.Second))
		label := "button:拒绝"
		if allow {
			label = "button:仅允许此次"
		}
		check(session.ClickLabel(label))
		select {
		case approved := <-result:
			if approved != allow {
				t.Fatalf("approval returned %t, expected %t", approved, allow)
			}
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}

	request, stop := context.WithCancel(ctx)
	cancelledResult := make(chan bool, 1)
	go func() { cancelledResult <- snapshot.mcp.confirm(request, "fixture/test", `{}`) }()
	check(session.WaitFor(func(app.Snapshot) bool { return window.mcp.confirming }, time.Second))
	stop()
	select {
	case approved := <-cancelledResult:
		if approved {
			t.Fatal("the cancelled call was approved")
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	check(session.WaitFor(func(app.Snapshot) bool { return !window.mcp.confirming }, time.Second))
}

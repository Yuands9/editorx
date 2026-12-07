package editor

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/Yuands9/editorx/internal/mcp"
	"github.com/Yuands9/editorx/internal/version"
)

type aiMCPRequestContext struct {
	servers map[string]editorMCPServer
	confirm func(context.Context, string, string) bool
	permit  func(string, string) bool
}

type aiMCPTools struct {
	clients []*mcp.Client
	tools   []aiMCPTool
	problem []string
	confirm func(context.Context, string, string) bool
	permit  func(string, string) bool
}

type aiMCPTool struct {
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	InputSchema json.RawMessage `json:"inputSchema"`
	client      *mcp.Client
	serverTool  string
	serverName  string
}

func openAIMCPTools(ctx context.Context, request aiMCPRequestContext, progress func(string)) *aiMCPTools {
	available := &aiMCPTools{confirm: request.confirm, permit: request.permit}
	type discovery struct {
		client *mcp.Client
		tools  []mcp.Tool
		err    error
	}
	names := slices.Sorted(maps.Keys(request.servers))
	results := make([]discovery, len(names))
	var connections sync.WaitGroup
	for i, name := range names {
		server := request.servers[name]
		if !server.enabled() || ctx.Err() != nil {
			continue
		}
		if progress != nil {
			progress(fmt.Sprintf(uiText("连接 MCP 服务 %s…"), name))
		}
		connections.Go(func() {
			client, tools, err := discoverAIMCPTools(ctx, server)
			results[i] = discovery{client, tools, err}
		})
	}
	connections.Wait()

	schemaBytes := 0
	for i, name := range names {
		client, tools, err := results[i].client, results[i].tools, results[i].err
		if err != nil {
			available.problem = append(available.problem, name+": "+limitMCPText(err.Error(), 400))
		}
		if client == nil {
			continue
		}
		if len(available.tools) >= 24 || schemaBytes >= 16<<10 {
			client.Close()
			continue
		}
		available.clients = append(available.clients, client)
		server := request.servers[name]
		seen := make(map[string]bool, len(tools))
		for _, tool := range tools {
			if len(available.tools) >= 24 || schemaBytes >= 16<<10 {
				break
			}
			if !server.allowsTool(tool.Name) || !validMCPToolName(tool.Name) || seen[tool.Name] || len(tool.InputSchema) > 4096 ||
				!bytes.HasPrefix(bytes.TrimSpace(tool.InputSchema), []byte("{")) {
				continue
			}
			seen[tool.Name] = true
			description := limitMCPText(tool.Description, 500)
			schemaBytes += len(tool.InputSchema) + len(description)
			available.tools = append(available.tools, aiMCPTool{
				Name: name + "/" + tool.Name, Description: description, InputSchema: tool.InputSchema,
				client: client, serverTool: tool.Name, serverName: name,
			})
		}
	}
	return available
}

func discoverAIMCPTools(ctx context.Context, server editorMCPServer) (*mcp.Client, []mcp.Tool, error) {
	var client *mcp.Client
	if server.Command != "" {
		process, err := mcp.Stdio(ctx, server.Command, server.Args)
		if err != nil {
			return nil, nil, err
		}
		client = process
	} else {
		token := ""
		if server.BearerTokenEnv != "" {
			token = os.Getenv(server.BearerTokenEnv)
			if token == "" {
				return nil, nil, errors.New(uiText("未找到 MCP 令牌环境变量"))
			}
		}
		httpClient := aiHTTPClient
		if address, err := url.Parse(server.URL); err == nil && aiLocalHost(address.Hostname()) {
			httpClient = aiDirectHTTPClient
		}
		client = mcp.StreamableHTTP(httpClient, server.URL, token)
	}
	timeout, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	if err := client.Initialize(timeout, version.Number); err != nil {
		client.Close()
		return nil, nil, err
	}
	tools, err := client.ListTools(timeout)
	if err != nil {
		client.Close()
		return nil, nil, err
	}
	return client, tools, nil
}

func (available *aiMCPTools) close() {
	for _, client := range available.clients {
		client.Close()
	}
}

func (available *aiMCPTools) call(ctx context.Context, name string, arguments json.RawMessage) string {
	if available == nil || available.confirm == nil {
		return uiText("本轮未启用 MCP 工具")
	}
	pos := slices.IndexFunc(available.tools, func(tool aiMCPTool) bool { return tool.Name == name })
	if pos < 0 {
		return uiText("MCP 工具不存在或未获准使用")
	}
	tool := available.tools[pos]
	if available.permit != nil && !available.permit(tool.serverName, tool.serverTool) {
		return uiText("MCP 工具不存在或未获准使用")
	}
	if len(arguments) == 0 {
		arguments = json.RawMessage("{}")
	}
	if len(arguments) > 3072 || !bytes.HasPrefix(bytes.TrimSpace(arguments), []byte("{")) || !json.Valid(arguments) {
		return uiText("MCP 工具参数必须是大小不超过 3 KB 的 JSON 对象")
	}
	if !available.confirm(ctx, name, string(arguments)) {
		return uiText("用户拒绝了这个 MCP 调用，请勿重复请求")
	}
	if available.permit != nil && !available.permit(tool.serverName, tool.serverTool) {
		return uiText("MCP 工具不存在或未获准使用")
	}
	timeout, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	result, err := tool.client.Call(timeout, mcp.Call{Name: tool.serverTool, Arguments: arguments})
	if err != nil {
		return limitMCPText(err.Error(), 500)
	}
	var output strings.Builder
	if result.IsError {
		output.WriteString("MCP tool error:\n")
	}
	if len(result.StructuredContent) != 0 {
		output.Write(result.StructuredContent)
	} else {
		for _, item := range result.Content {
			if output.Len() >= 4096 {
				break
			}
			if item.Type == "text" {
				output.WriteString(item.Text)
				output.WriteByte('\n')
			}
		}
	}
	if output.Len() == 0 {
		return uiText("MCP 工具未返回文本内容")
	}
	return limitMCPText(output.String(), 4096)
}

func limitMCPText(text string, limit int) string {
	if len(text) <= limit {
		return text
	}
	for limit > 0 && !utf8.RuneStart(text[limit]) {
		limit--
	}
	return text[:limit] + "…"
}

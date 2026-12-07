package editor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Yuands9/editorx/internal/mcp"
	"github.com/vivaui/viva/ui"
)

const (
	mcpStdio = "stdio"
	mcpHTTP  = "Streamable HTTP"
)

type mcpConfigurationState struct {
	probeName          string
	probe              *ui.EffectState[[]mcp.Tool, int]
	tools              []mcp.Tool
	config             editorMCPConfig
	original           string
	loadError, problem string
	notice             string
	editJSON           bool
	raw                ui.Field
	service            *mcpServiceForm
}

type mcpServiceForm struct {
	original, transport                string
	name, command, args, url, tokenEnv ui.Field
}

func readMCPSettingsText(directory string) (string, error) {
	if directory == "" {
		var err error
		directory, err = editorDataDirectory()
		if err != nil {
			return "", err
		}
	}
	raw, err := readTextAsset(filepath.Join(directory, mcpConfigurationFile), 64<<10)
	if errors.Is(err, os.ErrNotExist) {
		return "{\n  \"mcpServers\": {}\n}\n", nil
	}
	return string(raw), err
}

func (m *editorApp) loadMCPSettings() {
	state := &m.appSettings.mcp
	*state = mcpConfigurationState{}
	raw, err := readMCPSettingsText(m.dataDirectory)
	if err != nil {
		state.loadError = err.Error()
		return
	}
	state.original = raw
	state.config, err = decodeEditorMCPConfig([]byte(raw))
	if err != nil {
		state.raw.SetText(raw)
		state.editJSON = true
		state.problem = err.Error()
	}
}

func (m *editorApp) saveMCPSettings(config editorMCPConfig) error {
	state := &m.appSettings.mcp
	current, err := readMCPSettingsText(m.dataDirectory)
	if err != nil {
		return err
	}
	if current != state.original {
		return errors.New(uiText("MCP 配置已在其他窗口或程序中修改，请重新读取。"))
	}
	if config.Servers == nil {
		config.Servers = make(map[string]editorMCPServer)
	}
	raw, err := json.MarshalIndent(config, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	if _, err := decodeEditorMCPConfig(raw); err != nil {
		return err
	}
	if m.dataDirectory == "" {
		m.dataDirectory, err = editorDataDirectory()
		if err != nil {
			return err
		}
	}

	if err := saveEditorMCPConfig(m.dataDirectory, config); err != nil {
		return err
	}
	state.config = config
	state.original = string(raw)
	state.problem, state.notice = "", uiText("MCP 配置已保存")
	m.status = state.notice

	return nil
}

func (m *editorApp) mcpSettings(c ui.C) {
	state := &m.appSettings.mcp
	ui.Row(c.Part("actions")).FillWidth().Gap(8).Items(ui.Center).Children(func() {
		ui.Slot(c).Grow(1)
		if ui.Button(c.Part("reload"), uiText("重新读取")).Ghost().Clicked() {
			c.After(m.loadMCPSettings)
		}
		if ui.Button(c.Part("edit-json"), uiText("编辑 JSON")).Outline().
			Disabled(state.editJSON || state.loadError != "").Clicked() {
			state.raw.SetText(state.original)
			state.service, state.editJSON = nil, true
			state.problem, state.notice = "", ""
		}
	})
	switch {
	case state.loadError != "":
		ui.Wrap(c, state.loadError).FillWidth().Color(m.theme.Danger)
	case state.editJSON:
		ui.Wrap(c, uiText("使用 mcpServers 配置 EditorX AI 可调用的外部服务。")).FillWidth().FontSize(13)
		ui.TextArea(c.Part("config"), &state.raw, uiText("MCP JSON 配置"), "").FillWidth().Height(245).AutoFocus()
		ui.Row(c.Part("json-actions")).Gap(8).Children(func() {
			if ui.Button(c.Part("cancel"), uiText("取消")).Outline().Clicked() {
				m.loadMCPSettings()
			}
			if ui.Button(c.Part("save"), uiText("保存配置")).Clicked() {
				c.After(func() {
					config, err := decodeEditorMCPConfig([]byte(state.raw.Text()))
					if err == nil {
						err = m.saveMCPSettings(config)
					}
					if err != nil {
						state.problem, state.notice = err.Error(), ""
						return
					}
					state.editJSON = false
				})
			}
		})
	case state.service != nil:
		m.mcpServiceEditor(c.Part("service-form"), state.service)
	default:
		m.mcpClientSettings(c.Part("client"))
		m.mcpTestedTools(c.Part("tools"))
	}
	if state.problem != "" {
		ui.Wrap(c.Part("problem"), state.problem).FillWidth().Color(m.theme.Danger).FontSize(12)
	} else if state.notice != "" {
		ui.Wrap(c.Part("notice"), state.notice).FillWidth().Muted().FontSize(12)
	}
}

func (m *editorApp) mcpClientSettings(c ui.C) {
	state := &m.appSettings.mcp
	ui.Wrap(c, uiText("已启用的服务会供 AI 自动选用。每次工具调用都需要确认。")).FillWidth().Muted().FontSize(13)
	for _, name := range slices.Sorted(maps.Keys(state.config.Servers)) {
		server := state.config.Servers[name]
		row := c.Part("service").Key(name)
		description := mcpStdio + " · " + server.Command
		if server.URL != "" {
			description = mcpHTTP + " · " + server.URL
		}
		m.applicationSetting(row, name, description, func() {
			enabled := !server.Disabled
			if ui.Switch(row.Part("enabled"), &enabled, "").Label(uiText("启用服务") + " " + name).Changed() {
				c.After(func() {
					server.Disabled = !enabled
					m.updateMCPService(name, name, server)
				})
			}
			test := uiText("测试连接") + " " + name
			if ui.Button(row.Part("test"), test).Icon(refreshIcon).IconOnly().Ghost().Tooltip(test).Disabled(state.probe != nil).Clicked() {
				c.After(func() { m.testMCPServer(name, server) })
			}
			edit := uiText("编辑") + " " + name
			if ui.Button(row.Part("edit"), edit).Icon(modelEditIcon).IconOnly().Ghost().Tooltip(edit).Clicked() {
				m.editMCPService(name, server)
			}
			remove := uiText("移除") + " " + name
			if ui.Button(row.Part("remove"), remove).Icon(closeIcon).IconOnly().Ghost().Tooltip(remove).Clicked() {
				c.After(func() { m.updateMCPService(name, "", editorMCPServer{}) })
			}
		})
	}
	if ui.Button(c.Part("add"), uiText("添加 MCP 服务")).Icon(plusIcon).Outline().
		Disabled(len(state.config.Servers) >= 8).Clicked() {
		m.editMCPService("", editorMCPServer{})
	}
}

func (m *editorApp) editMCPService(name string, server editorMCPServer) {
	form := &mcpServiceForm{original: name, transport: mcpStdio}
	if server.URL != "" {
		form.transport = mcpHTTP
	}
	form.name.SetText(name)
	form.command.SetText(server.Command)
	if len(server.Args) > 0 {
		args, _ := json.Marshal(server.Args)
		form.args.SetText(string(args))
	}
	form.url.SetText(server.URL)
	form.tokenEnv.SetText(server.BearerTokenEnv)
	state := &m.appSettings.mcp
	state.service, state.problem, state.notice = form, "", ""
	state.probe, state.tools = nil, nil
}

func (m *editorApp) mcpServiceEditor(c ui.C, form *mcpServiceForm) {
	state := &m.appSettings.mcp
	field := func(id, label, placeholder string, value *ui.Field) {
		label = uiText(label)
		ui.Text(c, label).FontSize(13)
		ui.TextField(c.Part(id), value, label, placeholder).FillWidth().Height(34)
	}
	field("name", "服务名称", "localDocs", &form.name)
	ui.Text(c, uiText("连接方式")).FontSize(13)
	ui.Select(c.Part("transport"), &form.transport, []string{mcpStdio, mcpHTTP}, nil).Label(uiText("连接方式")).Width(180).Height(34)
	if form.transport == mcpStdio {
		field("command", "启动命令", "node", &form.command)
		field("args", "启动参数（JSON 数组）", `["server.js"]`, &form.args)
	} else {
		field("url", "URL", "https://example.com/mcp", &form.url)
		field("token", "令牌环境变量", "MCP_TOKEN", &form.tokenEnv)
	}
	ui.Row(c.Part("actions")).Gap(8).Children(func() {
		if ui.Button(c.Part("cancel"), uiText("取消")).Outline().Clicked() {
			state.service, state.problem = nil, ""
		}
		if ui.Button(c.Part("save"), uiText("保存服务")).Clicked() {
			c.After(func() {
				name := strings.TrimSpace(form.name.Text())
				if name == "" {
					state.problem = uiText("请输入 MCP 服务名称。")
					return
				}
				if _, exists := state.config.Servers[name]; exists && form.original != name {
					state.problem = uiText("MCP 服务名称已存在。")
					return
				}
				old := state.config.Servers[form.original]
				server := editorMCPServer{Disabled: old.Disabled}
				if form.transport == mcpStdio {
					server.Command = strings.TrimSpace(form.command.Text())
					if args := strings.TrimSpace(form.args.Text()); args != "" && (!strings.HasPrefix(args, "[") || json.Unmarshal([]byte(args), &server.Args) != nil) {
						state.problem = uiText("启动参数必须是 JSON 字符串数组。")
						return
					}
				} else {
					server.URL = strings.TrimSpace(form.url.Text())
					server.BearerTokenEnv = strings.TrimSpace(form.tokenEnv.Text())
				}
				if server.Command == old.Command && server.URL == old.URL && server.BearerTokenEnv == old.BearerTokenEnv && slices.Equal(server.Args, old.Args) {
					server.AllowedTools = old.AllowedTools
				}
				m.updateMCPService(form.original, name, server)
			})
		}
	})
}

func (m *editorApp) updateMCPService(original, name string, server editorMCPServer) {
	state := &m.appSettings.mcp
	config := state.config
	config.Servers = maps.Clone(config.Servers)
	if config.Servers == nil {
		config.Servers = make(map[string]editorMCPServer)
	}
	delete(config.Servers, original)
	if name != "" {
		config.Servers[name] = server
	}
	if err := m.saveMCPSettings(config); err != nil {
		state.problem, state.notice = err.Error(), ""
		return
	}
	state.service = nil
}

func (m *editorApp) testMCPServer(name string, server editorMCPServer) {
	state := &m.appSettings.mcp
	state.probeName = name
	state.tools, state.problem, state.notice = nil, "", ""
	state.probe = ui.NewEffect[[]mcp.Tool, int](func(ctx context.Context) ([]mcp.Tool, error) {
		client, tools, err := discoverAIMCPTools(ctx, server)
		if err != nil {
			return nil, err
		}
		client.Close()
		seen := make(map[string]bool)
		filtered := make([]mcp.Tool, 0, min(250, len(tools)))
		for _, tool := range tools {
			if !validMCPToolName(tool.Name) || seen[tool.Name] {
				continue
			}
			seen[tool.Name] = true
			filtered = append(filtered, tool)
			if len(filtered) == 250 {
				break
			}
		}
		slices.SortFunc(filtered, func(a, b mcp.Tool) int { return strings.Compare(a.Name, b.Name) })
		return filtered, nil
	})
}

func (m *editorApp) mcpTestedTools(c ui.C) {
	state := &m.appSettings.mcp
	if state.probe != nil {
		ui.Effect(c.Part("probe"), state.probe, 0)
		tools, err, ready := state.probe.Take()
		if !ready {
			ui.Text(c, uiText("正在测试连接…")).Muted()
			return
		}
		state.probe = nil
		if err != nil {
			state.problem = limitMCPText(err.Error(), 500)
			return
		}
		state.tools = tools
	}
	if state.tools == nil {
		return
	}
	server, exists := state.config.Servers[state.probeName]
	if !exists {
		return
	}
	ui.Text(c, fmt.Sprintf(uiText("%s 已连接 · %d 个工具"), state.probeName, len(state.tools))).Bold()
	for _, tool := range state.tools {
		row := c.Part("tool").Key(tool.Name)
		enabled := server.allowsTool(tool.Name)
		m.applicationSetting(row, tool.Name, limitMCPText(tool.Description, 260), func() {
			if ui.Switch(row.Part("allowed"), &enabled, "").Label(uiText("允许 AI 使用") + " " + tool.Name).Changed() {
				c.After(func() {
					allowed := make([]string, 0, len(state.tools))
					if server.AllowedTools == nil {
						for _, available := range state.tools {
							allowed = append(allowed, available.Name)
						}
					} else {
						allowed = slices.Clone(*server.AllowedTools)
					}
					if enabled {
						allowed = append(allowed, tool.Name)
					} else {
						allowed = slices.DeleteFunc(allowed, func(name string) bool { return name == tool.Name })
					}
					server.AllowedTools = &allowed
					m.updateMCPService(state.probeName, state.probeName, server)
				})
			}
		})
	}
}

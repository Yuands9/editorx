package editor

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
)

const mcpConfigurationFile = "mcp.json"

type editorMCPConfig struct {
	Servers map[string]editorMCPServer `json:"mcpServers"`
}

type editorMCPServer struct {
	Command        string    `json:"command,omitempty"`
	Args           []string  `json:"args,omitempty"`
	URL            string    `json:"url,omitempty"`
	BearerTokenEnv string    `json:"bearerTokenEnv,omitempty"`
	Disabled       bool      `json:"disabled,omitempty"`
	AllowedTools   *[]string `json:"allowedTools,omitempty"`
}

func (server editorMCPServer) enabled() bool {
	return !server.Disabled && (server.AllowedTools == nil || len(*server.AllowedTools) != 0)
}

func (server editorMCPServer) allowsTool(name string) bool {
	return server.AllowedTools == nil || slices.Contains(*server.AllowedTools, name)
}

func readEditorMCPConfig(directory string) (editorMCPConfig, error) {
	data, err := readTextAsset(filepath.Join(directory, mcpConfigurationFile), 64<<10)
	if errors.Is(err, os.ErrNotExist) {
		return editorMCPConfig{}, nil
	}
	if err != nil {
		return editorMCPConfig{}, err
	}
	return decodeEditorMCPConfig([]byte(data))
}

func decodeEditorMCPConfig(data []byte) (editorMCPConfig, error) {
	var config editorMCPConfig
	// Older desktop builds persisted listener and logging options in the same file.
	var stored struct {
		editorMCPConfig
		LegacySharing json.RawMessage `json:"shareEditorContext"`
		LegacyLogDays json.RawMessage `json:"logDays"`
		LegacyLogMiB  json.RawMessage `json:"logMiB"`
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if len(data) > 64<<10 || !bytes.HasPrefix(bytes.TrimSpace(data), []byte("{")) {
		return config, errors.New(uiText("MCP 配置必须为 JSON 对象，大小不得超过 64 KB"))
	}
	if err := decoder.Decode(&stored); err != nil {
		return config, err
	}
	if err := decoder.Decode(new(json.RawMessage)); err != io.EOF {
		return config, errors.New(uiText("MCP 配置最后还有额外内容"))
	}
	config = stored.editorMCPConfig
	if len(config.Servers) > 8 {
		return config, errors.New(uiText("最多可配置 8 个 MCP 服务"))
	}
	for name, server := range config.Servers {
		if name == "" || len(name) > 48 || strings.ContainsFunc(name, func(r rune) bool {
			return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '-' && r != '_'
		}) {
			return config, errors.New(uiText("MCP 服务名称只能包含字母、数字、下划线或连字符"))
		}
		if server.AllowedTools != nil {
			if len(*server.AllowedTools) > 250 {
				return config, errors.New(uiText("每个 MCP 服务最多授权 250 个工具"))
			}
			for _, tool := range *server.AllowedTools {
				if !validMCPToolName(tool) {
					return config, errors.New(uiText("MCP 工具名称无效"))
				}
			}
		}
		if (server.Command == "") == (server.URL == "") || len(server.Args) > 32 {
			return config, fmt.Errorf(uiText("MCP 服务 %s 需要填写 Command 或 URL，命令参数最多 32 个"), name)
		}
		if server.URL == "" {
			if server.BearerTokenEnv != "" || strings.TrimSpace(server.Command) == "" || strings.ContainsRune(server.Command, 0) {
				return config, fmt.Errorf(uiText("MCP 服务 %s 的命令或认证设置无效"), name)
			}
			continue
		}
		address, err := url.Parse(server.URL)
		if err != nil || address.Hostname() == "" || address.User != nil || address.RawQuery != "" || address.ForceQuery || address.Fragment != "" ||
			address.Scheme != "https" && !(address.Scheme == "http" && aiLocalHost(address.Hostname())) || len(server.Args) != 0 {
			return config, fmt.Errorf(uiText("MCP 服务 %s 需要使用 HTTPS URL，本机地址可以使用 HTTP"), name)
		}
		if server.BearerTokenEnv != "" && strings.ContainsAny(server.BearerTokenEnv, "=\x00\r\n ") {
			return config, fmt.Errorf(uiText("MCP 服务 %s 的令牌环境变量名称无效"), name)
		}
	}
	return config, nil
}

func saveEditorMCPConfig(directory string, config editorMCPConfig) error {
	if err := os.MkdirAll(directory, 0700); err != nil {
		return err
	}
	return writeFileAtomically(filepath.Join(directory, mcpConfigurationFile), func(writer io.Writer) error {
		encoder := json.NewEncoder(writer)
		encoder.SetIndent("", "  ")
		return encoder.Encode(config)
	})
}

func validMCPToolName(name string) bool {
	return name != "" && len(name) <= 128 && !strings.ContainsFunc(name, unicode.IsControl)
}

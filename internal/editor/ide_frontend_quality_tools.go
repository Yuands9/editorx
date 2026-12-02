package editor

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/vivaui/viva/text"
)

var errFrontendToolMissing = errors.New("frontend tool not installed")

type frontendDiagnostic struct {
	location            lspLocation
	tool, code, message string
	warning             bool
	span                text.Span
}

func frontendToolPath(root, path, tool string) (entry, directory string, legacyESLint bool) {
	// Search project packages first, including dependencies hoisted above a workspace member.
	var flatDirectory, legacyDirectory string
	directory = root
	for folder := filepath.Dir(path); ; folder = filepath.Dir(folder) {
		inProject := gitPathWithin(root, folder)
		if entry == "" {
			manifestPath := filepath.Join(folder, "node_modules", tool, "package.json")
			if raw, err := readTextAsset(manifestPath, 256<<10); err == nil {
				var manifest struct{ Bin json.RawMessage }
				if json.Unmarshal(raw, &manifest) == nil {
					var bin string
					if json.Unmarshal(manifest.Bin, &bin) != nil {
						var bins map[string]string
						if json.Unmarshal(manifest.Bin, &bins) == nil {
							bin = bins[tool]
						}
					}
					base := filepath.Dir(manifestPath)
					candidate := filepath.Join(base, bin)
					if bin != "" && gitPathWithin(base, candidate) {
						if info, err := os.Stat(candidate); err == nil && info.Mode().IsRegular() {
							entry = candidate
						}
					}
				}
			}
		}
		if inProject && tool == "eslint" && flatDirectory == "" {
			if configExists(folder, "eslint.config.js", "eslint.config.mjs", "eslint.config.cjs", "eslint.config.ts", "eslint.config.mts", "eslint.config.cts") {
				flatDirectory = folder
			} else if legacyDirectory == "" && legacyESLintConfig(folder) {
				legacyDirectory = folder
			}
		}
		if folder == filepath.Dir(folder) || (!inProject && entry != "") {
			break
		}
	}
	if tool == "eslint" {
		if flatDirectory != "" {
			return entry, flatDirectory, false
		}
		return entry, legacyDirectory, legacyDirectory != ""
	}
	return entry, directory, false
}

func configExists(directory string, names ...string) bool {
	for _, name := range names {
		if info, err := os.Stat(filepath.Join(directory, name)); err == nil && info.Mode().IsRegular() {
			return true
		}
	}
	return false
}

func legacyESLintConfig(folder string) bool {
	if configExists(folder, ".eslintrc", ".eslintrc.js", ".eslintrc.cjs", ".eslintrc.json", ".eslintrc.yaml", ".eslintrc.yml") {
		return true
	}
	raw, err := readTextAsset(filepath.Join(folder, "package.json"), 1<<20)
	var manifest struct{ ESLintConfig json.RawMessage }
	return err == nil && json.Unmarshal(raw, &manifest) == nil && len(manifest.ESLintConfig) != 0
}

type frontendToolOutput struct {
	bytes.Buffer
	limit     int
	truncated bool
}

func (out *frontendToolOutput) Write(value []byte) (int, error) {
	length := min(len(value), out.limit-out.Len())
	_, _ = out.Buffer.Write(value[:length])
	out.truncated = out.truncated || length != len(value)
	return len(value), nil
}

func runFrontendQualityTool(ctx context.Context, directory, entry, tool, source, preferredNode string, legacy bool, args ...string) ([]byte, error) {
	node, err := lookupIDERuntime(toolName("node.exe"), preferredNode)
	if err != nil {
		return nil, errors.New(uiText("未找到 Node.js，无法运行前端工具。"))
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, node, append([]string{entry}, args...)...)
	command.Dir, command.WaitDelay = directory, time.Second
	command.Stdin = strings.NewReader(source)
	if legacy {
		command.Env = append(os.Environ(), "ESLINT_USE_FLAT_CONFIG=false")
	}
	out, diagnostic := frontendToolOutput{limit: 8 << 20}, frontendToolOutput{limit: 4096}
	command.Stdout, command.Stderr = &out, &diagnostic
	configureCustomTool(command)
	err = runEditorTool(command)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if out.truncated {
		return nil, errors.New(uiText("前端工具输出超过大小限制。"))
	}
	var exit *exec.ExitError
	if err == nil || tool == "ESLint" && errors.As(err, &exit) && exit.ExitCode() == 1 && out.Len() > 0 {
		return out.Bytes(), nil
	}
	if message := strings.TrimSpace(diagnostic.String()); message != "" {
		return nil, errors.New(message)
	}
	return nil, err
}

func lintFrontend(ctx context.Context, root, path, source string, tools ideRuntimeToolPaths) ([]frontendDiagnostic, error) {
	entry, directory, legacy := frontendToolPath(root, path, "eslint")
	if override := tools["ESLint"]; override != "" {
		entry, directory = override, firstRuntimePath(directory, root)
	}
	if entry == "" || directory == "" {
		return nil, nil
	}
	raw, err := runFrontendQualityTool(ctx, directory, entry, "ESLint", source, tools["Node.js"], legacy,
		"--stdin", "--stdin-filename", path, "--format", "json", "--no-color")
	if err != nil {
		return nil, err
	}
	var files []struct {
		Messages []struct {
			RuleID, Message                            string
			Severity, Line, Column, EndLine, EndColumn int
		}
	}
	if err := json.Unmarshal(raw, &files); err != nil {
		return nil, err
	}
	var problems []frontendDiagnostic
	uri := lspFileURI(path)
	for _, file := range files {
		for _, item := range file.Messages {
			if item.Line < 1 || item.Column < 1 || item.Severity == 0 || item.Message == "" {
				continue
			}
			start := lspPosition{Line: item.Line - 1, Character: item.Column - 1}
			end := start
			if item.EndLine > 0 && item.EndColumn > 0 {
				end = lspPosition{Line: item.EndLine - 1, Character: item.EndColumn - 1}
			}
			problems = append(problems, frontendDiagnostic{location: lspLocation{uri, lspRange{Start: start, End: end}},
				tool: "ESLint", code: item.RuleID, message: item.Message, warning: item.Severity == 1})
			if len(problems) >= 150 {
				return problems, nil
			}
		}
	}
	return problems, nil
}

func formatFrontend(ctx context.Context, root, path, source string, tools ideRuntimeToolPaths) (string, error) {
	entry, directory, _ := frontendToolPath(root, path, "prettier")
	if override := tools["Prettier"]; override != "" {
		entry, directory = override, firstRuntimePath(directory, root)
	}
	if entry == "" {
		return source, errFrontendToolMissing
	}
	raw, err := runFrontendQualityTool(ctx, directory, entry, "Prettier", source, tools["Node.js"], false, "--stdin-filepath", path)
	if err != nil {
		return source, err
	}
	if !utf8.Valid(raw) || bytes.IndexByte(raw, 0) >= 0 {
		return source, fmt.Errorf("Prettier: %s", uiText("输出不是有效文本。"))
	}
	return strings.ReplaceAll(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\r", "\n"), nil
}

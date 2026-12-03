package editor

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/vivaui/viva/ui"
)

type ideBuildDiagnostic struct {
	path, message string
	line, column  int
}

var ideBuildANSI = regexp.MustCompile("\\x1b\\[[0-9;]*[A-Za-z]")
var ideMavenDiagnostic = regexp.MustCompile("^(?:\\[ERROR\\]\\s*)?(.+\\.java):\\[(\\d+)(?:,\\s*(\\d+))?\\]\\s*(.*)$")
var ideJavacDiagnostic = regexp.MustCompile("^(.+\\.java):(\\d+)(?::(\\d+))?:\\s*(?:error:|错误[:：])?\\s*(.*)$")

const frontendDiagnosticExtension = `(?:vue|[cm]?tsx?|[cm]?jsx?|css|scss|less)`

var ideTypeScriptDiagnostic = regexp.MustCompile(`(?i)^(.+\.` + frontendDiagnosticExtension + `)\((\d+),\s*(\d+)\):\s*(.*)$`)
var ideFrontendDiagnostic = regexp.MustCompile(`(?i)^(?:file:\s*|\[vite:[^]]+\]\s*)?(.+\.` + frontendDiagnosticExtension + `):(\d+):(\d+)(?:(?:\s*:\s*|\s+-\s+)(.*))?$`)

func parseIDEBuildDiagnostic(directory, line string) (ideBuildDiagnostic, bool) {
	line = strings.TrimSpace(ideBuildANSI.ReplaceAllString(decodeIDEBuildText(line), ""))
	match := ideMavenDiagnostic.FindStringSubmatch(line)
	if match == nil {
		match = ideJavacDiagnostic.FindStringSubmatch(line)
	}
	if match == nil {
		match = ideTypeScriptDiagnostic.FindStringSubmatch(line)
	}
	if match == nil {
		match = ideFrontendDiagnostic.FindStringSubmatch(line)
	}
	if match == nil {
		return ideBuildDiagnostic{}, false
	}
	path := strings.TrimSpace(match[1])
	// Maven's compiler plugin also reports Windows files as /D:/folder/File.java.
	if len(path) > 3 && path[0] == '/' && path[2] == ':' && ((path[1] >= 'A' && path[1] <= 'Z') || (path[1] >= 'a' && path[1] <= 'z')) {
		path = path[1:]
	}
	path = filepath.FromSlash(path)
	if !filepath.IsAbs(path) {
		path = filepath.Join(directory, path)
	}
	number, _ := strconv.Atoi(match[2])
	column, _ := strconv.Atoi(match[3])
	if number < 1 {
		return ideBuildDiagnostic{}, false
	}
	return ideBuildDiagnostic{filepath.Clean(path), strings.TrimSpace(match[4]), number, max(1, column)}, true
}

func (task *ideBuildRun) recordDiagnostics(data []byte) {
	// Called while holding task.mu; chunks may divide paths or UTF-8 characters.
	task.pending += string(data)
	for {
		line, rest, ok := strings.Cut(task.pending, "\n")
		if !ok {
			break
		}
		task.pending = rest
		if task.debugPort != nil {
			if port := springDebugPort(line); port != 0 {
				select {
				case task.debugPort <- port:
				default:
				}
			}
		}
		if task.maven != nil {
			task.maven.record(line)
		}
		if len(task.diagnostics) >= 500 {
			continue
		}
		if diagnostic, ok := parseIDEBuildDiagnostic(firstRuntimePath(task.commandDirectory, task.directory), line); ok {
			duplicate := false
			for _, prior := range task.diagnostics {
				if prior == diagnostic {
					duplicate = true
					break
				}
			}
			if !duplicate {
				task.diagnostics = append(task.diagnostics, diagnostic)
			}
		}
	}
	if len(task.pending) > 32<<10 {
		task.pending = task.pending[len(task.pending)-(32<<10):]
	}
}

func (m *editorApp) openBuildDiagnostic(diagnostic ideBuildDiagnostic) {
	if info, err := os.Stat(diagnostic.path); err != nil || !info.Mode().IsRegular() {
		m.ide.build.activeOutput().status = uiText("无法打开编译错误对应的源文件") + " · " + diagnostic.path
		return
	}
	location := lspLocation{Range: lspRange{Start: lspPosition{Line: diagnostic.line - 1, Character: diagnostic.column - 1}}}
	m.openIDELocation(location, diagnostic.path)
}

func (m *editorApp) ideBuildProblems(c ui.C, state *ideBuildOutput, blocked bool) {
	area := ui.List(c, &state.problemList, len(state.diagnostics), func(row ui.ListRow) {
		diagnostic := state.diagnostics[row.Index]
		path := diagnostic.path
		if rel, err := filepath.Rel(state.output.directory, path); err == nil && !strings.HasPrefix(rel, "..") {
			path = rel
		}
		label := fmt.Sprintf("%s:%d:%d  %s", path, diagnostic.line, diagnostic.column, diagnostic.message)
		ui.Row(row.C).FillWidth().Height(28).Items(ui.Center).Children(func() {
			button := ui.Button(row.C.Part("open"), label).Icon(ideProblemIcon).ButtonRecipe(m.diagnosticButtonLook(false)).
				Ghost().Grow(1).MinWidth(0).Height(27).PadX(12).Justify(ui.Start).FontSize(12).Ellipsis().Disabled(blocked)
			if state.mavenPane == nil {
				button.Tooltip(label)
			}
			if button.Clicked() {
				row.C.After(func() { m.openBuildDiagnostic(diagnostic) })
			}
			m.aiProblemButton(row.C.Part("ask"), diagnostic.path, diagnostic.line, diagnostic.column, diagnostic.message, blocked)
		})
	}).FillWidth().Grow(1).MinHeight(0).Scrollbars()
	preserveIDEToolScroll(area, &state.problemScroll, nil)
}

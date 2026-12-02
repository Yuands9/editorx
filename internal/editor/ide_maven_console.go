package editor

import (
	"fmt"
	"strings"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/codeeditor"
)

type mavenBuildSummary struct {
	errors, warnings int
	elapsed          string
}

func (summary *mavenBuildSummary) record(line string) {
	if strings.ContainsRune(line, '\x1b') {
		line = ideBuildANSI.ReplaceAllString(line, "")
	}
	switch {
	case strings.HasPrefix(line, "[ERROR]"):
		if strings.TrimSpace(line[len("[ERROR]"):]) != "" {
			summary.errors++
		}
	case strings.HasPrefix(line, "[WARNING]"):
		if strings.TrimSpace(line[len("[WARNING]"):]) != "" {
			summary.warnings++
		}
	case strings.HasPrefix(line, "[WARN]"):
		if strings.TrimSpace(line[len("[WARN]"):]) != "" {
			summary.warnings++
		}
	case strings.HasPrefix(line, "[INFO] Total time:"):
		summary.elapsed = strings.TrimSpace(line[len("[INFO] Total time:"):])
	}
}

func (m *editorApp) highlightMavenLog(_ string, line string, runs []components.CodeEditorRun) []components.CodeEditorRun {
	level, message, ok := strings.Cut(line, "]")
	if !ok {
		return runs
	}
	switch level {
	case "[ERROR", "[WARNING", "[WARN":
		return append(runs, components.CodeEditorRun{Start: 0, End: len(line), Color: m.diagnosticInk(level != "[ERROR")})
	case "[INFO":
		runs = append(runs, components.CodeEditorRun{Start: 0, End: len(level) + 1, Color: m.theme.Ring})
	}
	if level != "[INFO" {
		return runs
	}
	body := strings.TrimSpace(message)
	if _, result, reactor := strings.Cut(body, " ..."); reactor {
		body = strings.TrimLeft(result, ". ")
	}
	status, _, _ := strings.Cut(body, " [")
	switch status {
	case "SUCCESS", "BUILD SUCCESS":
		ink := gfx.RGB(117, 183, 125)
		if m.light {
			ink = gfx.RGB(44, 115, 63)
		}
		return append(runs, components.CodeEditorRun{Start: strings.LastIndex(line, status), End: len(line), Color: ink})
	case "FAILURE", "BUILD FAILURE":
		return append(runs, components.CodeEditorRun{Start: strings.LastIndex(line, status), End: len(line), Color: m.diagnosticInk(false)})
	case "SKIPPED":
		return append(runs, components.CodeEditorRun{Start: strings.LastIndex(line, status), End: len(line), Color: m.theme.MutedForeground})
	}
	return runs
}

func (m *editorApp) mavenOutput(c ui.C, build *ideBuildOutput, blocked bool) {
	pane := build.mavenPane
	if pane == nil {
		return
	}
	pane.view.Snapshot.Highlight = m.highlightMavenLog
	pane.view.Snapshot.FontSize = 12
	pane.view.Snapshot.LineNumbers = false
	pane.view.Snapshot.ShowIndentGuides = false
	pane.view.Snapshot.CurrentLine = false
	pane.view.Snapshot.MatchBrackets = false
	pane.view.Snapshot.Disabled = blocked
	ui.Row(c).FillWidth().Grow(1).MinHeight(0).Gap(5).Children(func() {
		if build.showTests && len(build.testRows) != 0 {
			ui.Column(c.Part("tests")).Width(min(330, c.Bounds().Width*0.45)).FillHeight().MinHeight(0).
				Radius(5).Background(m.theme.Card).Clip().Children(func() {
				m.mavenTestResultsPanel(c.Part("results"), build, blocked)
			})
		} else if build.mavenProblems && len(build.diagnostics) != 0 {
			ui.Column(c.Part("problems")).Width(min(320, c.Bounds().Width*0.28)).FillHeight().MinHeight(0).
				Radius(5).Background(m.theme.Card).Clip().Children(func() {
				m.ideBuildProblems(c.Part("locations"), build, blocked)
			})
		}
		codeeditor.View(c.Part("log"), uiText("构建输出"), pane.view).Grow(1).MinWidth(0).FillHeight().MinHeight(0).
			DrawOver(func(d *ui.DrawContext) {
				if pane.restoreScroll != nil {
					pane.view.Code.SetScrollX(pane.restoreScroll.X)
					pane.view.Code.SetScrollY(pane.restoreScroll.Y)
					pane.restoreScroll = nil
					d.Canvas.RequestFrame()
				}
			})
	})
}

func (m *editorApp) mavenOutputSummary(c ui.C, tab *mavenRunTab, blocked bool) {
	build := &tab.ideBuildOutput
	if len(build.testRows) != 0 {
		label := uiText("测试结果")
		if count := build.tests.counts[mavenTestFailed]; count != 0 {
			label = fmt.Sprintf(uiText("%d 个测试失败"), count)
		}
		button := ui.Button(c.Part("tests"), label).Ghost().Height(26).Disabled(blocked)
		if build.showTests {
			button.Secondary()
		}
		if button.Clicked() {
			build.showTests = !build.showTests
		}
	}
	for _, item := range []struct {
		label   string
		count   int
		warning bool
	}{{"%d 个错误", build.mavenSummary.errors, false}, {"%d 个警告", build.mavenSummary.warnings, true}} {
		if item.count != 0 {
			ui.Text(c.Key(item.label), fmt.Sprintf(uiText(item.label), item.count)).FontSize(11).Color(m.diagnosticInk(item.warning))
		}
	}
	if elapsed := build.mavenSummary.elapsed; len(tab.commands) <= 1 && elapsed != "" {
		ui.Text(c.Part("elapsed"), elapsed).FontSize(11).Muted()
	}
	if len(build.diagnostics) != 0 {
		button := ui.Button(c.Part("show-problems"), uiText("编译问题")).Ghost().Height(26).Disabled(blocked)
		if build.mavenProblems {
			button.Secondary()
		}
		if button.Clicked() {
			build.mavenProblems = !build.mavenProblems
			build.showTests = false
		}
	}
}

package editor

import (
	"fmt"
	"slices"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"
)

func (m *editorApp) ideDiagnosticSummary(c ui.C, tab *editorTab, blocked bool) {
	errors, warnings := len(m.ide.java.inspection.result.byFile[tab.doc.path]), 0
	if check := tab.frontendProblems; !m.editorPrefs.DisableFrontendDiagnostics && check.current(tab) {
		for _, group := range [][]frontendDiagnostic{check.types, check.lint} {
			for _, issue := range group {
				if issue.warning {
					warnings++
				} else {
					errors++
				}
			}
		}
	}
	for _, entry := range []struct {
		count   int
		label   string
		warning bool
	}{{errors, "%d 个错误", false}, {warnings, "%d 个警告", true}} {
		if entry.count == 0 {
			continue
		}
		if ui.Button(c.Key(entry.label), fmt.Sprintf(uiText(entry.label), entry.count)).Icon(ideProblemIcon).
			ButtonRecipe(m.diagnosticButtonLook(entry.warning)).Ghost().Height(25).
			Tooltip(uiText("查看当前文件的问题")).Disabled(blocked).Clicked() {
			c.After(func() { m.showIDETool(ideProblems) })
		}
	}
}

func (m *editorApp) ideProjectProblemsSummary(c ui.C, blocked bool) {
	count := len(m.ide.java.inspection.result.problems) + len(m.ide.build.activeOutput().diagnostics)
	if !m.editorPrefs.DisableFrontendDiagnostics {
		frontendCount := 0
		for _, tab := range m.tabs {
			if check := tab.frontendProblems; check.current(tab) {
				frontendCount += check.count()
			}
		}
		count += min(frontendCount, 500)
	}
	if count == 0 {
		return
	}
	label := fmt.Sprintf(uiText("%d 个项目问题"), count)
	if ui.Button(c, label).Icon(ideProblemIcon).Ghost().Height(24).FontSize(12).
		Tooltip(label + " · Alt+6").Disabled(blocked).Clicked() {
		c.After(func() { m.showIDETool(ideProblems) })
	}
}

func (m *editorApp) diagnosticInk(warning bool) gfx.Color {
	if warning {
		color, _ := m.diskWarningColors()
		return color
	}
	if m.light {
		return gfx.RGB(174, 53, 68)
	}
	return gfx.RGB(229, 118, 130)
}

func (m *editorApp) diagnosticButtonLook(warning bool) func(gfx.Theme, components.ButtonVariant, gfx.State) components.ButtonLook {
	return func(theme gfx.Theme, variant components.ButtonVariant, state gfx.State) components.ButtonLook {
		look := editorControlStyles.Button(theme, variant, state)
		if !state.Disabled {
			look.Foreground = m.diagnosticInk(warning)
		}
		return look
	}
}

func (m *editorApp) diagnosticUnderline(spans []text.Span, warning bool) components.CodeEditorMarkLayer {
	slices.SortFunc(spans, func(a, b text.Span) int { return a.Start - b.Start })
	count := 0
	for _, span := range spans {
		if count > 0 && span.Start <= spans[count-1].End {
			spans[count-1].End = max(span.End, spans[count-1].End)
		} else {
			spans[count] = span
			count++
		}
	}
	return components.CodeEditorMarkLayer{Spans: spans[:count], Color: m.diagnosticInk(warning), Underline: true}
}

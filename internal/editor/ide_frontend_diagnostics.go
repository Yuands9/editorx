package editor

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"
)

const frontendCheckDelay = 650 * time.Millisecond

type frontendDocumentProblems struct {
	editor                   *text.Editor
	path                     string
	revision                 uint64
	root                     string
	catalogVersion           uint64
	drafts                   []frontendDiagnosticDraft
	due                      time.Time
	typeStarted, lintStarted bool
	types, lint              []frontendDiagnostic
	typeError, lintError     string
}

type frontendDiagnosticDraft struct {
	tabID    int
	path     string
	revision uint64
}

func (check *frontendDocumentProblems) current(tab *editorTab) bool {
	return check != nil && tab != nil && tab.source.text == check.editor &&
		tab.doc.path == check.path && tab.source.text.TrackEdits() == check.revision
}

func (check *frontendDocumentProblems) count() int {
	return len(check.types) + len(check.lint)
}

func frontendTypeDiagnostics(ctx context.Context, server *ideLanguageServer, path string) ([]frontendDiagnostic, error) {
	type position struct{ Line, Offset int }
	var problems []frontendDiagnostic
	for _, command := range []string{"syntacticDiagnosticsSync", "semanticDiagnosticsSync"} {
		var response struct {
			Body []struct {
				Start, End     position
				Text, Category string
				Code           int
			}
		}
		args := map[string]string{"file": filepath.ToSlash(path)}
		var err error
		if server.rpc.tsserver {
			err = server.rpc.call(ctx, command, args, &response.Body)
		} else {
			err = server.rpc.call(ctx, "workspace/executeCommand", map[string]any{
				"command":   "typescript.tsserverRequest",
				"arguments": []any{command, args, map[string]any{"executionTarget": 0, "expectsResult": true}},
			}, &response)
		}
		if err != nil {
			return problems, err
		}
		for _, item := range response.Body {
			if item.Start.Line < 1 || item.Start.Offset < 1 ||
				item.Text == "" || item.Category != "error" && item.Category != "warning" {
				continue
			}
			start := lspPosition{Line: item.Start.Line - 1, Character: item.Start.Offset - 1}
			end := lspPosition{Line: item.End.Line - 1, Character: item.End.Offset - 1}
			location := lspLocation{lspFileURI(path), lspRange{Start: start, End: end}}
			problems = append(problems, frontendDiagnostic{location: location, tool: "TypeScript",
				code: fmt.Sprintf("TS%d", item.Code), message: item.Text, warning: item.Category == "warning"})
			if len(problems) >= 150 {
				return problems, nil
			}
		}
	}
	return problems, nil
}

func (m *editorApp) updateFrontendChecks(c ui.C) {
	s := &m.ide.frontend
	defer func() {
		if s.lint != nil {
			ui.Effect(c.Part("eslint"), s.lint, 0)
		}
	}()
	if s.lint != nil {
		if problems, err, done := s.lint.Take(); done {
			check := s.lintCheck
			s.lint, s.lintCheck = nil, nil
			check.lint = problems
			if err != nil {
				check.lintError = err.Error()
			}
		}
	}
	tab := m.active
	if m.editorPrefs.DisableFrontendDiagnostics || !m.frontendTab(tab) || m.editorSplit != nil ||
		tab.source.text.CompositionActive() {
		s.checkingTab = nil
		return
	}
	root := m.projectRoot(tab.doc.path)
	if root == "" {
		s.checkingTab = nil
		return
	}
	now := time.Now()
	catalog := m.watchedProjectCatalog(root)
	var version uint64
	if catalog != nil {
		version = catalog.version.Load()
	}
	drafts := s.checkDrafts[:0]
	for _, other := range m.tabs {
		if m.frontendTab(other) && gitPathWithin(root, other.doc.path) && other.modified() {
			drafts = append(drafts, frontendDiagnosticDraft{other.id, other.doc.path, other.source.text.TrackEdits()})
		}
	}
	if len(drafts) < len(s.checkDrafts) {
		clear(s.checkDrafts[len(drafts):])
	}
	s.checkDrafts = drafts
	check := tab.frontendProblems
	if !check.current(tab) || check.root != root || check.catalogVersion != version || !slices.Equal(check.drafts, drafts) {
		if s.lintCheck != nil && s.lintCheck == check {
			s.lint, s.lintCheck = nil, nil
		}
		check = &frontendDocumentProblems{
			editor: tab.source.text, path: tab.doc.path, revision: tab.source.text.TrackEdits(),
			root: root, catalogVersion: version, drafts: slices.Clone(drafts), due: now.Add(frontendCheckDelay),
		}
		tab.frontendProblems = check
	}
	s.checkingTab = tab
	if check.lintStarted && check.typeStarted {
		return
	}
	if now.Before(check.due) {
		if canvas := c.Canvas(); canvas != nil {
			canvas.RequestFrameIn(check.due.Sub(now))
		}
		return
	}
	if !m.interactionBlocked() && !m.appSettings.open {
		if !check.typeStarted && s.request == nil && s.install == nil {
			check.typeStarted = true
			m.requestFrontend("diagnostics")
		}
		if !check.lintStarted && s.lint == nil {
			check.lintStarted = true
			s.lintCheck = check
			path, source, data := check.path, tab.source.text.CommittedString(), m.dataDirectory
			s.lint = ui.NewEffect[[]frontendDiagnostic, int](func(ctx context.Context) ([]frontendDiagnostic, error) {
				problems, err := lintFrontend(ctx, root, path, source, readIDERuntimeToolPaths(data, root))
				return setFrontendDiagnosticSpans(source, problems), err
			})
		}
	}
}

func (s *ideFrontendLanguage) finishTypeDiagnostics(reply ideFrontendReply, err error) {
	if reply.check == nil || !reply.check.current(s.tab) || s.tab.frontendProblems != reply.check {
		return
	}
	reply.check.types = reply.diagnostics
	if err != nil {
		reply.check.typeError = err.Error()
	}
}

func setFrontendDiagnosticSpans(source string, problems []frontendDiagnostic) []frontendDiagnostic {
	if len(problems) == 0 {
		return problems
	}
	sort.SliceStable(problems, func(i, j int) bool {
		a, b := problems[i].location.Range.Start, problems[j].location.Range.Start
		if a.Line != b.Line {
			return a.Line < b.Line
		}
		return a.Character < b.Character
	})
	for i := range problems {
		issue := &problems[i]
		at, ok := lspPositionOffset(source, issue.location.Range.Start)
		if !ok {
			continue
		}
		end, _ := lspPositionOffset(source, issue.location.Range.End)
		if end <= at && at < len(source) && source[at] != '\n' {
			_, size := utf8.DecodeRuneInString(source[at:])
			end = at + size
		}
		if end > at {
			issue.span = text.Span{Start: at, End: end}
		}
	}
	return problems
}

func (m *editorApp) markFrontendDiagnostics(tab *editorTab) {
	check := tab.frontendProblems
	if m.editorPrefs.DisableFrontendDiagnostics || !check.current(tab) || check.count() == 0 {
		return
	}
	var errors, warnings []text.Span
	for _, issues := range [][]frontendDiagnostic{check.types, check.lint} {
		for _, issue := range issues {
			if issue.span.End == 0 {
				continue
			}
			if issue.warning {
				warnings = append(warnings, issue.span)
			} else {
				errors = append(errors, issue.span)
			}
		}
	}
	tab.source.view.Snapshot.MarkLayers = []components.CodeEditorMarkLayer{
		m.diagnosticUnderline(warnings, true), m.diagnosticUnderline(errors, false),
	}
}

func (m *editorApp) frontendProblemsPanel(c ui.C, blocked bool) bool {
	if m.editorPrefs.DisableFrontendDiagnostics {
		return false
	}
	var problems []frontendDiagnostic
	for _, tab := range m.tabs {
		if check := tab.frontendProblems; check.current(tab) {
			problems = append(problems, check.types...)
			problems = append(problems, check.lint...)
			if len(problems) >= 500 {
				problems = problems[:500]
				break
			}
		}
	}
	shown := len(problems) > 0
	if tab := m.active; tab != nil {
		if check := tab.frontendProblems; check.current(tab) {
			for _, tool := range []struct{ name, problem string }{{"TypeScript", check.typeError}, {"ESLint", check.lintError}} {
				if tool.problem != "" {
					shown = true
					line, _, _ := strings.Cut(tool.problem, "\n")
					ui.Wrap(c.Key(tool.name), tool.name+" · "+line).FontSize(12).Color(m.diagnosticInk(false)).PadX(10).FillWidth()
				}
			}
		}
	}
	if len(problems) == 0 {
		return shown
	}
	s := &m.ide.frontend
	ui.Text(c.Part("heading"), uiText("前端检查")).Muted().PadX(10).PadY(5)
	area := ui.List(c.Part("list"), &s.problemList, len(problems), func(row ui.ListRow) {
		problem := problems[row.Index]
		path := lspURIPath(problem.location.URI)
		pos := problem.location.Range.Start
		tool := problem.tool
		if problem.code != "" {
			tool += " " + problem.code
		}
		label := fmt.Sprintf("%s:%d:%d  %s · %s", filepath.Base(path), pos.Line+1, pos.Character+1, tool,
			strings.Join(strings.Fields(problem.message), " "))
		ui.Row(row.C).FillWidth().Height(28).Items(ui.Center).Children(func() {
			if ui.Button(row.C.Part("open"), label).Icon(ideProblemIcon).ButtonRecipe(m.diagnosticButtonLook(problem.warning)).
				Ghost().Grow(1).MinWidth(0).Height(28).PadX(10).Justify(ui.Start).FontSize(12).
				Ellipsis().Tooltip(path + "\n" + label).Disabled(blocked).Clicked() {
				row.C.After(func() { m.openIDELocation(problem.location, path) })
			}
			m.aiProblemButton(row.C.Part("ask"), path, pos.Line+1, pos.Character+1, tool+" · "+problem.message, blocked)
		})
	}).FillWidth().Grow(1).MinHeight(0).Scrollbars()
	preserveIDEToolScroll(area, &s.problemScroll, nil)
	return true
}

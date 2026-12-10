package editor

import (
	"context"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"
)

type javaInspectionProblem struct {
	location lspLocation
	span     text.Span
	method   string
	syntax   string
}

type javaInspectionDocument struct {
	tab      *editorTab
	path     string
	revision uint64
}

type javaInspectionResult struct {
	index    *javaSourceIndex
	problems []javaInspectionProblem
	byFile   map[string][]javaInspectionProblem
}

type ideJavaInspection struct {
	root       string
	index      *javaSourceIndex
	catalog    *projectFileCatalog
	generation uint64
	docs       []javaInspectionDocument
	job        *ui.EffectState[javaInspectionResult, int]
	result     javaInspectionResult
	list       ui.ListState
	scroll     float32
}

func (index *javaSourceIndex) completeJavaAncestry(receiver string, seen map[string]bool) bool {
	if receiver == "java.lang.Object" || receiver == "Object" {
		return true
	}
	if seen[receiver] {
		return true
	}
	if len(seen) >= 64 {
		return false
	}
	seen[receiver] = true
	types := index.resolveTypes(nil, receiver)
	if len(types) != 1 {
		return false
	}
	typ := types[0]
	bindings := index.typeBindings(typ, receiver)
	for _, parent := range typ.parents {
		if !index.completeJavaAncestry(index.canonicalType(typ.file, parent, bindings), seen) {
			return false
		}
	}
	return true
}

// Qualified constructor expressions such as new Outer.Inner() are not method calls.
func javaConstructorStart(tokens []javaSourceToken, at int) int {
	for at >= 2 && tokens[at-1].value == "." && tokens[at-2].identifier {
		at -= 2
	}
	if at > 0 && tokens[at-1].value == "new" {
		return at
	}
	return -1
}

func javaSyntaxProblems(file *javaSourceFile, source string, tokens []javaSourceToken) []javaInspectionProblem {
	var openings []javaSourceToken
	var problems []javaInspectionProblem
	report := func(token javaSourceToken, label string) {
		if len(problems) >= 20 {
			return
		}
		problems = append(problems, javaInspectionProblem{
			location: javaSourceSpanAt(source, token).in(file),
			span:     text.Span{Start: token.start, End: token.end}, syntax: label,
		})
	}
	for at, token := range tokens {
		if token.identifier && at > 0 && at+3 < len(tokens) &&
			(tokens[at-1].value == "{" || tokens[at-1].value == ";") &&
			tokens[at+1].identifier && tokens[at+2].identifier &&
			(tokens[at+3].value == "=" || tokens[at+3].value == ";") &&
			strings.Contains(source[token.end:tokens[at+1].start], "\n") {
			switch token.value {
			case "final", "volatile", "static", "private", "public", "protected", "transient":
			default:
				report(token, "无法解析此 Java 语句")
			}
		}
		switch token.value {
		case "(", "[", "{":
			openings = append(openings, token)
		case ")", "]", "}":
			want := "("
			switch token.value {
			case "]":
				want = "["
			case "}":
				want = "{"
			}
			if len(openings) == 0 || openings[len(openings)-1].value != want {
				report(token, "分隔符不匹配")
			} else {
				openings = openings[:len(openings)-1]
			}
		}
	}
	if len(openings) != 0 && len(problems) == 0 {
		report(openings[len(openings)-1], "缺少配对的结束分隔符")
	}
	return problems
}

func (index *javaSourceIndex) unresolvedJavaMethods(ctx context.Context, path, source string, priorIndex *javaSourceIndex) []javaInspectionProblem {
	file := index.files[index.paths.key(path)]
	if file == nil {
		return nil
	}
	tokens := javaSourceTokens(source)
	query := index.sourceQuery(file, tokens, 0)
	staticImports := make(map[string]bool)
	for i := 0; i+2 < len(tokens) && tokens[i].value != "{"; i++ {
		if tokens[i].value != "import" || tokens[i+1].value != "static" {
			continue
		}
		for i += 2; i < len(tokens) && tokens[i].value != "{"; i++ {
			if tokens[i].value == ";" {
				staticImports[tokens[i-1].value] = true
				break
			}
		}
	}
	problems := javaSyntaxProblems(file, source, tokens)
	type methodKey struct{ receiver, name string }
	missingMethods := make(map[methodKey]bool)
	completeAncestry := make(map[string]bool)
	hasCompleteAncestry := func(receiver string) bool {
		complete, found := completeAncestry[receiver]
		if !found {
			complete = index.completeJavaAncestry(receiver, make(map[string]bool))
			if len(completeAncestry) < 512 {
				completeAncestry[receiver] = complete
			}
		}
		return complete
	}
	for at, token := range tokens {
		if ctx.Err() != nil || len(problems) >= 100 {
			break
		}
		if !token.identifier || at < 1 {
			continue
		}
		previous := tokens[at-1].value
		called := at+1 < len(tokens) && tokens[at+1].value == "("
		methodReference := previous == ":" && at >= 3 && tokens[at-2].value == ":"
		if !called && !methodReference {
			continue
		}
		qualified := previous == "." || methodReference
		switch token.value {
		case "return", "throw", "assert", "case", "if", "else", "for", "while", "do", "switch", "catch", "synchronized", "try", "this", "super",
			"equals", "toString", "getClass", "hashCode", "clone", "wait", "notify", "notifyAll", "finalize", "values", "valueOf", "new":
			continue
		}
		if javaConstructorStart(tokens, at) >= 0 || previous == "@" ||
			!qualified && (token.value == "yield" || staticImports[token.value] || staticImports["*"]) {
			continue
		}
		query.owner, query.offset, query.remaining = index.sourceTypeAt(file, token.start), token.start, 256
		if query.owner == nil {
			continue
		}
		if !qualified {
			inBody := false
			for _, method := range query.owner.methods {
				if method.concrete && token.start > method.offset && token.start < method.end && method.offset >= 0 {
					inBody = true
					break
				}
			}
			if !inBody {
				continue
			}
		}
		receivers := query.receivers(at)
		if len(receivers) != 1 {
			continue
		}
		receiver := receivers[0]
		key := methodKey{receiver, token.value}
		missing, resolved := missingMethods[key]
		if !resolved {
			if len(index.sourceMethods(receiver, token.value, -1, make(map[string]bool))) == 0 {
				missing = hasCompleteAncestry(receiver) || priorIndex != nil && priorIndex != index &&
					len(priorIndex.sourceMethods(receiver, token.value, -1, make(map[string]bool))) != 0
			}
			if len(missingMethods) < 512 {
				missingMethods[key] = missing
			}
		}
		label := ""
		if !missing {
			// A method may exist with a different signature. Only rule out overloads
			// when all source ancestors are available to the resolver.
			if !called || query.pairs[at+1] <= at+1 || !hasCompleteAncestry(receiver) {
				continue
			}
			args := query.arguments(at + 1)
			candidates := index.sourceMethods(receiver, token.value, len(args), make(map[string]bool))
			if len(candidates) != 0 {
				knownType := func(name string) bool { return javaPrimitive(name) || name == "java.lang.String" }
				knownArguments := true
				for _, end := range args {
					types := query.expression(end)
					if len(types) != 1 || !knownType(types[0]) {
						knownArguments = false
						break
					}
				}
				if !knownArguments || slices.ContainsFunc(candidates, func(method javaSourceTarget) bool {
					return slices.ContainsFunc(method.method.parameters, func(parameter string) bool {
						return !knownType(index.canonicalType(method.owner.file, parameter, method.bindings))
					})
				}) || len(query.call(at)) != 0 {
					continue
				}
			}
			label = "没有匹配参数的方法"
		}
		pos := lspPositionAt(source, token.start)
		problems = append(problems, javaInspectionProblem{location: lspLocation{
			URI: file.uri, Range: lspRange{Start: pos, End: lspPositionAt(source, token.end)},
		}, span: text.Span{Start: token.start, End: token.end}, method: token.value, syntax: label})
	}
	return problems
}

func (m *editorApp) updateJavaInspections(c ui.C) {
	s := &m.ide.java.inspection
	root := m.javaSymbolRoot()
	index := m.ide.java.index
	if root == "" || s.root != "" && !editorPathsEqual(s.root, root) {
		*s = ideJavaInspection{}
	}
	if index == nil || !editorPathsEqual(index.root, root) {
		s.job, s.docs, s.index, s.result.index = nil, nil, nil, nil
		return
	}
	var docs []javaInspectionDocument
	for _, tab := range m.tabs {
		if tab.pendingText == nil && m.javaTab(tab) && gitPathWithin(root, tab.doc.path) {
			docs = append(docs, javaInspectionDocument{tab, tab.doc.path, tab.source.text.TrackEdits()})
		}
	}
	catalog := m.watchedProjectCatalog(root)
	var generation uint64
	if catalog != nil {
		generation = catalog.version.Load()
	}
	if s.root != root || s.index != index || s.catalog != catalog || s.generation != generation ||
		!slices.Equal(s.docs, docs) {
		previous := index
		if s.index == index && s.result.index != nil {
			previous = s.result.index
		}
		s.root, s.index, s.catalog, s.generation, s.docs = root, index, catalog, generation, docs
		s.job, s.result = nil, javaInspectionResult{}
		drafts, ok := m.javaDrafts(root)
		if !ok {
			return
		}
		sources := make(map[string]string, len(docs))
		remaining := 16 << 20
		for _, doc := range docs {
			source := doc.tab.source.text.CommittedString()
			if len(source) <= remaining {
				sources[index.paths.key(doc.path)] = source
				remaining -= len(source)
			}
		}
		s.job = ui.NewEffect[javaInspectionResult, int](func(ctx context.Context) (javaInspectionResult, error) {
			timer := time.NewTimer(600 * time.Millisecond)
			defer timer.Stop()
			select {
			case <-ctx.Done():
				return javaInspectionResult{}, ctx.Err()
			case <-timer.C:
			}
			current, _, err := refreshIDEJavaProjectIndex(ctx, "", root, previous, drafts, nil, catalog)
			if err != nil {
				return javaInspectionResult{}, err
			}
			result := javaInspectionResult{index: current, byFile: make(map[string][]javaInspectionProblem)}
			const maxProblems = 500
			inspect := func(path, source string) {
				found := current.unresolvedJavaMethods(ctx, path, source, index)
				if len(found) == 0 {
					return
				}
				found = found[:min(len(found), maxProblems-len(result.problems))]
				result.byFile[path] = found
				result.problems = append(result.problems, found...)
			}
			for _, doc := range docs {
				if ctx.Err() != nil || len(result.problems) == maxProblems {
					break
				}
				if source, ok := sources[current.paths.key(doc.path)]; ok {
					inspect(doc.path, source)
				}
			}
			for _, key := range slices.Sorted(maps.Keys(current.files)) {
				if ctx.Err() != nil || len(result.problems) == maxProblems {
					break
				}
				if _, open := sources[key]; open {
					continue
				}
				file := current.files[key]
				source, draft := drafts[key]
				if !draft {
					doc, err := readDocument(file.path)
					if err != nil {
						continue
					}
					source = doc.saved
				}
				inspect(file.path, source)
			}
			return result, ctx.Err()
		})
	}
	if s.job != nil {
		ui.Effect(c.Part("inspection"), s.job, 0)
		if result, err, done := s.job.Take(); done {
			s.job = nil
			if err == nil {
				s.result, s.list, s.scroll = result, ui.ListState{}, 0
				// Inspections may have consumed a newer batch of filesystem events
				// than the warm index. Reuse that disk index when returning to this project.
				if catalog != nil && result.index.catalogSnapshot != nil && len(result.index.drafts) == 0 &&
					result.index.catalogSnapshot.watchVersion == catalog.version.Load() {
					m.ide.java.index, s.index = result.index, result.index
				}
			}
		}
	}
}

func (m *editorApp) markJavaInspections(tab *editorTab) {
	problems := m.ide.java.inspection.result.byFile[tab.doc.path]
	if len(problems) == 0 {
		return
	}
	spans := make([]text.Span, 0, len(problems))
	for _, problem := range problems {
		spans = append(spans, problem.span)
	}
	tab.source.view.Snapshot.MarkLayers = []components.CodeEditorMarkLayer{m.diagnosticUnderline(spans, false)}
}

func (m *editorApp) ideProblemsPanel(c ui.C, blocked bool) {
	s := &m.ide.java.inspection
	build := m.ide.build.activeOutput()
	frontend := m.frontendProblemsPanel(c.Part("frontend"), blocked)
	if len(s.result.problems) == 0 && len(build.diagnostics) == 0 && !frontend {
		label := "暂无问题"
		if s.job != nil || m.ide.java.warm != nil {
			label = "正在检查项目中的 Java 文件…"
		}
		ui.Text(c, uiText(label)).Muted().Pad(10)
		return
	}
	if len(s.result.problems) != 0 {
		ui.Text(c.Part("analysis"), uiText("代码检查")).Muted().PadX(10).PadY(5)
		area := ui.List(c.Part("analysis-list"), &s.list, len(s.result.problems), func(row ui.ListRow) {
			problem := s.result.problems[row.Index]
			path := lspURIPath(problem.location.URI)
			message := uiText(problem.syntax)
			if problem.method != "" {
				label := "找不到方法 %s"
				if problem.syntax != "" {
					label = "没有匹配参数的方法 %s"
				}
				message = fmt.Sprintf(uiText(label), problem.method)
			}
			label := fmt.Sprintf("%s:%d · %s", filepath.Base(path), problem.location.Range.Start.Line+1, message)
			ui.Row(row.C).FillWidth().Height(28).Items(ui.Center).Children(func() {
				if ui.Button(row.C.Part("open"), label).Icon(ideProblemIcon).ButtonRecipe(m.diagnosticButtonLook(false)).
					Ghost().Grow(1).MinWidth(0).Height(28).PadX(10).Justify(ui.Start).FontSize(12).
					Ellipsis().Tooltip(path + "\n" + message).Disabled(blocked).Clicked() {
					row.C.After(func() { m.openIDELocation(problem.location, path) })
				}
				pos := problem.location.Range.Start
				m.aiProblemButton(row.C.Part("ask"), path, pos.Line+1, pos.Character+1, message, blocked)
			})
		}).FillWidth().Grow(1).MinHeight(0).Scrollbars()
		preserveIDEToolScroll(area, &s.scroll, nil)
	}
	if len(build.diagnostics) != 0 {
		if len(s.result.problems) != 0 {
			ui.Text(c.Part("build"), uiText("构建输出")).Muted().PadX(10).PadY(5)
		}
		m.ideBuildProblems(c.Part("build-list"), build, blocked)
	}
}

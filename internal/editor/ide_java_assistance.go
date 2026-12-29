package editor

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"
)

type javaAssistanceItem struct {
	label    string
	detail   string
	location lspLocation
	edit     *javaRefactorEdit
}

type javaAssistance struct {
	open           bool
	title          string
	tab            *editorTab
	source         string
	items          []javaAssistanceItem
	calls, callers []javaAssistanceItem
	showCallees    bool
}

func javaParameterTarget(tokens []javaSourceToken, pairs map[int]int, caret int) int {
	at := javaTokenAt(tokens, caret)
	if at >= 0 && at+1 < len(tokens) && tokens[at].identifier && tokens[at+1].value == "(" {
		return at
	}
	for i := len(tokens) - 1; i > 0; i-- {
		if tokens[i].value != "(" || tokens[i].end > caret || !tokens[i-1].identifier {
			continue
		}
		if close := pairs[i]; close > i && tokens[close].start < caret {
			continue
		}
		return i - 1
	}
	return -1
}

func javaNearParameters(source string, caret int) bool {
	tokens := javaSourceTokens(source)
	return javaParameterTarget(tokens, javaTokenPairs(tokens), caret) >= 0
}

func (index *javaSourceIndex) javaDetails(ctx context.Context, path, source string, caret int, action string, buffers map[string]string) (*javaAssistance, []lspLocation, error) {
	file := index.files[index.paths.key(path)]
	if file == nil {
		return nil, nil, nil
	}
	tokens := javaSourceTokens(source)
	at := javaTokenAt(tokens, caret)
	pairs := javaTokenPairs(tokens)
	if action == "parameters" {
		at = javaParameterTarget(tokens, pairs, caret)
	}
	if at < 0 {
		return nil, nil, nil
	}
	targets := index.queryTargets(file, tokens, at)
	if action == "super" {
		var parents []javaSourceTarget
		for _, target := range targets {
			if target.method == nil {
				continue
			}
			for _, parent := range target.owner.parents {
				parent = index.canonicalType(target.owner.file, parent, target.bindings)
				for _, candidate := range index.sourceMethods(parent, target.method.name, len(target.method.parameters), make(map[string]bool)) {
					if index.sameReferenceTarget(candidate, target) {
						parents = append(parents, candidate)
					}
				}
			}
		}
		return nil, javaUniqueLocations(parents), nil
	}
	help := &javaAssistance{open: true, source: source}
	switch action {
	case "quick-fix":
		help.title = "快速修复"
		help.items = index.javaQuickFixes(file, source, tokens, at)
	case "parameters":
		help.title = "方法参数"
		query := index.sourceQuery(file, tokens, tokens[at].start)
		for _, receiver := range query.receivers(at) {
			targets = append(targets, index.sourceMethods(receiver, tokens[at].value, -1, make(map[string]bool))...)
		}
		for _, location := range javaUniqueLocations(targets) {
			for _, target := range targets {
				if target.location == location && target.method != nil {
					help.items = append(help.items, javaDetailsItem(target, "", true))
					break
				}
			}
		}
	case "documentation":
		help.title = "快速文档"
		for _, target := range targets {
			value := index.javaIndexedText(target.owner.file, buffers)
			help.items = append(help.items, javaDetailsItem(target, value, false))
		}
	case "hierarchy":
		if len(targets) != 1 || targets[0].method == nil {
			return nil, nil, nil
		}
		help.title = "调用层次"
		target := targets[0]
		help.items = []javaAssistanceItem{javaDetailsItem(target, "", false)}
		references, err := index.navigate(ctx, path, source, caret, "references", buffers)
		if err != nil {
			return nil, nil, err
		}
		seen := make(map[lspLocation]bool)
		for _, reference := range references {
			other := index.files[index.paths.key(lspURIPath(reference.URI))]
			if other == nil {
				continue
			}
			value := index.javaIndexedText(other, buffers)
			if offset, ok := lspPositionOffset(value, reference.Range.Start); ok {
				owner := index.sourceTypeAt(other, offset)
				if owner == nil {
					continue
				}
				for _, method := range owner.methods {
					if !method.generated && method.offset < offset && offset < method.end {
						loc := method.location.in(other)
						if !seen[loc] {
							seen[loc] = true
							help.callers = append(help.callers, javaAssistanceItem{label: owner.name + "." + javaMethodLabel(&method), detail: other.path, location: reference})
						}
						break
					}
				}
			}
		}
		value := index.javaIndexedText(target.owner.file, buffers)
		body := javaSourceTokens(value)
		query := index.sourceQuery(target.owner.file, body, target.method.offset)
		clear(seen)
		for i, token := range body {
			if ctx.Err() != nil || token.start >= target.method.end || len(help.calls) >= paletteResultLimit {
				break
			}
			if token.start <= target.method.offset || !token.identifier || i+1 >= len(body) || body[i+1].value != "(" {
				continue
			}
			query.offset, query.remaining = token.start, 256
			for _, called := range query.call(i) {
				if !seen[called.location] {
					seen[called.location] = true
					help.calls = append(help.calls, javaDetailsItem(called, "", false))
				}
			}
		}
	}
	return help, nil, ctx.Err()
}

func (index *javaSourceIndex) javaIndexedText(file *javaSourceFile, buffers map[string]string) string {
	if value, ok := buffers[index.paths.key(file.path)]; ok {
		return value
	}
	doc, err := readDocument(file.path)
	if err != nil {
		return ""
	}
	return doc.saved
}

func javaDetailsItem(target javaSourceTarget, value string, parameters bool) javaAssistanceItem {
	item := javaAssistanceItem{label: target.owner.fullName, detail: target.owner.file.path, location: target.location}
	offset := target.owner.start
	if method := target.method; method != nil {
		offset = method.offset
		item.label = javaMethodLabel(method)
		if parameters {
			var declarations []string
			for _, variable := range target.owner.variables {
				if variable.start == offset && variable.offset > offset {
					declarations = append(declarations, variable.typeName+" "+variable.name)
				}
			}
			if len(declarations) == len(method.parameters) {
				item.label = method.name + "(" + strings.Join(declarations, ", ") + ")"
			}
		}
		if method.returnType != "" {
			item.label = method.returnType + " " + item.label
		}
		item.detail = target.owner.fullName + " · " + filepath.Base(item.detail)
	}
	if offset > 0 && offset <= len(value) {
		before := value[:offset]
		if end := strings.LastIndex(before, "*/"); end >= 0 && !strings.ContainsAny(before[end+2:], ";{}") {
			start := strings.LastIndex(before[:end], "/**")
			if start >= 0 && !strings.Contains(before[start+3:end], "*/") {
				var lines []string
				for _, line := range strings.Split(before[start+3:end], "\n") {
					line = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "*"))
					lines = append(lines, line)
				}
				doc := strings.TrimSpace(strings.Join(lines, "\n"))
				if doc != "" {
					item.detail += "\n\n" + string([]rune(doc)[:min(len([]rune(doc)), 1600)])
				}
			}
		}
	}
	return item
}

func (index *javaSourceIndex) javaQuickFixes(file *javaSourceFile, source string, tokens []javaSourceToken, at int) []javaAssistanceItem {
	token := tokens[at]
	if !token.identifier {
		return nil
	}
	if i := at + 1; i < len(tokens) && tokens[i].value == "(" {
		query := index.sourceQuery(file, tokens, token.start)
		if len(query.call(at)) != 0 {
			return nil
		}
		var items []javaAssistanceItem
		seen := make(map[string]bool)
		for _, receiver := range query.receivers(at) {
			arity := len(query.arguments(at + 1))
			for _, method := range index.sourceMethods(receiver, "", arity, make(map[string]bool)) {
				name := method.method.name
				if name == token.value || seen[name] || !query.canAccessMethod(method) ||
					!javaNearMethodName(token.value, name) {
					continue
				}
				seen[name] = true
				edit := &javaRefactorEdit{start: token.start, end: token.end, value: name}
				items = append(items, javaAssistanceItem{label: name, detail: javaMethodLabel(method.method), edit: edit})
				if len(items) >= 8 {
					return items
				}
			}
		}
		return items
	}
	var items []javaAssistanceItem
	if len(index.resolveTypes(file, token.value)) == 0 || !slices.ContainsFunc(file.imports, func(name string) bool { return strings.HasSuffix(name, "."+token.value) }) {
		for _, typ := range index.findJavaTypes(token.value) {
			if typ.file.packageName == "" || typ.file.packageName == file.packageName ||
				javaImportedType(file, typ.fullName) {
				continue
			}
			offset := 0
			prefix := ""
			for i, head := range tokens {
				if head.value == "{" {
					break
				}
				if head.value == ";" && i > 0 {
					offset, prefix = head.end, "\n"
				}
			}
			edit := &javaRefactorEdit{start: offset, end: offset, value: prefix + "import " + typ.fullName + ";\n"}
			items = append(items, javaAssistanceItem{label: typ.fullName, detail: "导入类", edit: edit})
			if len(items) >= 8 {
				break
			}
		}
	}
	return items
}

func (index *javaSourceIndex) findJavaTypes(name string) []*javaSourceType {
	var found []*javaSourceType
	for _, types := range index.types {
		for _, typ := range types {
			if typ.name == name && typ.start >= 0 && !slices.Contains(found, typ) {
				found = append(found, typ)
			}
		}
	}
	slices.SortFunc(found, func(a, b *javaSourceType) int { return strings.Compare(a.fullName, b.fullName) })
	return found
}

func javaImportedType(file *javaSourceFile, fullName string) bool {
	pkg, _, _ := strings.Cut(fullName, ".")
	if i := strings.LastIndexByte(fullName, '.'); i >= 0 {
		pkg = fullName[:i]
	}
	return slices.Contains(file.imports, fullName) || slices.Contains(file.imports, pkg+".*")
}

func javaNearMethodName(a, b string) bool {
	if len(a) < 3 || len(b) < 3 || len(a) > len(b)+1 || len(b) > len(a)+1 {
		return false
	}
	if len(a) > len(b) {
		a, b = b, a
	}
	for i := range len(a) {
		if a[i] == b[i] {
			continue
		}
		if len(a) != len(b) {
			return a[i:] == b[i+1:]
		}
		return a[i+1:] == b[i+1:] || i+1 < len(a) && a[i] == b[i+1] && a[i+1] == b[i] && a[i+2:] == b[i+2:]
	}
	return len(a) != len(b)
}

func (m *editorApp) javaAssistanceDialog(c ui.C) {
	help := m.ide.java.assistance
	if help == nil {
		return
	}
	dismissed := ui.ModalWith(c, &help.open, uiText(help.title), ui.ModalSpec{Width: min(690, c.Bounds().Width-32)}, func() {
		items := help.items
		if help.title == "调用层次" {
			ui.Text(c, help.items[0].label).FontSize(13).Bold()
			ui.Row(c.Part("direction")).Gap(5).Children(func() {
				for _, mode := range []struct {
					label   string
					callees bool
				}{{"调用方", false}, {"被调用方法", true}} {
					button := ui.Button(c.Key(mode.label), uiText(mode.label)).Ghost().Height(27)
					if help.showCallees == mode.callees {
						button.Secondary()
					}
					if button.Clicked() {
						help.showCallees = mode.callees
					}
				}
			})
			items = help.callers
			if help.showCallees {
				items = help.calls
			}
		}
		if len(items) == 0 {
			ui.Text(c, uiText("没有找到可用结果")).Muted().FontSize(12)
			return
		}
		ui.Scroll(c.Part("items")).FillWidth().MaxHeight(270).Scrollbars().Children(func() {
			ui.Column(c).FillWidth().Gap(7).Children(func() {
				for i, item := range items {
					row := c.KeyInt(i)
					if item.edit == nil && item.location.URI == "" {
						ui.Text(row, item.label).FontSize(13).Bold()
					} else if ui.Button(row, item.label).Ghost().Height(27).FillWidth().Justify(ui.Start).Ellipsis().Clicked() {
						c.After(func() {
							m.ide.java.assistance = nil
							if item.edit != nil {
								if m.active == help.tab && help.tab.source.text.CommittedString() == help.source {
									editor := help.tab.source.text
									editor.ReplaceRange(text.Range{Start: editor.RuneIndex(item.edit.start), End: editor.RuneIndex(item.edit.end)}, item.edit.value)
									help.tab.source.focus = true
								}
								return
							}
							m.openJavaLocation(item.location)
						})
					}
					ui.Wrap(row.Part("detail"), uiText(item.detail)).FillWidth().FontSize(12).Muted()
				}
			})
		})
	}, func() {
		if ui.Button(c.Part("close"), uiText("关闭")).Ghost().Clicked() {
			c.After(func() {
				m.ide.java.assistance = nil
				m.focusActiveSource()
			})
		}
	})
	if dismissed || !help.open {
		m.ide.java.assistance = nil
		m.focusActiveSource()
	}
}

func (m *editorApp) optimizeJavaImports() {
	tab := m.active
	if !m.javaTab(tab) || tab.source.readOnly {
		return
	}
	editor := tab.source.text
	value := editor.CommittedString()
	start, end, replacement, status := organizedJavaImports(value)
	if status == "" {
		return
	}
	if value[start:end] != replacement {
		editor.ReplaceRange(text.Range{Start: editor.RuneIndex(start), End: editor.RuneIndex(end)}, replacement)
	}
	m.status = status
	tab.source.focus = true
}

func organizedJavaImports(value string) (int, int, string, string) {
	tokens := javaSourceTokens(value)
	type javaImport struct {
		start, end      int
		name, statement string
	}
	var imports []javaImport
	for i := 0; i < len(tokens) && tokens[i].value != "{"; i++ {
		if tokens[i].value != "import" {
			continue
		}
		first := i
		for i++; i < len(tokens) && tokens[i].value != ";" && tokens[i].value != "{"; i++ {
		}
		if i >= len(tokens) || tokens[i].value != ";" || i <= first+1 {
			return 0, 0, "", ""
		}
		imports = append(imports, javaImport{tokens[first].start, tokens[i].end, tokens[i-1].value, value[tokens[first].start:tokens[i].end]})
	}
	if len(imports) == 0 {
		return 0, 0, "", ""
	}
	start, end := imports[0].start, imports[len(imports)-1].end
	body := value[end:]
	names := make(map[string]bool)
	for _, name := range strings.FieldsFunc(body, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '_' && r != '$'
	}) {
		names[name] = true
	}
	var normal, static []string
	seen := make(map[string]bool)
	for i, entry := range imports {
		if i > 0 && strings.TrimSpace(value[imports[i-1].end:entry.start]) != "" {
			return 0, 0, "", uiText("导入区包含注释，请先整理注释")
		}
		if seen[entry.statement] {
			continue
		}
		seen[entry.statement] = true
		if entry.name != "*" && !names[entry.name] {
			continue
		}
		if strings.HasPrefix(strings.TrimSpace(strings.TrimPrefix(entry.statement, "import")), "static ") {
			static = append(static, entry.statement)
		} else {
			normal = append(normal, entry.statement)
		}
	}
	slices.Sort(normal)
	slices.Sort(static)
	replacement := strings.Join(normal, "\n")
	if len(static) > 0 {
		if replacement != "" {
			replacement += "\n\n"
		}
		replacement += strings.Join(static, "\n")
	}
	return start, end, replacement, fmt.Sprintf(uiText("已整理 %d 条导入"), len(imports))
}

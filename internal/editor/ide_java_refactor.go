package editor

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/codeeditor"
)

type javaRefactorEdit struct {
	start, end int
	value      string
}

type javaRefactorFile struct {
	path, source string
	edits        []javaRefactorEdit
}

type javaRefactorDialog struct {
	open            bool
	action, title   string
	tab             *editorTab
	name            ui.Field
	parameterType   string
	from, to, caret int
	job             *ui.EffectState[[]javaRefactorFile, int]
	plan            []javaRefactorFile
	root            string
	selected        int
	choices         []int
	preview         *ui.EffectState[javaRefactorDiff, int]
	diff            codeeditor.Diff
	changes         javaRefactorDiff
	problem         string
}

type javaRefactorDiff struct {
	historyDiff
	updated string
}

type javaRefactorUndoFile struct {
	path     string
	tabID    int
	revision uint64
}

var javaSignatureDefaults = map[string]string{
	"boolean": "false", "int": "0", "long": "0L", "double": "0.0", "String": "null",
}

func (m *editorApp) openJavaRefactor(action string) {
	tab := m.active
	if !m.javaTab(tab) || tab.source.readOnly || m.projectRoot(tab.doc.path) == "" {
		m.status = uiText("请先打开 Java 项目")
		return
	}
	editor := tab.source.text
	selection := editor.Selection()
	dialog := &javaRefactorDialog{open: true, action: action, tab: tab, parameterType: "int",
		caret: editor.ByteOffset(editor.Caret()),
		from:  editor.ByteOffset(min(selection.Start, selection.End)),
		to:    editor.ByteOffset(max(selection.Start, selection.End))}
	switch action {
	case "rename":
		dialog.title = "重命名 Java 方法"
	case "signature":
		dialog.title = "更改方法签名"
	case "extract":
		if dialog.from == dialog.to {
			m.status = uiText("请先选中要提取的完整语句")
			return
		}
		dialog.title = "提取 Java 方法"
	}
	m.ide.java.refactor = dialog
	m.invalidator.Invalidate()
}

func validJavaRefactorName(name string) bool {
	tokens := javaSourceTokens(name)
	return len(tokens) == 1 && tokens[0].identifier && tokens[0].value == name &&
		!strings.Contains(" abstract assert boolean break byte case catch char class const continue default do double else enum extends false final finally float for goto if implements import instanceof int interface long native new null package private protected public record return short static strictfp super switch synchronized this throw throws transient true try var void volatile while yield _ ", " "+name+" ")
}

func (m *editorApp) previewJavaRefactor(dialog *javaRefactorDialog) {
	name := strings.TrimSpace(dialog.name.Text())
	if !validJavaRefactorName(name) {
		dialog.problem = uiText("请输入有效的 Java 标识符")
		return
	}
	root := m.projectRoot(dialog.tab.doc.path)
	dialog.root = root
	drafts, ok := m.javaDrafts(root)
	if !ok {
		dialog.problem = uiText(javaDraftLimitMessage)
		return
	}
	path, source := dialog.tab.doc.path, dialog.tab.source.text.CommittedString()
	action, parameterType := dialog.action, dialog.parameterType
	caret, from, to := dialog.caret, dialog.from, dialog.to
	index, catalog := m.ide.java.index, m.watchedProjectCatalog(root)
	dialog.problem = ""
	dialog.job = ui.NewEffect[[]javaRefactorFile, int](func(ctx context.Context) ([]javaRefactorFile, error) {
		current, _, err := refreshIDEJavaProjectIndex(ctx, "", root, index, drafts, nil, catalog)
		if err != nil {
			return nil, err
		}
		return current.planJavaRefactor(ctx, path, source, name, action, parameterType, caret, from, to, drafts)
	})
	m.invalidator.Invalidate()
}

func (index *javaSourceIndex) planJavaRefactor(ctx context.Context, path, source, name, action, parameterType string, caret, from, to int, drafts map[string]string) ([]javaRefactorFile, error) {
	file := index.files[strings.ToLower(path)]
	if file == nil {
		return nil, errors.New(uiText("没有找到 Java 源文件"))
	}
	if action == "extract" {
		return index.planJavaExtract(file, source, name, from, to)
	}
	tokens := javaSourceTokens(source)
	targets := index.queryTargets(file, tokens, javaTokenAt(tokens, caret))
	if len(targets) != 1 || targets[0].method == nil || targets[0].method.generated || targets[0].method.name == targets[0].owner.name {
		return nil, errors.New(uiText("请将光标放在可识别的 Java 方法上"))
	}
	target := targets[0]
	method := target.method
	if action == "rename" && method.name == name {
		return nil, errors.New(uiText("请输入一个新的方法名"))
	}
	if action == "signature" && (!method.private || method.varargs) {
		return nil, errors.New(uiText("当前支持为私有非变参方法追加参数"))
	}
	if action == "signature" {
		for _, variable := range target.owner.variables {
			if variable.name == name && variable.offset >= method.offset && variable.offset < method.end {
				return nil, errors.New(uiText("参数名已在方法内使用"))
			}
		}
		for _, other := range target.owner.methods {
			if other.name == method.name && (other.varargs || len(other.parameters) == len(method.parameters)+1) {
				return nil, errors.New(uiText("新增参数可能影响已有重载"))
			}
		}
	}
	var changes []javaRefactorFile
	for key, other := range index.files {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if action == "signature" && other != target.owner.file {
			continue
		}
		value := source
		if key != strings.ToLower(path) {
			value = javaIndexedText(other, drafts)
		}
		if !strings.Contains(value, method.name) {
			continue
		}
		tokens := javaSourceTokens(value)
		pairs := javaTokenPairs(tokens)
		var edits []javaRefactorEdit
		for i, token := range tokens {
			if token.value != method.name || !token.identifier {
				continue
			}
			if i+1 >= len(tokens) || tokens[i+1].value != "(" {
				if action == "signature" && i >= 2 && tokens[i-1].value == ":" && tokens[i-2].value == ":" {
					for _, candidate := range index.queryTargets(other, tokens, i) {
						if candidate.method == method {
							return nil, errors.New(uiText("方法引用需要先转换为调用再更改签名"))
						}
					}
				}
				if action == "signature" {
					continue
				}
			}
			candidates := index.queryTargets(other, tokens, i)
			related := 0
			for _, candidate := range candidates {
				if index.sameReferenceTarget(candidate, target) {
					related++
					if action == "rename" && len(index.sourceMethods(candidate.owner.fullName, name, -1, make(map[string]bool))) != 0 {
						return nil, errors.New(uiText("目标类或父类已存在同名方法"))
					}
				}
			}
			if related == 0 {
				continue
			}
			if related != len(candidates) {
				return nil, errors.New(uiText("存在有歧义的方法引用，无法安全重构"))
			}
			if action == "rename" {
				edits = append(edits, javaRefactorEdit{token.start, token.end, name})
				continue
			}
			close := pairs[i+1]
			if close <= i+1 {
				return nil, errors.New(uiText("请先修复方法的语法错误"))
			}
			insert := javaSignatureDefaults[parameterType]
			if other == target.owner.file && token.start == method.offset {
				insert = parameterType + " " + name
			}
			if close != i+2 {
				insert = ", " + insert
			}
			edits = append(edits, javaRefactorEdit{tokens[close].start, tokens[close].start, insert})
		}
		if len(edits) > 0 {
			changes = append(changes, javaRefactorFile{other.path, value, edits})
		}
	}
	slices.SortFunc(changes, func(a, b javaRefactorFile) int { return strings.Compare(a.path, b.path) })
	return changes, nil
}

func (index *javaSourceIndex) planJavaExtract(file *javaSourceFile, source, name string, from, to int) ([]javaRefactorFile, error) {
	tokens := javaSourceTokens(source)
	first := slices.IndexFunc(tokens, func(token javaSourceToken) bool { return token.start >= from })
	last := slices.IndexFunc(tokens, func(token javaSourceToken) bool { return token.end > to })
	if last < 0 {
		last = len(tokens)
	}
	failure := errors.New(uiText("请选择方法体中的完整连续语句"))
	if first < 2 || first >= last || tokens[last-1].value != ";" ||
		strings.TrimSpace(source[from:tokens[first].start]) != "" || strings.TrimSpace(source[tokens[last-1].end:to]) != "" {
		return nil, failure
	}
	switch tokens[first-1].value {
	case "{", ";", "}":
	default:
		return nil, failure
	}
	start, end := tokens[first].start, tokens[last-1].end
	owner := index.sourceTypeAt(file, start)
	if owner == nil {
		return nil, failure
	}
	var method *javaSourceMethod
	for i := range owner.methods {
		entry := &owner.methods[i]
		if entry.concrete && !entry.generated && entry.offset < start && entry.end > end {
			method = entry
			break
		}
	}
	if method == nil {
		return nil, failure
	}
	pairs := javaTokenPairs(tokens)
	methodName := javaTokenAt(tokens, method.offset)
	if methodName < 0 || pairs[methodName+1] <= methodName+1 {
		return nil, failure
	}
	parametersEnd := pairs[methodName+1]
	bodyStart := parametersEnd + 1
	for bodyStart < first && tokens[bodyStart].value != "{" {
		bodyStart++
	}
	if bodyStart >= first {
		return nil, failure
	}
	for i := bodyStart + 1; i < first; i++ {
		if tokens[i].value == "{" && pairs[i] >= first {
			return nil, errors.New(uiText("请选择方法体顶层的连续语句"))
		}
	}
	if len(index.sourceMethods(owner.fullName, name, -1, make(map[string]bool))) != 0 {
		return nil, errors.New(uiText("目标类或父类已存在同名方法"))
	}
	for i := first; i < last; i++ {
		switch tokens[i].value {
		case "{", "}", "return", "break", "continue", "throw", "yield", "if", "while", "for", "switch", "try", "assert":
			return nil, errors.New(uiText("当前仅支持提取无控制转移的连续语句"))
		}
	}
	var declarations, arguments []string
	for _, variable := range owner.variables {
		if variable.offset >= start && variable.offset < end {
			return nil, errors.New(uiText("请选择不含局部变量声明的语句"))
		}
		if variable.offset < method.offset || variable.offset >= start || variable.start > start || variable.end <= start {
			continue
		}
		for i := first; i < last; i++ {
			if tokens[i].value != variable.name || tokens[i-1].value == "." {
				continue
			}
			after := tokens[i+1].value
			if after == "=" || i+2 < last && tokens[i+2].value == "=" ||
				after == "+" && tokens[i+2].value == "+" || after == "-" && tokens[i+2].value == "-" ||
				tokens[i-1].value == "+" && tokens[i-2].value == "+" || tokens[i-1].value == "-" && tokens[i-2].value == "-" ||
				variable.typeName == "var" || slices.ContainsFunc(method.typeParameters, func(p javaSourceParameter) bool { return p.name == variable.typeName }) {
				return nil, errors.New(uiText("所选语句修改了局部变量或使用了无法提取的类型"))
			}
			if !slices.Contains(arguments, variable.name) {
				declarations = append(declarations, variable.typeName+" "+variable.name)
				arguments = append(arguments, variable.name)
			}
		}
	}
	indent := func(offset int) string {
		line := source[strings.LastIndexByte(source[:offset], '\n')+1 : offset]
		return line[:len(line)-len(strings.TrimLeft(line, " \t"))]
	}
	outer, inner := indent(method.offset), indent(start)
	step := "    "
	if strings.HasPrefix(inner, outer) && len(inner) > len(outer) {
		step = inner[len(outer):]
	}
	lead := "private "
	if method.static {
		lead += "static "
	}
	var body []string
	for i, line := range strings.Split(source[start:end], "\n") {
		if i > 0 {
			line = strings.TrimPrefix(line, inner)
		}
		body = append(body, outer+step+line)
	}
	throws := strings.TrimSpace(source[tokens[parametersEnd].end:tokens[bodyStart].start])
	if throws != "" {
		throws = " " + throws
	}
	helper := "\n\n" + outer + lead + "void " + name + "(" + strings.Join(declarations, ", ") + ")" + throws + " {\n" + strings.Join(body, "\n") + "\n" + outer + "}"
	return []javaRefactorFile{{file.path, source, []javaRefactorEdit{
		{start, end, name + "(" + strings.Join(arguments, ", ") + ");"}, {method.end, method.end, helper},
	}}}, nil
}

func (m *editorApp) applyJavaRefactor(dialog *javaRefactorDialog) {
	type applyFile struct {
		file  javaRefactorFile
		tab   *editorTab
		doc   document
		edits []text.Replacement
	}
	var ready []applyFile
	for _, file := range dialog.plan {
		tab := m.tabAtPath(file.path)
		var doc document
		if tab != nil {
			if tab.source.readOnly || tab.source.text.CompositionActive() || tab.savingText != nil || tab.source.text.CommittedString() != file.source ||
				tab.diskChange != nil && (tab.diskChange.changed || tab.diskChange.missing) {
				dialog.problem = uiText("预览后文件已变化，请重新预览") + " · " + filepath.Base(file.path)
				dialog.plan = nil
				return
			}
		} else {
			var err error
			doc, err = readDocument(file.path)
			if err != nil || doc.saved != file.source {
				dialog.problem = uiText("预览后文件已变化，请重新预览") + " · " + filepath.Base(file.path)
				dialog.plan = nil
				return
			}
		}
		var editor *text.Editor
		if tab == nil {
			editor = text.NewEditor(doc.saved)
		} else {
			editor = tab.source.text
		}
		edits := make([]text.Replacement, 0, len(file.edits))
		for _, edit := range file.edits {
			edits = append(edits, text.Replacement{Range: text.Range{Start: editor.RuneIndex(edit.start), End: editor.RuneIndex(edit.end)}, Text: edit.value})
		}
		if err := editor.ValidateReplaceRanges(edits, text.ReplaceRangesOptions{}); err != nil {
			dialog.problem = fmt.Sprintf(uiText("无法修改 %s：%v"), filepath.Base(file.path), err)
			return
		}
		ready = append(ready, applyFile{file, tab, doc, edits})
	}
	var undo []javaRefactorUndoFile
	var applied []*text.Editor
	for _, item := range ready {
		tab := item.tab
		if tab == nil {
			tab = m.addTab(item.doc, filepath.Base(item.file.path))
		}
		editor := tab.source.text
		if err := editor.ReplaceRanges(item.edits); err != nil {
			for _, prior := range slices.Backward(applied) {
				prior.Undo()
			}
			dialog.problem = fmt.Sprintf(uiText("无法修改 %s：%v"), filepath.Base(item.file.path), err)
			return
		}
		applied = append(applied, editor)
		undo = append(undo, javaRefactorUndoFile{item.file.path, tab.id, editor.TrackEdits()})
		tab.projectPreview = false
	}
	m.ide.java.refactor, m.ide.java.refactorUndo = nil, undo
	m.status = fmt.Sprintf(uiText("已重构 %d 个文件，可从代码菜单整批撤销"), len(ready))
	m.activate(dialog.tab)
	dialog.tab.source.focus = true
}

func (m *editorApp) undoJavaRefactor() {
	var editors []*text.Editor
	for _, file := range m.ide.java.refactorUndo {
		tab := m.tabAtPath(file.path)
		if tab == nil || tab.id != file.tabID || tab.source.readOnly || tab.savingText != nil || tab.source.text.CompositionActive() ||
			tab.source.text.TrackEdits() != file.revision || !tab.source.text.CanUndo() || tab.diskChange != nil && (tab.diskChange.changed || tab.diskChange.missing) {
			m.status = uiText("重构文件已关闭或变化，无法整批撤销") + " · " + filepath.Base(file.path)
			return
		}
		editors = append(editors, tab.source.text)
	}
	for _, editor := range slices.Backward(editors) {
		editor.Undo()
	}
	m.ide.java.refactorUndo = nil
	m.status = fmt.Sprintf(uiText("已撤销重构 · %d 个文件"), len(editors))
}

func (dialog *javaRefactorDialog) selectFile(index int) {
	dialog.selected, dialog.changes, dialog.diff = index, javaRefactorDiff{}, codeeditor.Diff{}
	file := dialog.plan[index]
	dialog.preview = ui.NewEffect[javaRefactorDiff, int](func(ctx context.Context) (javaRefactorDiff, error) {
		var updated strings.Builder
		updated.Grow(len(file.source))
		previous := 0
		for _, edit := range file.edits {
			if err := ctx.Err(); err != nil {
				return javaRefactorDiff{}, err
			}
			if edit.start < previous || edit.end < edit.start || edit.end > len(file.source) {
				return javaRefactorDiff{}, errors.New(uiText("重构范围已失效，请重新预览"))
			}
			updated.WriteString(file.source[previous:edit.start])
			updated.WriteString(edit.value)
			previous = edit.end
		}
		updated.WriteString(file.source[previous:])
		value := updated.String()
		return javaRefactorDiff{compareHistoryLines(file.source, value), value}, ctx.Err()
	})
}

func (m *editorApp) javaRefactorWindow(c ui.C) {
	dialog := m.ide.java.refactor
	if dialog == nil {
		return
	}
	if dialog.job != nil {
		ui.Effect(c.Part("preview"), dialog.job, 0)
		if plan, err, ready := dialog.job.Take(); ready {
			dialog.job = nil
			if err != nil {
				dialog.problem = err.Error()
			} else if len(plan) == 0 {
				dialog.problem = uiText("没有找到可重构的源码位置")
			} else {
				dialog.plan = plan
				dialog.choices = make([]int, len(plan))
				for i := range plan {
					dialog.choices[i] = i
				}
				index := slices.IndexFunc(plan, func(file javaRefactorFile) bool { return file.path == dialog.tab.doc.path })
				dialog.selectFile(max(0, index))
			}
		}
	}
	width := float32(510)
	if len(dialog.plan) != 0 {
		width = min(1040, c.Bounds().Width-36)
	}
	dismissed := ui.ModalWith(c, &dialog.open, uiText(dialog.title), ui.ModalSpec{Width: width}, func() {
		if len(dialog.plan) == 0 {
			ui.TextField(c.Part("name"), &dialog.name, uiText("新名称"), uiText("输入新名称")).FillWidth().Height(32).Disabled(dialog.job != nil).AutoFocus()
			if dialog.action == "signature" {
				ui.Select(c.Part("type"), &dialog.parameterType, []string{"int", "long", "double", "boolean", "String"}, func(name string) string { return name }).
					Label(uiText("追加参数的类型")).FillWidth().Height(30).Disabled(dialog.job != nil)
				ui.Text(c, uiText("现有调用会补上默认值")+" · "+javaSignatureDefaults[dialog.parameterType]).Muted().FontSize(12)
			}
		} else {
			m.javaRefactorPreview(c.Part("changes"), dialog)
		}
		if dialog.problem != "" {
			ui.Wrap(c.Part("problem"), dialog.problem).FillWidth().FontSize(12).Muted()
		}
	}, func() {
		if ui.Button(c.Part("cancel"), uiText("取消")).Ghost().Clicked() {
			c.After(func() { m.ide.java.refactor = nil })
		}
		if len(dialog.plan) != 0 {
			if ui.Button(c.Part("apply"), uiText("应用修改")).Disabled(dialog.preview != nil || len(dialog.changes.blocks) == 0).Clicked() {
				c.After(func() { m.applyJavaRefactor(dialog) })
			}
		} else if ui.Button(c.Part("preview-action"), uiText("预览修改")).Disabled(dialog.job != nil).Clicked() {
			c.After(func() { m.previewJavaRefactor(dialog) })
		}
	})
	if dismissed || !dialog.open {
		m.ide.java.refactor = nil
	}
}

func (m *editorApp) javaRefactorPreview(c ui.C, dialog *javaRefactorDialog) {
	selected := dialog.selected
	ui.Select(c.Part("file"), &selected, dialog.choices, func(index int) string {
		file := dialog.plan[index]
		path, err := filepath.Rel(dialog.root, file.path)
		if err != nil {
			path = file.path
		}
		return fmt.Sprintf(uiText("%s · %d 处"), path, len(file.edits))
	}).Label(uiText("修改的文件")).FillWidth().Height(30)
	if selected != dialog.selected {
		dialog.selectFile(selected)
	}
	if dialog.preview != nil {
		ui.Effect(c.Part("diff-work"), dialog.preview, 0)
		if diff, err, done := dialog.preview.Take(); done {
			dialog.preview = nil
			dialog.changes = diff
			if err != nil {
				dialog.problem = err.Error()
			}
		} else {
			ui.Text(c, uiText("正在生成差异…")).Muted()
			return
		}
	}
	ui.Row(c.Part("labels")).FillWidth().Height(25).Gap(8).Items(ui.Center).Children(func() {
		ui.Text(c, uiText("修改前")).Grow(1).Basis(0).FontSize(12).Bold()
		ui.Text(c, uiText("修改后")).Grow(1).Basis(0).FontSize(12).Bold()
	})
	dialog.diff.Snapshot = components.CodeDiffSnapshot{
		Result: dialog.changes.changes, Value: dialog.changes.updated, ReadOnly: true, CenterGutters: true, RowSeparators: dialog.changes.separators,
		Language: "Java", Highlight: m.highlightHistoryLine, FontSize: float32(m.editorPrefs.FontSize),
		TabWidth: m.editorPrefs.TabWidth, MonoFace: gfx.MonoFamily(m.editorPrefs.FontFamily),
		VerticalScrollbarID: gfx.Item(1), HorizontalScrollbarID: gfx.Item(2),
	}
	codeeditor.DiffView(c.Part("diff"), uiText("Java 重构差异"), &dialog.diff).FillWidth().Height(min(400, max(156, c.Bounds().Height-220)))
}

package editor

import (
	"math/big"
	"slices"
	"strconv"
	"strings"
	"text/scanner"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/window"
)

type namingStyle uint8

const (
	namingUpper namingStyle = iota
	namingLower
	namingSnake
	namingCamel
	namingPascal
	namingKebab
)

var namingFormats = [...]string{"全大写", "全小写", "蛇形 snake_case", "小驼峰 camelCase", "大驼峰 PascalCase", "短横线 kebab-case"}

func namingCharacter(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsNumber(r) || unicode.IsMark(r)
}

func namingSeparator(r rune) bool {
	return r == ' ' || r == '\t' || r == '_' || r == '-'
}

func convertNaming(value string, style namingStyle) string {
	switch style {
	case namingUpper:
		return strings.ToUpper(value)
	case namingLower:
		return strings.ToLower(value)
	}
	var result strings.Builder
	runes := []rune(value)
	for start := 0; start < len(runes); {
		if !namingCharacter(runes[start]) {
			result.WriteRune(runes[start])
			start++
			continue
		}
		end := start + 1
		for end < len(runes) && (namingCharacter(runes[end]) || namingSeparator(runes[end])) {
			end++
		}
		last := end
		for last > start && namingSeparator(runes[last-1]) {
			last--
		}
		words := strings.FieldsFunc(string(runes[start:last]), namingSeparator)
		wordIndex := 0
		for _, word := range words {
			letters := []rune(word)
			from := 0
			for i := 1; i <= len(letters); i++ {
				if i < len(letters) && !(unicode.IsUpper(letters[i]) &&
					(unicode.IsLower(letters[i-1]) || unicode.IsDigit(letters[i-1]) ||
						i+1 < len(letters) && unicode.IsUpper(letters[i-1]) && unicode.IsLower(letters[i+1]))) {
					continue
				}
				part := letters[from:i]
				if wordIndex > 0 && style == namingSnake {
					result.WriteByte('_')
				}
				if wordIndex > 0 && style == namingKebab {
					result.WriteByte('-')
				}
				for j, r := range part {
					if j == 0 && (style == namingPascal || style == namingCamel && wordIndex > 0) {
						result.WriteRune(unicode.ToUpper(r))
					} else {
						result.WriteRune(unicode.ToLower(r))
					}
				}
				from = i
				wordIndex++
			}
		}
		result.WriteString(string(runes[last:end]))
		start = end
	}
	return result.String()
}

func namingWord(editor *text.Editor, selection text.Range, allowDash bool) text.Range {
	if selection.Start != selection.End {
		return selection
	}
	value := editor.CommittedString()
	start := editor.ByteOffset(selection.Start)
	end := start
	isWord := func(r rune) bool { return namingCharacter(r) || r == '_' || allowDash && r == '-' }
	for start > 0 {
		r, size := utf8.DecodeLastRuneInString(value[:start])
		if !isWord(r) {
			break
		}
		start -= size
	}
	for end < len(value) {
		r, size := utf8.DecodeRuneInString(value[end:])
		if !isWord(r) {
			break
		}
		end += size
	}
	return text.Range{Start: editor.RuneIndex(start), End: editor.RuneIndex(end)}
}

const documentToolInputLimit = 256

var documentMathSymbols = strings.NewReplacer("×", "*", "÷", "/", "−", "-", "＋", "+", "－", "-", "（", "(", "）", ")")

func calculateDocumentExpression(value string) string {
	value = documentMathSymbols.Replace(strings.TrimSpace(value))
	if len(value) == 0 || len(value) > documentToolInputLimit {
		return ""
	}
	var expression documentExpression
	expression.input.Init(strings.NewReader(value))
	expression.input.Mode = scanner.ScanInts | scanner.ScanFloats
	expression.input.Error = func(*scanner.Scanner, string) {}
	expression.token = expression.input.Scan()
	result := expression.parse(1)
	if result == nil || expression.token != scanner.EOF || expression.input.ErrorCount != 0 {
		return ""
	}
	if result.IsInt() {
		return result.Num().String()
	}
	return new(big.Float).SetPrec(64).SetRat(result).Text('g', 16)
}

type documentExpression struct {
	input scanner.Scanner
	token rune
}

func (p *documentExpression) parse(minPrecedence int) *big.Rat {
	left := p.operand()
	for left != nil {
		operator := p.token
		precedence := 1
		switch operator {
		case '+', '-':
		case '*', '/':
			precedence = 2
		default:
			return left
		}
		if precedence < minPrecedence {
			return left
		}
		p.token = p.input.Scan()
		right := p.parse(precedence + 1)
		if right == nil {
			return nil
		}
		switch operator {
		case '+':
			left.Add(left, right)
		case '-':
			left.Sub(left, right)
		case '*':
			left.Mul(left, right)
		case '/':
			if right.Sign() == 0 {
				return nil
			}
			left.Quo(left, right)
		}
	}
	return nil
}

func (p *documentExpression) operand() *big.Rat {
	token, value := p.token, p.input.TokenText()
	switch token {
	case '+', '-':
		p.token = p.input.Scan()
		result := p.operand()
		if result != nil && token == '-' {
			result.Neg(result)
		}
		return result
	case '(':
		p.token = p.input.Scan()
		result := p.parse(1)
		if p.token != ')' {
			return nil
		}
		p.token = p.input.Scan()
		return result
	case scanner.Int, scanner.Float:
		p.token = p.input.Scan()
		mantissa, exponent, hasExponent := strings.Cut(strings.ToLower(value), "e")
		if strings.Trim(mantissa, "0123456789.") != "" {
			return nil
		}
		if hasExponent {
			number, err := strconv.Atoi(exponent)
			if err != nil || number < -100 || number > 100 {
				return nil
			}
		}
		if token == scanner.Int {
			// Rat interprets a leading zero on integer literals as octal.
			value = strings.TrimLeft(value, "0")
			if value == "" {
				value = "0"
			}
		}
		result, _ := new(big.Rat).SetString(value)
		return result
	default:
		return nil
	}
}

var documentDateLayouts = [...]string{time.DateOnly, time.DateTime, "2006/01/02", time.RFC3339Nano, "Unix 秒", "Unix 毫秒"}
var documentDateLabels = [...]string{"YYYY-MM-DD", "YYYY-MM-DD HH:mm:ss", "YYYY/MM/DD", "ISO 8601", "Unix 秒", "Unix 毫秒"}

func parseDocumentDate(value string, zone *time.Location) (time.Time, bool) {
	value = strings.TrimSpace(value)
	if epoch, err := strconv.ParseInt(value, 10, 64); err == nil {
		digits := len(strings.TrimLeft(value, "+-"))
		switch {
		case digits <= 10:
			return time.Unix(epoch, 0).In(zone), true
		case digits == 13:
			return time.UnixMilli(epoch).In(zone), true
		}
	}
	for _, layout := range []string{
		time.RFC3339Nano, time.DateTime, time.DateOnly, "2006-1-2 15:04",
		"2006-1-2", "2006/1/2 15:04:05", "2006/1/2 15:04", "2006/1/2",
		"2006年1月2日 15:04:05", "2006年1月2日", "2006-01-02T15:04:05", "2006-01-02T15:04",
	} {
		if date, err := time.ParseInLocation(layout, value, zone); err == nil {
			return date, true
		}
	}
	return time.Time{}, false
}

func formatDocumentDate(value time.Time, format string) string {
	switch format {
	case "Unix 秒":
		return strconv.FormatInt(value.Unix(), 10)
	case "Unix 毫秒":
		return strconv.FormatInt(value.UnixMilli(), 10)
	default:
		return value.Format(format)
	}
}

type documentToolDialog struct {
	open     bool
	action   editorShortcut
	editor   *text.Editor
	pane     *editorPane
	tab      *editorTab
	rename   *projectRenameDialog
	revision uint64
	ranges   []text.Range
	input    ui.Field
	format   string
}

func (m *editorApp) documentToolPane() *editorPane {
	tab, pane := m.active, m.splitEditingPane()
	if tab == nil || pane == nil || pane.readOnly || tab.largeText != nil {
		return nil
	}
	if pane == tab.source && !editableTextSource(tab) {
		return nil
	}
	return pane
}

func (m *editorApp) runFocusedDocumentShortcut(action editorShortcut, event gfx.KeyEvent) bool {
	target := event.Target
	if target.IsZero() || m.appSettings.open || m.docTool != nil {
		return false
	}
	if rename := m.projectRename; action == shortcutNamingFormat && rename != nil && target == rename.name.ID {
		return event.Repeat || m.cycleNamingFormat(rename.name.GetEditor(), rename)
	}
	if m.interactionBlocked() {
		return false
	}
	switch action {
	case shortcutRenameProjectEntry:
		if node := m.projectEntryToRename(target); node != nil {
			m.openProjectRename(node.path, node.directory)
			return true
		}
	case shortcutNamingFormat, shortcutCalculateSelection, shortcutInsertDate, shortcutConvertDate:
		pane := m.documentToolPane()
		if pane == nil || target != pane.id {
			return false
		}
		if action == shortcutNamingFormat {
			return event.Repeat || m.cycleNamingFormat(pane.text, nil)
		}
		return m.openDocumentTool(action, pane, nil)
	}
	return false
}

type namingCycle struct {
	editor     *text.Editor
	revision   uint64
	targets    []text.Replacement
	selections []text.Range
	primary    int
	expected   text.Range
	selected   []bool
	next       namingStyle
}

func (m *editorApp) namingRanges(editor *text.Editor, rename *projectRenameDialog) (primary int, selected []bool, ranges []text.Range) {
	allowDash := false
	if m.active != nil {
		switch m.active.format() {
		case "纯文本", "Markdown", "CSS":
			allowDash = true
		}
	}
	var stemLimit int
	if rename != nil {
		stemLimit = utf8.RuneCountInString(projectRenameStem(editor.CommittedString(), rename.directory))
	}
	primarySelection := editor.Selection()
	for _, selection := range editor.Selections() {
		span := selection
		if rename == nil {
			span = namingWord(editor, selection, allowDash)
		} else if selection.Start == selection.End {
			span = text.Range{End: stemLimit}
		} else {
			span.Start, span.End = min(span.Start, stemLimit), min(span.End, stemLimit)
		}
		if span.Start >= span.End {
			continue
		}
		at := len(ranges)
		if at > 0 && span.Start < ranges[at-1].End {
			at--
			// A caret within an explicitly selected word should not edit it twice.
			if selection.Start < selection.End {
				ranges[at] = span
				selected[at] = true
			}
		} else {
			ranges = append(ranges, span)
			selected = append(selected, selection.Start != selection.End)
		}
		if selection == primarySelection {
			primary = at
		}
	}
	return primary, selected, ranges
}

func replaceNamingRanges(editor *text.Editor, replacements []text.Replacement) error {
	if len(replacements) == 1 {
		editor.ReplaceRange(replacements[0].Range, replacements[0].Text)
	}
	if len(replacements) > 1 {
		return editor.ReplaceRanges(replacements)
	}
	return nil
}

func (m *editorApp) cycleNamingFormat(editor *text.Editor, rename *projectRenameDialog) bool {
	if editor == nil || editor.CompositionActive() {
		return false
	}
	revision, selections := editor.TrackEdits(), editor.Selections()
	source := editor.CommittedString()
	state := m.caseCycle
	if state == nil || state.editor != editor || state.revision != revision ||
		!slices.Equal(state.selections, selections) || state.expected != editor.Selection() {
		primary, selected, ranges := m.namingRanges(editor, rename)
		if len(ranges) == 0 {
			m.caseCycle = nil
			m.status = uiText("请选择要转换的文字，或将光标放在单词内")
			return true
		}
		state = &namingCycle{editor: editor, primary: primary, selected: selected, targets: make([]text.Replacement, len(ranges))}
		for i, span := range ranges {
			original := source[editor.ByteOffset(span.Start):editor.ByteOffset(span.End)]
			state.targets[i] = text.Replacement{Range: span, Text: strings.Clone(original)}
		}
	}
	values := make([]string, len(state.targets))
	replacements := make([]text.Replacement, 0, len(state.targets))
	for range namingFormats {
		style := state.next
		state.next = (style + 1) % namingStyle(len(namingFormats))
		for i, target := range state.targets {
			span := target.Range
			values[i] = convertNaming(target.Text, style)
			if values[i] != source[editor.ByteOffset(span.Start):editor.ByteOffset(span.End)] {
				replacements = append(replacements, text.Replacement{Range: span, Text: values[i]})
			}
		}
		if len(replacements) == 0 {
			continue
		}
		if err := replaceNamingRanges(editor, replacements); err != nil {
			m.caseCycle = nil
			m.fail(err)
			return true
		}
		newSelections := make([]text.Range, len(state.targets))
		shift := 0
		for i := range state.targets {
			target := &state.targets[i]
			length := utf8.RuneCountInString(values[i])
			start := target.Range.Start + shift
			shift += length - (target.Range.End - target.Range.Start)
			target.Range = text.Range{Start: start, End: start + length}
			newSelections[i] = target.Range
			if !state.selected[i] {
				newSelections[i].Start = newSelections[i].End
			}
		}
		editor.SetSelections(newSelections, state.primary)
		state.revision = editor.TrackEdits()
		state.selections = editor.Selections()
		state.expected = editor.Selection()
		m.caseCycle = state
		m.status = uiText(namingFormats[style])
		if rename != nil {
			rename.problem = ""
		}
		return true
	}
	m.caseCycle = nil
	m.status = uiText("此处没有可转换的命名格式")
	return true
}

func (m *editorApp) openDocumentTool(action editorShortcut, pane *editorPane, rename *projectRenameDialog) bool {
	state := &documentToolDialog{open: true, action: action, pane: pane, tab: m.active, rename: rename}
	switch {
	case rename != nil:
		state.editor = rename.name.GetEditor()
	case pane != nil && !pane.readOnly:
		state.editor = pane.text
	default:
		return false
	}
	editor := state.editor
	if editor == nil || editor.CompositionActive() {
		return false
	}
	state.revision = editor.TrackEdits()
	if action == shortcutNamingFormat {
		m.caseCycle = nil
		_, _, state.ranges = m.namingRanges(editor, rename)
		if len(state.ranges) == 0 {
			m.status = uiText("请选择要转换的文字，或将光标放在单词内")
			return true
		}
	} else {
		if action == shortcutInsertDate {
			m.applyEditorMenuEvent(m.active, pane, window.TextEvent{Kind: window.TextInsert, Text: time.Now().Format(time.DateTime)})
			return true
		}
		selection := editor.Selection()
		state.ranges = []text.Range{selection}
		start, end := editor.ByteOffset(selection.Start), editor.ByteOffset(selection.End)
		if end-start <= documentToolInputLimit {
			state.input.SetText(editor.CommittedString()[start:end])
		}
		state.format = documentDateLabels[0]
	}
	m.docTool = state
	return true
}

func (m *editorApp) applyDocumentTool(state *documentToolDialog, format namingStyle, result string) {
	editor := state.editor
	if editor.TrackEdits() != state.revision || editor.CompositionActive() ||
		state.rename != nil && state.rename != m.projectRename ||
		state.rename == nil && (state.tab != m.active || state.pane.readOnly) {
		m.status = uiText("原文已变化，请重新打开文档工具")
		return
	}
	if state.action == shortcutNamingFormat {
		source := editor.CommittedString()
		var replacements []text.Replacement
		for _, selection := range state.ranges {
			value := source[editor.ByteOffset(selection.Start):editor.ByteOffset(selection.End)]
			if converted := convertNaming(value, format); converted != value {
				replacements = append(replacements, text.Replacement{Range: selection, Text: converted})
			}
		}
		if err := replaceNamingRanges(editor, replacements); err != nil {
			m.fail(err)
		}
		return
	}
	editor.BreakUndoGroup()
	editor.ReplaceRange(state.ranges[0], result)
	editor.BreakUndoGroup()
}

func (m *editorApp) documentToolsMenu(c ui.C, menu *ui.MenuItems, pane *editorPane, composing bool) {
	items := []editorShortcut{shortcutNamingFormat, shortcutCalculateSelection, shortcutInsertDate, shortcutConvertDate}
	menu.Sub(m.menuText("文档工具"), func(submenu *ui.MenuItems) {
		for _, action := range items {
			label := editorShortcutSpecs[action].label
			if m.shortcutMenu(submenu.Item(m.menuText(label)).Disabled(composing), action).Clicked() {
				c.After(func() { m.openDocumentTool(action, pane, nil) })
			}
		}
	}).Icon(blankMenuIcon)
}

func (m *editorApp) showDocumentTool(c ui.C) {
	state := m.docTool
	if state == nil {
		return
	}
	closeTool := func() {
		m.docTool = nil
		if state.pane != nil {
			state.pane.focus = true
		}
	}
	title := editorShortcutSpecs[state.action].label
	var result string
	submitted := false
	dismissed := ui.ModalWith(c, &state.open, uiText(title), ui.ModalSpec{Width: 440}, func() {
		ui.Column(c).FillWidth().Gap(8).Children(func() {
			if state.action == shortcutNamingFormat {
				for index, label := range namingFormats {
					if ui.Button(c.KeyInt(index), uiText(label)).FillWidth().Clicked() {
						c.After(func() {
							m.applyDocumentTool(state, namingStyle(index), "")
							closeTool()
						})
					}
				}
				return
			}
			if state.action == shortcutCalculateSelection {
				field := ui.TextField(c, &state.input, uiText("表达式"), "(12 + 8) / 4").FillWidth().AutoFocus()
				submitted = field.Submitted()
				result = calculateDocumentExpression(state.input.Text())
				if result == "" && strings.TrimSpace(state.input.Text()) != "" {
					ui.Wrap(c, uiText("请输入有效的加减乘除表达式，除数不能为零")).FillWidth().Muted()
				}
			} else {
				field := ui.TextField(c, &state.input, uiText("日期或时间戳"), "2026-01-02 09:30:00").FillWidth().AutoFocus()
				field.OnKey(func(event gfx.KeyEvent) gfx.EventResult {
					if event.Release || event.Modifiers != 0 || state.input.GetEditor().CompositionActive() {
						return gfx.EventResult{}
					}
					count := len(documentDateLabels)
					index := slices.Index(documentDateLabels[:], state.format)
					switch event.Key {
					case gfx.KeyUp:
						index = (index + count - 1) % count
					case gfx.KeyDown:
						index = (index + 1) % count
					default:
						return gfx.EventResult{}
					}
					state.format = documentDateLabels[index]
					return gfx.EventResult{Handled: true, Repaint: true}
				})
				submitted = field.Submitted()
				ui.Select(c, &state.format, documentDateLabels[:], m.menuText).Label(uiText("输出格式（↑ / ↓）")).FillWidth()
				ui.Wrap(c, uiText("未标时区的日期使用系统时区，支持 Unix 秒和 13 位毫秒时间戳。")).FillWidth().Muted()
				if value, ok := parseDocumentDate(state.input.Text(), time.Local); ok {
					for index, label := range documentDateLabels {
						if state.format == label {
							result = formatDocumentDate(value, documentDateLayouts[index])
							break
						}
					}
				} else if strings.TrimSpace(state.input.Text()) != "" {
					ui.Wrap(c, uiText("无法识别日期或时间戳")).FillWidth().Muted()
				}
			}
			if result != "" {
				ui.Wrap(c, result).FillWidth()
			}
		})
	}, func() {
		if ui.Button(c, uiText("取消")).Ghost().Clicked() {
			c.After(closeTool)
		}
		if state.action != shortcutNamingFormat {
			label := "替换选区"
			if state.ranges[0].Start == state.ranges[0].End {
				label = "插入"
			}
			if ui.Button(c, uiText(label)).Disabled(result == "").Clicked() || submitted && result != "" {
				c.After(func() {
					m.applyDocumentTool(state, 0, result)
					closeTool()
				})
			}
		}
	})
	if dismissed {
		closeTool()
	}
}

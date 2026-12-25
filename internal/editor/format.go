package editor

import (
	"encoding/json"
	"errors"
	"io"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/ui"
)

var syntaxLanguages = [...]string{"纯文本", "JSON", "YAML", "INI", "TOML", "XML", "HTML", "HTTP", "Vue", "Properties", "ENV", "Markdown"}
var dataSyntaxLanguages = [...]string{"JSON Lines", "CSV", "TSV", "日志"}

func supportedSyntaxLanguage(name string) bool {
	return slices.Contains(syntaxLanguages[:], name) || slices.Contains(dataSyntaxLanguages[:], name) || codeSyntaxByName[name] != nil
}

func (m *editorApp) selectLanguage(t *editorTab, language string) {
	previous := t.format()
	t.languageOverride = language
	current := t.format()
	if previous == "Markdown" && current != "Markdown" && t.markdownInput.editingClosed {
		t.setMarkdownEditingClosed(false)
	}
	if previous == "JSON" && current != "JSON" {
		t.jsonMenu, t.diffMenus = false, [2]bool{}
		t.result.text.CancelComposition()
		t.comparison.text.CancelComposition()
		t.result.focus, t.result.focused = false, false
		t.comparison.focus, t.comparison.focused = false, false
	}
	if previous == "HTML" && current != "HTML" {
		t.html.close()
	}
	m.focusActiveSource()
}

var structuredLogEntry = regexp.MustCompile(
	`^(?:\[?\d{4}-\d\d-\d\d[T ]\d\d:\d\d:\d\d(?:[.,]\d+)?(?:Z|[+-]\d\d:?\d\d)?\]?\s+(?:\[[^\]\r\n]+\]\s+)?|` +
		`\d\d:\d\d:\d\d(?:[.,]\d+)?\s+\[[^\]\r\n]+\]\s+)` +
		`\[?(?:TRACE|DEBUG|INFO|NOTICE|WARN|WARNING|ERROR|FATAL|CRITICAL)(?:\]|\s|:)`,
)
var javaLogLauncher = regexp.MustCompile(`(?i)^(?:"(?:[^"\r\n]*[\\/])?java(?:\.exe)?"|(?:[^\s"']*[\\/])?java(?:\.exe)?)\s`)

func looksLikeLog(source string) bool {
	// Exported logs may start with several metadata lines before the first event.
	const sampleBytes = 8 << 10
	source = strings.TrimLeft(source, " \t\r\n\ufeff")
	if len(source) > sampleBytes && javaLogLauncher.MatchString(source[:sampleBytes]) {
		// IntelliJ may print a Java command whose classpath fills the entire sample.
		if end := strings.IndexByte(source, '\n'); end >= sampleBytes {
			source = source[end+1:]
		}
	}
	for line := range strings.SplitSeq(source[:min(len(source), sampleBytes)], "\n") {
		line = strings.TrimSpace(strings.TrimPrefix(line, "\ufeff"))
		// An example inside a Markdown heading, quote or fenced block is still Markdown.
		if strings.HasPrefix(line, "#") || strings.HasPrefix(line, ">") || strings.HasPrefix(line, "\x60\x60\x60") || strings.HasPrefix(line, "~~~") {
			return false
		}
		if structuredLogEntry.MatchString(line) {
			return true
		}
	}
	return false
}

func markdownFormatSample(source string) string {
	const sampleBytes = 64 << 10
	if len(source) <= sampleBytes {
		return source
	}
	if end := strings.LastIndexByte(source[:sampleBytes], '\n'); end >= 0 {
		return source[:end]
	}
	return ""
}

func hasScriptFileName(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".bat", ".cmd", ".groovy", ".rb", ".lua", ".pl", ".fish", ".vbs", ".dockerfile", ".jenkinsfile":
		return true
	}
	switch strings.ToLower(filepath.Base(name)) {
	case "jenkinsfile", "dockerfile", "makefile", "gnumakefile":
		return true
	}
	return false
}

var scriptStatement = regexp.MustCompile(
	`^(?:` +
		// Python imports, definitions and multiline string assignments.
		`from[ \t]+[.A-Za-z_][\w.]*[ \t]+import[ \t]+[A-Za-z_*(]|` +
		`(?:async[ \t]+)?def[ \t]+[A-Za-z_]\w*[ \t]*\([^\r\n]*\)[ \t]*(?:->[^:\r\n]+)?:|` +
		`[A-Za-z_]\w*[ \t]*=[ \t]*[brufBRUF]{0,2}(?:"""|''')|` +
		// PowerShell variable assignments can begin with a type in brackets.
		`(?:\[[\w.]+(?:\[\])?\][ \t]*)?\$[A-Za-z_][\w:]*[ \t]*[+*/%-]?=[ \t]*[^= \t]|` +
		// JavaScript/Groovy declarations and Jenkins pipeline syntax.
		`(?:const|let|var|def)[ \t]+[A-Za-z_$][\w$]*[ \t]*=[ \t]*(?:['"\x60{\[]|[^= \t][^\r\n]*;[ \t]*$)|` +
		`(?:async[ \t]+)?function[ \t]+[A-Za-z_$][\w$]*[ \t]*\([^\r\n]*\)[ \t]*\{|console\.(?:log|info|warn|error|debug)\(|` +
		`@Library[ \t]*\(|pipeline[ \t]*\{|` +
		// Shell options, heredocs, batch startup and Ruby imports.
		`set[ \t]+[-+][A-Za-z]+(?:[ \t]|$)|(?:cat|tee)[ \t]+<<-?[ \t]*(?:'[A-Za-z_]\w*'|"[A-Za-z_]\w*"|[A-Za-z_]\w*)(?:[ \t>#]|$)|` +
		`(?i:@echo[ \t]+(?:off|on)(?:[ \t]|$))|require[ \t]+['"][\w./:-]+['"](?:[ \t]*;)?(?:[ \t]*#.*)?$` +
		`)`,
)

// A build instruction or a target name can be prose on its own. Require the
// next Dockerfile instruction or a tab-prefixed Make recipe with a command prefix.
var buildScriptStart = regexp.MustCompile(
	`^(?:FROM[ \t]+(?:--platform=[^ \t\r\n]+[ \t]+)?[^ \t\r\n]+(?:[ \t]+(?i:AS)[ \t]+[\w.-]+)?[ \t]*\r?\n` +
		`(?:[ \t]*(?:#[^\r\n]*)?\r?\n)*(?:ADD|COPY|CMD|ENTRYPOINT|ENV|EXPOSE|LABEL|RUN|USER|WORKDIR)[ \t]+\S|` +
		`[\w./%-]+(?:[ \t]+[\w./%-]+)*[ \t]*:[^\r\n]*\r?\n\t(?:[@+-][^ \t\r\n]|\$\())`,
)

func looksLikeScript(source string) bool {
	if strings.HasPrefix(strings.TrimLeft(source, " \t\r\n\ufeff"), "#!") {
		return true
	}
	const sampleBytes = 8 << 10
	source = strings.TrimPrefix(source, "\ufeff")
	for sample := source[:min(len(source), sampleBytes)]; sample != ""; {
		line, rest, _ := strings.Cut(sample, "\n")
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, "//") {
			sample = rest
			continue
		}
		// Only consider the first statement after leading comments. Code in
		// Markdown prose, a fence, or an indented example cannot reclassify it.
		indent := line[:len(line)-len(strings.TrimLeft(line, " \t"))]
		if len(indent) >= 4 || strings.ContainsRune(indent, '\t') {
			return false
		}
		return scriptStatement.MatchString(trimmed) || buildScriptStart.MatchString(sample)
	}
	return false
}

func suggestOpenedFormat(name, source string) string {
	value := strings.TrimLeft(source, " \t\r\n")
	if value == "" {
		return ""
	}
	format := documentFormat(name)
	if format == "HTTP" || codeSyntaxByName[format] != nil || hasScriptFileName(name) || looksLikeScript(source) {
		return ""
	}
	if (value[0] == '{' || value[0] == '[') && json.Valid([]byte(value)) {
		if format != "JSON" {
			return "JSON"
		}
		return ""
	}
	if format == "Markdown" {
		return ""
	}
	if (format == "纯文本" || format == "日志") && looksLikeLog(source) {
		if format == "纯文本" {
			return "日志"
		}
		return ""
	}

	var parsed markdown.Document
	parsed.Parse(markdownFormatSample(source))
	// 有既定语法的文件里，注释、列表和普通引号可能与 Markdown 标记相似。
	textLike := format == "纯文本" || format == "日志" || format == "JSON"
	items := 0
	for _, block := range parsed.Blocks {
		if block.Kind == markdown.Code || block.Kind == markdown.Table {
			return "Markdown"
		}
		if block.Kind == markdown.Item {
			items++
		}
		spans := parsed.Spans(&block)
		if textLike && (items >= 2 || len(spans) > 0 && (block.Kind == markdown.Heading || block.Quote > 0)) {
			return "Markdown"
		}
		for _, span := range spans {
			if span.Image != "" || span.Link != "" && span.Text != span.Link ||
				textLike && span.Style&(markdown.Bold|markdown.Strike|markdown.Mono) != 0 {
				return "Markdown"
			}
		}
	}
	return ""
}

func (m *editorApp) fileFormatPromptPending() bool {
	return !m.appSettings.open && m.active != nil && m.active.formatPromptOpen
}

func (m *editorApp) fileFormatDialog(c ui.C) {
	if !m.fileFormatPromptPending() || m.otherInteractionsBlocked() {
		return
	}
	tab := m.active
	format := tab.suggestedFormat
	closePrompt := func() {
		tab.formatPromptOpen, tab.suggestedFormat = false, ""
		m.focusActiveSource()
	}
	description := "「" + tab.title() + uiText("」的内容看起来是 ") + format + uiText("。请选择显示格式。")
	paste := tab.doc.path == "" && format == "Markdown"
	if paste {
		description = uiText("粘贴的内容看起来像 Markdown。要切换到 Markdown 分屏编辑吗？原文会保留。")
	}
	if ui.ModalWith(c, &tab.formatPromptOpen, uiText("检测到文件格式"), ui.ModalSpec{Description: description, Width: 470}, nil, func() {
		if ui.Button(c, uiText("保留原格式")).Outline().Clicked() {
			c.After(closePrompt)
		}
		if ui.Button(c, uiText("以 ")+format+uiText(" 展示")).Clicked() {
			c.After(func() {
				tab.formatPromptOpen, tab.suggestedFormat = false, ""
				if paste {
					tab.markdownMode = "分屏"
				}
				m.selectLanguage(tab, format)
			})
		}
	}) {
		closePrompt()
	}
}

func untitledLooksLikeJSON(value string) bool {
	if strings.HasPrefix(value, "{") {
		return true
	}
	if !strings.HasPrefix(value, "[") {
		return false
	}
	items := strings.TrimSpace(value[1:])
	if items == "" || items == "]" || strings.ContainsRune(`{["`, rune(items[0])) {
		return true
	}
	if !strings.ContainsRune("-0123456789tfn", rune(items[0])) {
		return false
	}
	// A leading Markdown link can start with a digit or a JSON literal's first letter.
	line, _, _ := strings.Cut(markdownFormatSample(value), "\n")
	labelEnd := strings.Index(line, "](")
	if labelEnd < 0 || json.Valid([]byte(value)) {
		return true
	}
	var parsed markdown.Document
	parsed.Parse(line)
	if parsed.InlineObjectAt(0).Destination == "" {
		return true
	}
	// A bracket inside an unfinished JSON string cannot close the link label.
	var prefix json.RawMessage
	err := json.NewDecoder(strings.NewReader(line[:labelEnd+1])).Decode(&prefix)
	return errors.Is(err, io.ErrUnexpectedEOF)
}

// Only paste events may suggest a format. Keystrokes, composition, undo and
// session restoration never reclassify an untitled document.
func (t *editorTab) untitledPaste(source string) string {
	if t.doc.path != "" || filepath.Ext(t.name) != "" || t.languageOverride != "" || t.jsonCompare ||
		t.source.text.CompositionActive() || source == "" {
		return source
	}
	sel := t.source.text.Selection()
	whole := sel.Start == 0 && sel.End == t.source.text.RuneCount()
	if !whole && t.detectedFormat != "" {
		return source
	}
	kind := pastedFormat(source)
	if kind == "Markdown" {
		t.suggestedFormat, t.formatPromptOpen = kind, true
	} else if whole {
		if kind == "纯文本" {
			kind = ""
		}
		t.detectedFormat = kind
		t.source.focus = true
	}
	return source
}

func pastedFormat(source string) string {
	kind := "纯文本"
	value := strings.TrimSpace(source)
	script := looksLikeScript(source)
	lower := strings.ToLower(value[:min(len(value), len("<!doctype html"))])
	switch {
	case script:
		// Keep the existing plain-text editor for detected scripts.
	case strings.HasPrefix(lower, "<!doctype html") || strings.HasPrefix(lower, "<html>") || strings.HasPrefix(lower, "<html "):
		kind = "HTML"
	case looksLikeLog(value):
		kind = "日志"
	case untitledLooksLikeJSON(value):
		kind = "JSON"
	default:
		var parsed markdown.Document
		parsed.Parse(markdownFormatSample(source))
		for _, block := range parsed.Blocks {
			if block.Kind != markdown.Paragraph || block.Quote > 0 {
				kind = "Markdown"
				break
			}
			for _, span := range parsed.Spans(&block) {
				if span.Style != 0 || span.Link != "" && span.LinkSource != 0 || span.Image != "" {
					kind = "Markdown"
					break
				}
			}
		}
	}
	return kind
}

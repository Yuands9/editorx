package editor

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
)

const groovyScript = "#!groovy\n@Library('pipeline') _\ndef config = \"\"\"\nitems:\n  - first\n  - second\n\"\"\""

func TestDBXDebugLogFormat(t *testing.T) {
	const source = "DBX debug log\r\nExported: 2026-11-27T23:49:41+08:00\r\nPlatform: Win32\r\n\r\n" +
		"[2026-11-27T19:37:39.486+08:00] [DEBUG] [DBX][api:success] request to https://example.test **operation**\r\n"
	m := newTestEditorWithDocument()
	m.active.source.replace(m.active.untitledPaste(source))
	if got := m.active.format(); got != "日志" {
		t.Fatalf("pasted DBX log detected as %s", got)
	}
	for _, test := range []struct{ name, source, want string }{
		{"debug.log", source, ""},
		{"debug.txt", source, "日志"},
		{"debug.md", source, ""},
		{"example.txt", "# 日志示例\n\n\x60\x60\x60text\n" + source + "\x60\x60\x60", "Markdown"},
	} {
		if got := suggestOpenedFormat(test.name, test.source); got != test.want {
			t.Fatalf("%s: got %q, want %q", test.name, got, test.want)
		}
	}
}

func TestUntitledPasteFormat(t *testing.T) {
	const javaEvent = "19:37:39.486 [main] DEBUG example.Client - request to https://example.test/api"
	const javaLog = "java.exe -classpath classes Example\n" + javaEvent
	for _, test := range []struct{ name, text, format string }{
		{"Java log", javaLog, "日志"},
		{"dated Java log", "2026-12-10 " + javaEvent, "日志"},
		{"long Java launcher", `"C:\Program Files\Java\bin\java.exe" -classpath ` + strings.Repeat("example.jar;", 6000) + " Example\n" + javaEvent, "日志"},
		{"Markdown log example", "```text\n" + javaLog + "\n```", "Markdown"},
		{"bare URL", "https://example.test", "纯文本"},
		{"plain text with URL", "访问 https://example.test 获取详情", "纯文本"},
		{"Jenkins Groovy script", groovyScript, "纯文本"},
		{"Jenkins Groovy script with BOM", "\ufeff" + strings.ReplaceAll(groovyScript, "\n", "\r\n"), "纯文本"},
		{"shell script with comments", "#!/bin/sh\n# Heading\necho ok", "纯文本"},
		{"Markdown Groovy example", "```groovy\n" + groovyScript + "\n```", "Markdown"},
		{"Markdown heading and list", "# 发布说明\n\n- 生成文件\n- 上传附件", "Markdown"},
		{"Markdown with later source example", "# 发布说明\n\n以下是示例。\n\nconst name = 'editor';", "Markdown"},
		{"Markdown with indented source example", "# 发布说明\n\n    const name = 'editor';", "Markdown"},
		{"Markdown with ambiguous assignment", "# 变量\n\nlet x = 2", "Markdown"},
		{"Markdown like a Make target", "# 构建说明\n\nBuild:\n\t- prepare input", "Markdown"},
		{"Markdown like a Docker instruction", "# 说明\nFROM scratch\n\n这是镜像名。", "Markdown"},
		{"Markdown link", "[主页](https://example.test)", "Markdown"},
		{"Markdown link with JSON-like label", "[text](https://example.test)", "Markdown"},
		{"Markdown link with numeric label", "[1](https://example.test)", "Markdown"},
		{"Markdown link with URL label", "[https://example.test](https://example.test)", "Markdown"},
		{"Markdown link with a PowerShell type as its label", "[float](https://example.test)", "Markdown"},
		{"JSON with link punctuation", `[1,"text ](https://example.test)"]`, "JSON"},
		{"incomplete JSON with link punctuation", `["text ](https://example.test)`, "JSON"},
		{"incomplete JSON after a numeric item", `[1,"text ](https://example.test)`, "JSON"},
		{"large plain text with URLs", strings.Repeat("访问 https://example.test 获取详情\n", 4096), "纯文本"},
	} {
		t.Run(test.name, func(t *testing.T) {
			m := newTestEditorWithDocument()
			session := openTestSession(t, m)
			session.Driver().SetClipboard(test.text)
			if handled, err := session.Driver().ShortcutChord(gfx.ModifierControl, 'v'); err != nil || !handled {
				t.Fatalf("paste failed: handled=%v, err=%v", handled, err)
			}
			if test.format == "Markdown" {
				if m.active.format() != "纯文本" || !m.active.formatPromptOpen || m.active.suggestedFormat != "Markdown" {
					t.Fatal("paste switched before confirmation or failed to ask")
				}
				if err := session.ClickLabel("以 Markdown 展示"); err != nil {
					t.Fatal(err)
				}
			}
			if tab := m.active; tab.source.text.CommittedString() != test.text || tab.format() != test.format {
				t.Fatalf("pasted text was changed or detected as %q, want %q", tab.format(), test.format)
			}
		})
	}
}

func TestLargeTrackedMixedTextEdits(t *testing.T) {
	prefix := strings.Repeat("中文🙂\n", 13500)
	suffix := strings.Repeat("測試\na", 11000)
	original := prefix + "标题🎉" + suffix
	editor := text.NewEditor(original)
	editor.TrackEdits()
	start := len([]rune(prefix))
	editor.SetSelection(text.Range{Start: start, End: start + 3})
	editor.Insert("a→界")
	want := prefix + "a→界" + suffix
	if editor.CommittedString() != want || !editor.Undo() || editor.String() != original || !editor.Redo() || editor.String() != want {
		t.Fatal("large UTF-8 replacement failed to preserve the surrounding text or its undo history")
	}
}

func TestUntitledMarkdownPasteCanStayPlain(t *testing.T) {
	m := newTestEditorWithDocument()
	s := openTestSession(t, m)
	if err := s.Type("memo "); err != nil {
		t.Fatal(err)
	}
	s.Driver().SetClipboard("**sample**")
	if handled, err := s.Driver().ShortcutChord(testPrimary, 'v'); err != nil || !handled {
		t.Fatal(err)
	}
	if err := s.ClickLabel("保留原格式"); err != nil {
		t.Fatal(err)
	}
	if err := s.Type("!"); err != nil {
		t.Fatal(err)
	}
	if tab := m.active; tab.format() != "纯文本" || tab.formatPromptOpen || tab.source.text.String() != "memo **sample**!" {
		t.Fatal("declining paste changed text, caret or language", tab.source.text.String())
	}
}

func TestScriptReplacesDetectedJSON(t *testing.T) {
	tab := newTestEditorWithDocument().active
	tab.source.replace(tab.untitledPaste(`{"value": 1}`))
	if got := tab.format(); got != "JSON" {
		t.Fatalf("detected %q before replacing JSON", got)
	}
	tab.source.text.SetSelection(text.Range{End: tab.source.text.RuneCount()})
	tab.source.replace(tab.untitledPaste("[float]$ratio = 0.25\nWrite-Output $ratio"))
	if got := tab.format(); got != "纯文本" {
		t.Fatalf("replacement script detected as %q", got)
	}
}

func TestSuggestOpenedFormat(t *testing.T) {
	for _, test := range []struct {
		name, source, want string
	}{
		{"object.txt", "  {\n\"内容\": [1, 2]\n}", "JSON"},
		{"array", `[{"a": 1}]`, "JSON"},
		{"wrong.md", `{"a": 1}`, "JSON"},
		{"native.JSON", `["**bold**"]`, ""},
		{"partial.txt", `{"a": 1`, ""},
		{"scalar.txt", "123", ""},
		{"readme", "# 标题\n\n正文", "Markdown"},
		{"wrong.json", "## 标题\n\n正文", "Markdown"},
		{"notes.txt", "```go\nprintln(1)\n```", "Markdown"},
		{"tasks.txt", "- 第一项\n- 第二项", "Markdown"},
		{"inline.txt", "内容含有 **加粗文本**", "Markdown"},
		{"link.txt", "[主页](https://example.test)", "Markdown"},
		{"native.Markdown", "# 标题", ""},
		{"config.yaml", "# 配置\nvalue: true", ""},
		{"script", "#!/bin/sh\n# 注释\necho hello", ""},
		{"script.txt", "\ufeff" + groovyScript, ""},
		{"pipeline.groovy", strings.TrimPrefix(groovyScript, "#!groovy\n"), ""},
		{"Jenkinsfile", strings.TrimPrefix(groovyScript, "#!groovy\n"), ""},
		{"settings.ps1", `[1,2,3]`, ""},
		{"draft.txt", "[float]$ratio = 0.25\nWrite-Output $ratio", ""},
		{"plain.txt", "普通正文 https://example.test", ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := suggestOpenedFormat(test.name, test.source); got != test.want {
				t.Fatalf("got %q, want %q", got, test.want)
			}
		})
	}
}

func TestScriptFileAndClipboardFormats(t *testing.T) {
	const fence = "```text\nExample\n```"
	jenkins := strings.TrimPrefix(groovyScript, "#!groovy\n")
	for _, fixture := range []struct {
		label, name, language, source string
	}{
		{"Python heading-like comment", "task.py", "Python", "# 数据导出\nfrom pathlib import Path\nPath('out.txt').write_text('ready')"},
		{"Python docstring", "task.py", "Python", "def summary():\n    \"\"\"\n" + fence + "\n    \"\"\"\n    return 'ready'"},
		{"Python with embedded Java log", "sample.py", "Python", "sample = \"\"\"\n12:34:56.789 [main] INFO example.Worker - started\n\"\"\"\nprint(sample)"},
		{"Bash without shebang", "deploy.sh", "Shell", "# 打包\nset -eu\nprintf '%s\\n' ready"},
		{"Bash heredoc", "deploy.sh", "Shell", "cat <<'EOF'\n[帮助](https://example.test)\nEOF"},
		{"PowerShell comment", "deploy.ps1", "PowerShell", "# 准备目录\n$folder = 'output'\nWrite-Output $folder"},
		{"PowerShell float annotation", "ratio.ps1", "PowerShell", "[float]$ratio = 0.25\nWrite-Output $ratio"},
		{"PowerShell here-string", "deploy.ps1", "PowerShell", "$guide = @'\n" + fence + "\n'@\nWrite-Output $guide"},
		{"JavaScript template literal", "build.js", "JavaScript", "const name = 'package';\nconsole.log(`building ${name}`);"},
		{"JavaScript template with link", "build.mjs", "JavaScript", "const guide = `[帮助](https://example.test)`;\nconsole.log(guide);"},
		{"Windows batch with link", "start.cmd", "纯文本", "@echo off\necho [使用说明](https://example.test)"},
		{"Groovy without shebang", "build.groovy", "纯文本", jenkins},
		{"Jenkinsfile without shebang", "Jenkinsfile", "纯文本", jenkins},
		{"Dockerfile comment", "Dockerfile", "纯文本", "# 构建基础镜像\nFROM scratch\nCOPY app /app"},
		{"Makefile comment", "Makefile", "纯文本", "# 生成文件\nbuild:\n\t@echo ready"},
		{"Ruby without shebang", "tasks.rb", "纯文本", "# 任务\nrequire 'json'\nputs JSON.generate({ready: true})"},
		{"Bash with shebang", "deploy.sh", "Shell", "#!/usr/bin/env bash\n# 打包\nset -eu\nprintf '%s\\n' ready"},
		{"Python with shebang", "tool.py", "Python", "#!/usr/bin/env python3\n# 准备\nprint('ready')"},
		{"Node with shebang", "bin.mjs", "JavaScript", "#!/usr/bin/env node\nconst name = 'package';\nconsole.log(`building ${name}`);"},
	} {
		t.Run(fixture.label, func(t *testing.T) {
			m := newTestEditorWithDocument()
			session := openTestSession(t, m)
			session.Driver().SetClipboard(fixture.source)
			if handled, err := session.Driver().ShortcutChord(gfx.ModifierControl, 'v'); err != nil || !handled {
				t.Fatalf("paste failed: handled=%v, err=%v", handled, err)
			}
			if tab := m.active; tab.format() != "纯文本" || tab.source.text.CommittedString() != fixture.source {
				t.Fatalf("pasted script was changed or detected as %q", tab.format())
			}
			path := filepath.Join(t.TempDir(), fixture.name)
			if err := os.WriteFile(path, []byte(fixture.source), 0600); err != nil {
				t.Fatal(err)
			}
			m.load(path)
			if err := session.Frame(); err != nil {
				t.Fatal(err)
			}
			tab := m.active
			if tab.doc.path != path || tab.source.text.CommittedString() != fixture.source ||
				tab.format() != fixture.language || tab.formatPromptOpen || tab.suggestedFormat != "" {
				t.Fatalf("opened script as %q with suggestion %q, want %q without a suggestion", tab.format(), tab.suggestedFormat, fixture.language)
			}
		})
	}
}

func TestOpenTextFormatPrompt(t *testing.T) {
	dir := t.TempDir()
	jsonPath := filepath.Join(dir, "数据.txt")
	markdownPath := filepath.Join(dir, "无扩展名")
	droppedPath := filepath.Join(dir, "保留.txt")
	const jsonSource = `{"name":"样例"}`
	const markdownSource = "# Markdown 标题\n\n正文"
	for path, source := range map[string]string{jsonPath: jsonSource, markdownPath: markdownSource, droppedPath: markdownSource} {
		if err := os.WriteFile(path, []byte(source), 0600); err != nil {
			t.Fatal(err)
		}
	}

	m := newEditorApp()
	session := openTestSession(t, m)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(session.Driver().QueueOpenFiles([]string{jsonPath, markdownPath}, nil))
	check(session.ClickLabel("button:打开文件"))
	assertChoice := func(tab *editorTab, path, source, format string) {
		t.Helper()
		if tab == nil || tab.doc.path != path || tab.source.text.CommittedString() != source || tab.format() != format || tab.modified() {
			t.Fatalf("opening %q did not preserve the document in %s", path, format)
		}
		data, err := os.ReadFile(path)
		if err != nil || string(data) != source {
			t.Fatalf("opening %q changed the file: %v", path, err)
		}
	}

	if m.active == nil || m.active.format() != "纯文本" || !session.HasText("检测到文件格式") {
		t.Fatal("opening Markdown with no extension did not offer a format choice")
	}
	check(session.ClickLabel("button:以 Markdown 展示"))
	assertChoice(m.active, markdownPath, markdownSource, "Markdown")
	if m.active.markdownMode != "预览" || !session.HasText("Markdown 标题") {
		t.Fatal("Markdown format did not open in preview")
	}

	m.activate(m.tabAtPath(jsonPath))
	check(session.Frame())
	check(session.ClickLabel("button:以 JSON 展示"))
	assertChoice(m.active, jsonPath, jsonSource, "JSON")
	_, err := session.Locate("textfield:JSON 处理结果")
	check(err)

	dropped, err := session.Drop(gfx.FileDropEvent{Phase: gfx.FileDropDrop, Paths: []string{droppedPath}})
	check(err)
	if !dropped {
		t.Fatal("file drop was rejected")
	}
	check(session.Frame())
	check(session.ClickLabel("button:保留原格式"))
	assertChoice(m.active, droppedPath, markdownSource, "纯文本")
	m.load(droppedPath)
	check(session.Frame())
	if len(m.tabs) != 3 || session.HasText("检测到文件格式") {
		t.Fatal("reopening an existing tab repeated the format prompt")
	}

	m.closeTab(m.active)
	m.load(droppedPath)
	check(session.Frame())
	check(session.Driver().Key(gfx.KeyEscape, 0))
	check(session.Frame())
	assertChoice(m.active, droppedPath, markdownSource, "纯文本")
	if session.HasText("检测到文件格式") {
		t.Fatal("Escape did not dismiss the format prompt")
	}
}

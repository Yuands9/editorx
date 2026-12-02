package editor

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/ui"
)

const (
	testFailureDetailLimit = 32 << 10
	testRunDetailLimit     = 2 << 20
)

type testReportFailure struct {
	Message string `xml:"message,attr"`
	Type    string `xml:"type,attr"`
	Stack   string `xml:",chardata"`
}

func (test *mavenTestCase) recordReportFailure(failure *testReportFailure) {
	test.outcome = mavenTestFailed
	summary := failure.Message
	stack := strings.TrimSpace(failure.Stack)
	if summary == "" {
		summary, _, _ = strings.Cut(stack, "\n")
		if summary == "" {
			summary = failure.Type
		}
	}
	if stack == "" {
		test.recordFailure(summary, failure.Type, failure.Message)
		return
	}
	test.recordFailure(summary, stack)
}

func (test *mavenTestCase) recordFailure(summary string, parts ...string) {
	test.message = compactTestMessage(summary)
	var detail strings.Builder
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		remaining := testFailureDetailLimit - detail.Len()
		if detail.Len() != 0 {
			if remaining <= 2 {
				test.failureTruncated = true
				break
			}
			detail.WriteString("\n\n")
			remaining -= 2
		}
		portion := testDetailPrefix(part, remaining)
		detail.WriteString(portion)
		if len(portion) < len(part) {
			test.failureTruncated = true
			break
		}
	}
	test.failureDetail = strings.ReplaceAll(detail.String(), "\r\n", "\n")
}

func testDetailPrefix(value string, limit int) string {
	end := min(limit, len(value))
	for end > 0 && end < len(value) && !utf8.RuneStart(value[end]) {
		end--
	}
	return value[:end]
}

func (results *mavenTestResults) keepFailureDetail(test *mavenTestCase) {
	prefix := testDetailPrefix(test.failureDetail, testRunDetailLimit-results.detailBytes)
	if len(prefix) < len(test.failureDetail) {
		test.failureDetail = strings.Clone(prefix)
		test.failureTruncated = true
	}
	results.detailBytes += len(test.failureDetail)
}

func (test mavenTestCase) withoutFailureDetail() mavenTestCase {
	test.failureDetail, test.failureTruncated = "", false
	return test
}

func (test mavenTestCase) javaSourcePath() string {
	if test.external() || !filepath.IsAbs(test.module) || !mavenTestClassName.MatchString(test.class) {
		return ""
	}
	outer, _, _ := strings.Cut(test.class, "$")
	return filepath.Join(test.module, "src", "test", "java", filepath.FromSlash(strings.ReplaceAll(outer, ".", "/")+".java"))
}

func (test mavenTestCase) hasSource() bool {
	return test.source != "" || test.javaSourcePath() != ""
}

func javaTestSource(test mavenTestCase, path string) (ideBuildDiagnostic, error) {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return ideBuildDiagnostic{}, errors.New(uiText("未找到测试源码"))
	}
	location := ideBuildDiagnostic{path: path, line: 1, column: 1}
	if info.Size() > 4<<20 {
		return location, nil
	}
	doc, err := readDocument(path)
	if err != nil {
		return location, nil
	}
	class := strings.ReplaceAll(test.class, "$", ".")
	for _, typ := range parseJavaSource(path, doc.saved).types {
		if typ.fullName != class {
			continue
		}
		location.line = int(typ.location.line) + 1
		for _, method := range typ.methods {
			if method.name == test.method {
				location.line = int(method.location.line) + 1
				break
			}
		}
		break
	}
	return location, nil
}

func (m *editorApp) openIDETestSource(test mavenTestCase) {
	m.ide.testSource = nil
	if test.source != "" {
		m.openBuildDiagnostic(ideBuildDiagnostic{path: test.source, line: max(1, test.line), column: 1})
		return
	}
	path := test.javaSourcePath()
	if path == "" {
		m.status = uiText("未找到测试源码")
		return
	}
	m.ide.testSource = ui.NewEffect[ideBuildDiagnostic, int](func(context.Context) (ideBuildDiagnostic, error) {
		return javaTestSource(test, path)
	})
	m.invalidator.Invalidate()
}

func (m *editorApp) updateIDETestSource(c ui.C) {
	source := m.ide.testSource
	if source == nil {
		return
	}
	ui.Effect(c, source, 0)
	location, err, ready := source.Take()
	if !ready {
		return
	}
	m.ide.testSource = nil
	if err != nil {
		m.status = err.Error()
		return
	}
	m.openBuildDiagnostic(location)
}

type ideTestFailureDialog struct {
	test   mavenTestCase
	output ui.Field
}

func (m *editorApp) testFailureButton(c ui.C, test mavenTestCase, blocked bool) {
	label := uiText("失败详情")
	if !ui.Button(c, label).Icon(infoIcon).IconOnly().Ghost().Size(25, 25).Tooltip(label).Disabled(blocked).Clicked() {
		return
	}
	c.After(func() {
		dialog := &ideTestFailureDialog{test: test, output: ui.Field{ReadOnly: true}}
		dialog.output.SetText(test.failureDetail)
		m.ide.testFailure = dialog
	})
}

func (m *editorApp) testFailureDialog(c ui.C) {
	dialog := m.ide.testFailure
	if dialog == nil {
		return
	}
	test := dialog.test
	summary := test.message
	if strings.HasPrefix(test.failureDetail, summary) {
		summary = ""
	}
	open := true
	ui.ModalWith(c, &open, uiText("失败详情"), ui.ModalSpec{Width: 700}, func() {
		ui.Wrap(c.Part("test"), ideTestClass(test)+" · "+test.name).FillWidth()
		if test.source != "" {
			ui.Wrap(c.Part("location"), fmt.Sprintf("%s:%d", test.source, test.line)).FillWidth().Muted()
		}
		if summary != "" {
			ui.Wrap(c.Part("summary"), summary).FillWidth().Muted()
		}
		if test.failureDetail != "" {
			ui.TextArea(c.Part("output"), &dialog.output, uiText("测试失败输出"), "").FillWidth().Height(290)
		}
		if test.failureTruncated {
			ui.Text(c.Part("limit"), uiText("失败详情过长，已截断")).Muted()
		} else if test.failureDetail == "" {
			ui.Text(c.Part("empty"), uiText("没有可显示的失败详情")).Muted()
		}
	}, func() {
		if test.hasSource() && ui.Button(c.Part("source"), uiText("打开测试源码")).Ghost().Clicked() {
			c.After(func() {
				m.ide.testFailure = nil
				m.openIDETestSource(test)
			})
		}
		if (test.failureDetail != "" || test.message != "") && ui.Button(c.Part("copy"), uiText("复制详情")).Ghost().Clicked() {
			c.After(func() {
				value := test.failureDetail
				if value == "" {
					value = summary
				} else if summary != "" {
					value = summary + "\n\n" + value
				}
				if err := app.SetClipboardText(value); err != nil {
					m.fail(err)
				}
			})
		}
		if ui.Button(c.Part("close"), uiText("关闭")).Clicked() {
			open = false
		}
	})
	if !open {
		m.ide.testFailure = nil
	}
}

package editor

import (
	"context"
	"encoding/xml"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/vivaui/viva/ui"
)

type mavenTestFailure struct {
	module, class, name, method, message, source string
	line                                         int
	integration                                  bool
}

type mavenTestReport struct {
	module      string
	modified    time.Time
	size        int64
	integration bool
}

func mavenMayRunTests(action string) bool {
	for goal := range strings.FieldsSeq(action) {
		switch goal {
		case "test", "prepare-package", "package", "pre-integration-test", "integration-test", "post-integration-test", "verify", "install", "deploy":
			return true
		}
		if strings.HasPrefix(goal, "surefire:") || strings.HasPrefix(goal, "failsafe:") ||
			strings.Contains(goal, ":maven-surefire-plugin:") || strings.Contains(goal, ":maven-failsafe-plugin:") {
			return true
		}
	}
	return false
}

func snapshotMavenReports(ctx context.Context, modules []ideBuildTarget) map[string]mavenTestReport {
	reports := make(map[string]mavenTestReport)
	for _, module := range modules {
		for _, kind := range []string{"surefire-reports", "failsafe-reports"} {
			if ctx.Err() != nil || len(reports) >= 2000 {
				return reports
			}
			directory := filepath.Join(module.directory, "target", kind)
			entries, _ := os.ReadDir(directory)
			for _, entry := range entries {
				if len(reports) >= 2000 || ctx.Err() != nil {
					return reports
				}
				if !entry.Type().IsRegular() || !strings.HasPrefix(entry.Name(), "TEST-") || !strings.HasSuffix(entry.Name(), ".xml") {
					continue
				}
				if info, err := entry.Info(); err == nil && info.Size() <= 8<<20 {
					reports[filepath.Join(directory, entry.Name())] = mavenTestReport{module.directory, info.ModTime(), info.Size(), kind == "failsafe-reports"}
				}
			}
		}
	}
	return reports
}

var mavenTestClassName = regexp.MustCompile(`^[\pL_$][\pL\pN_$]*(?:\.[\pL_$][\pL\pN_$]*)*$`)
var mavenTestMethodName = regexp.MustCompile(`^[\pL_$][\pL\pN_$]*$`)

func readMavenTestFailures(ctx context.Context, modules []ideBuildTarget, previous map[string]mavenTestReport) []mavenTestFailure {
	type errorDetails struct {
		Message string `xml:"message,attr"`
		Stack   string `xml:",chardata"`
	}
	var failures []mavenTestFailure
	reports := snapshotMavenReports(ctx, modules)
	for _, path := range slices.Sorted(maps.Keys(reports)) {
		if ctx.Err() != nil || len(failures) >= 200 {
			break
		}
		report := reports[path]
		if report == previous[path] {
			continue
		}
		value, err := readTextAsset(path, 8<<20)
		if err != nil {
			continue
		}
		var suite struct {
			Cases []struct {
				Class   string        `xml:"classname,attr"`
				Name    string        `xml:"name,attr"`
				Failure *errorDetails `xml:"failure"`
				Error   *errorDetails `xml:"error"`
			} `xml:"testcase"`
		}
		if xml.Unmarshal([]byte(value), &suite) != nil {
			continue
		}
		for _, test := range suite.Cases {
			details := test.Failure
			if details == nil {
				details = test.Error
			}
			if details == nil || len(test.Class) > 1024 || len(test.Name) > 1024 || !mavenTestClassName.MatchString(test.Class) {
				continue
			}
			method := test.Name
			if at := strings.IndexAny(method, "([{"); at >= 0 {
				method = method[:at]
			}
			if !mavenTestMethodName.MatchString(method) {
				method = ""
			}
			message := details.Message
			if message == "" {
				message, _, _ = strings.Cut(strings.TrimSpace(details.Stack), "\n")
			}
			message = strings.Join(strings.Fields(strings.ToValidUTF8(message[:min(1200, len(message))], "")), " ")
			failure := mavenTestFailure{module: report.module, class: test.Class, name: test.Name, method: method,
				message: strings.Clone(message), integration: report.integration}
			failure.findSource(details.Stack)
			failures = append(failures, failure)
			if len(failures) >= 200 {
				break
			}
		}
	}
	return failures
}

func (failure *mavenTestFailure) findSource(stack string) {
	outer, _, _ := strings.Cut(failure.class, "$")
	path := filepath.Join(failure.module, "src", "test", "java", filepath.FromSlash(strings.ReplaceAll(outer, ".", "/")+".java"))
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return
	}
	failure.source, failure.line = path, 1
	for frame := range strings.SplitSeq(stack, "\n") {
		frame = strings.TrimSpace(frame)
		if !strings.Contains(frame, "at "+failure.class+".") || !strings.HasSuffix(frame, ")") {
			continue
		}
		_, line, ok := strings.Cut(frame, "("+filepath.Base(path)+":")
		if number, err := strconv.Atoi(strings.TrimSuffix(line, ")")); ok && err == nil && number > 0 {
			failure.line = number
			return
		}
	}
	if failure.method != "" && info.Size() <= 4<<20 {
		if doc, err := readDocument(path); err == nil {
			for _, typ := range parseJavaSource(path, doc.saved).types {
				for _, method := range typ.methods {
					if method.name == failure.method {
						failure.line = int(method.location.line) + 1
						return
					}
				}
			}
		}
	}
}

func (failure mavenTestFailure) invocation() (mavenTask, string) {
	selector := failure.class
	if failure.method != "" {
		selector += "#" + failure.method
	}
	target := ideBuildTarget{failure.module, "Maven"}
	if failure.integration {
		return mavenTask{target, "test-compile failsafe:integration-test failsafe:verify"}, "-Dit.test=" + selector
	}
	return mavenTask{target, "test"}, "-Dtest=" + selector
}

func (m *editorApp) mavenTestFailuresPanel(c ui.C, build *ideBuildOutput, blocked bool) {
	ui.List(c, &build.testList, len(build.testFailures), func(row ui.ListRow) {
		failure := build.testFailures[row.Index]
		class := failure.class[strings.LastIndexByte(failure.class, '.')+1:]
		row.Element.Height(43).PadX(6).Items(ui.Center).Gap(4).Children(func() {
			label := class + "." + failure.name
			ui.Column(row.C.Part("test")).Grow(1).MinWidth(0).Children(func() {
				if ui.Button(row.C.Part("source"), label).Ghost().FillWidth().Height(22).FontSize(12).Tooltip(failure.class + " · " + failure.message).
					Disabled(blocked || failure.source == "").Clicked() {
					row.C.After(func() { m.openBuildDiagnostic(ideBuildDiagnostic{path: failure.source, line: failure.line, column: 1}) })
				}
				ui.Text(row.C, failure.message).FontSize(11).Muted().Ellipsis()
			})
			label = uiText("重跑失败用例")
			if failure.method == "" {
				label = uiText("重跑测试类")
			}
			if ui.Button(row.C.Part("rerun"), label).Icon(runTaskIcon).IconOnly().Ghost().Size(25, 25).
				Disabled(blocked || build.run != nil).Tooltip(fmt.Sprintf("%s · %s", label, filepath.Base(failure.module))).Clicked() {
				row.C.After(func() {
					task, _ := failure.invocation()
					m.runMavenInvocations([]mavenTask{task}, ideBuildOptions{test: failure})
				})
			}
		})
	}).Fill().MinHeight(0)
}

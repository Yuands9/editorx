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

type mavenTestCase struct {
	module, class, name, method, message, source string
	tool, goal, reactor, selector                string
	offset, end                                  int
	failureDetail                                string
	line                                         int
	integration, failureTruncated                bool
	outcome                                      mavenTestOutcome
}

type mavenTestOutcome uint8

const (
	mavenTestPassed mavenTestOutcome = iota
	mavenTestFailed
	mavenTestSkipped
)

const mavenTestDisplayLimit = 1000

type mavenTestResults struct {
	counts             [3]int
	cases              []mavenTestCase
	failures           []mavenTestCase
	displayReplacement int
	detailBytes        int
}

func (results *mavenTestResults) add(test mavenTestCase) {
	results.counts[test.outcome]++
	if test.outcome == mavenTestFailed {
		results.failures = append(results.failures, mavenTestCase{module: test.module, class: test.class,
			method: test.method, tool: test.tool, goal: test.goal, reactor: test.reactor, integration: test.integration,
			source: test.source, selector: test.selector, name: test.name, line: test.line, outcome: mavenTestFailed})
	}
	if len(results.cases) < mavenTestDisplayLimit {
		results.keepFailureDetail(&test)
		results.cases = append(results.cases, test)
		results.displayReplacement = len(results.cases)
		return
	}
	if test.outcome == mavenTestFailed {
		for results.displayReplacement > 0 {
			results.displayReplacement--
			if results.cases[results.displayReplacement].outcome != mavenTestFailed {
				results.keepFailureDetail(&test)
				results.cases[results.displayReplacement] = test
				break
			}
		}
	}
}

type mavenTestInvocation struct {
	task     mavenTask
	argument string
	reactor  string
	test     mavenTestCase
}

type mavenTestReport struct {
	module, tool, goal string
	modified           time.Time
	size               int64
	integration        bool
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
			if ctx.Err() != nil {
				return reports
			}
			directory := filepath.Join(module.directory, "target", kind)
			entries, _ := os.ReadDir(directory)
			for _, entry := range entries {
				if ctx.Err() != nil {
					return reports
				}
				if !entry.Type().IsRegular() || !strings.HasPrefix(entry.Name(), "TEST-") || !strings.HasSuffix(entry.Name(), ".xml") {
					continue
				}
				if info, err := entry.Info(); err == nil && info.Size() <= 8<<20 {
					reports[filepath.Join(directory, entry.Name())] = mavenTestReport{module: module.directory, modified: info.ModTime(), size: info.Size(), integration: kind == "failsafe-reports"}
				}
			}
		}
	}
	return reports
}

var mavenTestClassName = regexp.MustCompile(`^[\pL_$][\pL\pN_$]*(?:\.[\pL_$][\pL\pN_$]*)*$`)
var mavenTestMethodName = regexp.MustCompile(`^[\pL_$][\pL\pN_$]*$`)

func readMavenTestResults(ctx context.Context, modules []ideBuildTarget, previous map[string]mavenTestReport, reactor string, results *mavenTestResults) {
	reports := snapshotJavaTestReports(ctx, modules)
	for _, path := range slices.Sorted(maps.Keys(reports)) {
		if ctx.Err() != nil {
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
				Class   string             `xml:"classname,attr"`
				Name    string             `xml:"name,attr"`
				Failure *testReportFailure `xml:"failure"`
				Error   *testReportFailure `xml:"error"`
				Skipped *struct{}          `xml:"skipped"`
			} `xml:"testcase"`
		}
		if xml.Unmarshal([]byte(value), &suite) != nil {
			continue
		}
		for _, test := range suite.Cases {
			if ctx.Err() != nil {
				return
			}
			if test.Name == "" || len(test.Class) > 1024 || len(test.Name) > 1024 || !mavenTestClassName.MatchString(test.Class) {
				continue
			}
			method := test.Name
			if at := strings.IndexAny(method, "([{"); at >= 0 {
				method = method[:at]
			}
			if !mavenTestMethodName.MatchString(method) {
				method = ""
			}
			entry := mavenTestCase{module: report.module, class: test.Class, name: test.Name, method: method, integration: report.integration,
				tool: report.tool, goal: report.goal, reactor: reactor}
			details := test.Failure
			if details == nil {
				details = test.Error
			}
			switch {
			case details != nil:
				entry.recordReportFailure(details)
				entry.setStackSource(details.Stack)
			case test.Skipped != nil:
				entry.outcome = mavenTestSkipped
			}
			results.add(entry)
		}
	}
}

func (test *mavenTestCase) setStackSource(stack string) {
	path := test.javaSourcePath()
	if path == "" || stack == "" {
		return
	}
	file := filepath.Base(path)
	for frame := range strings.SplitSeq(stack, "\n") {
		frame = strings.TrimSpace(frame)
		if !strings.HasPrefix(frame, "at ") || !strings.HasSuffix(frame, ")") {
			continue
		}
		method, line, found := strings.Cut(frame[3:], "("+file+":")
		if !found || !strings.HasPrefix(method[strings.LastIndexByte(method, '/')+1:], test.class+".") {
			continue
		}
		number, err := strconv.Atoi(strings.TrimSuffix(line, ")"))
		if err != nil || number < 1 {
			continue
		}
		if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
			test.source, test.line = path, number
		}
		return
	}
}

func (test mavenTestCase) invocation() (mavenTask, string) {
	if test.external() {
		return mavenTask{ideBuildTarget{test.module, test.tool}, "test"}, test.selector
	}
	selector := test.class
	if test.tool == "Gradle" {
		goal := test.goal
		if goal == "" {
			goal = "test"
		}
		if test.method != "" {
			selector += "." + test.method
		}
		return mavenTask{ideBuildTarget{test.module, "Gradle"}, goal}, selector
	}
	if test.method != "" {
		selector += "#" + test.method
	}
	target := ideBuildTarget{test.module, "Maven"}
	if test.integration {
		return mavenTask{target, "test-compile failsafe:integration-test failsafe:verify"}, "-Dit.test=" + selector
	}
	return mavenTask{target, "test"}, "-Dtest=" + selector
}

func failedMavenTestInvocations(tests []mavenTestCase) []mavenTestInvocation {
	return testInvocations(tests, true)
}

func testInvocations(tests []mavenTestCase, failedOnly bool) []mavenTestInvocation {
	type group struct {
		task    mavenTask
		reactor string
	}
	var order []group
	selectors := make(map[group][]string)
	seen := make(map[mavenTestInvocation]bool)
	var runs []mavenTestInvocation
	for _, test := range tests {
		if failedOnly && test.outcome != mavenTestFailed {
			continue
		}
		task, argument := test.invocation()
		run := mavenTestInvocation{task: task, argument: argument, reactor: test.reactor}
		if test.external() {
			if test.selector != "" && test.source == "" {
				continue
			}
			run.test = test.withoutFailureDetail()
		}
		if seen[run] {
			continue
		}
		seen[run] = true
		if test.external() {
			runs = append(runs, run)
			continue
		}
		key := group{task, test.reactor}
		if len(selectors[key]) == 0 {
			order = append(order, key)
		}
		selectors[key] = append(selectors[key], argument)
	}
	for _, key := range order {
		arguments := selectors[key]
		batch := arguments[0]
		for _, argument := range arguments[1:] {
			selector, separator := argument, "\n"
			if key.task.target.tool == "Maven" {
				_, selector, _ = strings.Cut(argument, "=")
				separator = ","
			}
			if len(batch)+len(selector)+1 > 3000 {
				runs = append(runs, mavenTestInvocation{task: key.task, argument: batch, reactor: key.reactor})
				batch = argument
				continue
			}
			batch += separator + selector
		}
		runs = append(runs, mavenTestInvocation{task: key.task, argument: batch, reactor: key.reactor})
	}
	return runs
}

func (m *editorApp) mavenTestResultsPanel(c ui.C, build *ideBuildOutput, blocked bool) {
	passed, failed, skipped := build.tests.counts[mavenTestPassed], build.tests.counts[mavenTestFailed], build.tests.counts[mavenTestSkipped]
	ui.Column(c).Fill().MinHeight(0).Gap(3).Children(func() {
		ui.Row(c.Part("test-summary")).PadX(6).FillWidth().Gap(4).Items(ui.Center).Children(func() {
			ui.Wrap(c, fmt.Sprintf(uiText("通过 %d · 失败 %d · 跳过 %d"), passed, failed, skipped)).Grow(1).MinWidth(0).FontSize(11).Muted()
			if failed > 0 && ui.Button(c.Part("rerun-all"), uiText("重跑失败测试")).Icon(runTaskIcon).IconOnly().Ghost().
				Tooltip(uiText("重跑失败测试")).Size(25, 25).Disabled(blocked || build.run != nil).Clicked() {
				c.After(func() {
					runs := failedMavenTestInvocations(build.tests.failures)
					tasks := make([]mavenTask, 0, len(runs))
					for _, run := range runs {
						tasks = append(tasks, run.task)
					}
					m.runMavenInvocations(tasks, ideBuildOptions{testBatch: runs})
				})
			}
		})
		ui.List(c.Part("test-list"), &build.testList, len(build.testRows), func(row ui.ListRow) {
			test := build.testRows[row.Index]
			if test.name == "" {
				row.Element.Height(24).PadX(7).Items(ui.Center).Children(func() {
					ui.Text(row.C, filepath.Base(test.module)+" · "+test.class).FontSize(11).Muted().FillWidth().Ellipsis()
				})
				return
			}
			class := test.class[strings.LastIndexByte(test.class, '.')+1:]
			label := class + "." + test.name
			status, ink := "通过", m.theme.Success
			if test.outcome == mavenTestFailed {
				status, ink = "失败", m.theme.Danger
			}
			if test.outcome == mavenTestSkipped {
				status, ink = "跳过", m.theme.MutedForeground
			}
			row.Element.Height(39).PadX(7).Items(ui.Center).Gap(4).Children(func() {
				ui.Text(row.C, uiText(status)).FontSize(11).Color(ink).Shrink(0)
				ui.Column(row.C.Part("test")).Grow(1).MinWidth(0).Children(func() {
					if ui.Button(row.C.Part("source"), label).Ghost().FillWidth().Height(20).FontSize(12).Tooltip(test.class).
						Disabled(blocked).Clicked() {
						row.C.After(func() { m.openIDETestSource(test) })
					}
					if test.message != "" {
						ui.Text(row.C, test.message).FontSize(11).Muted().Ellipsis()
					}
				})
				if test.outcome == mavenTestFailed {
					m.testFailureButton(row.C.Part("details"), test, blocked)
				}
				rerun := uiText("重跑测试")
				if test.method == "" {
					rerun = uiText("重跑测试类")
				} else if test.outcome == mavenTestFailed {
					rerun = uiText("重跑失败用例")
				}
				if ui.Button(row.C.Part("rerun"), rerun).Icon(runTaskIcon).IconOnly().Ghost().Size(25, 25).
					Disabled(blocked || build.run != nil || test.external() && test.source == "").Tooltip(rerun).Clicked() {
					row.C.After(func() {
						task, _ := test.invocation()
						m.runMavenInvocations([]mavenTask{task}, ideBuildOptions{test: test.withoutFailureDetail()})
					})
				}
			})
		}).Fill().MinHeight(0).Scrollbars()
	})
}

func mavenGroupedTests(tests []mavenTestCase) []mavenTestCase {
	tests = slices.Clone(tests)
	slices.SortStableFunc(tests, func(a, b mavenTestCase) int {
		if a.module != b.module {
			return strings.Compare(a.module, b.module)
		}
		return strings.Compare(a.class, b.class)
	})
	var rows []mavenTestCase
	var module, class string
	for _, test := range tests {
		if module != test.module || class != test.class {
			module, class = test.module, test.class
			rows = append(rows, mavenTestCase{module: module, class: class})
		}
		rows = append(rows, test)
	}
	return rows
}

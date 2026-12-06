package editor

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
)

func TestIDELargeReportSetIncludesNewFailure(t *testing.T) {
	root := t.TempDir()
	directory := filepath.Join(root, "target", "surefire-reports")
	if err := os.MkdirAll(directory, 0700); err != nil {
		t.Fatal(err)
	}
	for index := range 2000 {
		if err := os.WriteFile(filepath.Join(directory, fmt.Sprintf("TEST-%04d.xml", index)), []byte("<testsuite/>"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	modules := []ideBuildTarget{{root, "Maven"}}
	previous := snapshotMavenReports(t.Context(), modules)
	writeIDEFollowupFiles(t, map[string]string{filepath.Join(directory, "TEST-2000.xml"): `<testsuite><testcase classname="demo.Failure" name="check"><failure/></testcase></testsuite>`})
	var results mavenTestResults
	readMavenTestResults(t.Context(), modules, previous, "", &results)
	if len(results.failures) != 1 || results.failures[0].class != "demo.Failure" {
		t.Fatalf("new failure not found: %+v", results.failures)
	}
}

func TestIDEMovedDebugBreakpointRetainsConditionAndWatches(t *testing.T) {
	root := t.TempDir()
	before, after := filepath.Join(root, "Source.java"), filepath.Join(root, "Renamed.java")
	writeIDEFollowupFiles(t, map[string]string{before: "class Source { void run() {} }"})
	m := newIDEEditorApp()
	m.addProjects(root)
	m.load(before)
	s := openTestSession(t, m)
	d := &m.ide.java.debug
	d.breakpoints = map[string][]int{before: {1}}
	d.breakpointConditions = map[string]map[int]string{before: {1: "value > 5"}}
	d.watches = []string{"value"}
	if err := m.renameProjectEntry(before, "Renamed.java"); err != nil {
		t.Fatal(err)
	}
	if err := s.Frame(); err != nil {
		t.Fatal(err)
	}
	state := m.snapshotSession()
	if m.active.doc.path != after || !slices.Equal(state.JavaBreakpoints[after], []int{1}) || len(state.JavaBreakpoints[before]) != 0 ||
		state.JavaBreakpointConditions[after][1] != "value > 5" || !slices.Equal(state.JavaDebugWatches, []string{"value"}) {
		t.Fatalf("debug state was lost after rename and snapshot: %+v", state.JavaBreakpointConditions)
	}
	restored := newIDEEditorApp()
	restored.restoreSession(state)
	if restored.ide.java.debug.breakpointConditions[after][1] != "value > 5" || !slices.Equal(restored.ide.java.debug.watches, []string{"value"}) {
		t.Fatal("debug settings did not round-trip through session restore")
	}
}

func TestIDEExactJavaRankSurvivesFilenameMatches(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "Settlement.java")
	index := &javaSourceIndex{root: root, files: map[string]*javaSourceFile{source: parseJavaSource(source, "class Settlement { void settlePayment() {} }")}}
	state := &navigationPalette{symbols: index.findJavaSymbols(t.Context(), "settlePayment")}
	for i := range paletteResultLimit {
		name := fmt.Sprintf("%03d-settlePayment-notes.txt", i)
		path := filepath.Join(root, name)
		state.items = append(state.items, navigationItem{label: name, path: path, search: strings.ToLower(name + " " + path)})
	}
	state.query.SetText("settlePayment")
	state.filter()
	if len(state.matches) == 0 || state.matches[0].javaLocation.URI == "" {
		t.Fatal("exact Java method did not rank ahead of substring files")
	}
}

func TestIDEPreparedSearchCacheSurvivesReopen(t *testing.T) {
	root, _ := gitReviewFixture(t)
	path := filepath.Join(root, "Prepared.java")
	writeIDEFollowupFiles(t, map[string]string{path: "class Prepared {}"})
	m := newIDEEditorApp()
	m.watchFiles = true
	m.addProjects(root)
	s := openTestSession(t, m)
	m.openIDESearchEverywhere()
	if err := s.WaitFor(func(app.Snapshot) bool {
		return slices.ContainsFunc(m.paletteProjects[root].items, func(item navigationItem) bool { return item.path == path }) && m.palette.scan == nil
	}, 5*time.Second); err != nil {
		t.Fatalf("%v search candidates=%d cached=%d", err, len(m.palette.items), len(m.paletteProjects[root].items))
	}
	m.palette = nil
	m.openIDESearchEverywhere()
	if m.palette.scan != nil || !slices.ContainsFunc(m.palette.items, func(item navigationItem) bool { return item.path == path }) {
		t.Fatal("reopening rebuilt the prepared candidates instead of reusing them")
	}
}

func TestIDEHTTPRefreshCurrentRequestEnvironment(t *testing.T) {
	root := t.TempDir()
	path, settings := filepath.Join(root, "api.http"), filepath.Join(root, "http-client.env.json")
	writeIDEFollowupFiles(t, map[string]string{path: "GET http://localhost/", settings: `{"first":{}}`})
	m := newIDEEditorApp()
	m.watchFiles = true
	m.addProjects(root)
	m.load(path)
	s := openTestSession(t, m)
	d := &m.active.httpRequest
	if err := s.WaitFor(func(app.Snapshot) bool { return slices.Contains(d.environments, "first") && d.envCatalog != nil }, 5*time.Second); err != nil {
		t.Fatal(err)
	}
	d.environment = "first"
	writeIDEFollowupFiles(t, map[string]string{settings: `{"revised":{}}`})
	if err := s.WaitFor(func(app.Snapshot) bool { return slices.Contains(d.environments, "revised") && d.environment == "" }, 5*time.Second); err != nil {
		t.Fatal(err)
	}
}

func TestIDESpringInjectionPrimaryQualifierAndAmbiguity(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "Consumer.java")
	const source = `package demo;
import org.springframework.beans.factory.annotation.*;
import org.springframework.stereotype.Component;
@Component class Consumer {
 @Autowired Service defaultService;
 @Autowired @Qualifier("fast") Service fastService;
 Consumer(@Qualifier("fast") Service constructorService) {}
}`
	factory := filepath.Join(root, "Factory.java")
	primary := filepath.Join(root, "Default.java")
	writeIDEFollowupFiles(t, map[string]string{
		path:                                source,
		filepath.Join(root, "Service.java"): "package demo; interface Service {}",
		primary: `package demo; import org.springframework.stereotype.Service; import org.springframework.context.annotation.Primary;
@org.springframework.stereotype.Component @Primary class Default implements demo.Service {}`,
		factory: `package demo; import org.springframework.context.annotation.*;
@Configuration class Factory { @Bean(name={"fast","backup"}) Service configured() { return null; } }`,
	})
	index, err := buildJavaSourceIndex(t.Context(), root, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	for token, want := range map[string]string{"defaultService": primary, "fastService": factory, "constructorService": factory} {
		locations := index.springInjectionLocations(t.Context(), path, source, strings.Index(source, token)+2)
		if len(locations) != 1 || lspURIPath(locations[0].URI) != want {
			t.Fatalf("%s: %+v", token, locations)
		}
	}
	unqualified := strings.ReplaceAll(source, "defaultService", "ambiguousService")
	index.files[strings.ToLower(primary)].types[0].spring.beans[0].Primary = false
	if locations := index.springInjectionLocations(context.Background(), path, unqualified, strings.Index(unqualified, "ambiguousService")+2); len(locations) != 2 {
		t.Fatalf("multiple matching Beans were not returned: %+v", locations)
	}
}

func TestIDEUnifiedTestsRunSelectedAndFilter(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "src", "test", "java", "demo", "ExplorerTest.java")
	writeIDEFollowupFiles(t, map[string]string{
		source:                             "package demo;\nimport org.junit.jupiter.api.Test;\nclass ExplorerTest { @Test void chosen() {} }",
		filepath.Join(root, "pom.xml"):     "<project/>",
		filepath.Join(root, "fixture.xml"): `<testsuite><testcase name="chosen" classname="demo.ExplorerTest"><failure message="selected fixture"/></testcase><testcase name="other" classname="demo.ExplorerTest"/></testsuite>`,
		filepath.Join(root, "mvnw.cmd"):    "@echo off\r\necho %*\r\nmkdir target\\surefire-reports 2>nul\r\ncopy /Y fixture.xml target\\surefire-reports\\TEST-Explorer.xml >nul\r\nexit /b 1\r\n",
	})
	m := newIDEEditorApp()
	m.dataDirectory = t.TempDir()
	m.addProjects(root)
	s := openTestSession(t, m)
	m.showIDETool(ideTests)
	if err := s.Frame(); err != nil {
		t.Fatal(err)
	}
	state := &m.ide.tests
	clickTestRow := func(label string) {
		t.Helper()
		var row int
		if err := s.WaitFor(func(app.Snapshot) bool {
			row = slices.IndexFunc(state.rows, func(item ideTestTreeRow) bool { return item.label == label })
			return row >= 0
		}, 5*time.Second); err != nil {
			t.Fatalf("test row %q: %v", label, err)
		}
		state.list.ScrollIntoView(row)
		if err := s.Frame(); err != nil {
			t.Fatal(err)
		}
		if err := s.ClickLabel("button:" + label); err != nil {
			t.Fatal(err)
		}
	}
	clickTestRow("ExplorerTest.chosen")
	if err := s.ClickLabel("button:运行所选测试"); err != nil {
		t.Fatal(err)
	}
	if err := s.WaitFor(func(app.Snapshot) bool { return state.run != nil && state.run.run == nil && len(state.results) == 2 }, 10*time.Second); err != nil {
		t.Fatal(err)
	}
	output, _, _ := state.run.output.snapshot(0, ideBuildDisplayLimit)
	if !strings.Contains(output, "-Dtest=demo.ExplorerTest#chosen") {
		t.Fatalf("wrong test selected: %s", output)
	}
	if err := s.ClickLabel("button:只看失败"); err != nil {
		t.Fatal(err)
	}
	if err := s.Frame(); err != nil {
		t.Fatal(err)
	}
	if len(state.visible) != 1 || state.visible[0].test.name != "chosen" || !m.ideToolVisible(ideTests) {
		t.Fatalf("bad failed view: %+v", state.visible)
	}
	clickTestRow("失败 · chosen")
	if err := s.ClickLabel("button:失败详情"); err != nil {
		t.Fatal(err)
	}
	if dialog := m.ide.testFailure; dialog == nil || dialog.output.Text() != "selected fixture" {
		t.Fatalf("test explorer did not open failure details: %+v", dialog)
	}
}

func TestIDEExternalTestReportsKeepRunnerSelectors(t *testing.T) {
	root := t.TempDir()
	py := filepath.Join(root, "pytest.xml")
	js := filepath.Join(root, "vitest.json")
	writeIDEFollowupFiles(t, map[string]string{
		py: `<testsuites><testsuite><testcase classname="tests.test_pay.TestPay" name="test_fee[10]" file="tests/test_pay.py" line="7"><failure message="expected">AssertionError: expected
tests/test_pay.py:8: AssertionError</failure></testcase></testsuite></testsuites>`,
		js: `{"testResults":[{"name":"src/fee.spec.ts","assertionResults":[{"title":"value","fullName":"calculations value","status":"failed","failureMessages":["expected\n+ actual","second assertion"]}]}]}`,
	})
	var results mavenTestResults
	for tool, path := range map[string]string{idePytestTool: py, ideVitestTool: js} {
		mavenTestCase{tool: tool}.readExternalReport(root, root, path, &results)
	}
	for _, test := range results.cases {
		part := map[string]string{idePytestTool: "tests/test_pay.py:8: AssertionError", ideVitestTool: "+ actual\n\nsecond assertion"}[test.tool]
		if part == "" || !strings.Contains(test.failureDetail, part) || !strings.HasPrefix(test.message, "expected") || test.failureTruncated {
			t.Fatalf("diagnostic missing or changed: %+v", test)
		}
	}
	runs := failedMavenTestInvocations(results.cases)
	if len(runs) != 2 {
		t.Fatalf("wrong runners: %+v", runs)
	}
	expected := map[string]string{idePytestTool: "TestPay::test_fee[10]", ideVitestTool: "calculations value"}
	for _, run := range runs {
		if run.test.selector != expected[run.test.tool] || !gitPathWithin(root, run.test.source) || run.test.failureDetail != "" {
			t.Fatalf("lost selector or source: %+v", run)
		}
	}
}

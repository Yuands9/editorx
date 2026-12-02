package editor

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

func writeIDEFollowupFiles(t *testing.T, files map[string]string) {
	t.Helper()
	for path, content := range files {
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestIDEGlobalSymbolsFollowProjectScope(t *testing.T) {
	a, b := filepath.Join(t.TempDir(), "first"), filepath.Join(t.TempDir(), "second")
	first := filepath.Join(a, "Sample.java")
	second := filepath.Join(b, "Billing.java")
	writeIDEFollowupFiles(t, map[string]string{first: "class Sample { void begin() {} }",
		second: "class Billing { void settlePayment() {} }"})
	m := newIDEEditorApp()
	m.addProjects(a, b)
	m.load(first)
	s := openTestSession(t, m)
	m.openIDESearchEverywhere()
	m.palette.query.SetText("Billing#settlePayment")
	if err := s.Frame(); err != nil {
		t.Fatal(err)
	}
	if err := s.WaitFor(func(app.Snapshot) bool {
		return slices.ContainsFunc(m.palette.matches, func(item navigationItem) bool {
			return item.project == b && lspURIPath(item.javaLocation.URI) == second && item.javaMethod
		})
	}, 10*time.Second); err != nil {
		t.Fatal(err)
	}
	if err := s.ClickLabel("button:全部项目"); err != nil {
		t.Fatal(err)
	}
	if err := s.Frame(); err != nil {
		t.Fatal(err)
	}
	if m.palette == nil || !m.palette.currentOnly || slices.ContainsFunc(m.palette.matches, func(item navigationItem) bool { return item.project == b }) {
		t.Fatal("current project scope retained Java symbols from the other project")
	}
}

func BenchmarkIDEPreparedPaletteMerge40K(b *testing.B) {
	state := &navigationPalette{projectFiles: make(map[string]paletteProjectResult)}
	for _, root := range []string{`D:\sample\market-frontend`, `D:\sample\market-backend`} {
		project := paletteProjectSource{root: root}
		paths := make([]string, 0, 20000)
		for index := range 20000 {
			file := fmt.Sprintf("module-%02d/src/main/java/components/Feature%05d.java", index%100, index)
			paths = append(paths, filepath.Join(root, file))
		}
		state.projects = append(state.projects, project)
		state.projectFiles[root] = paletteProjectResult{source: project, items: preparePaletteItems(context.Background(), root, paths)}
	}
	state.rebuildProjectItems()
	b.ReportAllocs()
	for b.Loop() {
		state.rebuildProjectItems()
	}
}

func TestIDEBreakpointsRebaseAndQueue(t *testing.T) {
	m := newIDEEditorApp()
	path := filepath.Join(t.TempDir(), "Demo.java")
	source := "class Demo {\n  void run() {\n    int marker=1;\n  }\n}\n"
	tab := m.addTab(document{path: path, saved: source, eol: "LF"}, "Demo.java")
	editor := tab.source.text
	d := &m.ide.java.debug
	editor.MoveTo(editor.RuneIndex(strings.Index(source, "int marker")), false)
	m.toggleIDEBreakpoint(tab, d)
	editor.MoveTo(0, false)
	editor.Insert("// new header\n")
	m.syncIDEBreakpointLines(tab, d)
	if !slices.Equal(d.breakpoints[path], []int{4}) {
		t.Fatalf("wrong rebased line: %v", d.breakpoints[path])
	}
	d.session = &ideDebugSession{}
	inflight := ui.NewEffect[bool, int](func(context.Context) (bool, error) { return false, nil })
	d.action = inflight
	editor.MoveTo(0, false)
	m.toggleIDEBreakpoint(tab, d)
	if d.action != inflight || !d.pendingBreakpoints[path] || !slices.Equal(d.breakpoints[path], []int{1, 4}) {
		t.Fatal("changing the breakpoint during a step did not queue the new lines")
	}
	d.session.breakpointStates = map[string][]ideBreakpointStatus{strings.ToLower(path): {{ID: 7, Line: 4}}}
	d.session.noteBreakpointEvent([]byte(`{"breakpoint":{"id":7,"verified":true}}`))
	if !d.session.breakpointVerified(path, 4) {
		t.Fatal("a confirmed breakpoint still appeared pending")
	}
}

func TestIDEMavenRerunKeepsHiddenFailures(t *testing.T) {
	var results mavenTestResults
	module := t.TempDir()
	for index := range mavenTestDisplayLimit + 1 {
		method := fmt.Sprintf("test%d", index)
		results.add(mavenTestCase{module: module, class: "demo.SampleTest", method: method, name: method, outcome: mavenTestFailed})
	}
	count := 0
	for _, run := range failedMavenTestInvocations(results.failures) {
		count += strings.Count(run.argument, "#")
	}
	if len(results.cases) != mavenTestDisplayLimit || count != mavenTestDisplayLimit+1 {
		t.Fatalf("displayed %d, scheduled %d", len(results.cases), count)
	}
}

func TestIDEHTTPRunsSelectedRequestWithEnvironment(t *testing.T) {
	var received = make(chan string, 2)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		received <- r.Method + " " + r.URL.Path + " " + r.Header.Get("X-Fake-Token") + " " + string(body)
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-Fixture", "visible")
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, `{"ok":true}`)
	}))
	defer server.Close()
	root := t.TempDir()
	path := filepath.Join(root, "sample.http")
	const requests = "@baseUrl = http://127.0.0.1:1\n### One\nGET {{baseUrl}}/one\n\n### Two\nPOST {{baseUrl}}/{{name}}\nX-Fake-Token: {{token}}\nContent-Type: application/json\n\n{\"value\":2}"
	writeIDEFollowupFiles(t, map[string]string{path: requests,
		filepath.Join(root, "http-client.env.json"):         fmt.Sprintf(`{"test":{"baseUrl":%q,"name":"two","token":"public-sample"}}`, server.URL),
		filepath.Join(root, "http-client.private.env.json"): `{"test":{"token":"private-sample"}}`})
	m := newIDEEditorApp()
	m.addProjects(root)
	m.load(path)
	s := openTestSession(t, m)
	tab := m.active
	d := &tab.httpRequest
	if err := s.WaitFor(func(app.Snapshot) bool { return slices.Contains(d.environments, "test") }, 5*time.Second); err != nil {
		t.Fatal(err)
	}
	d.environment = "test"
	tab.source.text.MoveTo(tab.source.text.RuneIndex(strings.Index(requests, "POST")), false)
	if err := s.Frame(); err != nil {
		t.Fatal(err)
	}
	if err := s.ClickLabel("button:运行当前请求"); err != nil {
		t.Fatal(err)
	}
	if err := s.WaitFor(func(app.Snapshot) bool { return d.response.status != "" || d.problem != "" }, 10*time.Second); err != nil {
		t.Fatalf("%v, running=%v, endpoint hits=%d, project=%q", err, d.job != nil, len(received), d.envRoot)
	}
	if d.problem != "" || d.response.status != "201 Created" || d.response.body != "{\n  \"ok\": true\n}" {
		t.Fatalf("HTTP response did not display status/JSON: %v %v", d.response, d.problem)
	}
	select {
	case got := <-received:
		if got != "POST /two private-sample {\"value\":2}" {
			t.Fatalf("selected request = %q", got)
		}
	default:
		t.Fatal("editor did not execute a request")
	}
	if len(received) != 0 {
		t.Fatal("another request was also executed")
	}
	if err := s.ClickLabel("button:响应头"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(d.output.Text(), "X-Fixture: visible") {
		t.Fatalf("response header was not shown: %q", d.output.Text())
	}
	if err := s.ClickLabel("button:响应正文"); err != nil {
		t.Fatal(err)
	}
	if err := s.ClickLabel("button:查找响应"); err != nil {
		t.Fatal(err)
	}
	d.find.SetText("true")
	if err := s.Frame(); err != nil {
		t.Fatal(err)
	}
	if err := s.ClickLabel("button:下一个"); err != nil {
		t.Fatal(err)
	}
	if d.findOffset != strings.Index(d.response.body, "true") {
		t.Fatalf("response find selected the wrong offset: %d", d.findOffset)
	}
	if err := s.ClickLabel("代码编辑区"); err != nil {
		t.Fatal(err)
	}
	tab.source.text.MoveTo(tab.source.text.RuneIndex(strings.Index(requests, "POST")), false)
	if err := s.Driver().Key(gfx.KeyEnter, gfx.ModifierControl); err != nil {
		t.Fatal(err)
	}
	if err := s.WaitFor(func(app.Snapshot) bool { return len(received) == 1 && d.job == nil }, 5*time.Second); err != nil {
		t.Fatalf("Ctrl+Enter did not run the selected request: %v", err)
	}
}

func TestIDEMavenReactorRunsFromAggregationRoot(t *testing.T) {
	root := t.TempDir()
	module := filepath.Join(root, "service")
	source := filepath.Join(module, "src", "test", "java", "demo", "ServiceTest.java")
	const java = "package demo;\nimport org.junit.jupiter.api.Test;\nclass ServiceTest {\n@Test\nvoid checks() { int halfway = 1; }\n}"
	writeIDEFollowupFiles(t, map[string]string{source: java,
		filepath.Join(root, "pom.xml"):   `<project><modules><module>service</module></modules></project>`,
		filepath.Join(module, "pom.xml"): `<project/>`,
		filepath.Join(root, "mvnw.cmd"):  "@echo off\r\necho %CD%\r\necho %*\r\n"})
	m := newIDEEditorApp()
	m.dataDirectory = t.TempDir()
	m.addProjects(root)
	m.load(source)
	s := openTestSession(t, m)
	if err := s.WaitFor(func(app.Snapshot) bool { return len(m.active.javaTests.tests) == 2 }, 6*time.Second); err != nil {
		t.Fatal(err)
	}
	m.active.source.text.MoveTo(m.active.source.text.RuneIndex(strings.Index(java, "halfway")), false)
	test, ok := m.mavenReactorTestAtCaret()
	if !ok || test.reactor != root || test.module != module || test.method != "checks" {
		t.Fatalf("wrong test at caret: %+v", test)
	}
	m.runJavaTest(test)
	if err := s.Frame(); err != nil {
		t.Fatal(err)
	}
	if err := s.WaitFor(func(app.Snapshot) bool {
		build := m.ide.build.mavenActive
		return build != nil && build.output != nil && build.run == nil
	}, 8*time.Second); err != nil {
		t.Fatal(err)
	}
	build := m.ide.build.mavenActive
	output, _, _ := build.output.snapshot(0, ideBuildDisplayLimit)
	for _, want := range []string{root, "-pl service -am", "-Dtest=demo.ServiceTest#checks", "-Dsurefire.failIfNoSpecifiedTests=false"} {
		if !strings.Contains(output, want) {
			t.Fatalf("missing %q in %q", want, output)
		}
	}
}

func TestIDEGradleGutterAndReports(t *testing.T) {
	root := t.TempDir()
	module := filepath.Join(root, "service")
	source := filepath.Join(module, "src", "test", "java", "demo", "GradleTest.java")
	writeIDEFollowupFiles(t, map[string]string{
		source:                                 "package demo;\nimport org.junit.jupiter.api.Test;\nclass GradleTest {\n@Test\nvoid example() {}\n}",
		filepath.Join(root, "settings.gradle"): "include('testing')\nproject(':testing').projectDir = file('service')",
		filepath.Join(root, "gradle", "wrapper", "gradle-wrapper.properties"): "distributionUrl=https://services.gradle.org/distributions/gradle-8.14.3-bin.zip\n",
		filepath.Join(root, "build.gradle"):                                   "subprojects { apply plugin: 'java' }",
		filepath.Join(module, "fixture.xml"):                                  `<testsuite><testcase classname="demo.GradleTest" name="example"/><testcase classname="demo.GradleTest" name="broken"><failure message="fixture"/></testcase><testcase classname="demo.GradleTest" name="skipped"><skipped/></testcase></testsuite>`,
		filepath.Join(root, "gradlew.bat"):                                    "@echo off\r\necho %*\r\nmkdir build\\test-results\\test 2>nul\r\ncopy /Y fixture.xml build\\test-results\\test\\TEST-GradleTest.xml >nul\r\n"})
	m := newIDEEditorApp()
	m.dataDirectory = t.TempDir()
	m.addProjects(root)
	m.load(source)
	s := openTestSession(t, m)
	if err := s.WaitFor(func(app.Snapshot) bool {
		_, err := s.Locate("button:运行测试 GradleTest.example")
		return err == nil
	}, 5*time.Second); err != nil {
		t.Fatal(err)
	}
	if err := s.ClickLabel("button:运行测试 GradleTest.example"); err != nil {
		t.Fatal(err)
	}
	if err := s.WaitFor(func(app.Snapshot) bool {
		build := m.ide.build.mavenActive
		return build != nil && build.output != nil && build.run == nil
	}, 8*time.Second); err != nil {
		t.Fatal(err)
	}
	build := m.ide.build.mavenActive
	output, _, _ := build.output.snapshot(0, ideBuildDisplayLimit)
	if !strings.Contains(output, ":testing:test --rerun --tests demo.GradleTest.example") || build.tests.counts != [3]int{1, 1, 1} {
		t.Fatalf("wrong Gradle invocation or report: %s, %+v", output, build.tests.counts)
	}
	reruns := failedMavenTestInvocations(build.tests.failures)
	if len(reruns) != 1 || reruns[0].task.target.tool != "Gradle" || reruns[0].argument != "demo.GradleTest.broken" {
		t.Fatalf("failure did not use Gradle rerun: %+v", reruns)
	}
}

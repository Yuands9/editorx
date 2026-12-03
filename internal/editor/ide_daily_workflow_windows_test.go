package editor

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
)

func TestIDEPaletteSearchesPastLargeFirstProject(t *testing.T) {
	large, small := filepath.Join(t.TempDir(), "large"), filepath.Join(t.TempDir(), "smaller")
	for _, root := range []string{large, small} {
		if err := os.Mkdir(root, 0700); err != nil {
			t.Fatal(err)
		}
	}
	wanted := filepath.Join(small, "TargetOnlyHere.txt")
	if err := os.WriteFile(wanted, nil, 0600); err != nil {
		t.Fatal(err)
	}
	m := newIDEEditorApp()
	m.watchFiles = true
	m.addProjects(large, small)
	session := openTestSession(t, m)
	if err := session.WaitFor(func(app.Snapshot) bool { return m.watchedProjectCatalog(large) != nil }, 5*time.Second); err != nil {
		t.Fatal(err)
	}
	defer m.closeProjectWatches()
	var many []string
	for index := range paletteFileLimit + 10 {
		many = append(many, filepath.Join(large, fmt.Sprintf("large-%05d.txt", index)))
	}
	catalog := m.watchedProjectCatalog(large)
	catalog.pending, catalog.resync = nil, false
	catalog.snapshot = &projectFileSnapshot{paths: many}
	m.openIDESearchEverywhere()
	m.palette.query.SetText("TargetOnlyHere")
	if err := session.Frame(); err != nil {
		t.Fatal(err)
	}
	if err := session.WaitFor(func(app.Snapshot) bool {
		return slices.ContainsFunc(m.palette.matches, func(item navigationItem) bool { return item.path == wanted && item.project == small })
	}, 5*time.Second); err != nil {
		t.Fatalf("project search lost %q: %v (temp=%q project=%q git=%q scan=%v items=%d matches=%d)",
			wanted, err, os.TempDir(), small, nearestGitWorktree(small), m.palette.scan != nil, len(m.palette.items), len(m.palette.matches))
	}
	if err := session.ClickLabel("button:全部项目"); err != nil {
		t.Fatal(err)
	}
	if err := session.Frame(); err != nil {
		t.Fatal(err)
	}
	if !m.palette.currentOnly || len(m.palette.matches) != 0 {
		t.Fatal("current-project scope retained a result from the other project")
	}
	if err := session.ClickLabel("button:当前项目 · large"); err != nil {
		t.Fatal(err)
	}
	if err := session.Frame(); err != nil {
		t.Fatal(err)
	}
	if m.palette.currentOnly || len(m.palette.matches) != 1 || m.palette.matches[0].path != wanted {
		t.Fatal("all-project scope did not restore the matching file")
	}
}

func TestIDEJUnitGutterRunsCurrentMethod(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "src", "test", "java", "example", "ServiceTest.java")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	code := "package example;\nimport org.junit.jupiter.api.Test;\n" +
		"class ServiceTest {\n @Test\n void works() {}\n void helper() {}\n}"
	for name, value := range map[string]string{
		path:                            code,
		filepath.Join(root, "pom.xml"):  "<project/>",
		filepath.Join(root, "mvnw.cmd"): "@echo off\r\necho %*\r\n",
	} {
		if err := os.WriteFile(name, []byte(value), 0600); err != nil {
			t.Fatal(err)
		}
	}
	m := newIDEEditorApp()
	m.dataDirectory = t.TempDir()
	m.addProjects(root)
	m.load(path)
	session := openTestSession(t, m)
	if err := session.WaitFor(func(app.Snapshot) bool {
		_, err := session.Locate("button:运行测试 ServiceTest.works")
		return err == nil
	}, 5*time.Second); err != nil {
		t.Fatal(err)
	}
	if _, err := session.Locate("button:运行测试 ServiceTest.helper"); err == nil {
		t.Fatal("ordinary method received a JUnit run action")
	}
	if err := session.ClickLabel("button:运行测试 ServiceTest.works"); err != nil {
		t.Fatal(err)
	}
	if err := session.WaitFor(func(app.Snapshot) bool {
		return m.ide.build.mavenActive != nil && m.ide.build.mavenActive.output != nil && m.ide.build.mavenActive.run == nil
	}, 8*time.Second); err != nil {
		t.Fatal(err)
	}
	build := m.ide.build.mavenActive
	output, _, _ := build.output.snapshot(0, ideBuildDisplayLimit)
	if build.failed || !strings.Contains(output, "-Dtest=example.ServiceTest#works") {
		t.Fatalf("test gutter selected the wrong Maven invocation: %s", output)
	}
}

func TestIDEEndpointCreatesEditableHTTPDraft(t *testing.T) {
	m := newIDEEditorApp()
	m.openJavaRouteRequest(javaSourceRoute{verb: "POST", path: "/orders/{id}/items/{item}"})
	if m.active == nil || m.active.title() != "request.http" || !m.active.modified() || m.active.doc.path != "" {
		t.Fatal("endpoint did not open a new unsaved HTTP document")
	}
	source := m.active.source.text.CommittedString()
	for _, want := range []string{"@baseUrl = http://localhost:8080", "@id = 1", "@item = 1", "POST {{baseUrl}}/orders/{{id}}/items/{{item}}"} {
		if !strings.Contains(source, want) {
			t.Fatalf("request missing %q: %s", want, source)
		}
	}
}

func TestIDESpringDebugPortFromProcessOutput(t *testing.T) {
	for line, want := range map[string]int{
		"Listening for transport dt_socket at address: 51234\r":     51234,
		"[INFO] Listening for transport dt_socket at address: 5005": 5005,
		"Listening for transport dt_socket at address: 65536":       0,
		"Started on HTTP port 8080":                                 0,
	} {
		if got := springDebugPort(line); got != want {
			t.Fatalf("%q produced %d, want %d", line, got, want)
		}
	}
}

func TestIDESpringDebugStartsLocalJVMAndReleasesIt(t *testing.T) {
	settings := testJavaToolSettings(t)
	if settings.DebugBundle == "" || settings.ProjectJDK == "" {
		t.Skip("requires Java debugger and project JDK")
	}
	root := t.TempDir()
	source := filepath.Join(root, "src", "main", "java", "DebugFixture.java")
	if err := os.MkdirAll(filepath.Dir(source), 0700); err != nil {
		t.Fatal(err)
	}
	const code = "public class DebugFixture {\n" +
		" public static void main(String[] args) throws Exception {\n" +
		"  int outer = 17;\n  inspect(outer);\n  Thread.sleep(60000);\n }\n" +
		" static void inspect(int parent) {\n  int value = 42;\n  int[] numbers = new int[113];\n  System.out.println(value);\n  System.out.println(value + 1);\n }\n}\n"
	for path, contents := range map[string]string{
		source:                         code,
		filepath.Join(root, "pom.xml"): `<project xmlns="http://maven.apache.org/POM/4.0.0"><modelVersion>4.0.0</modelVersion><groupId>example</groupId><artifactId>debug-fixture</artifactId><version>1</version></project>`,
		filepath.Join(root, "mvnw.cmd"): fmt.Sprintf("@echo off\r\necho %%*\r\n\"%s\" -agentlib:jdwp=transport=dt_socket,server=y,suspend=y,address=127.0.0.1:0 -cp \"%%~dp0.\" DebugFixture\r\n",
			filepath.Join(settings.ProjectJDK, "bin", "java.exe")),
	} {
		if err := os.WriteFile(path, []byte(contents), 0600); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, filepath.Join(settings.ProjectJDK, "bin", "javac.exe"), "-g", "-d", root, source)
	configureCustomTool(command)
	if out, err := command.CombinedOutput(); err != nil {
		t.Fatalf("compile Java fixture: %v %s", err, out)
	}
	m := newIDEEditorApp()
	m.dataDirectory = t.TempDir()
	m.ide.java.settings, m.ide.java.settingsRead = settings, true
	m.addProjects(root)
	m.load(source)
	session := openTestSession(t, m)
	d := &m.ide.java.debug
	d.breakpoints = map[string][]int{source: {10}}
	d.breakpointConditions = map[string]map[int]string{source: {10: "value == 42"}}
	d.watches = []string{"value + 3"}
	defer d.stop()
	m.debugSpringBoot(root, springRunConfig{Name: "Local fixture", Module: "."})
	if err := session.Frame(); err != nil {
		t.Fatal(err)
	}
	if err := session.WaitFor(func(app.Snapshot) bool {
		return d.session != nil && len(d.frames) >= 2 && d.frames[0].Line == 10
	}, 85*time.Second); err != nil {
		t.Fatalf("debugger did not stop at line 10: %v (%s)", err, d.status)
	}
	if !slices.ContainsFunc(d.variables, func(variable ideDebugVariable) bool {
		return variable.Name == "value" && variable.Value == "42"
	}) {
		t.Fatal("debugging did not show the local variable")
	}
	top, caller := d.frames[0], d.frames[1]
	m.selectDebugFrame(d, caller)
	if err := session.Frame(); err != nil {
		t.Fatal(err)
	}
	if err := session.WaitFor(func(app.Snapshot) bool {
		return d.frameID == caller.ID && slices.ContainsFunc(d.variables, func(variable ideDebugVariable) bool {
			return variable.Name == "outer" && variable.Value == "17"
		})
	}, 10*time.Second); err != nil {
		t.Fatal(err, d.status)
	}
	m.selectDebugFrame(d, top)
	if err := session.Frame(); err != nil {
		t.Fatal(err)
	}
	if err := session.WaitFor(func(app.Snapshot) bool { return d.frameID == top.ID && len(d.variables) > 0 }, 10*time.Second); err != nil {
		t.Fatal(err, d.status)
	}
	for _, variable := range d.variables {
		if variable.Name == "numbers" && variable.Reference > 0 {
			if err := session.ClickLabel("button:" + variable.Name + " = " + variable.Value); err != nil {
				t.Fatal(err)
			}
			if err := session.WaitFor(func(app.Snapshot) bool { return len(d.children[variable.Reference]) == ideDebugPageSize }, 10*time.Second); err != nil {
				t.Fatal(err, d.status)
			}
			d.loadDebugPage(variable, d.variablePages[variable.Reference])
			if err := session.WaitFor(func(app.Snapshot) bool { return len(d.children[variable.Reference]) == 2*ideDebugPageSize }, 10*time.Second); err != nil {
				t.Fatal(err, d.status)
			}
			break
		}
	}
	if err := session.WaitFor(func(app.Snapshot) bool {
		return slices.ContainsFunc(d.watchResults, func(result ideDebugVariable) bool { return result.Value == "45" })
	}, 10*time.Second); err != nil {
		t.Fatal(err, d.watchResults)
	}
	d.watch.SetText("value + 1")
	if err := session.Frame(); err != nil {
		t.Fatal(err)
	}
	if err := session.ClickLabel("button:求值"); err != nil {
		t.Fatal(err)
	}
	if err := session.WaitFor(func(app.Snapshot) bool { return d.evaluation != nil && d.evaluation.Value == "43" }, 10*time.Second); err != nil {
		t.Fatal(err, d.status)
	}
	m.javaDebugCommand("next")
	if err := session.Frame(); err != nil {
		t.Fatal(err)
	}
	if err := session.WaitFor(func(app.Snapshot) bool {
		return len(d.frames) != 0 && d.frames[0].Line == 11
	}, 10*time.Second); err != nil {
		t.Fatal(err, d.status)
	}
	run := d.spring
	if run == nil {
		t.Fatal("debug session did not own its Spring process")
	}
	output, _, _ := run.snapshot(0, ideBuildDisplayLimit)
	if !strings.Contains(output, "-Dspring-boot.run.jvmArguments=-agentlib:jdwp=") {
		t.Fatal("Maven invocation lacked its JVM debug option")
	}
	d.stop()
	select {
	case <-run.debugFinished:
	case <-time.After(8 * time.Second):
		t.Fatal("the local JVM was not released when debugging stopped")
	}
}

func TestIDEPaletteGitIgnoreKeepsTrackedFiles(t *testing.T) {
	root, git := gitReviewFixture(t)
	for _, name := range []string{"omit.log", "tracked.log", "visible.txt"} {
		if err := os.WriteFile(filepath.Join(root, name), nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, ".gitignore"), []byte("*.log\n"), 0600); err != nil {
		t.Fatal(err)
	}
	git("add", "-f", "tracked.log")
	result := readPaletteProject(t.Context(), paletteProjectSource{root: root, repositories: root})
	if slices.Contains(result.paths, filepath.Join(root, "omit.log")) ||
		!slices.Contains(result.paths, filepath.Join(root, "tracked.log")) ||
		!slices.Contains(result.paths, filepath.Join(root, "visible.txt")) {
		t.Fatalf("unexpected Git-scoped file list: %v", result.paths)
	}
}

func TestIDEMavenRerunGroupsFailuresByModuleAndRunner(t *testing.T) {
	a, b := filepath.Join(t.TempDir(), "one"), filepath.Join(t.TempDir(), "two")
	first := mavenTestCase{module: a, class: "demo.FirstTest", method: "fails", outcome: mavenTestFailed}
	second := mavenTestCase{module: a, class: "demo.SecondTest", method: "fails", outcome: mavenTestFailed}
	integration := mavenTestCase{module: b, class: "demo.ProbeIT", integration: true, outcome: mavenTestFailed}
	success := mavenTestCase{module: a, class: "demo.SecondTest", method: "good"}
	options := failedMavenTestInvocations([]mavenTestCase{first, first, second, integration, success})
	if len(options) != 2 || options[0].task.target.directory != a ||
		options[0].argument != "-Dtest=demo.FirstTest#fails,demo.SecondTest#fails" ||
		options[1].task.target.directory != b || options[1].argument != "-Dit.test=demo.ProbeIT" {
		t.Fatalf("incorrect rerun grouping: %#v", options)
	}
}

package editor

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
)

func TestIDEJavaNavigationDoesNotWaitForCacheWrite(t *testing.T) {
	root, files := javaSourceFixture(t)
	path := filepath.Join(root, "web", "Controller.java")
	source := files["web/Controller.java"]
	m := newIDEEditorApp()
	m.dataDirectory = t.TempDir()
	m.addProjects(root)
	tab := m.addTab(document{path: path, saved: source, eol: "LF"}, filepath.Base(path))
	javaDiskCache.write.Lock()
	defer javaDiskCache.write.Unlock()
	s := openTestSession(t, m)
	caret := strings.Index(source, "service.fetch") + len("service.fe")
	tab.source.text.MoveTo(tab.source.text.RuneIndex(caret), false)
	if err := s.Keys("F12"); err != nil {
		t.Fatal(err)
	}
	if err := s.WaitFor(func(app.Snapshot) bool {
		return m.active != nil && m.active.doc.path == filepath.Join(root, "impl", "ServiceImpl.java")
	}, 4*time.Second); err != nil {
		t.Fatalf("Java navigation waited for disk cache: %v (%s)", err, m.ide.java.status)
	}
}

func TestIDEFrontendChecksReuseCompletedTabs(t *testing.T) {
	root := t.TempDir()
	firstPath, secondPath := filepath.Join(root, "App.tsx"), filepath.Join(root, "dependency.ts")
	source := "export const value = 1\n"
	for _, path := range []string{firstPath, secondPath} {
		if err := os.WriteFile(path, []byte(source), 0600); err != nil {
			t.Fatal(err)
		}
	}
	m := newIDEEditorApp()
	m.editorPrefs.DisableIDEAutoSave = true
	m.addProjects(root)
	second := m.addTab(document{path: secondPath, saved: source, eol: "LF"}, filepath.Base(secondPath))
	first := m.addTab(document{path: firstPath, saved: source, eol: "LF"}, filepath.Base(firstPath))
	s := openTestSession(t, m)
	if first.frontendProblems == nil {
		t.Fatal("first frontend tab was not scheduled")
	}
	completed := first.frontendProblems
	completed.typeStarted, completed.lintStarted = true, true
	m.activate(second)
	if err := s.Frame(); err != nil {
		t.Fatal(err)
	}
	m.activate(first)
	if err := s.Frame(); err != nil {
		t.Fatal(err)
	}
	if first.frontendProblems != completed {
		t.Fatal("unchanged frontend tab discarded its completed checks")
	}
	second.source.replace("export const value = 'new type'\n")
	if err := s.Frame(); err != nil {
		t.Fatal(err)
	}
	if first.frontendProblems == completed {
		t.Fatal("an unsaved project dependency change did not invalidate the cache")
	}
}

func TestIDESpringRunConfigurationAndLaunch(t *testing.T) {
	root := t.TempDir()
	module := filepath.Join(root, "service")
	working := filepath.Join(module, "working folder")
	if err := os.MkdirAll(working, 0700); err != nil {
		t.Fatal(err)
	}
	for path, value := range map[string]string{
		filepath.Join(root, "pom.xml"):            `<project><modules><module>service</module></modules></project>`,
		filepath.Join(module, "pom.xml"):          `<project/>`,
		filepath.Join(root, toolName("mvnw.cmd")): fixtureScript("@echo off\r\necho %*\r\nexit /b 0\r\n", `echo "$*"`),
	} {
		if err := os.WriteFile(path, []byte(value), 0700); err != nil {
			t.Fatal(err)
		}
	}
	m := newIDEEditorApp()
	m.dataDirectory = t.TempDir()
	m.addProjects(root)
	s := openTestSession(t, m)
	m.openSpringRuns()
	dialog := m.ide.springRun
	dialog.name.SetText("Local service")
	dialog.module.SetText("service")
	dialog.profiles.SetText("dev,local")
	dialog.directory.SetText("working folder")
	dialog.jvm.SetText("-Xmx512m")
	dialog.args.SetText("--server.port=8081 --greeting=local")
	if err := s.Frame(); err != nil {
		t.Fatal(err)
	}
	if err := s.ClickLabel("button:保存配置"); err != nil {
		t.Fatal(err)
	}
	settings, err := readIDEJavaSettings(m.dataDirectory)
	configs := settings.SpringRuns[springRunProjectKey(root)]
	if err != nil || len(configs) != 1 || configs[0].Module != "service" || m.ide.springRun != nil {
		t.Fatalf("Spring configuration did not persist: %#v (%v)", configs, err)
	}
	if err := s.WaitFor(func(app.Snapshot) bool { return m.activeIDEProjectType()&ideProjectJava != 0 }, time.Second*4); err != nil {
		t.Fatal(err)
	}
	if err := s.ClickLabel("button:运行"); err != nil {
		t.Fatal(err)
	}
	if err := s.ClickLabel("menuitem:Local service"); err != nil {
		t.Fatal(err)
	}
	if err := s.WaitFor(func(app.Snapshot) bool {
		return m.ide.build.mavenActive != nil && m.ide.build.mavenActive.output != nil && m.ide.build.mavenActive.run == nil
	}, 8*time.Second); err != nil {
		t.Fatal(err)
	}
	tab := m.ide.build.mavenActive
	output, _, _ := tab.output.snapshot(0, ideBuildDisplayLimit)
	for _, value := range []string{springBootGoal, "-Dspring-boot.run.profiles=dev,local", working,
		"-Dspring-boot.run.jvmArguments=-Xmx512m", "-Dspring-boot.run.arguments=--server.port=8081 --greeting=local"} {
		if !strings.Contains(output, value) {
			t.Fatalf("Maven invocation missing %q in %q (%s)", value, output, tab.status)
		}
	}
}

func TestIDEMavenFailedTestActions(t *testing.T) {
	root := t.TempDir()
	reports := filepath.Join(root, "target", "surefire-reports")
	source := filepath.Join(root, "src", "test", "java", "example", "ServiceTest.java")
	for _, path := range []string{reports, filepath.Dir(source)} {
		if err := os.MkdirAll(path, 0700); err != nil {
			t.Fatal(err)
		}
	}
	report := `<testsuite><testcase classname="example.ServiceTest" name="bad(java.lang.String)[1]"><failure message="expected 2">java.lang.AssertionError:
  at example.ServiceTest.bad(ServiceTest.java:4)</failure></testcase><testcase classname="example.ServiceTest" name="good"/><testcase classname="example.ServiceTest" name="skipped"><skipped/></testcase></testsuite>`
	for path, value := range map[string]string{
		filepath.Join(root, "pom.xml"):           `<project/>`,
		filepath.Join(root, "new-report.xml"):    report,
		filepath.Join(reports, "TEST-Stale.xml"): strings.ReplaceAll(report, "bad", "stale"),
		source:                                   "package example;\nclass ServiceTest {\n  void bad(String arg) {\n    throw new AssertionError();\n  }\n}\n",
		filepath.Join(root, toolName("mvnw.cmd")): fixtureScript("@echo off\r\necho %*\r\necho %* | findstr /L /C:\"-Dtest=example.ServiceTest#bad\" >nul\r\n"+
			"if %errorlevel% equ 0 exit /b 0\r\ncopy /Y new-report.xml target\\surefire-reports\\TEST-ServiceTest.xml >nul\r\nexit /b 1\r\n", `echo "$*"
for arg; do [ "$arg" = "-Dtest=example.ServiceTest#bad" ] && exit 0; done
cp new-report.xml target/surefire-reports/TEST-ServiceTest.xml
exit 1`),
	} {
		if err := os.WriteFile(path, []byte(value), 0700); err != nil {
			t.Fatal(err)
		}
	}
	m := newIDEEditorApp()
	m.dataDirectory = t.TempDir()
	m.addProjects(root)
	s := openTestSession(t, m)
	m.runMavenTask(mavenTask{ideBuildTarget{root, "Maven"}, "test"})
	if err := s.WaitFor(func(app.Snapshot) bool {
		tab := m.ide.build.mavenActive
		return tab != nil && tab.run == nil
	}, 8*time.Second); err != nil {
		t.Fatal(err)
	}
	first := m.ide.build.mavenActive
	if !first.failed || !first.showTests || first.tests.counts != [3]int{1, 1, 1} || first.tests.cases[0].method != "bad" {
		t.Fatalf("unexpected current-run failures: %#v (%s)", first.tests.cases, first.status)
	}
	if err := s.ClickLabel("button:失败详情"); err != nil {
		t.Fatal(err)
	}
	dialog := m.ide.testFailure
	if dialog == nil || !strings.Contains(dialog.output.Text(), "at example.ServiceTest.bad(ServiceTest.java:4)") {
		t.Fatalf("failure stack missing: %+v", dialog)
	}
	if err := s.ClickLabel("button:关闭"); err != nil {
		t.Fatal(err)
	}
	if m.ide.testFailure != nil {
		t.Fatal("failure details remained open")
	}
	if err := s.ClickLabel("button:ServiceTest.bad(java.lang.String)[1]"); err != nil {
		t.Fatal(err)
	}
	if m.active == nil || m.active.doc.path != source {
		t.Fatal("test failure did not open the source")
	}
	editor := m.active.source.text
	if line := lspPositionAt(editor.CommittedString(), editor.ByteOffset(editor.Caret())).Line; line != 3 {
		t.Fatal("test failure did not reveal the stack frame", line)
	}
	if err := s.ClickLabel("button:重跑失败用例"); err != nil {
		t.Fatal(err)
	}
	if err := s.WaitFor(func(app.Snapshot) bool {
		return m.ide.build.mavenActive != first && m.ide.build.mavenActive.run == nil
	}, 8*time.Second); err != nil {
		t.Fatal(err)
	}
	second := m.ide.build.mavenActive
	output, _, _ := second.output.snapshot(0, ideBuildDisplayLimit)
	if second.failed || len(second.tests.cases) != 0 || !strings.Contains(output, "-Dtest=example.ServiceTest#bad") {
		t.Fatalf("single-test rerun was incorrect: %q, %#v", output, second.tests.cases)
	}
}

func TestIDEDirectorySearchPublishesBeforeScanFinishes(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"a.txt", "b.txt"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte("needle"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	query, err := (searchOptions{}).compile("needle")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var first directorySearchResult
	final, err := searchDirectories(ctx, []string{root}, query, nil, nil, nil, func(progress directorySearchResult) {
		if len(progress.hits) != 0 {
			first = progress
			cancel()
		}
	})
	if err != nil || len(first.hits) != 1 || filepath.Base(first.hits[0].path) != "a.txt" || !final.partial || len(final.hits) != 1 {
		t.Fatalf("streaming or cancellation failed: %+v %+v %v", first, final, err)
	}
}

package editor

import (
	"archive/zip"
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

func TestIDEMavenToolAndLocalDependencySources(t *testing.T) {
	root := t.TempDir()
	project, repository := filepath.Join(root, "project"), filepath.Join(root, "repository")
	module := filepath.Join(project, "children", "application")
	java := filepath.Join(module, "Main.java")
	const source = "import lib.Outer; class Main { void test() { new Outer.Inner().label(); } }"
	write := func(path, content string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	archive := func(path string, entries map[string]string) {
		t.Helper()
		file, err := os.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		defer file.Close()
		writer := zip.NewWriter(file)
		for name, value := range entries {
			entry, err := writer.Create(name)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := entry.Write([]byte(value)); err != nil {
				t.Fatal(err)
			}
		}
		if err := writer.Close(); err != nil {
			t.Fatal(err)
		}
	}
	write(mavenPomPath(project), `<project><groupId>fixture</groupId><artifactId>root</artifactId><version>1</version>
		<modules><module>children/application</module></modules><properties><library.version>2</library.version></properties>
		<dependencyManagement><dependencies><dependency><groupId>fixture</groupId><artifactId>library</artifactId>
		<version>${library.version}</version></dependency></dependencies></dependencyManagement></project>`)
	write(mavenPomPath(module), `<project><parent><groupId>fixture</groupId><artifactId>root</artifactId><version>1</version>
		<relativePath>../../pom.xml</relativePath></parent><artifactId>application</artifactId>
		<dependencies><dependency><groupId>fixture</groupId><artifactId>library</artifactId></dependency></dependencies>
		<profiles><profile><id>ci</id></profile></profiles>
		<build><plugins><plugin><artifactId>maven-demo-plugin</artifactId><version>1</version></plugin></plugins></build></project>`)
	write(filepath.Join(module, toolName("mvnw.cmd")), fixtureScript("@echo off\r\necho reactor-phase %*\r\n"+
		"for %%a in (%*) do if \"%%~a\"==\"demo:check\" goto failed\r\n"+
		"echo [WARNING] fixture warning\r\necho [INFO] application ........ SUCCESS [  0.018 s]\r\n"+
		"echo [INFO] BUILD SUCCESS\r\necho [INFO] Total time:  0.042 s\r\nexit /b 0\r\n"+
		":failed\r\necho [ERROR] Main.java:[1,3] fixture diagnostic\r\necho [INFO] BUILD FAILURE\r\nexit /b 1\r\n", `echo "reactor-phase $*"
for arg; do
  if [ "$arg" = demo:check ]; then
    echo '[ERROR] Main.java:[1,3] fixture diagnostic'
    echo '[INFO] BUILD FAILURE'
    exit 1
  fi
done
echo '[WARNING] fixture warning'
echo '[INFO] application ........ SUCCESS [  0.018 s]'
echo '[INFO] BUILD SUCCESS'
echo '[INFO] Total time:  0.042 s'`))
	if err := os.Chmod(filepath.Join(module, toolName("mvnw.cmd")), 0700); err != nil {
		t.Fatal(err)
	}
	write(java, source)
	base := filepath.Join(repository, "fixture", "library", "2", "library-2")
	write(base+".pom", `<project><groupId>fixture</groupId><artifactId>library</artifactId><version>2</version>
		<dependencies><dependency><groupId>fixture</groupId><artifactId>helper</artifactId><version>3</version></dependency></dependencies></project>`)
	archive(base+".jar", map[string]string{"lib/Outer.class": "", "lib/Outer$Inner.class": ""})
	archive(base+"-sources.jar", map[string]string{"lib/Outer.java": "package lib;\npublic class Outer {\n public static class Inner {\n  public int label() { return 123; }\n }\n}\n"})
	helper := filepath.Join(repository, "fixture", "helper", "3", "helper-3")
	write(helper+".pom", `<project><groupId>fixture</groupId><artifactId>helper</artifactId><version>3</version></project>`)
	archive(helper+".jar", map[string]string{"lib/Helper.class": ""})
	plugin := filepath.Join(repository, "org", "apache", "maven", "plugins", "maven-demo-plugin", "1", "maven-demo-plugin-1.jar")
	write(plugin, "")
	archive(plugin, map[string]string{"META-INF/maven/plugin.xml": "<plugin><goalPrefix>demo</goalPrefix><mojos><mojo><goal>check</goal></mojo></mojos></plugin>"})
	settings := filepath.Join(root, "settings.xml")
	write(settings, "<settings><localRepository>"+repository+"</localRepository></settings>")
	prefs := ideJavaSettings{MavenSettings: settings}
	libraries := mavenLocalLibraries(context.Background(), ideBuildTarget{module, "Maven"}, prefs)
	if len(libraries) != 2 || libraries[0].artifact != base+".jar" || libraries[1].artifact != helper+".jar" {
		t.Fatalf("effective dependencies: %+v", libraries)
	}
	if binary, ok := mavenJavaLibrarySource(libraries[1], []string{"lib.Helper"}, "", -1); !ok || !strings.Contains(binary.source, helper+".jar") {
		t.Fatal("binary-only library is missing its local archive path")
	}
	m := newIDEEditorApp()
	m.dataDirectory = t.TempDir()
	if err := prefs.save(m.dataDirectory); err != nil {
		t.Fatal(err)
	}
	m.addProjects(project)
	m.load(java)
	m.sidebarPrefs.ProjectOpenAction = "single"
	s := openTestSession(t, m)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(s.WaitFor(func(app.Snapshot) bool { return m.ideToolAvailable(ideMaven) }, 6*time.Second))
	check(s.ClickLabel("button:Maven"))
	check(s.WaitFor(func(app.Snapshot) bool {
		return m.ide.maven.discovery == nil && len(m.ide.maven.tree.modules) == 2
	}, 6*time.Second))
	if !m.ideToolVisible(ideMaven) || m.ide.maven.selected.directory != module ||
		!slices.Contains(m.ide.maven.tree.modules, ideBuildTarget{project, "Maven"}) ||
		m.ide.maven.dependency != nil || len(m.ide.maven.libraries) != 0 {
		t.Fatalf("Maven scope or eager dependencies: %v, %v", m.ide.maven.selected, m.ide.maven.tree.modules)
	}
	lifecycleKey := module + "|lifecycle"
	check(s.ClickLabel("button:生命周期"))
	if !m.ide.maven.expanded[lifecycleKey] {
		t.Fatal("single-clicking the lifecycle row should not toggle it by default")
	}
	check(s.DoubleClickLabel("button:生命周期"))
	if m.ide.maven.expanded[lifecycleKey] {
		t.Fatal("double-clicking the lifecycle row should collapse it")
	}
	check(s.ClickLabel("button:展开或收起生命周期 · application"))
	if !m.ide.maven.expanded[lifecycleKey] {
		t.Fatal("the lifecycle arrow should expand the group in one click")
	}
	first, err := s.Locate("button:clean")
	check(err)
	second, err := s.Locate("button:validate")
	check(err)
	if gap := second.Bounds.Y - first.Bounds.Y - first.Bounds.Height; gap < 3 {
		t.Fatalf("Maven rows touch or overlap: gap %.1f", gap)
	}
	check(s.ClickLabel("button:配置档"))
	check(s.ClickLabel("checkbox:ci"))
	if !m.mavenProfileActive("ci") || m.ide.build.activeOutput().run != nil {
		t.Fatal("profile selection did not update without starting Maven")
	}
	check(s.ClickLabel("button:插件"))
	check(s.WaitFor(func(app.Snapshot) bool { return len(m.ide.maven.plugins) == 1 }, 6*time.Second))
	check(s.ClickLabel("button:maven-demo-plugin"))
	_, err = s.Locate("button:demo:check")
	check(err)
	check(s.ClickLabel("button:插件"))
	check(s.ClickLabel("button:依赖"))
	check(s.WaitFor(func(app.Snapshot) bool {
		return m.ide.maven.dependency == nil && len(m.ide.maven.libraries) == 2
	}, 6*time.Second))
	if preview := os.Getenv("VIVA_PREVIEW_DIR"); preview != "" {
		check(s.Screenshot(filepath.Join(preview, "ide-maven-tool.png")))
	}
	check(s.ClickLabel("button:package"))
	if m.ide.build.activeOutput().run != nil || m.ide.maven.goal.goals != "package" {
		t.Fatal("a single click must select the Maven goal without running it")
	}
	check(s.DoubleClickLabel("button:package"))
	check(s.WaitFor(func(app.Snapshot) bool {
		return m.ide.build.activeOutput().run == nil && strings.Contains(m.ide.build.activeOutput().field.Text(), "reactor-phase")
	}, 8*time.Second))
	if !m.ideToolVisible(ideBuild) || !m.ideToolVisible(ideMaven) || m.ide.build.mavenActive.commands[0].target.directory != module ||
		!strings.Contains(m.ide.build.activeOutput().field.Text(), "-P ci package") {
		t.Fatalf("Maven and build output did not stay open for the selected module: %+v", m.ide.build.mavenActive.commands)
	}
	mavenButton, err := s.Locate("button:运行选中的 Maven 目标")
	check(err)
	output, err := s.Locate("textfield:构建输出")
	check(err)
	if mavenButton.Bounds.X < 900 || output.Bounds.Y < mavenButton.Bounds.Y+150 || output.Bounds.X+output.Bounds.Width <= mavenButton.Bounds.X {
		t.Fatalf("Maven must stay on the right above the full-width build output: %v / %v", mavenButton.Bounds, output.Bounds)
	}
	if preview := os.Getenv("VIVA_PREVIEW_DIR"); preview != "" {
		check(s.Screenshot(filepath.Join(preview, "ide-maven-and-output.png")))
	}
	if summary := m.ide.build.activeOutput().mavenSummary; summary.warnings != 1 || summary.errors != 0 || summary.elapsed != "0.042 s" {
		t.Fatalf("unexpected Maven output summary: %+v", summary)
	}
	if runs := m.highlightMavenLog("", "[INFO] application ........ SUCCESS [  0.018 s]", nil); len(runs) != 2 ||
		runs[0].Color == runs[1].Color {
		t.Fatalf("expected separately colored Maven log level and result: %+v", runs)
	}
	if _, err := s.Locate("button:跳过测试"); err == nil {
		t.Fatal("the Maven toolbar still displays a global skip-tests switch")
	}
	testGoal, err := s.Locate("button:test")
	check(err)
	if testGoal.Disabled {
		t.Fatal("the test phase should be available")
	}
	check(s.ClickLabel("button:重新运行 Maven 目标"))
	check(s.WaitFor(func(app.Snapshot) bool {
		return m.ide.build.activeOutput().run == nil && strings.Contains(m.ide.build.activeOutput().field.Text(), "-P ci package")
	}, 8*time.Second))
	check(s.ClickLabel("button:运行 Maven 目标…"))
	check(s.ClickLabel("textfield:Maven 目标"))
	check(s.Type("clean demo:check"))
	check(s.Keys("Enter"))
	check(s.WaitFor(func(app.Snapshot) bool {
		return m.ide.build.activeOutput().run == nil && strings.Contains(m.ide.build.activeOutput().field.Text(), "-P ci clean demo:check")
	}, 8*time.Second))
	if m.ide.build.activeOutput().mavenSummary.errors != 1 || len(m.ide.build.activeOutput().diagnostics) != 1 ||
		m.ide.build.activeOutput().diagnostics[0].path != java {
		t.Fatalf("Maven errors were not linked to source: %+v", m.ide.build.activeOutput().diagnostics)
	}
	check(s.ClickLabel("button:编译问题"))
	check(s.ClickLabel("button:Main.java:1:3  fixture diagnostic"))
	if m.active.doc.path != java || m.active.source.text.Caret() != 2 {
		t.Fatal("Maven compilation problem did not jump to the original location")
	}
	check(s.ClickLabel("button:收起底部工具窗口"))
	if !m.ideToolVisible(ideMaven) || m.ideToolVisible(ideBuild) {
		t.Fatal("hiding output also hid Maven")
	}
	tab := m.active
	offset := strings.Index(source, "Inner")
	tab.source.text.MoveTo(tab.source.text.RuneIndex(offset+2), false)
	m.requestJava("definition")
	check(s.Frame())
	check(s.WaitFor(func(app.Snapshot) bool { return m.active != tab }, 7*time.Second))
	if !m.active.source.readOnly || !strings.Contains(m.active.source.text.CommittedString(), "class Inner") || m.ide.java.server != nil {
		t.Fatal("F12 did not open the local dependency source in a read-only tab")
	}
	m.navigateLocation(-1)
	check(s.Frame())
	call := strings.Index(source, "label") + 2
	tab.source.text.MoveTo(tab.source.text.RuneIndex(call), false)
	m.requestJava("definition")
	check(s.Frame())
	check(s.WaitFor(func(app.Snapshot) bool { return m.active != tab }, 7*time.Second))
	label := strings.Index(m.active.source.text.CommittedString(), "label()")
	ctrlClickSourceText(t, s, m.active, label+2)
	if m.active != tab || tab.source.text.ByteOffset(tab.source.text.Caret()) != call {
		t.Fatal("return from a dependency method did not restore the original call site")
	}
}

func TestIDEMavenBatchSkipAndSingleClick(t *testing.T) {
	first, second := filepath.Join(t.TempDir(), "first"), filepath.Join(t.TempDir(), "second")
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, project := range []string{first, second} {
		name := filepath.Base(project)
		check(os.MkdirAll(project, 0700))
		check(os.WriteFile(mavenPomPath(project), []byte("<project><artifactId>"+name+"</artifactId></project>"), 0600))
		check(os.WriteFile(filepath.Join(project, toolName("mvnw.cmd")), []byte(fixtureScript("@echo off\r\necho "+name+" %*\r\n", "echo "+name+` "$*"`)), 0700))
	}
	m := newIDEEditorApp()
	m.dataDirectory = t.TempDir()
	m.addProjects(first, second)
	m.chooseToolbarProject(first)
	s := openTestSession(t, m)
	waitProjectLoads(t, m, s)
	check(s.ClickLabel("button:设置"))
	check(s.ClickLabel("button:项目与构建"))
	check(s.ClickLabel("combobox:构建任务执行方式"))
	check(s.ClickLabel("option:单击执行"))
	application, err := readApplicationPreferences(m.dataDirectory)
	check(err)
	if application.forMode(true).Sidebar.BuildAction != "single" {
		t.Fatal("IDE build activation setting was not persisted")
	}
	check(s.ClickLabel("button:关闭设置页"))
	wait := func(predicate func() bool) {
		t.Helper()
		check(s.WaitFor(func(app.Snapshot) bool { return predicate() }, 8*time.Second))
	}
	wait(func() bool { return m.ideToolAvailable(ideMaven) })
	check(s.ClickLabel("button:Maven"))
	wait(func() bool { return m.ide.maven.selected.directory == first && m.ide.maven.discovery == nil })
	check(s.ClickLabel("button:生命周期"))
	if m.ide.maven.expanded[first+"|lifecycle"] {
		t.Fatal("the explicit single-click setting should collapse the lifecycle group")
	}
	check(s.ClickLabel("button:生命周期"))
	check(s.RightClickLabel("button:clean"))
	check(s.ClickLabel("menuitem:跳过 Maven 目标"))
	settings, err := readIDEJavaSettings(m.dataDirectory)
	check(err)
	if !settings.mavenGoalSkipped(ideBuildTarget{first, "Maven"}, "clean") ||
		settings.mavenGoalSkipped(ideBuildTarget{second, "Maven"}, "clean") {
		t.Fatal("skip did not persist independently per Maven project")
	}
	check(s.ClickLabel("button:validate"))
	if m.ide.build.activeOutput().run == nil {
		t.Fatalf("single click did not start Maven: %q (%q)", m.ide.build.activeOutput().status, m.sidebarPrefs.BuildAction)
	}
	wait(func() bool { return m.ide.build.activeOutput().run == nil })
	if output := m.ide.build.activeOutput().field.Text(); !strings.Contains(output, "first ") || !strings.Contains(output, " validate") {
		t.Fatal("single click ran the wrong goal", output)
	}
	check(s.ClickLabel("button:批量运行 Maven…"))
	wait(func() bool { return m.ide.maven.batch != nil && len(m.ide.maven.batch.targets) == 2 })
	check(s.ClickLabel("checkbox:second"))
	check(s.ClickLabel("textfield:Maven 目标"))
	check(s.Keys("cmd+a"))
	check(s.Keys("Backspace"))
	check(s.ClickLabel("button:clean"))
	check(s.ClickLabel("button:test"))
	check(s.ClickLabel("button:package"))
	if m.ide.maven.batch.goals.Text() != "clean test package" {
		t.Fatalf("unexpected Maven goals: %q", m.ide.maven.batch.goals.Text())
	}
	if preview := os.Getenv("VIVA_PREVIEW_DIR"); preview != "" {
		check(s.Screenshot(filepath.Join(preview, "maven-batch-dialog.png")))
	}
	check(s.ClickLabel("button:运行"))
	wait(func() bool { return m.ide.build.activeOutput().run == nil })
	output := m.ide.build.activeOutput().field.Text()
	var firstRun, secondRun string
	for _, line := range strings.Split(output, "\n") {
		if strings.HasPrefix(line, "first ") {
			firstRun = strings.TrimSpace(line)
		}
		if strings.HasPrefix(line, "second ") {
			secondRun = strings.TrimSpace(line)
		}
	}
	if !strings.HasSuffix(firstRun, " test package") || strings.Contains(firstRun, " clean ") ||
		!strings.HasSuffix(secondRun, " clean test package") || strings.Index(output, firstRun) >= strings.Index(output, secondRun) ||
		!strings.Contains(output, "[1/2]") || !strings.Contains(output, "[2/2]") {
		t.Fatal("multiple Maven projects were not run in order with their own skips", output)
	}
	if preview := os.Getenv("VIVA_PREVIEW_DIR"); preview != "" {
		check(s.Screenshot(filepath.Join(preview, "maven-batch-output.png")))
	}
	check(s.ClickLabel("button:恢复 Maven 目标 · clean"))
	settings, err = readIDEJavaSettings(m.dataDirectory)
	check(err)
	if settings.mavenGoalSkipped(ideBuildTarget{first, "Maven"}, "clean") {
		t.Fatal("restoring the Maven goal did not clear the skip")
	}
}

func TestIDEMavenTreeRunsDifferentGoals(t *testing.T) {
	project := t.TempDir()
	for _, name := range []string{"alpha", "beta"} {
		module := filepath.Join(project, name)
		if err := os.MkdirAll(module, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(mavenPomPath(module), []byte("<project><artifactId>"+name+"</artifactId></project>"), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(module, toolName("mvnw.cmd")), []byte(fixtureScript("@echo off\r\necho "+name+" %*\r\n", "echo "+name+` "$*"`)), 0700); err != nil {
			t.Fatal(err)
		}
	}
	m := newIDEEditorApp()
	m.dataDirectory = t.TempDir()
	m.addProjects(project)
	s := openTestSession(t, m)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(s.WaitFor(func(app.Snapshot) bool { return m.ideToolAvailable(ideMaven) }, 6*time.Second))
	check(s.ClickLabel("button:Maven"))
	check(s.WaitFor(func(app.Snapshot) bool {
		return len(m.ide.maven.tree.modules) == 2 && m.ide.maven.discovery == nil
	}, 6*time.Second))
	alpha, beta := filepath.Join(project, "alpha"), filepath.Join(project, "beta")
	for _, name := range []string{"alpha", "beta"} {
		directory := filepath.Join(project, name)
		if !m.ide.maven.expanded[directory] {
			check(s.ClickLabel("button:展开或收起 Maven 模块 · " + name))
		}
	}
	ctrlClick := func(label string) {
		t.Helper()
		check(s.Driver().KeyDown(gfx.KeyControlLeft, ""))
		check(s.ClickLabel("button:" + label))
		check(s.Driver().KeyUp(gfx.KeyControlLeft, ""))
	}
	check(s.ClickLabel("button:alpha"))
	ctrlClick("beta")
	check(s.ClickLabel("button:批量运行 Maven…"))
	check(s.WaitFor(func(app.Snapshot) bool {
		return m.ide.maven.batch != nil && len(m.ide.maven.batch.targets) == 2
	}, 6*time.Second))
	if got := m.ide.maven.batch.selected; len(got) != 2 || got[0].directory != alpha || got[1].directory != beta {
		t.Fatalf("Maven batch did not pick up selected modules: %v", got)
	}
	check(s.ClickLabel("button:取消"))
	if m.ide.maven.expanded[beta+"|lifecycle"] {
		check(s.ClickLabel("button:展开或收起生命周期 · beta"))
	}
	if !m.ide.maven.expanded[alpha+"|lifecycle"] {
		check(s.ClickLabel("button:展开或收起生命周期 · alpha"))
	}
	check(s.ClickLabel("button:clean"))
	ctrlClick("package")
	check(s.ClickLabel("button:展开或收起生命周期 · alpha"))
	check(s.ClickLabel("button:展开或收起生命周期 · beta"))
	ctrlClick("test")
	want := []mavenTask{{ideBuildTarget{alpha, "Maven"}, "clean package"}, {ideBuildTarget{beta, "Maven"}, "test"}}
	if got := m.ide.maven.selectedMavenTasks(); m.ide.build.activeOutput().run != nil || !slices.Equal(got, want) {
		t.Fatalf("unexpected Maven multi-selection: %v", got)
	}
	check(s.ClickLabel("button:运行选中的 Maven 目标"))
	check(s.WaitFor(func(app.Snapshot) bool {
		output := m.ide.build.activeOutput().field.Text()
		return m.ide.build.activeOutput().run == nil && strings.Contains(strings.ReplaceAll(output, "\r\n", "\n"), " clean package\n") &&
			strings.Contains(strings.ReplaceAll(output, "\r\n", "\n"), " test\n") && strings.Contains(output, "[2/2]")
	}, 8*time.Second))
	if !slices.Equal(m.ide.build.mavenActive.tasks, want) {
		t.Fatalf("unexpected Maven commands: %v", m.ide.build.mavenActive.tasks)
	}
}

func TestIDEMavenRunsProjectsIndependently(t *testing.T) {
	project := t.TempDir()
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"alpha", "beta"} {
		module := filepath.Join(project, name)
		check(os.MkdirAll(module, 0700))
		check(os.WriteFile(mavenPomPath(module), []byte("<project><artifactId>"+name+"</artifactId></project>"), 0600))
		wrapper := "@echo off\r\necho " + name + "-started %*\r\n:wait\r\n" +
			"if exist done.flag goto done\r\nping -n 2 127.0.0.1 >nul\r\ngoto wait\r\n:done\r\necho " + name + "-done\r\n"
		check(os.WriteFile(filepath.Join(module, toolName("mvnw.cmd")), []byte(fixtureScript(wrapper, "echo "+name+`-started "$*"; while [ ! -f done.flag ]; do sleep 0.1; done; echo `+name+"-done")), 0700))
	}
	m := newIDEEditorApp()
	m.dataDirectory = t.TempDir()
	m.addProjects(project)
	s := openTestSession(t, m)
	defer m.ide.cancelBuilds()
	wait := func(predicate func() bool) {
		t.Helper()
		check(s.WaitFor(func(app.Snapshot) bool { return predicate() }, 9*time.Second))
	}
	wait(func() bool { return m.ideToolAvailable(ideMaven) })
	check(s.ClickLabel("button:Maven"))
	state := &m.ide.maven
	wait(func() bool { return state.discovery == nil && len(state.tree.modules) == 2 })
	build := &m.ide.build
	for _, name := range []string{"alpha", "beta"} {
		directory := filepath.Join(project, name)
		if !state.expanded[directory] {
			check(s.ClickLabel("button:展开或收起 Maven 模块 · " + name))
		}
		if !state.expanded[directory+"|lifecycle"] {
			check(s.ClickLabel("button:展开或收起生命周期 · " + name))
		}
		check(s.DoubleClickLabel("button:package"))
		wait(func() bool {
			return build.mavenActive != nil && strings.Contains(build.mavenActive.field.Text(), name+"-started")
		})
		check(s.ClickLabel("button:展开或收起生命周期 · " + name))
	}
	if len(build.mavenTabs) != 2 || build.mavenTabs[0].run == nil || build.mavenTabs[1].run == nil {
		t.Fatal("two independent project builds should be running together")
	}
	alpha, beta := build.mavenTabs[0], build.mavenTabs[1]
	if preview := os.Getenv("VIVA_PREVIEW_DIR"); preview != "" {
		check(s.Screenshot(filepath.Join(preview, "maven-parallel-runs.png")))
	}
	check(s.ClickLabel("button:alpha [package]"))
	if build.mavenActive != alpha || !strings.Contains(alpha.field.Text(), "alpha-started") ||
		strings.Contains(alpha.field.Text(), "beta-started") {
		t.Fatal("Maven tabs did not keep independent output")
	}
	rawBeta, _, _ := beta.output.snapshot(0, ideBuildOutputLimit)
	if beta.mavenPane != nil || !strings.Contains(rawBeta, "beta-started") || strings.Contains(rawBeta, "alpha-started") {
		t.Fatal("hidden Maven tab should keep its own output and release its renderer")
	}
	check(s.ClickLabel("button:停止构建"))
	wait(func() bool { return alpha.run == nil })
	if alpha.status != uiText("构建任务已停止") || beta.run == nil {
		t.Fatalf("stopping alpha affected beta: %q / %q", alpha.status, beta.status)
	}
	if preview := os.Getenv("VIVA_PREVIEW_DIR"); preview != "" {
		check(s.Screenshot(filepath.Join(preview, "maven-completed-runs.png")))
	}
	check(s.ClickLabel("button:关闭已完成的 Maven 运行"))
	if build.mavenActive != beta || len(build.mavenTabs) != 1 || beta.run == nil {
		t.Fatal("closing completed runs did not preserve and select the running task")
	}
	check(os.WriteFile(filepath.Join(project, "beta", "done.flag"), nil, 0600))
	wait(func() bool { return beta.run == nil && strings.Contains(beta.field.Text(), "beta-done") })
	if beta.status != uiText("构建任务完成") {
		t.Fatal("beta did not finish independently")
	}
}

func TestMavenCompletedLogKeepsTailAndSnapshot(t *testing.T) {
	task := &ideBuildRun{maven: &mavenBuildSummary{}}
	line := "[INFO] Compiling sources and resolving dependencies\n"
	log := strings.Repeat(line, ideBuildOutputLimit/len(line)+1)
	_, _ = task.Write([]byte(log))
	before, revision, cut := task.snapshot(0, ideBuildOutputLimit)
	if !cut {
		t.Fatal("oversize log should be truncated")
	}
	task.compactMavenLog()
	if len(task.compressedLog) == 0 || task.log.Cap() != 0 {
		t.Fatal("completed Maven log retained its original buffer")
	}
	if after, nextRevision, stillCut := task.snapshot(0, ideBuildOutputLimit); after != before || nextRevision != revision || !stillCut {
		t.Fatal("compression changed the previously available output")
	}
	if display, _, _ := task.snapshot(0, ideBuildDisplayLimit); display != before[len(before)-ideBuildDisplayLimit:] {
		t.Fatal("console did not restore the latest output")
	}
}

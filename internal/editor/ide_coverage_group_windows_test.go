package editor

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
	"weak"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/text"
)

func TestIDECoverageImportMarksSavedSource(t *testing.T) {
	project := t.TempDir()
	source := filepath.Join(project, "service", "src", "main", "java", "demo", "Example.java")
	report := filepath.Join(project, "service", "target", "site", "jacoco", "jacoco.xml")
	lcov := filepath.Join(project, "lcov.info")
	outside := filepath.Join(t.TempDir(), "outside.js")
	writeIDEFollowupFiles(t, map[string]string{
		filepath.Join(project, "pom.xml"): "<project/>",
		source:                            "package demo;\nclass Example {\n    int value() { return 3; }\n}\n",
		outside:                           "alert(1);\n",
		report: `<?xml version="1.0"?><!DOCTYPE report SYSTEM "report.dtd"><report name="demo"><package name="demo"><sourcefile name="Example.java">
<line nr="1" mi="0" ci="1"/><line nr="2" mi="0" ci="5" mb="1"/><line nr="3" mi="3" ci="0"/>
</sourcefile></package></report>`,
		lcov: "SF:service/src/main/java/demo/Example.java\nDA:2,1\nDA:3,0,test-checksum\nend_of_record\nSF:" + outside + "\nDA:1,9\nend_of_record\n",
	})
	stamp := time.Now().Add(-time.Minute)
	if err := os.Chtimes(source, stamp, stamp); err != nil {
		t.Fatal(err)
	}
	lcovResult, err := readIDECoverage(t.Context(), project, lcov)
	if err != nil || len(lcovResult.files) != 1 {
		t.Fatalf("incorrect LCOV paths: %+v %v", lcovResult, err)
	}
	key := strings.ToLower(source)
	if marks := lcovResult.files[key]; marks == nil || !bytes.Equal(marks.lines, []byte{0, coverageCovered, coverageMissed}) {
		t.Fatalf("incorrect LCOV marks: %+v", marks)
	}
	m := newIDEEditorApp()
	m.dataDirectory = t.TempDir()
	m.addProjects(project)
	s := openTestSession(t, m)
	m.loadTextFile(source, "", nil)
	m.active.bookmarks.lines = []int{1}
	m.showIDETool(ideTests)
	m.loadIDECoverage(project, report)
	expected := []byte{coverageCovered, coveragePartial, coverageMissed}
	if err := s.WaitFor(func(app.Snapshot) bool {
		return bytes.Equal(m.active.source.view.Snapshot.LineNumberAccents, expected)
	}, 5*time.Second); err != nil {
		t.Fatalf("%v: %s", err, m.ide.coverage.problem)
	}
	if markers := m.active.source.view.Snapshot.GutterMarkers; len(markers) != 1 || markers[0].Line != 1 {
		t.Fatal("coverage hid an existing bookmark")
	}
	m.active.source.text.Insert("changed\n")
	if err := s.Frame(); err != nil {
		t.Fatal(err)
	}
	if len(m.active.source.view.Snapshot.LineNumberAccents) != 0 {
		t.Fatal("edited text still showed old coverage line numbers")
	}
	if err := s.ClickLabel("button:清除覆盖率"); err != nil || m.ide.coverage.report.files != nil {
		t.Fatalf("could not clear coverage: %v", err)
	}
}

func TestIDECompoundRunStartsAndStopsAllMembers(t *testing.T) {
	project := t.TempDir()
	configs := []springRunConfig{{Name: "服务甲", Module: "alpha"}, {Name: "服务乙", Module: "beta"}}
	for _, config := range configs {
		path := filepath.Join(project, config.Module)
		writeIDEFollowupFiles(t, map[string]string{
			filepath.Join(path, "pom.xml"):  "<project/>",
			filepath.Join(path, "mvnw.cmd"): "@echo off\r\necho ready-" + config.Module + "\r\nping -n 30 127.0.0.1 >nul\r\n",
		})
	}
	writeIDEFollowupFiles(t, map[string]string{filepath.Join(project, "pom.xml"): "<project/>"})
	m := newIDEEditorApp()
	m.dataDirectory = t.TempDir()
	m.addProjects(project)
	s := openTestSession(t, m)
	key := springRunProjectKey(project)
	if err := m.saveIDEToolPreferences(&ideJavaSettings{SpringRuns: map[string][]springRunConfig{key: configs}}, nil); err != nil {
		t.Fatal(err)
	}
	if err := s.WaitFor(func(app.Snapshot) bool { return m.activeIDEProjectType()&ideProjectJava != 0 }, 5*time.Second); err != nil {
		t.Fatal(err)
	}
	if err := s.ClickLabel("button:运行"); err != nil {
		t.Fatal(err)
	}
	if err := s.ClickLabel("menuitem:组合运行配置…"); err != nil {
		t.Fatal(err)
	}
	m.ide.springGroup.name.SetText("本地服务")
	if err := s.Frame(); err != nil {
		t.Fatal(err)
	}
	for _, label := range []string{"checkbox:服务甲", "checkbox:服务乙", "button:保存配置"} {
		if err := s.ClickLabel(label); err != nil {
			t.Fatal(err)
		}
	}
	settings, err := readIDEJavaSettings(m.dataDirectory)
	groups := settings.SpringGroups[key]
	if err != nil || len(groups) != 1 || !slices.Equal(groups[0].Members, []string{"服务甲", "服务乙"}) {
		problem := ""
		if m.ide.springGroup != nil {
			problem = m.ide.springGroup.problem
		}
		t.Fatalf("group was not saved: %+v %v (%s)", groups, err, problem)
	}
	t.Cleanup(m.ide.cancelBuilds)
	if err := s.ClickLabel("button:运行"); err != nil {
		t.Fatal(err)
	}
	if err := s.ClickLabel("menuitem:运行组合 · 本地服务"); err != nil {
		t.Fatal(err)
	}
	tabs := m.ide.build.mavenTabs
	if m.ide.activeSpringGroup == nil || len(tabs) != 2 || tabs[0].title() != "服务甲" || tabs[1].title() != "服务乙" {
		t.Fatal("members did not receive separate run tabs")
	}
	if err := s.WaitFor(func(app.Snapshot) bool {
		for i, tab := range tabs {
			output, _, _ := tab.output.snapshot(0, ideBuildDisplayLimit)
			if !strings.Contains(output, "ready-"+configs[i].Module) {
				return false
			}
		}
		return true
	}, 8*time.Second); err != nil {
		t.Fatal(err)
	}
	if err := s.ClickLabel("button:停止运行组合"); err != nil {
		t.Fatal(err)
	}
	if err := s.WaitFor(func(app.Snapshot) bool {
		return m.ide.activeSpringGroup == nil && tabs[0].run == nil && tabs[1].run == nil
	}, 5*time.Second); err != nil {
		t.Fatal(err)
	}
	if _, _, err := resolveSpringGroup(project, groups[0], []springRunConfig{configs[0], {Name: configs[1].Name, Module: configs[0].Module}}); err == nil {
		t.Fatal("accepted overlapping modules")
	}
}

func TestIDERunHistoryReleasesClosedTabs(t *testing.T) {
	m := newIDEEditorApp()
	build := &m.ide.build
	running := &mavenRunTab{ideBuildOutput: ideBuildOutput{run: &ideBuildRun{}}}
	build.mavenTabs = append(build.mavenTabs, running)
	first := &mavenRunTab{}
	m.ide.tests.run = first
	build.mavenTabs = append(build.mavenTabs, first)
	for range 2 * completedMavenRunLimit {
		build.mavenTabs = append(build.mavenTabs, &mavenRunTab{})
	}
	m.pruneCompletedMavenRuns()
	if len(build.mavenTabs) != completedMavenRunLimit+1 || m.ide.tests.run != nil || build.mavenTabs[0] != running {
		t.Fatal("history cap dropped live tabs or kept old test output")
	}
	closed := closeBuildOutputFixture(m)
	runtime.GC()
	if closed.Value() != nil {
		t.Fatal("closing completed tabs retained the last test output")
	}
	if len(build.mavenTabs) != 1 || build.mavenTabs[0] != running {
		t.Fatal("closing history removed the live build")
	}
}

//go:noinline
func closeBuildOutputFixture(m *editorApp) weak.Pointer[ideBuildRun] {
	output := &ideBuildRun{}
	_, _ = output.Write(bytes.Repeat([]byte{'a'}, ideBuildOutputLimit))
	tab := &mavenRunTab{ideBuildOutput: ideBuildOutput{output: output}}
	m.ide.tests.run = tab
	m.ide.build.mavenActive = tab
	m.ide.build.mavenTabs = append(m.ide.build.mavenTabs, tab)
	m.closeCompletedMavenRuns()
	return weak.Make(output)
}

func TestIDEJavaIndexSaveUsesLoadLimits(t *testing.T) {
	var output bytes.Buffer
	writer := javaIndexLimitedWriter{output: &output, remaining: 3}
	if _, err := writer.Write([]byte("ok")); err != nil {
		t.Fatal(err)
	}
	if count, err := writer.Write([]byte("too much")); count != 0 || err != errJavaIndexTooLarge || output.String() != "ok" {
		t.Fatalf("wrote an oversized cache chunk: %d, %v", count, err)
	}
	files := make(map[string]*javaSourceFile, maxJavaIndexFiles+1)
	for i := 0; i <= maxJavaIndexFiles; i++ {
		files[fmt.Sprint(i)] = nil
	}
	path := filepath.Join(t.TempDir(), "index.gob")
	if err := os.WriteFile(path, []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	index := javaIndexCacheWrite{index: &javaSourceIndex{files: files}, path: path}
	if err := index.save(context.Background()); err != errJavaIndexTooLarge {
		t.Fatalf("accepted an index the reader would reject: %v", err)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "old" {
		t.Fatalf("oversized record replaced the prior cache: %q %v", data, err)
	}
}

func TestEditorGotoLineAndUnicodeColumn(t *testing.T) {
	m := newTestEditorWithDocument()
	tab := m.active
	tab.source.text.Insert("one\n中文🙂abc\nthree")
	s := openTestSession(t, m)
	m.openGotoLine()
	m.gotoLine.field.SetText("2：4")
	if err := s.Frame(); err != nil {
		t.Fatal(err)
	}
	if err := s.ClickLabel("button:跳转"); err != nil {
		t.Fatal(err)
	}
	editor := tab.source.text
	position := text.PositionAt(editor.String(), editor.ByteOffset(editor.Caret()))
	if position.Line != 1 || position.Column != 3 || m.gotoLine.open {
		t.Fatalf("wrong caret position: %+v", position)
	}
}

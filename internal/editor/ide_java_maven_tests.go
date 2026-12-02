package editor

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/ui"
)

func javaJUnitAnnotation(file *javaSourceFile, tokens []javaSourceToken) bool {
	name, _ := javaSourceTypeName(tokens, 1)
	last := strings.LastIndexByte(name, '.')
	pkg, short := "", name
	if last >= 0 {
		pkg, short = name[:last], name[last+1:]
	}
	var packages []string
	switch short {
	case "Test":
		packages = []string{"org.junit", "org.junit.jupiter.api"}
	case "RepeatedTest", "TestFactory", "TestTemplate":
		packages = []string{"org.junit.jupiter.api"}
	case "ParameterizedTest":
		packages = []string{"org.junit.jupiter.params"}
	default:
		return false
	}
	if pkg != "" {
		return slices.Contains(packages, pkg)
	}
	for _, imported := range file.imports {
		for _, candidate := range packages {
			if imported == candidate+"."+short || imported == candidate+".*" {
				return true
			}
		}
	}
	return false
}

type javaMavenTestSource struct {
	project, path string
	revision      uint64
	job           *ui.EffectState[[]mavenTestCase, int]
	tests         []mavenTestCase
}

func mavenTestsInSource(ctx context.Context, project, path, source string) []mavenTestCase {
	module := nearestMavenModule(path, project)
	if module.directory == "" || !gitPathWithin(filepath.Join(module.directory, "src", "test", "java"), path) {
		module = nearestGradleTestModule(path, project)
	}
	if module.directory == "" {
		return nil
	}
	reactor := ""
	if module.tool == "Maven" {
		reactor = mavenTestReactor(ctx, project, module.directory)
	}
	file := parseJavaSource(path, source)
	var tests []mavenTestCase
	for _, class := range file.types {
		name := strings.TrimPrefix(class.fullName, strings.TrimPrefix(file.packageName+".", "."))
		binaryName := strings.TrimPrefix(file.packageName+"."+strings.ReplaceAll(name, ".", "$"), ".")
		if class.abstract || !mavenTestClassName.MatchString(binaryName) {
			continue
		}
		var methods []mavenTestCase
		for _, method := range class.methods {
			if method.junit && method.concrete && mavenTestMethodName.MatchString(method.name) {
				methods = append(methods, mavenTestCase{module: module.directory, class: binaryName,
					name: class.name + "." + method.name, method: method.name, source: path, line: int(method.location.line) + 1,
					tool: module.tool, reactor: reactor, offset: method.offset, end: method.end})
			}
		}
		if len(methods) != 0 {
			tests = append(tests, mavenTestCase{module: module.directory, class: binaryName,
				name: class.name, source: path, line: int(class.location.line) + 1, tool: module.tool, reactor: reactor, offset: class.start, end: class.end})
			tests = append(tests, methods...)
		}
	}
	return tests
}

func (m *editorApp) addMavenTestMarkers(c ui.C, tab *editorTab, blocked bool) {
	if !m.javaTab(tab) || !strings.Contains(strings.ToLower(filepath.ToSlash(tab.doc.path)), "/src/test/java/") {
		return
	}
	path, editor := tab.doc.path, tab.source.text
	project := m.projectRoot(path)
	if project == "" || editor.CompositionActive() {
		return
	}
	cache := &tab.javaTests
	if revision := editor.TrackEdits(); cache.path != path || cache.project != project || cache.revision != revision {
		source := editor.CommittedString()
		*cache = javaMavenTestSource{path: path, project: project, revision: revision}
		cache.job = ui.NewEffect[[]mavenTestCase, int](func(ctx context.Context) ([]mavenTestCase, error) {
			if !strings.Contains(source, "@") {
				return nil, nil
			}
			return mavenTestsInSource(ctx, project, path, source), ctx.Err()
		})
	}
	if cache.job != nil {
		ui.Effect(c.Part("java-test-detection"), cache.job, 0)
		if tests, err, done := cache.job.Take(); done {
			cache.job = nil
			if err == nil {
				cache.tests = tests
			}
		}
	}
	snapshot := &tab.source.view.Snapshot
	for index, test := range cache.tests {
		line := test.line - 1
		at, exists := slices.BinarySearchFunc(snapshot.GutterMarkers, line, func(marker components.CodeEditorGutterMarker, line int) int {
			return marker.Line - line
		})
		if exists {
			continue
		}
		id := ui.ID(c.Key(fmt.Sprintf("maven-test-%d", index)))
		label := fmt.Sprintf(uiText("运行测试 %s"), test.name)
		marker := components.CodeEditorGutterMarker{Line: line, ID: id, Icon: runTaskIcon, Label: label, Color: m.theme.Success}
		snapshot.GutterMarkers = slices.Insert(snapshot.GutterMarkers, at, marker)
		if !blocked && c.GetF().Surface.Clicked(id) {
			c.After(func() {
				test.reactor = ""
				m.runJavaTest(test)
			})
		}
	}
}

package editor

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

func gradleBuildFile(directory string) bool {
	for _, file := range []string{"build.gradle", "build.gradle.kts"} {
		if info, err := os.Stat(filepath.Join(directory, file)); err == nil && info.Mode().IsRegular() {
			return true
		}
	}
	return false
}

func gradleSettingsFile(directory string) bool {
	for _, file := range []string{"settings.gradle", "settings.gradle.kts"} {
		if info, err := os.Stat(filepath.Join(directory, file)); err == nil && info.Mode().IsRegular() {
			return true
		}
	}
	return false
}

func nearestGradleTestModule(path, project string) ideBuildTarget {
	for directory := filepath.Dir(path); gitPathWithin(project, directory); directory = filepath.Dir(directory) {
		if gitPathWithin(filepath.Join(directory, "src", "test", "java"), path) {
			if gradleBuildFile(directory) || gradleSettingsFile(directory) {
				return ideBuildTarget{directory, "Gradle"}
			}
			for parent := filepath.Dir(directory); parent != directory && gitPathWithin(project, parent); parent = filepath.Dir(parent) {
				if gradleSettingsFile(parent) {
					return ideBuildTarget{directory, "Gradle"}
				}
				if parent == filepath.Dir(parent) {
					break
				}
			}
			return ideBuildTarget{}
		}
		if directory == filepath.Dir(directory) {
			break
		}
	}
	return ideBuildTarget{}
}

var gradleMappedProject = regexp.MustCompile("(?m)^\\s*project\\(\\s*['\"]([^'\"]+)['\"]\\s*\\)\\s*\\.\\s*projectDir\\s*=\\s*(?:rootProject\\.)?file\\(\\s*['\"]([^'\"]+)['\"]\\s*\\)")
var gradleDistributionVersion = regexp.MustCompile("gradle-(\\d+)\\.(\\d+)(?:\\.[0-9]+)?(?:-[^/\\\\]+)?-(?:bin|all)\\.zip")
var gradleInstallationVersion = regexp.MustCompile("(?i)^gradle-(\\d+)\\.(\\d+)(?:\\.|$)")

func gradleSelectedTestTask(module, project, task string) string {
	for directory := module; gitPathWithin(project, directory); directory = filepath.Dir(directory) {
		if gradleSettingsFile(directory) {
			relative, err := filepath.Rel(directory, module)
			if err == nil && relative != "." {
				for _, filename := range []string{"settings.gradle", "settings.gradle.kts"} {
					settings, _ := readTextAsset(filepath.Join(directory, filename), 512<<10)
					for _, mapping := range gradleMappedProject.FindAllStringSubmatch(string(settings), -1) {
						path := filepath.FromSlash(mapping[2])
						if !filepath.IsAbs(path) {
							path = filepath.Join(directory, path)
						}
						if strings.EqualFold(filepath.Clean(path), filepath.Clean(module)) {
							return ":" + strings.TrimPrefix(mapping[1], ":") + ":" + task
						}
					}
				}
				return ":" + strings.ReplaceAll(filepath.ToSlash(relative), "/", ":") + ":" + task
			}
			break
		}
		if directory == filepath.Dir(directory) {
			break
		}
	}
	return ":" + task
}

func nearestGradleWrapper(directory, project string) string {
	for gitPathWithin(project, directory) {
		wrapper := filepath.Join(directory, toolName("gradlew.bat"))
		if info, err := os.Stat(wrapper); err == nil && info.Mode().IsRegular() {
			return wrapper
		}
		parent := filepath.Dir(directory)
		if parent == directory {
			break
		}
		directory = parent
	}
	return ""
}

func gradleRerunOption(executable string) string {
	var version []string
	if strings.EqualFold(filepath.Base(executable), toolName("gradlew.bat")) {
		properties, _ := readTextAsset(filepath.Join(filepath.Dir(executable), "gradle", "wrapper", "gradle-wrapper.properties"), 64<<10)
		for line := range strings.SplitSeq(string(properties), "\n") {
			key, value, found := strings.Cut(strings.TrimSpace(line), "=")
			if found && strings.TrimSpace(key) == "distributionUrl" {
				version = gradleDistributionVersion.FindStringSubmatch(value)
				break
			}
		}
	} else {
		version = gradleInstallationVersion.FindStringSubmatch(filepath.Base(filepath.Dir(filepath.Dir(executable))))
	}
	if len(version) != 0 {
		major, _ := strconv.Atoi(version[1])
		minor, _ := strconv.Atoi(version[2])
		if major > 7 || major == 7 && minor >= 6 {
			return "--rerun"
		}
	}
	return "--rerun-tasks"
}

func gradleTestModules(ctx context.Context, target ideBuildTarget) []ideBuildTarget {
	modules := []ideBuildTarget{target}
	visited := 0
	_ = filepath.WalkDir(target.directory, func(path string, entry fs.DirEntry, err error) error {
		if ctx.Err() != nil || visited >= 2048 {
			return fs.SkipAll
		}
		if err != nil || !entry.IsDir() || path == target.directory {
			return nil
		}
		visited++
		if pathName := entry.Name(); projectCatalogExcluded(pathName) || pathName == "build" || pathName == "src" || strings.HasPrefix(pathName, ".") {
			return fs.SkipDir
		}
		reportDirectory, reportErr := os.Stat(filepath.Join(path, "build", "test-results"))
		sourceDirectory, sourceErr := os.Stat(filepath.Join(path, "src", "test", "java"))
		if reportErr == nil && reportDirectory.IsDir() || sourceErr == nil && sourceDirectory.IsDir() || gradleBuildFile(path) {
			modules = append(modules, ideBuildTarget{path, "Gradle"})
		}
		return nil
	})
	return modules
}

func snapshotJavaTestReports(ctx context.Context, modules []ideBuildTarget) map[string]mavenTestReport {
	if len(modules) == 0 {
		return nil
	}
	if modules[0].tool != "Gradle" {
		return snapshotMavenReports(ctx, modules)
	}
	reports := make(map[string]mavenTestReport)
	for _, module := range modules {
		base := filepath.Join(module.directory, "build", "test-results")
		tasks, _ := os.ReadDir(base)
		for _, task := range tasks {
			if ctx.Err() != nil {
				return reports
			}
			if !task.IsDir() || !mavenTestMethodName.MatchString(task.Name()) {
				continue
			}
			directory := filepath.Join(base, task.Name())
			entries, _ := os.ReadDir(directory)
			for _, entry := range entries {
				if ctx.Err() != nil {
					return reports
				}
				if !entry.Type().IsRegular() || !strings.HasPrefix(entry.Name(), "TEST-") || !strings.HasSuffix(entry.Name(), ".xml") {
					continue
				}
				if info, err := entry.Info(); err == nil && info.Size() <= 8<<20 {
					reports[filepath.Join(directory, entry.Name())] = mavenTestReport{module: module.directory, tool: module.tool, goal: task.Name(), modified: info.ModTime(), size: info.Size()}
				}
			}
		}
	}
	return reports
}

func mavenTestReactor(ctx context.Context, project, module string) string {
	reactor := ""
	for directory := filepath.Dir(module); gitPathWithin(project, directory) && ctx.Err() == nil; directory = filepath.Dir(directory) {
		root := ideBuildTarget{directory, "Maven"}
		modules := expandMavenModules(ctx, directory, []ideBuildTarget{root})
		if slices.ContainsFunc(modules, func(target ideBuildTarget) bool { return strings.EqualFold(target.directory, module) }) {
			reactor = directory
		}
		if directory == filepath.Dir(directory) {
			break
		}
	}
	return reactor
}

func (m *editorApp) mavenReactorTestAtCaret() (mavenTestCase, bool) {
	tab := m.active
	if !m.javaTab(tab) {
		return mavenTestCase{}, false
	}
	source := tab.source.text
	cache := &tab.javaTests
	if cache.path != tab.doc.path || cache.revision != source.TrackEdits() {
		return mavenTestCase{}, false
	}
	caret := source.ByteOffset(source.Caret())
	var test mavenTestCase
	for _, candidate := range cache.tests {
		if candidate.reactor != "" && candidate.offset <= caret && caret < candidate.end && candidate.offset >= test.offset {
			test = candidate
		}
	}
	return test, test.class != ""
}

func (m *editorApp) runJavaTest(test mavenTestCase) {
	task, _ := test.invocation()
	m.runMavenInvocations([]mavenTask{task}, ideBuildOptions{test: test})
}

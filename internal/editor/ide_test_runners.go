package editor

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

const idePytestTool = "pytest"
const ideVitestTool = "Vitest"

func (test mavenTestCase) external() bool {
	return test.tool == idePytestTool || test.tool == ideVitestTool
}

func vitestEntry(module, project string) string {
	for directory := module; gitPathWithin(project, directory); directory = filepath.Dir(directory) {
		path := filepath.Join(directory, "node_modules", "vitest", "vitest.mjs")
		if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
			return path
		}
		if directory == filepath.Dir(directory) {
			break
		}
	}
	return ""
}

func externalTestCommand(ctx context.Context, dataDirectory, project, report string, test mavenTestCase, tools ideRuntimeToolPaths) (*exec.Cmd, error) {
	var executable string
	var args []string
	if test.tool == idePytestTool {
		settings, err := readIDEPythonSettings(dataDirectory)
		if err != nil {
			return nil, err
		}
		preferences, found := settings[strings.ToLower(test.module)]
		interpreterRoot := test.module
		if !found && project != "" {
			preferences = settings[strings.ToLower(project)]
			if preferences.Interpreter != "" {
				interpreterRoot = project
			}
		}
		executable, args, err = preferences.interpreter(interpreterRoot)
		if err != nil && project != "" && project != interpreterRoot && preferences.Interpreter == "" {
			executable, args, err = preferences.interpreter(project)
		}
		if err != nil {
			return nil, err
		}
		args = append(args, "-u", "-X", "utf8", "-m", "pytest", "--junitxml="+report, "-o", "junit_family=xunit1")
		if test.source != "" {
			target := test.source
			if test.selector != "" {
				target += "::" + test.selector
			}
			args = append(args, "--", target)
		}
	} else {
		entry := vitestEntry(test.module, project)
		if entry == "" {
			return nil, errors.New(uiText("未找到项目安装的 Vitest"))
		}
		executable = tools["Node.js"]
		if executable == "" {
			var err error
			executable, err = exec.LookPath(toolName("node.exe"))
			if err != nil {
				return nil, errors.New(uiText("未找到 Node.js"))
			}
		}
		args = []string{entry, "run", "--reporter=default", "--reporter=json", "--outputFile.json=" + report}
		if test.selector != "" {
			args = append(args, "--testNamePattern", "^"+regexp.QuoteMeta(test.selector)+"$")
		}
		if test.source != "" {
			args = append(args, "--", test.source)
		}
	}
	command := exec.CommandContext(ctx, executable, args...)
	command.Dir = test.module
	configureCustomTool(command)
	return command, nil
}

func externalTestSource(module, project, path string) string {
	if path == "" {
		return ""
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(module, filepath.FromSlash(path))
	}
	if !gitPathWithin(project, path) {
		return ""
	}
	return filepath.Clean(path)
}

func compactTestMessage(message string) string {
	return strings.Join(strings.Fields(strings.ToValidUTF8(message[:min(1200, len(message))], "")), " ")
}

func (test mavenTestCase) readExternalReport(module, project, path string, results *mavenTestResults) {
	content, err := readTextAsset(path, 8<<20)
	if err != nil {
		return
	}
	if test.tool == idePytestTool {
		type testCase struct {
			Class   string             `xml:"classname,attr"`
			Name    string             `xml:"name,attr"`
			File    string             `xml:"file,attr"`
			Line    int                `xml:"line,attr"`
			Failure *testReportFailure `xml:"failure"`
			Error   *testReportFailure `xml:"error"`
			Skipped *struct{}          `xml:"skipped"`
		}
		type suite struct {
			Cases []testCase `xml:"testcase"`
		}
		var report struct {
			Cases  []testCase `xml:"testcase"`
			Suites []suite    `xml:"testsuite"`
		}
		if xml.Unmarshal(content, &report) != nil {
			return
		}
		cases := report.Cases
		for _, suite := range report.Suites {
			cases = append(cases, suite.Cases...)
		}
		for _, item := range cases {
			source := externalTestSource(module, project, item.File)
			if item.Name == "" {
				continue
			}
			selector := item.Name
			moduleName := strings.ReplaceAll(filepath.ToSlash(strings.TrimSuffix(item.File, filepath.Ext(item.File))), "/", ".")
			if class, nested := strings.CutPrefix(item.Class, moduleName+"."); nested {
				selector = strings.ReplaceAll(class, ".", "::") + "::" + item.Name
			}
			entry := mavenTestCase{module: module, tool: test.tool, name: item.Name, class: item.Class,
				source: source, line: max(1, item.Line+1), selector: selector}
			switch {
			case item.Failure != nil:
				entry.recordReportFailure(item.Failure)
			case item.Error != nil:
				entry.recordReportFailure(item.Error)
			case item.Skipped != nil:
				entry.outcome = mavenTestSkipped
			}
			results.add(entry)
		}
		return
	}
	var report struct {
		TestResults []struct {
			Name             string
			AssertionResults []struct {
				FullName, Status string
				FailureMessages  []string
				Location         struct{ Line int }
			}
		}
	}
	if json.Unmarshal(content, &report) != nil {
		return
	}
	for _, file := range report.TestResults {
		source := externalTestSource(module, project, file.Name)
		for _, item := range file.AssertionResults {
			if item.FullName == "" {
				continue
			}
			entry := mavenTestCase{module: module, tool: test.tool, name: item.FullName, class: filepath.Base(file.Name),
				source: source, line: max(1, item.Location.Line), selector: item.FullName}
			switch item.Status {
			case "passed":
			case "failed":
				entry.outcome = mavenTestFailed
				if len(item.FailureMessages) != 0 {
					entry.recordFailure(item.FailureMessages[0], item.FailureMessages...)
				}
			default:
				entry.outcome = mavenTestSkipped
			}
			results.add(entry)
		}
	}
}

func runIDEExternalTest(ctx context.Context, data, project string, test mavenTestCase, tools ideRuntimeToolPaths, output *ideBuildRun) error {
	file, err := os.CreateTemp("", "editorx-test-report-*")
	if err != nil {
		return err
	}
	path := file.Name()
	_ = file.Close()
	defer os.Remove(path)
	command, err := externalTestCommand(ctx, data, project, path, test, tools)
	if err != nil {
		return err
	}
	command.Stdout, command.Stderr = output, output
	err = runIDEBuildCommand(command)
	if ctx.Err() == nil {
		test.readExternalReport(test.module, project, path, &output.tests)
	}
	return err
}

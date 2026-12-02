package editor

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"
)

var ideBuildIcon = gfx.Icon{ViewBox: 24, Stroke: 1.6, Cap: gfx.CapRound, Join: gfx.JoinRound, Commands: []gfx.PathCommand{
	gfx.MoveTo(4, 8), gfx.LineTo(12, 4), gfx.LineTo(20, 8), gfx.LineTo(20, 17), gfx.LineTo(12, 21),
	gfx.LineTo(4, 17), gfx.LineTo(4, 8), gfx.LineTo(12, 12), gfx.LineTo(20, 8), gfx.MoveTo(12, 12), gfx.LineTo(12, 21),
}}

const ideBuildOutputLimit = 512 << 10
const ideBuildDisplayLimit = 48 << 10

type ideBuildTarget struct{ directory, tool string }

type ideBuildOptions struct {
	script       string
	spring       springRunConfig
	test         mavenTestCase
	testBatch    []mavenTestInvocation
	springDebug  bool
	testDebug    bool
	testExplorer bool
}

func (options ideBuildOptions) specialMavenRun() bool {
	return options.spring.Name != "" || options.test.class != "" || len(options.testBatch) > 0
}

type ideBuildState struct {
	ideBuildOutput
	open, refresh  bool
	python         bool
	pythonConfig   *idePythonConfig
	nodeScripts    ideNodeScripts
	preferNode     bool
	project        string
	selected       ideBuildTarget
	targets        []ideBuildTarget
	paths          []string
	discovery      *ui.EffectState[[]ideBuildTarget, int]
	mavenTabs      []*mavenRunTab
	mavenActive    *mavenRunTab
	mavenConsole   bool
	nextMavenTab   int
	revealMavenTab bool
}

type ideBuildOutput struct {
	diagnostics   []ideBuildDiagnostic
	problemList   ui.ListState
	problemScroll float32
	showProblems  bool
	statusPython  bool
	mavenPane     *editorPane
	mavenSummary  mavenBuildSummary
	mavenProblems bool
	tests         mavenTestResults
	testRows      []mavenTestCase
	showTests     bool
	testList      ui.ListState
	run           *ideBuildRun
	output        *ideBuildRun
	field         ui.Field
	revision      uint64
	status        string
	failed        bool
}

type ideBuildRun struct {
	directory        string
	commandDirectory string
	pending          string
	diagnostics      []ideBuildDiagnostic
	cancel           context.CancelFunc
	python           bool
	selectedTests    bool
	debugPort        chan int
	debugFinished    chan struct{}
	done             chan error
	mu               sync.Mutex
	log              bytes.Buffer
	compressedLog    []byte
	writes           uint64
	maven            *mavenBuildSummary
	tests            mavenTestResults
	cut              bool
}

func (task *ideBuildRun) Write(data []byte) (int, error) {
	task.mu.Lock()
	defer task.mu.Unlock()
	written := len(data)
	task.recordDiagnostics(data)
	if overflow := task.log.Len() + written - ideBuildOutputLimit; overflow > 0 {
		task.cut = true
		prior := min(overflow, task.log.Len())
		task.log.Next(prior)
		data = data[overflow-prior:]
	}
	_, _ = task.log.Write(data)
	task.writes++
	// A writer must report the original slice length, including evicted bytes.
	return written, nil
}

func (task *ideBuildRun) compactMavenLog() {
	task.mu.Lock()
	defer task.mu.Unlock()
	task.pending = ""
	if task.log.Len() < ideBuildDisplayLimit {
		return
	}
	var packed bytes.Buffer
	writer, err := gzip.NewWriterLevel(&packed, gzip.BestSpeed)
	if err != nil {
		return
	}
	_, writeErr := writer.Write(task.log.Bytes())
	if closeErr := writer.Close(); writeErr == nil && closeErr == nil && packed.Len() < task.log.Len() {
		task.compressedLog = bytes.Clone(packed.Bytes())
		task.log = bytes.Buffer{}
	}
}

func (task *ideBuildRun) snapshot(after uint64, limit int) (string, uint64, bool) {
	task.mu.Lock()
	defer task.mu.Unlock()
	if task.writes == after {
		return "", after, false
	}
	log := task.log.Bytes()
	if task.compressedLog != nil {
		reader, err := gzip.NewReader(bytes.NewReader(task.compressedLog))
		if err != nil {
			return "", task.writes, task.cut
		}
		log, err = io.ReadAll(reader)
		reader.Close()
		if err != nil {
			return "", task.writes, task.cut
		}
	}
	start := max(0, len(log)-limit)
	var output strings.Builder
	for _, line := range strings.SplitAfter(string(log[start:]), "\n") {
		value := decodeIDEBuildText(line)
		if task.maven != nil && strings.ContainsRune(value, '\x1b') {
			value = ideBuildANSI.ReplaceAllString(value, "")
		}
		output.WriteString(value)
	}
	return output.String(), task.writes, task.cut || start > 0
}

func (build *ideBuildOutput) cancelTask() {
	if build.run != nil {
		build.run.cancel()
	}
}

func (ide *ideWindowState) cancelBuilds() {
	ide.build.cancelTask()
	for _, tab := range ide.build.mavenTabs {
		tab.cancelTask()
	}
}

func (build *ideBuildState) activeOutput() *ideBuildOutput {
	if build.mavenConsole && build.mavenActive != nil {
		return &build.mavenActive.ideBuildOutput
	}
	return &build.ideBuildOutput
}

func scanIDEBuildTargets(ctx context.Context, project string, paths []string) ([]ideBuildTarget, error) {
	for _, directory := range []string{project, filepath.Join(project, "apps"), filepath.Join(project, "packages")} {
		entries, err := os.ReadDir(directory)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			if entry.Type() != os.ModeDir || strings.HasPrefix(entry.Name(), ".") || len(paths) >= 128 {
				continue
			}
			switch strings.ToLower(entry.Name()) {
			case "node_modules", "vendor", "target", "build", "dist":
				continue
			}
			paths = append(paths, filepath.Join(directory, entry.Name()))
		}
	}
	seen := make(map[string]bool)
	var targets []ideBuildTarget
	for _, root := range paths {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		folded := strings.ToLower(root)
		if seen[folded] {
			continue
		}
		seen[folded] = true
		for _, manifest := range []struct{ name, tool string }{
			{"pom.xml", "Maven"}, {"build.gradle", "Gradle"}, {"build.gradle.kts", "Gradle"}, {"go.mod", "Go"},
			{"package.json", ideNodeTool},
		} {
			if info, err := os.Stat(filepath.Join(root, manifest.name)); err == nil && !info.IsDir() {
				target := ideBuildTarget{root, manifest.tool}
				if !slices.Contains(targets, target) {
					targets = append(targets, target)
				}
			}
		}
	}
	for _, module := range expandMavenModules(ctx, project, targets) {
		if !slices.Contains(targets, module) {
			targets = append(targets, module)
		}
	}
	return targets, ctx.Err()
}

func (target ideBuildTarget) command(ctx context.Context, action string, prefs ideJavaSettings, mavenOptions ...string) (*exec.Cmd, error) {
	var args []string
	switch target.tool {
	case "Maven":
		args = append([]string{"-B", "-Dstyle.color=never"}, prefs.mavenArguments()...)
		args = append(args, mavenOptions...)
		args = append(args, strings.Fields(action)...)
	case "Gradle":
		args = append([]string{"--no-daemon", "--console=plain", action}, mavenOptions...)
	case "Go":
		args = []string{action, "./..."}
	default:
		return nil, errors.New(uiText("不支持此构建工具"))
	}
	executable, err := target.executable(prefs)
	if err != nil {
		return nil, err
	}
	var command *exec.Cmd
	if target.tool == "Go" {
		command = exec.CommandContext(ctx, executable, args...)
	} else {
		var err error
		command, err = ideBuildToolCommand(ctx, executable, args)
		if err != nil {
			return nil, err
		}
	}
	if prefs.ProjectJDK != "" && target.tool != "Go" {
		command.Env = append(command.Environ(), "JAVA_HOME="+prefs.ProjectJDK)
	}
	command.Dir, command.WaitDelay = target.directory, 2*time.Second
	configureCustomTool(command)
	return command, nil
}

func (target ideBuildTarget) executable(prefs ideJavaSettings) (string, error) {
	if target.tool == "Go" || target.tool == "Gradle" {
		if path := prefs.runtimeTools[target.tool]; path != "" {
			return path, nil
		}
	}
	var wrapper, name string
	switch target.tool {
	case "Maven":
		if prefs.Maven != "" {
			return prefs.Maven, nil
		}
		wrapper, name = "mvnw.cmd", "mvn.cmd"
	case "Gradle":
		wrapper, name = "gradlew.bat", "gradle.bat"
	case "Go":
		name = "go.exe"
	default:
		return "", errors.New(uiText("不支持此构建工具"))
	}
	if target.directory != "" && wrapper != "" {
		path := filepath.Join(target.directory, wrapper)
		if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
			return path, nil
		}
	}
	path, err := exec.LookPath(name)
	if err != nil {
		return "", fmt.Errorf(uiText("未找到 %s，请确认项目 Wrapper 或系统 PATH 已配置"), target.tool)
	}
	return path, nil
}

func ideBuildToolCommand(ctx context.Context, executable string, args []string) (*exec.Cmd, error) {
	// Keep paths and arguments out of PowerShell source.
	payload, err := json.Marshal(args)
	if err != nil {
		return nil, err
	}
	shell := filepath.Join(os.Getenv("SystemRoot"), "System32", "WindowsPowerShell", "v1.0", "powershell.exe")
	command := exec.CommandContext(ctx, shell, "-NoLogo", "-NoProfile", "-NonInteractive", "-Command",
		"$ErrorActionPreference='Stop'; $items=@(ConvertFrom-Json -InputObject $env:EDITORX_BUILD_ARGS); & $env:EDITORX_BUILD_EXE @items; exit $LASTEXITCODE")
	command.Env = append(os.Environ(), "EDITORX_BUILD_EXE="+executable, "EDITORX_BUILD_ARGS="+string(payload))
	command.WaitDelay = 2 * time.Second
	configureCustomTool(command)
	return command, nil
}

func (m *editorApp) openIDEFrontend() {
	build := &m.ide.build
	if build.run != nil && build.run.python {
		return
	}
	build.open, build.python, build.mavenConsole = true, false, false
	if build.run == nil {
		build.preferNode = true
	}
	m.showIDETool(ideBuild)
}

func (m *editorApp) toggleIDEBuild() {
	build := &m.ide.build
	if build.run != nil && build.run.python {
		return
	}
	if m.ideToolVisible(ideBuild) && !build.python {
		m.hideIDETool(ideBuild)
		return
	}
	build.open, build.python, build.refresh, build.preferNode = true, false, true, false
	build.mavenConsole = false
	m.showIDETool(ideBuild)
}

func (m *editorApp) updateIDEBuild(c ui.C) {
	build := &m.ide.build
	if build.open && !build.python {
		project := m.currentToolbarProject()
		paths := append([]string{project}, m.tools.repositories.byProject[project]...)
		if project == "" {
			build.project, build.paths, build.discovery, build.targets, build.selected = "", nil, nil, nil, ideBuildTarget{}
		} else if build.refresh || project != build.project || !slices.Equal(paths, build.paths) {
			if project != build.project {
				build.targets, build.selected = nil, ideBuildTarget{}
			}
			build.project, build.paths, build.refresh = project, paths, false
			build.discovery = ui.NewEffect[[]ideBuildTarget, int](func(ctx context.Context) ([]ideBuildTarget, error) {
				return scanIDEBuildTargets(ctx, project, slices.Clone(paths))
			})
		}
		if build.discovery != nil {
			ui.Effect(c.Part("discovery"), build.discovery, 0)
			if targets, _, done := build.discovery.Take(); done {
				build.targets, build.discovery = targets, nil
				if !slices.Contains(targets, build.selected) {
					build.selected = ideBuildTarget{}
					if len(targets) > 0 {
						build.selected = targets[0]
					}
				}
			}
		}
	} else {
		build.discovery = nil
	}
	if build.preferNode && build.discovery == nil && !build.python {
		if index := slices.IndexFunc(build.targets, func(target ideBuildTarget) bool {
			return target.tool == ideNodeTool && m.active != nil && gitPathWithin(target.directory, m.active.doc.path) && target.directory != build.project
		}); index >= 0 {
			build.selected = build.targets[index]
		} else if index := slices.IndexFunc(build.targets, func(target ideBuildTarget) bool { return target.tool == ideNodeTool }); index >= 0 {
			build.selected = build.targets[index]
		}
		build.preferNode = false
	}
	m.updateIDENodeScripts(c.Part("node-scripts"))
	if build.finishTask() {
		m.rememberIDETests(build.tests)
	}
	if build.open && build.ideBuildOutput.updateOutput() && m.ideToolVisible(ideBuild) && !build.mavenConsole {
		m.showIDETool(ideProblems)
	}
	for _, tab := range build.mavenTabs {
		if tab.finishTask() {
			m.rememberIDETests(tab.tests)
		}
	}
	if group := m.ide.activeSpringGroup; group != nil {
		for tab, run := range group.tabs {
			if tab.run != run {
				delete(group.tabs, tab)
			}
		}
		if len(group.tabs) == 0 {
			m.ide.activeSpringGroup = nil
		}
	}
	m.pruneCompletedMavenRuns()
	if build.mavenActive != nil {
		if build.mavenConsole && m.ideToolVisible(ideBuild) {
			build.mavenActive.refreshOutput()
		} else {
			build.mavenActive.releaseView()
		}
	}
}

func (build *ideBuildOutput) finishTask() bool {
	if build.run != nil {
		select {
		case err := <-build.run.done:
			build.tests = build.run.tests
			build.testRows = mavenGroupedTests(build.tests.cases)
			build.showTests = len(build.testRows) != 0 && (build.tests.counts[mavenTestFailed] != 0 || build.run.selectedTests)
			build.testList = ui.ListState{}
			build.run.cancel()
			build.run = nil
			build.failed = err != nil && !errors.Is(err, context.Canceled)
			switch {
			case build.statusPython && err == nil:
				build.status = uiText("Python 任务完成")
			case build.statusPython && errors.Is(err, context.Canceled):
				build.status = uiText("Python 任务已停止")
			case build.statusPython:
				build.status = uiText("Python 任务失败") + " · " + err.Error()
			case err == nil:
				build.status = uiText("构建任务完成")
			case errors.Is(err, context.Canceled):
				build.status = uiText("构建任务已停止")
			default:
				build.status = uiText("构建任务失败") + " · " + err.Error()
			}
			return true
		default:
		}
	}
	return false
}

func (build *ideBuildOutput) updateOutput() (firstProblem bool) {
	if build.output != nil {
		value, revision, cut := build.output.snapshot(build.revision, ideBuildDisplayLimit)
		if build.revision != revision {
			build.output.mu.Lock()
			firstProblem = len(build.diagnostics) == 0 && len(build.output.diagnostics) > 0
			if firstProblem {
				build.showProblems = true
			}
			build.diagnostics = slices.Clone(build.output.diagnostics)
			if build.output.maven != nil {
				build.mavenSummary = *build.output.maven
			}
			build.output.mu.Unlock()
			if cut {
				value = uiText("显示最新输出") + "\n" + value
			}
			if pane := build.mavenPane; pane != nil {
				selection := pane.text.Selection()
				code := &pane.view.Code
				follow := code.MaxScrollY()-code.ScrollY() <= 18 && selection.Start == selection.End
				pane.text = text.NewEditor(value)
				pane.view.Document, pane.input.Editor = pane.text, pane.text
				build.field.Bind(pane.text)
				if follow {
					pane.text.MoveTo(pane.text.RuneCount(), false)
				} else {
					length := pane.text.RuneCount()
					pane.text.SetSelection(text.Range{Start: min(selection.Start, length), End: min(selection.End, length)})
				}
				build.revision = revision
				return
			}
			layout := build.field.GetArea()
			readingEarlierOutput := !cut && layout != nil && layout.Painted &&
				layout.Scroll+layout.Content.Height+layout.LineHeight < float32(len(layout.Rows))*layout.LineHeight
			if readingEarlierOutput {
				selection := build.field.GetEditor().Selection()
				build.field.SetText(value)
				length := build.field.GetEditor().RuneCount()
				build.field.Select(min(selection.Start, length), min(selection.End, length))
			} else {
				build.field.SetText(value)
			}
			build.revision = revision
		}
	}
	return
}

func (m *editorApp) startIDETask(target ideBuildTarget, action, script string) {
	if target.tool == "Maven" || target.tool == "Gradle" && (action == "test" || action == "build" || action == "check") {
		m.runMavenTask(mavenTask{target, action})
		return
	}
	if m.ide.build.run == nil && target.directory != "" {
		m.startIDEBuild(&m.ide.build.ideBuildOutput, []mavenTask{{target, action}}, ideBuildOptions{script: script})
	}
}

func (m *editorApp) unsavedBuildFile(commands []mavenTask) string {
	windows := []*editorApp{m}
	if m.desktop != nil {
		windows = m.desktop.store.windows
	}
	for _, window := range windows {
		for _, tab := range window.tabs {
			if tab.doc.path != "" && tab.modified() && slices.ContainsFunc(commands, func(command mavenTask) bool {
				return gitPathWithin(command.target.directory, tab.doc.path)
			}) {
				return tab.title()
			}
		}
	}
	return ""
}

func (m *editorApp) startIDEBuild(build *ideBuildOutput, commands []mavenTask, options ideBuildOptions) {
	script := options.script
	target, action := commands[0].target, commands[0].goals
	python := target.tool == "Python"
	build.statusPython, build.failed = python, true
	if title := m.unsavedBuildFile(commands); title != "" {
		message := "请先保存构建目录中有改动的文件"
		if python {
			message = "请先保存项目中有改动的文件"
		}
		build.status = uiText(message) + " · " + title
		return
	}
	var prefs ideJavaSettings
	if slices.ContainsFunc(commands, func(command mavenTask) bool {
		return command.target.tool == "Maven" || command.target.tool == "Gradle"
	}) {
		var err error
		prefs, err = m.javaSettings()
		if err != nil {
			build.status = err.Error()
			return
		}
	}
	commandPrefs := make([]ideJavaSettings, 0, len(commands))
	commandProjects := make([]string, len(commands))
	for index := range commands {
		command := &commands[index]
		settings := prefs
		project := m.projectRoot(command.target.directory)
		commandProjects[index] = project
		settings.runtimeTools = readIDERuntimeToolPaths(m.dataDirectory, project)
		if command.target.tool == "Gradle" && settings.runtimeTools["Gradle"] == "" {
			if wrapper := nearestGradleWrapper(command.target.directory, project); wrapper != "" {
				if settings.runtimeTools == nil {
					settings.runtimeTools = make(ideRuntimeToolPaths)
				}
				settings.runtimeTools["Gradle"] = wrapper
			}
		}
		if command.target.tool == "Maven" {
			settings = m.mavenBuildPreferences(command.target, settings)
			if !options.specialMavenRun() {
				command.goals = prefs.enabledMavenGoals(command.target, command.goals)
				if command.goals == "" {
					return
				}
				settings.skipMavenTests = settings.mavenGoalSkipped(command.target, "test")
			}
			if settings.Maven == "" && options.specialMavenRun() {
				root := m.projectRoot(command.target.directory)
				for path := command.target.directory; gitPathWithin(root, path); path = filepath.Dir(path) {
					wrapper := filepath.Join(path, "mvnw.cmd")
					if info, err := os.Stat(wrapper); err == nil && info.Mode().IsRegular() {
						settings.Maven = wrapper
						break
					}
					if strings.EqualFold(root, path) || filepath.Dir(path) == path {
						break
					}
				}
			}
		}
		commandPrefs = append(commandPrefs, settings)
	}
	ctx, cancel := context.WithCancel(context.Background())
	task := &ideBuildRun{cancel: cancel, done: make(chan error, 1), python: python, directory: target.directory, selectedTests: options.test.class != "" || len(options.testBatch) != 0}
	if options.springDebug || options.testDebug {
		task.debugPort, task.debugFinished = make(chan int, 1), make(chan struct{})
	}
	build.diagnostics, build.problemList, build.problemScroll, build.showProblems = nil, ui.ListState{}, 0, false
	build.mavenPane, build.mavenSummary, build.mavenProblems = nil, mavenBuildSummary{}, false
	build.tests, build.testRows, build.showTests = mavenTestResults{}, nil, false
	build.field = ui.Field{ReadOnly: true}
	if target.tool == "Maven" {
		task.maven = &mavenBuildSummary{}
	}
	build.run, build.output, build.revision, build.failed = task, task, 0, false
	build.status = uiText("正在运行构建任务…") + " · " + target.tool + " " + action
	if target.tool == ideNodeTool && script != "" {
		build.status += " " + script
	}
	if python {
		build.status = uiText("正在运行 Python 任务…")
	}
	if options.spring.Name != "" {
		build.status = uiText("正在运行 Spring Boot…") + " · " + options.spring.Name
	}
	directory, workspace := m.dataDirectory, m.currentToolbarProject()
	if d := m.desktop; d != nil {
		d.buildWork.Add(1)
	}
	go func() {
		if d := m.desktop; d != nil {
			defer d.buildWork.Done()
		}
		if task.debugFinished != nil {
			defer close(task.debugFinished)
		}
		var err, batchError error
		for index, invocation := range commands {
			if err = ctx.Err(); err != nil {
				break
			}
			target, action := invocation.target, invocation.goals
			python := target.tool == "Python"
			externalTest := options.test
			var selection, reactor string
			if len(options.testBatch) != 0 {
				selection, reactor = options.testBatch[index].argument, options.testBatch[index].reactor
				externalTest = options.testBatch[index].test
			} else if options.test.class != "" {
				_, selection = options.test.invocation()
				reactor = options.test.reactor
			}
			var command *exec.Cmd
			var modules []ideBuildTarget
			var previousReports map[string]mavenTestReport
			switch {
			case target.tool == "Maven" && options.spring.Name == "" && mavenMayRunTests(action):
				modules = expandMavenModules(ctx, target.directory, []ideBuildTarget{target})
			case target.tool == "Gradle" && selection != "":
				modules = []ideBuildTarget{target}
			case target.tool == "Gradle":
				modules = gradleTestModules(ctx, target)
			}
			if len(modules) != 0 {
				previousReports = snapshotJavaTestReports(ctx, modules)
			}
			if len(commands) > 1 {
				task.mu.Lock()
				task.commandDirectory = target.directory
				task.mu.Unlock()
				_, _ = fmt.Fprintf(task, "\n[INFO] [%d/%d] %s [%s]\n", index+1, len(commands), target.directory, action)
			}
			switch {
			case externalTest.external():
				err = runIDEExternalTest(ctx, directory, commandProjects[index], externalTest, commandPrefs[index].runtimeTools, task)
			case python:
				command, err = runIDEPythonCommand(ctx, directory, target.directory, action, script)
			case target.tool == ideNodeTool:
				command, err = ideNodeCommand(ctx, target.directory, workspace, action, script, commandPrefs[index].runtimeTools)
			default:
				var extra []string
				if options.spring.Name != "" {
					config := options.spring
					if options.springDebug {
						config.JVMArgs = strings.TrimSpace(config.JVMArgs + " -agentlib:jdwp=transport=dt_socket,server=y,suspend=y,address=127.0.0.1:0")
					}
					extra = config.mavenArguments(target.directory)
				}
				if options.testDebug {
					extra = append(extra, mavenTestDebugArguments(options.test.integration)...)
				}
				executor := target
				if selection != "" && target.tool == "Gradle" {
					action = gradleSelectedTestTask(target.directory, commandProjects[index], action)
					executable, executableErr := executor.executable(commandPrefs[index])
					if executableErr != nil {
						err = executableErr
						break
					}
					extra = append(extra, gradleRerunOption(executable))
					for test := range strings.SplitSeq(selection, "\n") {
						extra = append(extra, "--tests", test)
					}
				} else if selection != "" {
					extra = append(extra, "-DskipTests=false", "-DskipITs=false", "-Dmaven.test.skip=false", selection)
					if reactor != "" {
						relative, relErr := filepath.Rel(reactor, target.directory)
						if relErr != nil || !filepath.IsLocal(relative) {
							err = errors.New(uiText("无法定位 Maven 聚合模块"))
							break
						}
						executor.directory = reactor
						extra = append(extra, "-pl", filepath.ToSlash(relative), "-am", "-Dsurefire.failIfNoSpecifiedTests=false", "-Dfailsafe.failIfNoSpecifiedTests=false")
					}
				}
				if err == nil {
					command, err = executor.command(ctx, action, commandPrefs[index], extra...)
				}
			}
			if err == nil && command != nil {
				command.Stdout, command.Stderr = task, task
				if python {
					err = command.Run()
				} else {
					err = runIDEBuildCommand(command)
				}
				// Complete the last diagnostic before the directory changes.
				_, _ = task.Write([]byte("\n"))
				if len(modules) != 0 && ctx.Err() == nil {
					readMavenTestResults(ctx, modules, previousReports, reactor, &task.tests)
				}
			}
			if err != nil {
				if len(commands) > 1 {
					err = fmt.Errorf("%s: %w", filepath.Base(target.directory), err)
				}
				if len(options.testBatch) == 0 || ctx.Err() != nil {
					break
				}
				batchError = errors.Join(batchError, err)
			}
		}
		if batchError != nil {
			err = batchError
		}
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		if task.maven != nil {
			task.compactMavenLog()
		}
		task.done <- err
		m.invalidator.Invalidate()
	}()
}

func (m *editorApp) buildGoalActivated(button ui.Box, row bool) bool {
	if !button.Clicked() {
		return false
	}
	click, _ := button.GetF().Surface.ClickInfo()
	double := m.sidebarPrefs.BuildAction == "double" || m.sidebarPrefs.BuildAction == "" && row
	return click.Clicks == 0 || double && click.Clicks == 2 || !double && click.Clicks == 1
}

func (m *editorApp) ideBuildPanel(c ui.C, blocked bool) {
	s := &m.ide.build
	busy, hasOutput := s.run != nil, s.output != nil && !s.output.python
	ui.Column(c).FillWidth().Grow(1).MinHeight(0).MarginX(8).Pad(9).Gap(6).
		Radius(10).Background(m.theme.Background).Children(func() {
		ui.Row(c.Part("heading")).FillWidth().Gap(6).Items(ui.Center).DrawOver(func(d *ui.DrawContext) {
			if busy {
				d.Canvas.RequestFrameIn(100 * time.Millisecond)
			}
		}).Children(func() {
			ui.Text(c, uiText("构建任务")).Bold().FontSize(13).Shrink(0)
			if len(s.targets) == 0 {
				label := uiText("项目中暂无 Maven、Gradle、Go 或 Node.js 构建目标")
				if s.project == "" {
					label = uiText("打开项目后选择构建目标")
				} else if s.discovery != nil {
					label = uiText("正在查找构建目标…")
				}
				ui.Text(c, label).Muted().FontSize(12).Grow(1).MinWidth(0).Ellipsis()
			} else {
				ui.Select(c.Part("target"), &s.selected, s.targets, func(target ideBuildTarget) string {
					return m.gitRepositoryLabel(target.directory) + " · " + target.tool
				}).Label(uiText("构建目标")).Grow(1).MinWidth(0).Height(30).Disabled(busy || blocked)
			}
			if s.selected.tool == "Maven" || s.selected.tool == "Gradle" {
				label, configure := uiText("JDK 设置"), m.openIDEJavaSettings
				if s.selected.tool == "Maven" {
					label, configure = uiText("Maven 设置"), m.openIDEMavenSettings
				}
				if ui.Button(c.Part("build-settings"), label).Icon(settingsIcon).IconOnly().Ghost().
					Size(28, 28).Disabled(blocked).Clicked() {
					c.After(configure)
				}
			}
			if ui.Button(c.Part("refresh"), uiText("重新检测构建目标")).Icon(refreshIcon).IconOnly().Ghost().
				Size(28, 28).Tooltip(uiText("重新检测构建目标")).Disabled(busy || blocked || s.project == "").Clicked() {
				s.refresh = true
				s.nodeScripts.directory = ""
				m.invalidator.Invalidate()
			}
		})
		if s.selected.directory != "" || hasOutput {
			ui.Row(c.Part("actions")).FillWidth().Gap(5).Items(ui.Center).Children(func() {
				actions := []struct{ label, action string }{{"编译", "compile"}, {"测试", "test"}, {"打包", "package"}}
				switch s.selected.tool {
				case "Gradle":
					actions[0].action, actions[2].action = "classes", "build"
				case "Go":
					actions[0].action, actions = "build", actions[:2]
				}
				if s.selected.tool == ideNodeTool {
					m.ideNodeScriptActions(c.Part("node"), busy, blocked)
					actions = nil
				}
				for _, item := range actions {
					if s.selected.directory == "" {
						continue
					}
					skipped := s.selected.tool == "Maven" && m.mavenGoalUnavailable(s.selected, item.action)
					button := ui.Button(c.Key(item.label), uiText(item.label)).Secondary().Height(28).
						Disabled(busy || blocked || s.discovery != nil || skipped)
					if m.buildGoalActivated(button, false) {
						target := s.selected
						c.After(func() { m.startIDETask(target, item.action, "") })
					}
				}
				stopLabel := "停止构建"
				if s.selected.tool == ideNodeTool {
					stopLabel = "停止任务"
				}
				if busy && ui.Button(c.Part("cancel"), uiText(stopLabel)).Outline().Height(28).Disabled(blocked).Clicked() {
					c.After(s.cancelTask)
				}
				ui.Slot(c).Grow(1)
				if hasOutput {
					m.copyIDETaskOutput(c.Part("copy"), s.output, blocked)
				}
			})
		}
		if s.status != "" && !s.statusPython {
			ui.Text(c.Part("status"), s.status).FontSize(12).Muted().Ellipsis()
		}
		if hasOutput {
			ui.TextArea(c.Part("output"), &s.field, uiText("构建输出"), "").FillWidth().Grow(1).MinHeight(0)
		}
	})
}

func (m *editorApp) copyIDETaskOutput(c ui.C, output *ideBuildRun, blocked bool) {
	if ui.Button(c, uiText("复制输出")).Ghost().Height(28).Disabled(blocked).Clicked() {
		c.After(func() {
			value, _, _ := output.snapshot(0, ideBuildOutputLimit)
			if err := app.SetClipboardText(value); err != nil {
				m.fail(err)
			}
		})
	}
}

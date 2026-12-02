package editor

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/vivaui/viva/ui"
)

type javaDebugToolsDialog struct {
	open                  bool
	problem               string
	jdt, bundle, javaHome ui.Field
}

func (m *editorApp) openJavaDebugTools() {
	prefs, err := m.javaSettings()
	dialog := &javaDebugToolsDialog{open: true}
	dialog.jdt.SetText(prefs.LanguageServer)
	dialog.bundle.SetText(prefs.DebugBundle)
	dialog.javaHome.SetText(prefs.LanguageJDK)
	if err != nil {
		dialog.problem = err.Error()
	}
	m.ide.java.debugTools = dialog
}

func (m *editorApp) javaDebugToolsModal(c ui.C) {
	state := &m.ide.java
	d := state.debugTools
	if d == nil {
		return
	}
	close := func() { state.debugTools = nil }
	if ui.ModalWith(c, &d.open, uiText("Java 调试工具"), ui.ModalSpec{Width: 640}, func() {
		ui.Column(c).FillWidth().Gap(5).Children(func() {
			m.ideToolPathRow(c.Part("jdt"), "JDT LS 目录", "留空时使用 JDTLS_HOME", &d.jdt, true, &d.problem, nil, nil)
			m.ideToolPathRow(c.Part("bundle"), "Java 调试 JAR", "留空时从 java-tools 目录查找", &d.bundle, false, &d.problem, nil, nil)
			m.ideToolPathRow(c.Part("java-home"), "调试工具 JDK", "留空时使用 JAVA_HOME 或系统 Java", &d.javaHome, true, &d.problem, nil, nil)
			if d.problem != "" {
				ui.Wrap(c, d.problem).FillWidth().Color(m.theme.Danger)
			}
		})
	}, func() {
		if ui.Button(c, uiText("取消")).Ghost().Clicked() {
			c.After(close)
		}
		if ui.Button(c, uiText("保存配置")).Clicked() {
			c.After(func() {
				prefs, err := m.javaSettings()
				prefs.LanguageServer = strings.TrimSpace(d.jdt.Text())
				prefs.DebugBundle = strings.TrimSpace(d.bundle.Text())
				prefs.LanguageJDK = ideProjectJDKPath(strings.TrimSpace(d.javaHome.Text()))
				for _, path := range []string{prefs.LanguageServer, prefs.DebugBundle, prefs.LanguageJDK} {
					if path != "" && !filepath.IsAbs(path) {
						d.problem = uiText("工具和配置文件请使用绝对路径")
						return
					}
				}
				if err == nil {
					err = m.saveIDEToolPreferences(&prefs, nil)
				}
				if err != nil {
					d.problem = err.Error()
					return
				}
				close()
			})
		}
	}) {
		close()
	}
}

func springDebugPort(line string) int {
	const prefix = "Listening for transport dt_socket at address: "
	line = strings.TrimSpace(line)
	line = strings.TrimPrefix(line, "[INFO] ")
	value, ok := strings.CutPrefix(line, prefix)
	if !ok {
		return 0
	}
	port, err := strconv.Atoi(value)
	if err != nil || port < 1 || port > 65535 {
		return 0
	}
	return port
}

func (m *editorApp) javaDebuggerSettings() (ideJavaSettings, error) {
	prefs, err := m.javaSettings()
	if err != nil {
		return prefs, err
	}
	prefs, _, err = prefs.toolPaths(m.dataDirectory)
	if err != nil {
		return prefs, err
	}
	if info, err := os.Stat(prefs.DebugBundle); err != nil || !info.Mode().IsRegular() {
		return prefs, errors.New(uiText("请先在调试工具中配置 Java 调试 JAR"))
	}
	if info, err := os.Stat(filepath.Join(prefs.LanguageServer, jdtConfiguration())); err != nil || !info.IsDir() {
		return prefs, errors.New(uiText("未找到已解压的 Eclipse JDT LS 目录"))
	}
	return prefs, nil
}

func (m *editorApp) attachLocalJava() {
	d := &m.ide.java.debug
	if d.starting != nil || d.session != nil {
		return
	}
	root := m.currentToolbarProject()
	if m.javaTab(m.active) && root == "" {
		root = m.javaProject(m.active)
	}
	port, err := strconv.Atoi(strings.TrimSpace(d.port.Text()))
	if root == "" || err != nil || port < 1 || port > 65535 {
		d.status = uiText("请输入有效的本地调试端口")
		return
	}
	settings, err := m.javaDebuggerSettings()
	if err != nil {
		d.status = err.Error()
		return
	}
	m.beginJavaDebug(root, settings, port, nil, "")
}

func (m *editorApp) debugSpringBoot(root string, config springRunConfig) {
	d := &m.ide.java.debug
	m.showJavaDebug()
	if root == "" {
		d.status = uiText("请先打开项目")
		return
	}
	if d.starting != nil || d.session != nil {
		d.status = uiText("请先结束当前 Java 调试")
		return
	}
	settings, err := m.javaDebuggerSettings()
	if err != nil {
		d.status = err.Error()
		return
	}
	if strings.Contains(config.JVMArgs, "jdwp") {
		d.status = uiText("请从运行配置中移除已有的 JDWP 参数")
		return
	}
	target, err := config.target(root)
	if err != nil {
		d.status = err.Error()
		return
	}
	options := ideBuildOptions{spring: config, springDebug: true}
	tab := m.runMavenInvocations([]mavenTask{{target, springBootGoal}}, options)
	m.showJavaDebug()
	if tab == nil {
		d.status = uiText("无法启动 Spring Boot 调试")
		return
	}
	if tab.run == nil {
		d.status = tab.status
		return
	}
	if m.workspaceToolbar.springRuns == nil {
		m.workspaceToolbar.springRuns = make(map[string]string)
	}
	m.workspaceToolbar.springRuns[springRunProjectKey(root)] = config.Name
	m.beginJavaDebug(root, settings, 0, tab.run, "")
}

func mavenTestDebugArguments(integration bool) []string {
	property := "-Dmaven.surefire.debug="
	if integration {
		property = "-Dmaven.failsafe.debug="
	}
	return []string{"-DforkCount=1", property + "-agentlib:jdwp=transport=dt_socket,server=y,suspend=y,address=127.0.0.1:0"}
}

func (m *editorApp) debugMavenTest(test mavenTestCase) {
	d := &m.ide.java.debug
	m.showJavaDebug()
	if d.starting != nil || d.session != nil {
		d.status = uiText("请先结束当前 Java 调试")
		return
	}
	task, _ := test.invocation()
	root := m.projectRoot(task.target.directory)
	if root == "" || !test.mavenDebuggable() {
		d.status = uiText("请选择项目中的 Maven Java 测试方法")
		return
	}
	settings, err := m.javaDebuggerSettings()
	if err != nil {
		d.status = err.Error()
		return
	}
	tab := m.runMavenInvocations([]mavenTask{task}, ideBuildOptions{test: test, testDebug: true})
	if tab == nil {
		d.status = m.status
		return
	}
	if tab.run == nil {
		d.status = tab.status
		return
	}
	m.beginJavaDebug(root, settings, 0, tab.run, test.source)
	m.showJavaDebug()
}

func javaDebugProjectName(ctx context.Context, server *ideLanguageServer, module, sourcePath string) string {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if sourcePath != "" {
		info, err := os.Stat(sourcePath)
		if err == nil && info.Size() <= 1<<20 {
			if source, err := os.ReadFile(sourcePath); err == nil {
				parsed := parseJavaSource(sourcePath, string(source))
				if len(parsed.types) != 0 {
					location := parsed.types[0].location
					var element struct {
						ProjectName string
					}
					if err := server.rpc.call(ctx, "workspace/executeCommand", map[string]any{
						"command":   "vscode.java.resolveElementAtSelection",
						"arguments": []any{lspFileURI(sourcePath), location.line, location.column},
					}, &element); err == nil && element.ProjectName != "" {
						return element.ProjectName
					}
				}
			}
		}
	}
	var mains []struct{ ProjectName string }
	if err := server.rpc.call(ctx, "workspace/executeCommand", map[string]any{
		"command": "vscode.java.resolveMainClass", "arguments": []string{lspFileURI(module)},
	}, &mains); err != nil || len(mains) == 0 {
		return ""
	}
	projectName := mains[0].ProjectName
	for _, main := range mains[1:] {
		if main.ProjectName != projectName {
			return ""
		}
	}
	return projectName
}

func (m *editorApp) beginJavaDebug(root string, prefs ideJavaSettings, port int, run *ideBuildRun, sourcePath string) {
	d := &m.ide.java.debug
	runtimeContext, cancelRuntime := context.WithCancel(context.Background())
	d.cancelStart, d.spring = cancelRuntime, run
	d.status = uiText("正在连接 Java 调试器…")
	directory := m.dataDirectory
	m.syncOpenDebugBreakpoints(d)
	d.staleSources = nil
	breakpoints := cloneIDEBreakpoints(d.breakpoints)
	conditions := cloneIDEBreakpointConditions(d.breakpointConditions)
	module := root
	if run != nil {
		module = run.directory
	}
	if sourcePath == "" && m.javaTab(m.active) && gitPathWithin(module, m.active.doc.path) {
		sourcePath = m.active.doc.path
	}
	d.starting = ui.NewEffect[*ideDebugSession, int](func(ctx context.Context) (*ideDebugSession, error) {
		stop := context.AfterFunc(ctx, cancelRuntime)
		defer stop()
		wait, cancel := context.WithTimeout(runtimeContext, 120*time.Second)
		defer cancel()
		selectedPort := port
		if run != nil {
			select {
			case selectedPort = <-run.debugPort:
			case <-run.debugFinished:
				cancelRuntime()
				return nil, errors.New(uiText("任务未启动 Java 调试端口，请查看运行输出"))
			case <-wait.Done():
				cancelRuntime()
				return nil, wait.Err()
			}
		}
		server, err := startJavaLanguageServer(runtimeContext, directory, root, prefs)
		if err != nil {
			cancelRuntime()
			return nil, err
		}
		complete := false
		defer func() {
			if !complete {
				cancelRuntime()
			}
		}()
		if err := server.waitReady(wait); err != nil {
			return nil, err
		}
		projectName := javaDebugProjectName(wait, server, module, sourcePath)
		session, err := attachJavaDebugger(wait, server, selectedPort, projectName, breakpoints, conditions, m.invalidator.Invalidate)
		if err != nil {
			return nil, err
		}
		session.cleanup = func() {
			defer cancelRuntime()
			server.shutdown()
		}
		if err := wait.Err(); err != nil {
			session.close()
			return nil, err
		}
		complete = true
		return session, nil
	})
	m.invalidator.Invalidate()
}

package editor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

const idePythonSettingsFile = "ide-python.json"

var runTaskIcon = gfx.Icon{ViewBox: 24, Stroke: 1.7, Cap: gfx.CapRound, Join: gfx.JoinRound, Commands: []gfx.PathCommand{
	gfx.MoveTo(7, 4), gfx.LineTo(20, 12), gfx.LineTo(7, 20), gfx.LineTo(7, 4),
}}

type idePythonSettings struct {
	Interpreter string `json:"interpreter,omitempty"`
	Directory   string `json:"directory,omitempty"`
	Module      string `json:"module,omitempty"`
	Arguments   string `json:"arguments,omitempty"`
	TestRunner  string `json:"testRunner,omitempty"`
}

type idePythonConfig struct {
	open                   bool
	root, problem, runner  string
	interpreter, directory ideAutomaticPath
	picker                 ideRuntimePicker
	module, arguments      ui.Field
}

func readIDEPythonSettings(directory string) (map[string]idePythonSettings, error) {
	settings := make(map[string]idePythonSettings)
	if directory == "" {
		return settings, nil
	}
	application, err := readApplicationPreferences(directory)
	if err != nil {
		return nil, err
	}
	if tools := application.ideTools(); tools != nil && tools.Python != nil {
		return tools.Python, nil
	}
	data, err := readTextAsset(filepath.Join(directory, idePythonSettingsFile), 1<<20)
	if errors.Is(err, os.ErrNotExist) {
		return settings, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(data, &settings); err != nil {
		return nil, err
	}
	if settings == nil {
		settings = make(map[string]idePythonSettings)
	}
	return settings, nil
}

func (p idePythonSettings) interpreter(root string) (string, []string, error) {
	if p.Interpreter != "" {
		path := p.Interpreter
		if !filepath.IsAbs(path) {
			path = filepath.Join(root, path)
		}
		if entry, err := os.Stat(path); err != nil || !runnableTool(path, entry) {
			return "", nil, errors.New(uiText("Python 解释器必须指向可执行文件"))
		}
		return path, nil, nil
	}
	for _, name := range []string{".venv", "venv", "env"} {
		path := filepath.Join(root, name, pythonEnvironmentBin(), toolName("python.exe"))
		if info, err := os.Stat(path); err == nil && !info.IsDir() {
			return path, nil, nil
		}
	}
	if path, err := exec.LookPath(toolName("python.exe")); err == nil && !strings.Contains(strings.ToLower(filepath.ToSlash(path)), "/microsoft/windowsapps/") {
		return path, nil, nil
	}
	if path, err := exec.LookPath("py.exe"); err == nil && runtime.GOOS == "windows" {
		return path, []string{"-3"}, nil
	}
	return "", nil, errors.New(uiText("未找到 Python，请在运行配置中选择解释器"))
}

func (p idePythonSettings) workingDirectory(root string) string {
	if p.Directory == "" {
		return root
	}
	if filepath.IsAbs(p.Directory) {
		return p.Directory
	}
	return filepath.Join(root, p.Directory)
}

func (p idePythonSettings) command(ctx context.Context, root, action, script string) (*exec.Cmd, error) {
	path, args, err := p.interpreter(root)
	if err != nil {
		return nil, err
	}
	directory := p.workingDirectory(root)
	if p.Directory != "" {
		if entry, err := os.Stat(directory); err != nil || !entry.IsDir() {
			return nil, errors.New(uiText("Python 工作目录不存在"))
		}
	}
	args = append(args, "-u", "-X", "utf8")
	switch action {
	case "script":
		if script == "" {
			return nil, errors.New(uiText("请先打开并保存 Python 脚本"))
		}
		args = append(args, script)
	case "module":
		if p.Module == "" || strings.HasPrefix(p.Module, "-") {
			return nil, errors.New(uiText("请在运行配置中填写模块名称"))
		}
		args = append(args, "-m", p.Module)
	case "test":
		if p.TestRunner == "unittest" {
			args = append(args, "-m", "unittest", "discover")
		} else {
			args = append(args, "-m", "pytest")
		}
	default:
		return nil, errors.New(uiText("未知的 Python 任务"))
	}
	if action != "test" {
		for _, value := range strings.Split(p.Arguments, "\n") {
			if value = strings.TrimSuffix(value, "\r"); value != "" {
				args = append(args, value)
			}
		}
	}
	command := exec.CommandContext(ctx, path, args...)
	command.Dir, command.WaitDelay = directory, 2*time.Second
	configureCustomTool(command)
	return command, nil
}

func (m *editorApp) pythonContext() (root, script string) {
	if tab := m.active; tab != nil && tab.doc.path != "" {
		path := tab.doc.path
		switch strings.ToLower(filepath.Ext(path)) {
		case ".py", ".pyw":
			script = path
		}
		root = m.projectRoot(path)
		if root == "" && script != "" {
			root = filepath.Dir(script)
		}
	}
	if root == "" {
		root = m.currentToolbarProject()
	}
	return root, script
}

func (m *editorApp) togglePythonRun() {
	build := &m.ide.build
	if build.run != nil && !build.run.python {
		return
	}
	if m.ideToolVisible(ideBuild) && build.python && !build.mavenConsole {
		m.hideIDETool(ideBuild)
		return
	}
	build.open, build.python, build.mavenConsole = true, true, false
	m.showIDETool(ideBuild)
}

func (m *editorApp) openIDEPythonConfig(root string) {
	if root == "" {
		return
	}
	settings, err := readIDEPythonSettings(m.dataDirectory)
	p := settings[strings.ToLower(root)]
	d := &idePythonConfig{open: true, root: root, runner: p.TestRunner, picker: newIDERuntimePicker("Python", root)}
	if d.runner != "unittest" {
		d.runner = "pytest"
	}
	d.interpreter.load(p.Interpreter)
	d.directory.load(p.Directory)
	d.directory.setDefault(root)
	d.module.SetText(p.Module)
	d.arguments.SetText(p.Arguments)
	if err != nil {
		d.problem = err.Error()
	}
	m.ide.build.pythonConfig = d
	m.invalidator.Invalidate()
}

func (m *editorApp) idePythonConfigDialog(c ui.C) {
	d := m.ide.build.pythonConfig
	if d == nil {
		return
	}
	d.picker.update(c.Part("detect"), &d.interpreter)
	dismiss := func() { m.ide.build.pythonConfig = nil }
	if ui.ModalWith(c, &d.open, uiText("Python 运行配置"), ui.ModalSpec{Width: 580}, func() {
		ui.Column(c.Part("fields")).FillWidth().Gap(6).Children(func() {
			ui.Text(c, d.root).FontSize(12).Muted().Ellipsis()
			m.ideToolPathRow(c.Part("interpreter"), "Python 解释器", "未找到可用路径", &d.interpreter.Field, false, &d.problem, &d.interpreter, &d.picker)
			ui.Row(c.Part("runner-row")).FillWidth().Gap(8).Items(ui.Center).Children(func() {
				ui.Text(c, uiText("测试运行器")).FontSize(12).Bold().Grow(1)
				ui.Select(c.Part("runner"), &d.runner, []string{"pytest", "unittest"}, func(name string) string { return name }).Label(uiText("测试运行器")).Width(136).Height(30)
			})
			m.ideToolPath(c.Part("directory"), "工作目录", "未找到可用路径", &d.directory.Field, true, &d.problem)
			ui.Text(c, uiText("模块名称")).FontSize(12).Bold()
			ui.TextField(c.Part("module"), &d.module, uiText("模块名称"), "package.module").FillWidth().Height(31)
			ui.Text(c, uiText("运行参数")).FontSize(12).Bold()
			ui.TextArea(c.Part("arguments"), &d.arguments, uiText("运行参数"), uiText("每行一个参数，可包含空格")).FillWidth().Height(58)
			if d.problem != "" {
				ui.Wrap(c, d.problem).FontSize(12).Color(m.theme.Danger).FillWidth()
			}
		})
	}, func() {
		if ui.Button(c.Part("cancel"), uiText("取消")).Outline().Clicked() {
			c.After(dismiss)
		}
		if ui.Button(c.Part("save"), uiText("保存配置")).Clicked() {
			c.After(func() {
				p := idePythonSettings{Interpreter: d.interpreter.override(), Directory: d.directory.override(),
					Module: strings.TrimSpace(d.module.Text()), Arguments: d.arguments.Text(), TestRunner: d.runner}
				settings, err := readIDEPythonSettings(m.dataDirectory)
				if err == nil {
					settings[strings.ToLower(d.root)] = p
					err = m.saveIDEToolPreferences(nil, settings)
				}
				if err != nil {
					d.problem = err.Error()
					return
				}
				dismiss()
			})
		}
	}) {
		dismiss()
	}
}

func (m *editorApp) idePythonPanel(c ui.C, blocked bool) {
	s := &m.ide.build
	root, script := m.pythonContext()
	busy := s.run != nil
	ui.Column(c).FillWidth().Grow(1).MinHeight(0).MarginX(8).Pad(10).Gap(7).
		Radius(10).Background(m.theme.Background).Children(func() {
		ui.Row(c.Part("heading")).FillWidth().Gap(8).Items(ui.Center).DrawOver(func(d *ui.DrawContext) {
			if busy {
				d.Canvas.RequestFrameIn(100 * time.Millisecond)
			}
		}).Children(func() {
			ui.Text(c, uiText("Python 运行")).Bold().FontSize(13).Shrink(0)
			label := uiText("打开 Python 脚本或项目")
			if root != "" {
				label = filepath.Base(root)
				if script != "" {
					label += "  ·  " + filepath.Base(script)
				}
			}
			ui.Text(c, label).Muted().FontSize(12).Grow(1).MinWidth(0).Ellipsis()
			if ui.Button(c.Part("settings"), uiText("运行配置")).Icon(settingsIcon).Ghost().Height(28).
				Disabled(blocked || busy || root == "").Clicked() {
				c.After(func() { m.openIDEPythonConfig(root) })
			}
			if ui.Button(c.Part("close"), uiText("隐藏运行面板")).Icon(closeIcon).IconOnly().Ghost().Size(28, 28).
				Tooltip(uiText("隐藏运行面板")).Disabled(blocked).Clicked() {
				c.After(m.hideIDETools)
			}
		})
		if root != "" || busy {
			ui.Row(c.Part("actions")).FillWidth().Gap(6).Items(ui.Center).Children(func() {
				target := ideBuildTarget{directory: root, tool: "Python"}
				run := ui.Button(c.Part("run"), uiText("运行当前脚本")).Icon(runTaskIcon).Secondary().Height(28).
					Disabled(blocked || busy || script == "")
				if m.buildGoalActivated(run, false) {
					c.After(func() { m.startIDETask(target, "script", script) })
				}
				runModule := ui.Button(c.Part("module"), uiText("运行模块")).Ghost().Height(28).Disabled(blocked || busy || root == "")
				if m.buildGoalActivated(runModule, false) {
					c.After(func() { m.startIDETask(target, "module", "") })
				}
				runTest := ui.Button(c.Part("test"), uiText("运行测试")).Ghost().Height(28).Disabled(blocked || busy || root == "")
				if m.buildGoalActivated(runTest, false) {
					c.After(func() { m.startIDETask(target, "test", "") })
				}
				if busy && ui.Button(c.Part("stop"), uiText("停止任务")).Outline().Height(28).Disabled(blocked).Clicked() {
					c.After(s.cancelTask)
				}
				ui.Slot(c).Grow(1)
				if s.output != nil && s.output.python {
					m.copyIDETaskOutput(c.Part("copy"), s.output, blocked)
				}
			})
		}
		if s.output != nil && s.output.python {
			ui.Text(c.Part("status"), s.status).FontSize(12).Muted().Ellipsis()
			ui.TextArea(c.Part("output"), &s.field, uiText("运行输出"), "").FillWidth().Grow(1).MinHeight(0)
		} else if s.status != "" && s.statusPython {
			ui.Wrap(c, s.status).FontSize(12).Muted().FillWidth()
		}
	})
}

func runIDEPythonCommand(ctx context.Context, data, root, action, script string) (*exec.Cmd, error) {
	settings, err := readIDEPythonSettings(data)
	if err != nil {
		return nil, fmt.Errorf(uiText("无法读取运行配置：%w"), err)
	}
	return settings[strings.ToLower(root)].command(ctx, root, action, script)
}

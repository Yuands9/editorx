package editor

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

func TestIDEPythonInterpreterAndArguments(t *testing.T) {
	root := t.TempDir()
	python := filepath.Join(root, ".venv", pythonEnvironmentBin(), toolName("python.exe"))
	if err := os.MkdirAll(filepath.Dir(python), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(python, nil, 0700); err != nil {
		t.Fatal(err)
	}
	prefs := idePythonSettings{Module: "package.entry", Arguments: "with spaces\r\n&literal", TestRunner: "unittest"}
	cmd, err := prefs.command(context.Background(), root, "module", "")
	if err != nil {
		t.Fatal(err)
	}
	if cmd.Path != python || cmd.Dir != root || strings.Join(cmd.Args[1:], "|") != "-u|-X|utf8|-m|package.entry|with spaces|&literal" {
		t.Fatalf("wrong interpreter, work folder, or argument boundaries: %q %q %q", cmd.Path, cmd.Dir, cmd.Args)
	}
	cmd, err = prefs.command(context.Background(), root, "test", "")
	if err != nil || strings.Join(cmd.Args[1:], "|") != "-u|-X|utf8|-m|unittest|discover" {
		t.Fatalf("wrong test runner or unexpected script arguments: %v %v", cmd, err)
	}
}

func TestIDEPythonRunsRealProject(t *testing.T) {
	python := os.Getenv("EDITORX_TEST_PYTHON")
	if python == "" {
		t.Skip("set EDITORX_TEST_PYTHON to a Python interpreter")
	}
	root := filepath.Join(t.TempDir(), "示例 Python")
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	write := func(name, content string) string {
		t.Helper()
		path := filepath.Join(root, name)
		if err := os.WriteFile(path, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	path := write("main.py", "import os, sys\nprint(os.path.basename(os.getcwd()), sys.argv[1], flush=True)\n")
	write("test_example.py", "import unittest\nclass Example(unittest.TestCase):\n    def test_answer(self):\n        self.assertEqual(6 * 7, 42)\n")
	write("slow.py", "import time\nprint('started', flush=True)\ntime.sleep(60)\n")
	m := newIDEEditorApp()
	store := &sessionStore{directory: t.TempDir()}
	store.attach(m)
	m.desktop = &editorDesktop{store: store}
	m.addProjects(root)
	m.load(path)
	s := openTestSession(t, m)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(s.Resize(1080, 680))
	check(s.ClickLabel("button:运行"))
	check(s.ClickLabel("menuitem:Python 运行"))
	check(s.ClickLabel("button:运行配置"))
	d := m.ide.build.pythonConfig
	if d == nil || d.root != root {
		t.Fatal("Python settings must select the active script's project")
	}
	d.interpreter.SetText(python)
	d.interpreter.configured = python
	d.runner = "unittest"
	d.arguments.SetText("参数 with spaces")
	d.module.SetText("main")
	if output := os.Getenv("VIVA_PREVIEW_DIR"); output != "" {
		check(s.Screenshot(filepath.Join(output, "python-run-config.png")))
	}
	check(s.ClickLabel("button:保存配置"))
	config, err := readIDEPythonSettings(m.dataDirectory)
	check(err)
	if config[strings.ToLower(root)].Interpreter != python || m.ide.build.pythonConfig != nil {
		t.Fatal("interpreter did not persist for its project")
	}
	state := &m.ide.build
	for _, test := range []struct{ action, output string }{
		{"运行当前脚本", "示例 Python 参数 with spaces"},
		{"运行模块", "示例 Python 参数 with spaces"},
		{"运行测试", "Ran 1 test"},
	} {
		check(s.ClickLabel("button:" + test.action))
		check(s.WaitFor(func(app.Snapshot) bool { return state.run == nil }, 8*time.Second))
		if state.status != "Python 任务完成" || !strings.Contains(state.field.Text(), test.output) {
			t.Fatalf("%s returned %q with output %q", test.action, state.status, state.field.Text())
		}
	}
	if output := os.Getenv("VIVA_PREVIEW_DIR"); output != "" {
		check(s.Screenshot(filepath.Join(output, "ide-python.png")))
	}
	m.load(filepath.Join(root, "slow.py"))
	check(s.ClickLabel("button:运行当前脚本"))
	check(s.WaitFor(func(app.Snapshot) bool { return state.run != nil && strings.Contains(state.field.Text(), "started") }, 8*time.Second))
	check(s.ClickLabel("button:停止任务"))
	check(s.WaitFor(func(app.Snapshot) bool { return state.run == nil && state.status == "Python 任务已停止" }, 8*time.Second))
	m.load(path)
	if result := m.functionShortcut(gfx.KeyEvent{Key: gfx.KeyF10, Modifiers: gfx.ModifierShift}); !result.Handled || state.run == nil {
		t.Fatal("Shift+F10 did not start the current script")
	}
	check(s.WaitFor(func(app.Snapshot) bool { return state.run == nil && state.status == "Python 任务完成" }, 8*time.Second))
}

package editor

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
)

func TestIDERuntimePickersAndToolSettings(t *testing.T) {
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	root, tools := t.TempDir(), t.TempDir()
	fixture := func(path string) {
		check(os.MkdirAll(filepath.Dir(path), 0700))
		check(os.WriteFile(path, []byte("test"), 0600))
	}
	jdk := filepath.Join(tools, "jdk-test")
	maven := filepath.Join(tools, "maven-test")
	python := filepath.Join(root, ".venv", pythonEnvironmentBin(), toolName("python.exe"))
	fixture(filepath.Join(jdk, "bin", toolName("javac.exe")))
	fixture(filepath.Join(jdk, "bin", toolName("java.exe")))
	fixture(filepath.Join(maven, "bin", toolName("mvn.cmd")))
	fixture(python)
	fixture(filepath.Join(root, "pom.xml"))
	t.Setenv("JAVA_HOME", jdk)
	t.Setenv("MAVEN_HOME", maven)

	m := newIDEEditorApp()
	m.menuLanguage, m.dataDirectory = menuChinese, t.TempDir()
	m.addProjects(root)
	session := openTestSession(t, m)
	check(session.Resize(1220, 850))
	selectPath := func(picker *ideRuntimePicker, path string) {
		t.Helper()
		check(session.Frame())
		check(session.WaitFor(func(app.Snapshot) bool { return picker.request == nil }, 10*time.Second))
		if !slices.Contains(picker.paths, path) {
			t.Fatalf("did not detect %q in %v", path, picker.paths)
		}
		check(session.ClickLabel("button:检测到的环境"))
		check(session.ClickLabel("menuitem:" + path))
		if config := m.ide.mavenConfig; config != nil {
			check(session.WaitFor(func(app.Snapshot) bool { return config.request == nil }, 5*time.Second))
		}
		check(session.ClickLabel("button:保存配置"))
		check(session.Frame())
	}
	m.openIDEJavaSettings()
	selectPath(&m.ide.java.config.picker, jdk)
	m.openIDEMavenSettings()
	executable := filepath.Join(maven, "bin", toolName("mvn.cmd"))
	selectPath(&m.ide.mavenConfig.picker, maven)
	m.openIDEPythonConfig(root)
	selectPath(&m.ide.build.pythonConfig.picker, python)
	old, err := readIDEJavaSettings(m.dataDirectory)
	check(err)
	p, err := configuredPython(m.dataDirectory, root)
	check(err)
	if old.ProjectJDK != jdk || old.Maven != executable || p.Interpreter != python {
		t.Fatalf("a selected environment was not persisted: %+v, %+v", old, p)
	}
	settings := filepath.Join(m.dataDirectory, applicationSettingsFile)
	before, err := os.Stat(settings)
	check(err)
	check(m.saveIDEToolPreferences(&old, nil))
	after, err := os.Stat(settings)
	check(err)
	if !before.ModTime().Equal(after.ModTime()) || !os.SameFile(before, after) {
		t.Fatal("unchanged runtime settings replaced the settings file")
	}
}

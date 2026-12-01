package editor

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/ui"
)

type ideRuntimeToolPaths map[string]string

func runtimeProjectKey(root string) string {
	if root == "" {
		return ""
	}
	return strings.ToLower(filepath.Clean(root))
}

func readIDERuntimeToolPaths(data, root string) ideRuntimeToolPaths {
	preferences, err := readApplicationPreferences(data)
	if err != nil {
		return nil
	}
	if tools := preferences.ideTools(); tools != nil {
		key := runtimeProjectKey(root)
		if len(tools.Runtime[""]) == 0 {
			return tools.Runtime[key]
		}
		combined := maps.Clone(tools.Runtime[""])
		maps.Copy(combined, tools.Runtime[key])
		return combined
	}
	return nil
}

func lookupIDERuntime(executable string, preferred string) (string, error) {
	if preferred != "" {
		return preferred, nil
	}
	return exec.LookPath(executable)
}

func runtimePathSelection(label, path string) (string, error) {
	if path == "" {
		return "", nil
	}
	if !filepath.IsAbs(path) {
		return "", errors.New(uiText("工具和配置文件请使用绝对路径"))
	}
	path = filepath.Clean(path)
	if label == "项目 JDK" {
		path = ideProjectJDKPath(path)
	}
	info, err := os.Stat(path)
	if label == "Maven 本地仓库" && (errors.Is(err, os.ErrNotExist) || err == nil && info.IsDir()) {
		return path, nil
	}
	if err != nil {
		return "", fmt.Errorf(uiText("找不到 %s 的路径：%w"), uiText(label), err)
	}
	if !info.IsDir() {
		if label == "项目 JDK" || label == "Maven 本地仓库" || !info.Mode().IsRegular() {
			return "", fmt.Errorf(uiText("请为 %s 选择有效的文件夹"), uiText(label))
		}
		return path, nil
	}
	var candidates []string
	switch label {
	case "项目 JDK":
		candidates = []string{"bin/java.exe"}
	case "Maven 安装目录":
		candidates = []string{"bin/mvn.cmd", "mvn.cmd", "mvnw.cmd"}
	case "Maven settings.xml":
		candidates = []string{"settings.xml", "conf/settings.xml"}
	case "Gradle":
		candidates = []string{"gradle.bat", "bin/gradle.bat", "gradlew.bat"}
	case "Go":
		candidates = []string{"go.exe", "bin/go.exe"}
	case "Node.js":
		candidates = []string{"node.exe", "bin/node.exe"}
	case "Python 解释器":
		candidates = []string{"python.exe", "Scripts/python.exe", "bin/python.exe"}
	default:
		candidates = []string{label + ".cmd", label + ".exe", "bin/" + label + ".cmd"}
	}
	for _, name := range candidates {
		file := filepath.Join(path, filepath.FromSlash(name))
		if info, err := os.Stat(file); err == nil && info.Mode().IsRegular() {
			if label == "项目 JDK" {
				return path, nil
			}
			return file, nil
		}
	}
	return "", fmt.Errorf(uiText("文件夹中找不到 %s"), uiText(label))
}

func (m *editorApp) ideRuntimeEditablePath(c ui.C, dialog *ideRuntimeDialog, label string, field *ui.Field) {
	ui.Text(c, uiText(label)).FontSize(12).Bold()
	ui.Row(c).FillWidth().Gap(6).Items(ui.Center).Children(func() {
		ui.TextField(c.Part("path"), field, uiText(label), uiText("自动检测")).Grow(1).MinWidth(0).Height(31)
		if label != "Maven 安装目录" && label != "Maven 本地仓库" {
			if ui.Button(c.Part("file"), uiText("选文件")).Ghost().Height(29).Clicked() {
				c.After(func() {
					paths, err := app.OpenFiles(app.OpenFileOptions{Title: fmt.Sprintf(uiText("选择 %s"), uiText(label))})
					if err == nil && len(paths) != 0 {
						field.SetText(paths[0])
					}
					if err != nil && !errors.Is(err, app.ErrCanceled) {
						dialog.problem = err.Error()
					}
				})
			}
		}
		if ui.Button(c.Part("folder"), uiText("选文件夹")).Icon(folderOpenIcon).Secondary().Height(29).Clicked() {
			c.After(func() {
				path, err := app.OpenDirectory(app.OpenDirectoryOptions{Title: fmt.Sprintf(uiText("选择 %s"), uiText(label))})
				if err == nil && path != "" {
					field.SetText(path)
				}
				if err != nil && !errors.Is(err, app.ErrCanceled) {
					dialog.problem = err.Error()
				}
			})
		}
	})
}

func (m *editorApp) saveIDERuntimeEnvironment(dialog *ideRuntimeDialog) error {
	preferences, err := m.allApplicationPreferences()
	if err != nil {
		return err
	}
	java, err := readIDEJavaSettings(m.dataDirectory)
	if err != nil {
		return err
	}
	python, err := readIDEPythonSettings(m.dataDirectory)
	if err != nil {
		return err
	}
	var runtime map[string]ideRuntimeToolPaths
	if previous := preferences.ideTools(); previous != nil {
		runtime = maps.Clone(previous.Runtime)
	}
	if runtime == nil {
		runtime = make(map[string]ideRuntimeToolPaths)
	}
	key := runtimeProjectKey(dialog.root)
	paths := maps.Clone(runtime[key])
	if paths == nil {
		paths = make(ideRuntimeToolPaths)
	}
	pythonKey := runtimeProjectKey(firstRuntimePath(dialog.pythonRoot, dialog.root))
	pythonProject := python[pythonKey]
	javaChanged, mavenChanged, pythonChanged, runtimeChanged := false, false, false, false
	for index, item := range dialog.paths {
		value := strings.TrimSpace(dialog.fields[index].Text())
		if value == item.path {
			continue
		}
		path, err := runtimePathSelection(item.label, value)
		if err != nil {
			return err
		}
		switch item.label {
		case "项目 JDK":
			java.ProjectJDK, javaChanged = path, true
		case "Maven 安装目录":
			java.Maven, mavenChanged = path, true
		case "Maven settings.xml":
			java.MavenSettings, mavenChanged = path, true
		case "Maven 本地仓库":
			java.MavenRepo, mavenChanged = path, true
		case "Python 解释器":
			pythonProject.Interpreter, pythonChanged = path, true
		default:
			runtimeChanged = true
			if path == "" {
				delete(paths, item.label)
			} else {
				paths[item.label] = path
			}
		}
	}
	var javaSettings *ideJavaSettings
	if javaChanged || mavenChanged {
		javaSettings = &java
	}
	if pythonChanged {
		python[pythonKey] = pythonProject
	} else {
		python = nil
	}
	if runtimeChanged {
		if len(paths) == 0 {
			delete(runtime, key)
		} else {
			runtime[key] = paths
		}
		err = m.saveIDEToolPreferences(javaSettings, python, runtime)
	} else {
		err = m.saveIDEToolPreferences(javaSettings, python)
	}
	if err == nil && mavenChanged {
		m.refreshMavenSettings()
	}
	return err
}

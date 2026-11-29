package editor

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

func (m *editorApp) openVSCodeWorkspaces(paths []string) {
	var folders []string
	for _, path := range paths {
		roots, err := readVSCodeWorkspace(path)
		if err != nil {
			m.fail(fmt.Errorf(uiText("无法打开 VS Code 工作区：%w"), err))
			return
		}
		for _, root := range roots {
			if !slices.ContainsFunc(folders, func(existing string) bool { return strings.EqualFold(existing, root) }) {
				folders = append(folders, root)
			}
		}
	}
	if len(folders) > 0 {
		m.chooseProjectWindow(folders...)
	}
}

func readVSCodeWorkspace(path string) ([]string, error) {
	var workspace struct {
		Folders []struct {
			Path string `json:"path"`
			URI  string `json:"uri"`
		} `json:"folders"`
	}
	if err := readVSCodeJSON(path, &workspace); err != nil {
		return nil, err
	}
	var roots []string
	for _, folder := range workspace.Folders {
		root := folder.Path
		if root == "" {
			root = lspURIPath(folder.URI)
		}
		if root == "" {
			continue
		}
		if !filepath.IsAbs(root) {
			root = filepath.Join(filepath.Dir(path), filepath.FromSlash(root))
		}
		roots = append(roots, filepath.Clean(root))
	}
	if len(roots) == 0 {
		return nil, errors.New(uiText("工作区未包含本地项目文件夹。"))
	}
	return roots, nil
}

func readVSCodeJSON(path string, target any) error {
	data, err := readTextAsset(path, 1<<20)
	if err != nil {
		return err
	}
	data, err = cleanWorkspaceJSON(bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf}))
	if err != nil {
		return err
	}
	return json.Unmarshal(data, target)
}

func vsCodeLocalPath(root, value string) string {
	value = strings.ReplaceAll(value, "${workspaceFolder}", root)
	if strings.Contains(value, "${") {
		return ""
	}
	if !filepath.IsAbs(value) {
		value = filepath.Join(root, value)
	}
	path := filepath.Clean(value)
	if !gitPathWithin(root, path) {
		return ""
	}
	return path
}

func vsCodeTypeScriptSDK(root string) string {
	var settings struct {
		TypeScriptSDK           string `json:"typescript.tsdk"`
		JavaScriptTypeScriptSDK string `json:"js/ts.tsdk.path"`
	}
	if readVSCodeJSON(filepath.Join(root, ".vscode", "settings.json"), &settings) != nil {
		return ""
	}
	path := settings.JavaScriptTypeScriptSDK
	if path == "" {
		path = settings.TypeScriptSDK
	}
	if path == "" {
		return ""
	}
	path = vsCodeLocalPath(root, path)
	if path != "" {
		if info, err := os.Stat(filepath.Join(path, "tsserver.js")); err == nil && info.Mode().IsRegular() {
			return path
		}
	}
	return ""
}

type vsCodeBrowserProfile struct {
	Name, Type, Request, URL, WebRoot, PreLaunchTask string
	taskDirectory, taskScript                        string
}

func readVSCodeBrowserProfiles(root string) []vsCodeBrowserProfile {
	var launch struct {
		Configurations []vsCodeBrowserProfile
	}
	if root == "" || readVSCodeJSON(filepath.Join(root, ".vscode", "launch.json"), &launch) != nil {
		return nil
	}
	var profiles []vsCodeBrowserProfile
	for _, profile := range launch.Configurations {
		if profile.Name == "" || profile.Request != "launch" || frontendDebugURL(profile.URL) == "" {
			continue
		}
		switch profile.Type {
		case "chrome", "pwa-chrome":
			profile.Type = "pwa-chrome"
		case "msedge", "pwa-msedge":
			profile.Type = "pwa-msedge"
		default:
			continue
		}
		profile.WebRoot = vsCodeLocalPath(root, profile.WebRoot)
		if profile.WebRoot == "" {
			continue
		}
		profile.taskDirectory, profile.taskScript = vsCodePackageTask(root, profile.PreLaunchTask)
		profiles = append(profiles, profile)
	}
	return profiles
}

func vsCodePackageTask(root, label string) (string, string) {
	if label == "" {
		return "", ""
	}
	var config struct {
		Tasks []struct {
			Label, Type, Script, Path string
			DependsOn                 json.RawMessage
		}
	}
	script, autoTask := strings.CutPrefix(label, "npm: ")
	directory := root
	if err := readVSCodeJSON(filepath.Join(root, ".vscode", "tasks.json"), &config); err != nil {
		config.Tasks = nil
	}
	for _, task := range config.Tasks {
		if task.Label != label {
			continue
		}
		if task.Type != "npm" || len(task.DependsOn) != 0 {
			return "", ""
		}
		script, autoTask = task.Script, true
		directory = vsCodeLocalPath(root, task.Path)
		break
	}
	if !autoTask || directory == "" || !ideNodeScriptName.MatchString(script) {
		return "", ""
	}
	manifest, err := readIDENodePackage(directory)
	if err != nil || manifest.Scripts[script] == "" {
		return "", ""
	}
	return directory, script
}

// Workspace files allow comments and trailing commas. Preserve quoted values,
// including escaped quotes and paths that happen to contain slashes.
func cleanWorkspaceJSON(data []byte) ([]byte, error) {
	output := make([]byte, 0, len(data))
	quoted := false
	for at := 0; at < len(data); at++ {
		ch := data[at]
		if quoted {
			output = append(output, ch)
			if ch == '\\' && at+1 < len(data) {
				at++
				output = append(output, data[at])
			} else if ch == '"' {
				quoted = false
			}
			continue
		}
		if ch == '/' && at+1 < len(data) {
			switch data[at+1] {
			case '/':
				for at+1 < len(data) && data[at+1] != '\n' {
					at++
				}
				output = append(output, ' ')
				continue
			case '*':
				end := bytes.Index(data[at+2:], []byte("*/"))
				if end < 0 {
					return nil, errors.New(uiText("工作区文件包含未结束的注释。"))
				}
				at += end + 3
				output = append(output, ' ')
				continue
			}
		}
		if ch == '}' || ch == ']' {
			tail := bytes.TrimRight(output, " \t\r\n")
			if len(tail) > 0 && tail[len(tail)-1] == ',' {
				output[len(tail)-1] = ' '
			}
		}
		output = append(output, ch)
		quoted = ch == '"'
	}
	return output, nil
}

package editor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/vivaui/viva/ui"
)

const ideNodeTool = "Node.js"

type ideNodePackage struct {
	PackageManager string            `json:"packageManager"`
	Scripts        map[string]string `json:"scripts"`
}

type ideNodeScripts struct {
	directory, manager, selected, problem string
	names                                 []string
	request                               *ui.EffectState[ideNodeScripts, int]
}

var ideNodeScriptName = regexp.MustCompile(`^[\pL\pN_][\pL\pN_./:-]*$`)

func readIDENodePackage(directory string) (ideNodePackage, error) {
	var manifest ideNodePackage
	data, err := readTextAsset(filepath.Join(directory, "package.json"), 1<<20)
	if err != nil {
		return manifest, err
	}
	data = []byte(strings.TrimPrefix(string(data), "\ufeff"))
	err = json.Unmarshal(data, &manifest)
	return manifest, err
}

func ideNodePackageManager(directory, workspace string, manifest ideNodePackage) string {
	for {
		manager, _, _ := strings.Cut(manifest.PackageManager, "@")
		switch manager {
		case "npm", "pnpm", "yarn", "bun":
			return manager
		}
		managers := []struct{ file, name string }{
			{"pnpm-lock.yaml", "pnpm"}, {"yarn.lock", "yarn"}, {"bun.lock", "bun"}, {"bun.lockb", "bun"},
			{"package-lock.json", "npm"}, {"npm-shrinkwrap.json", "npm"},
		}
		for _, candidate := range managers {
			if info, err := os.Stat(filepath.Join(directory, candidate.file)); err == nil && info.Mode().IsRegular() {
				return candidate.name
			}
		}
		parent := filepath.Dir(directory)
		if workspace == "" || parent == directory || !gitPathWithin(workspace, parent) {
			return "npm"
		}
		directory = parent
		manifest, _ = readIDENodePackage(directory)
	}
}

func ideNodeCommand(ctx context.Context, directory, workspace, action, script string, overrides ...ideRuntimeToolPaths) (*exec.Cmd, error) {
	manifest, err := readIDENodePackage(directory)
	if err != nil {
		return nil, fmt.Errorf(uiText("无法读取 package.json：%w"), err)
	}
	manager := ideNodePackageManager(directory, workspace, manifest)
	args := []string{"install"}
	if action != "install" {
		if !ideNodeScriptName.MatchString(script) || manifest.Scripts[script] == "" {
			return nil, errors.New(uiText("package.json 中找不到该脚本，请刷新后重试。"))
		}
		args = []string{"run", script}
	}
	var tools ideRuntimeToolPaths
	if len(overrides) != 0 {
		tools = overrides[0]
	}
	executable := tools[manager]
	if executable == "" {
		executable, err = ideNodePackageExecutable(manager)
	}
	if err != nil {
		return nil, fmt.Errorf(uiText("未找到 %s，请安装后将它加入 PATH。"), manager)
	}
	command, err := ideBuildToolCommand(ctx, executable, args)
	if err == nil {
		command.Dir = directory
		if node := tools["Node.js"]; node != "" {
			command.Env = append(command.Environ(), "PATH="+filepath.Dir(node)+string(os.PathListSeparator)+os.Getenv("PATH"))
		}
	}
	return command, err
}

func ideNodePackageExecutable(manager string) (string, error) {
	path, err := exec.LookPath(toolName(manager + ".cmd"))
	if err == nil {
		return path, nil
	}
	return exec.LookPath(toolName(manager + ".exe"))
}

func (m *editorApp) updateIDENodeScripts(c ui.C) {
	build := &m.ide.build
	state := &build.nodeScripts
	directory := build.selected.directory
	if build.selected.tool != ideNodeTool {
		*state = ideNodeScripts{}
		return
	}
	if directory != state.directory {
		project := build.project
		*state = ideNodeScripts{directory: directory}
		state.request = ui.NewEffect[ideNodeScripts, int](func(ctx context.Context) (ideNodeScripts, error) {
			manifest, err := readIDENodePackage(directory)
			if err != nil {
				return ideNodeScripts{}, err
			}
			scripts := ideNodeScripts{directory: directory, manager: ideNodePackageManager(directory, project, manifest)}
			for name, source := range manifest.Scripts {
				if source != "" && ideNodeScriptName.MatchString(name) {
					scripts.names = append(scripts.names, name)
				}
			}
			slices.Sort(scripts.names)
			for _, preferred := range []string{"dev", "start", "serve", "build"} {
				if slices.Contains(scripts.names, preferred) {
					scripts.selected = preferred
					break
				}
			}
			if scripts.selected == "" && len(scripts.names) != 0 {
				scripts.selected = scripts.names[0]
			}
			return scripts, ctx.Err()
		})
	}
	if state.request != nil {
		ui.Effect(c, state.request, 0)
		if scripts, err, ready := state.request.Take(); ready {
			state.request = nil
			if err != nil {
				state.problem = fmt.Sprintf(uiText("无法读取 package.json：%w"), err)
			} else {
				*state = scripts
			}
		}
	}
}

func (m *editorApp) ideNodeScriptActions(c ui.C, busy, blocked bool) {
	build := &m.ide.build
	state := &build.nodeScripts
	disabled := blocked || busy || build.discovery != nil || state.request != nil
	if state.problem != "" {
		ui.Text(c, state.problem).Color(m.theme.Danger).FontSize(12).Grow(1).MinWidth(0).Ellipsis()
	} else if len(state.names) != 0 {
		ui.Select(c.Part("script"), &state.selected, state.names, func(name string) string { return name }).
			Label(uiText("package.json 脚本")).Width(150).Height(28).Disabled(disabled)
		run := ui.Button(c.Part("run"), uiText("运行脚本")).Icon(runTaskIcon).Secondary().Height(28).Disabled(disabled)
		if m.buildGoalActivated(run, false) {
			target, script := build.selected, state.selected
			c.After(func() { m.startIDETask(target, "run", script) })
		}
	} else {
		label := "package.json 中暂无可运行脚本"
		if state.request != nil {
			label = "正在读取 package.json…"
		}
		ui.Text(c, uiText(label)).FontSize(12).Muted().Grow(1).MinWidth(0).Ellipsis()
	}
	if state.manager != "" {
		install := ui.Button(c.Part("install"), uiText("安装依赖")).Ghost().Height(28).Disabled(disabled)
		if m.buildGoalActivated(install, false) {
			target := build.selected
			c.After(func() { m.startIDETask(target, "install", "") })
		}
	}
}

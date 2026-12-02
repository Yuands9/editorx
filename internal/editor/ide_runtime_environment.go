package editor

import (
	"context"
	"encoding/xml"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/vivaui/viva/ui"
)

type ideRuntimeContext struct {
	root, file   string
	selected     ideBuildTarget
	repositories []string
}

func (m *editorApp) runtimeContext() ideRuntimeContext {
	root := m.currentToolbarProject()
	context := ideRuntimeContext{root: root, selected: m.ide.build.selected,
		repositories: slices.Clone(m.tools.repositories.byProject[root])}
	if m.active != nil && m.active.doc.path != "" && (root == "" || gitPathWithin(root, m.active.doc.path)) {
		context.file = m.active.doc.path
	}
	return context
}

func (r ideRuntimeContext) target(targets []ideBuildTarget, tool string) ideBuildTarget {
	if r.selected.tool == tool && slices.Contains(targets, r.selected) {
		return r.selected
	}
	var nearest, first ideBuildTarget
	for _, target := range targets {
		if target.tool != tool {
			continue
		}
		if first.directory == "" {
			first = target
		}
		if r.file != "" && gitPathWithin(target.directory, r.file) && len(target.directory) > len(nearest.directory) {
			nearest = target
		}
	}
	if nearest.directory != "" {
		return nearest
	}
	if first.directory != "" {
		return first
	}
	return ideBuildTarget{directory: r.root, tool: tool}
}

func (r ideRuntimeContext) mavenSettingsTarget(ctx context.Context, targets []ideBuildTarget) ideBuildTarget {
	if r.selected.tool == "Maven" && r.selected.directory != "" && gitPathWithin(r.root, r.selected.directory) {
		return r.selected
	}
	if len(targets) == 0 && r.file != "" {
		for folder := filepath.Dir(r.file); folder != "" && (r.root == "" || gitPathWithin(r.root, folder)); {
			if info, err := os.Stat(filepath.Join(folder, "pom.xml")); err == nil && info.Mode().IsRegular() {
				return ideBuildTarget{directory: folder, tool: "Maven"}
			}
			parent := filepath.Dir(folder)
			if parent == folder {
				break
			}
			folder = parent
		}
	}
	if len(targets) == 0 && r.root != "" {
		if info, err := os.Stat(filepath.Join(r.root, "pom.xml")); err != nil || !info.Mode().IsRegular() {
			targets = r.buildTargets(ctx)
		}
	}
	return r.target(targets, "Maven")
}

func (r ideRuntimeContext) buildTargets(ctx context.Context) []ideBuildTarget {
	if r.root == "" {
		return nil
	}
	roots := append([]string{r.root}, r.repositories...)
	targets, _ := scanIDEBuildTargets(ctx, r.root, roots)
	return targets
}

func defaultProjectJavaPath() string {
	if home := strings.TrimSpace(os.Getenv("JAVA_HOME")); home != "" {
		return filepath.Join(strings.Trim(home, `"`), "bin", toolName("java.exe"))
	}
	return runtimeExecutable(toolName("java.exe"))
}

func runtimeExecutable(name string) string {
	path, _ := exec.LookPath(name)
	return path
}

type ideJavaDefaults struct {
	maven, settings, repository string
	profiles                    mavenProfileEnvironment
}

type mavenProfileEnvironment struct {
	names, active map[string]bool
}

type mavenSettingsFile struct {
	Repository string `xml:"localRepository"`
	Profiles   []struct {
		ID      string `xml:"id"`
		Default bool   `xml:"activation>activeByDefault"`
	} `xml:"profiles>profile"`
	Active []string `xml:"activeProfiles>activeProfile"`
}

func resolveIDEJavaDefaults(target ideBuildTarget, tool, settings string) ideJavaDefaults {
	var defaults ideJavaDefaults
	defaults.maven, _ = target.executable(ideJavaSettings{})
	if tool == "" {
		tool = defaults.maven
	}
	home, _ := os.UserHomeDir()
	if home != "" {
		defaults.repository = filepath.Join(home, ".m2", "repository")
	}
	projectArgs := mavenProjectArguments(target.directory)
	installation := mavenInstallationHome(tool)
	globalPath := ""
	if path := mavenPathOption(projectArgs, "-gs", "--global-settings"); path != "" {
		globalPath = mavenAbsolutePath(target.directory, path)
	} else if installation != "" {
		path := filepath.Join(installation, "conf", "settings.xml")
		if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
			globalPath = path
		}
	}
	userPath := ""
	if projectSettings := mavenPathOption(projectArgs, "-s", "--settings"); projectSettings != "" {
		userPath = mavenAbsolutePath(target.directory, projectSettings)
		defaults.settings = userPath
	} else {
		if home != "" {
			path := filepath.Join(home, ".m2", "settings.xml")
			if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
				userPath = path
			}
		}
		defaults.settings = firstRuntimePath(globalPath, userPath)
	}
	global := readMavenSettings(globalPath)
	user := readMavenSettings(firstRuntimePath(settings, userPath))
	if repository := mavenPathOption(projectArgs, "-Dmaven.repo.local"); repository != "" {
		defaults.repository = mavenAbsolutePath(target.directory, repository)
	} else if repository := firstRuntimePath(strings.TrimSpace(user.Repository), strings.TrimSpace(global.Repository)); repository != "" {
		repository = expandMavenSettingsPath(repository, home, installation)
		if !strings.Contains(repository, "${") {
			repository = mavenAbsolutePath(target.directory, repository)
		}
		defaults.repository = repository
	}
	defaults.profiles = resolveMavenProfiles(global, user, projectArgs)
	return defaults
}

func mavenInstallationHome(program string) string {
	if program == "" || strings.EqualFold(filepath.Base(program), toolName("mvnw.cmd")) {
		return ""
	}
	if info, err := os.Lstat(program); err == nil && info.Mode()&os.ModeSymlink != 0 {
		if resolved, err := filepath.EvalSymlinks(program); err == nil {
			program = resolved
		}
	}
	installation := mavenInstallPath(program)
	if installation == program {
		return filepath.Dir(program)
	}
	return installation
}

func mavenProjectArguments(directory string) []string {
	for directory != "" {
		config := filepath.Join(directory, ".mvn")
		if info, err := os.Stat(config); err == nil && info.IsDir() {
			raw, _ := readTextAsset(filepath.Join(config, "maven.config"), 64<<10)
			var arguments []string
			for _, line := range strings.Split(strings.TrimPrefix(string(raw), "\ufeff"), "\n") {
				if line = strings.TrimSpace(line); line != "" && !strings.HasPrefix(line, "#") {
					arguments = append(arguments, line)
				}
			}
			return arguments
		}
		parent := filepath.Dir(directory)
		if parent == directory {
			break
		}
		directory = parent
	}
	return nil
}

func mavenPathOption(arguments []string, names ...string) string {
	for index := len(arguments) - 1; index >= 0; index-- {
		argument := arguments[index]
		for _, name := range names {
			if argument == name && index+1 < len(arguments) && !strings.HasPrefix(arguments[index+1], "-") {
				return strings.Trim(arguments[index+1], `"'`)
			}
			for _, separator := range []string{"=", " ", "\t"} {
				if value, ok := strings.CutPrefix(argument, name+separator); ok {
					return strings.Trim(strings.TrimSpace(value), `"'`)
				}
			}
		}
	}
	return ""
}

func mavenAbsolutePath(directory, path string) string {
	if filepath.IsAbs(path) || directory == "" {
		return filepath.Clean(path)
	}
	return filepath.Join(directory, path)
}

func readMavenSettings(path string) mavenSettingsFile {
	var settings mavenSettingsFile
	if path == "" {
		return settings
	}
	raw, err := readTextAsset(path, 1<<20)
	if err != nil || xml.Unmarshal(raw, &settings) != nil {
		return mavenSettingsFile{}
	}
	return settings
}

func resolveMavenProfiles(global, user mavenSettingsFile, args []string) mavenProfileEnvironment {
	profiles := mavenProfileEnvironment{names: make(map[string]bool), active: make(map[string]bool)}
	defaults := make(map[string]bool)
	for _, settings := range []mavenSettingsFile{global, user} {
		for _, profile := range settings.Profiles {
			if id := strings.TrimSpace(profile.ID); id != "" {
				defaults[id] = profile.Default
				profiles.names[id] = true
			}
		}
		for _, id := range settings.Active {
			if id = strings.TrimSpace(id); id != "" {
				profiles.active[id], profiles.names[id] = true, true
			}
		}
	}
	explicit := make(map[string]bool)
	for i, option := range args {
		switch {
		case option == "-P" || option == "--activate-profiles":
			if i+1 < len(args) {
				maps.Copy(explicit, configuredMavenProfiles(strings.Trim(args[i+1], `"'`)))
			}
		case strings.HasPrefix(option, "-P"):
			maps.Copy(explicit, configuredMavenProfiles(strings.Trim(strings.TrimLeft(option[2:], "= \t"), `"'`)))
		case strings.HasPrefix(option, "--activate-profiles=") || strings.HasPrefix(option, "--activate-profiles "):
			maps.Copy(explicit, configuredMavenProfiles(mavenPathOption([]string{option}, "--activate-profiles")))
		}
	}
	maps.Copy(profiles.active, explicit)
	for id := range explicit {
		profiles.names[id] = true
	}
	settingsExplicit := false
	for id := range defaults {
		settingsExplicit = settingsExplicit || profiles.active[id]
	}
	if !settingsExplicit {
		for id, enabled := range defaults {
			if _, configured := profiles.active[id]; enabled && !configured {
				profiles.active[id] = true
			}
		}
	}
	return profiles
}

func expandMavenSettingsPath(value, home, installation string) string {
	return os.Expand(value, func(key string) string {
		if key == "user.home" && home != "" {
			return home
		}
		if key == "maven.home" && installation != "" {
			return installation
		}
		if name, ok := strings.CutPrefix(key, "env."); ok {
			if value, present := os.LookupEnv(name); present {
				return value
			}
		}
		return "${" + key + "}"
	})
}

type ideRuntimePath struct{ label, path string }

type ideRuntimeDialog struct {
	open       bool
	root       string
	pythonRoot string
	problem    string
	request    *ui.EffectState[[]ideRuntimePath, int]
	paths      []ideRuntimePath
	fields     []ui.Field
}

func (m *editorApp) openIDERuntimeEnvironment() {
	runtime := m.runtimeContext()
	kind, data := m.activeIDEProjectType(), m.dataDirectory
	pythonRoot, _ := m.pythonContext()
	m.ide.runtime = &ideRuntimeDialog{open: true, root: runtime.root, pythonRoot: pythonRoot,
		request: ui.NewEffect[[]ideRuntimePath, int](func(ctx context.Context) ([]ideRuntimePath, error) {
			targets := runtime.buildTargets(ctx)
			var paths []ideRuntimePath
			add := func(label, path string) {
				paths = append(paths, ideRuntimePath{label, path})
			}
			if kind&ideProjectJava != 0 || kind&ideProjectMaven != 0 || slices.ContainsFunc(targets, func(target ideBuildTarget) bool { return target.tool == "Gradle" || target.tool == "Maven" }) {
				prefs, _ := readIDEJavaSettings(data)
				add("项目 JDK", firstRuntimePath(prefs.ProjectJDK, defaultProjectJavaPath()))
				target := runtime.target(targets, "Maven")
				if slices.Contains(targets, target) {
					defaults := resolveIDEJavaDefaults(target, prefs.Maven, prefs.MavenSettings)
					add("Maven 安装目录", mavenInstallPath(firstRuntimePath(prefs.Maven, defaults.maven)))
					add("Maven settings.xml", firstRuntimePath(prefs.MavenSettings, defaults.settings))
					add("Maven 本地仓库", firstRuntimePath(prefs.MavenRepo, defaults.repository))
				}
			}
			for _, tool := range []string{"Gradle", "Go"} {
				target := runtime.target(targets, tool)
				if slices.Contains(targets, target) {
					path, _ := target.executable(ideJavaSettings{})
					add(tool, path)
				}
			}
			if pythonRoot != "" && kind&ideProjectPython != 0 {
				prefs, _ := configuredPython(data, pythonRoot)
				python, _, _ := prefs.interpreter(pythonRoot)
				add("Python 解释器", python)
			}
			if kind&ideProjectFrontend != 0 || frontendLanguageID(runtime.file) != "" {
				target := runtime.target(targets, ideNodeTool)
				directory := target.directory
				if directory == "" {
					directory = filepath.Dir(runtime.file)
				}
				root := firstRuntimePath(runtime.root, directory)
				add("Node.js", runtimeExecutable(toolName("node.exe")))
				if manifest, err := readIDENodePackage(directory); err == nil {
					manager := ideNodePackageManager(directory, root, manifest)
					path, _ := ideNodePackageExecutable(manager)
					add(manager, path)
				}
			}
			tools := readIDERuntimeToolPaths(data, runtime.root)
			for index := range paths {
				paths[index].path = firstRuntimePath(tools[paths[index].label], paths[index].path)
			}
			return paths, ctx.Err()
		})}
}

func firstRuntimePath(value, fallback string) string {
	if value != "" {
		return value
	}
	return fallback
}

func (m *editorApp) ideRuntimeEnvironmentDialog(c ui.C) {
	d := m.ide.runtime
	if d == nil {
		return
	}
	if d.request != nil {
		ui.Effect(c.Part("detect"), d.request, 0)
		if paths, _, done := d.request.Take(); done {
			d.paths, d.request = paths, nil
			d.fields = make([]ui.Field, len(paths))
			for index, item := range paths {
				d.fields[index].SetText(item.path)
			}
		}
	}
	dismiss := func() { m.ide.runtime = nil }
	if ui.ModalWith(c, &d.open, uiText("运行环境"), ui.ModalSpec{Width: 660}, func() {
		if d.request != nil {
			ui.Text(c.Part("loading"), uiText("正在检测运行环境…")).Muted()
			return
		}
		if len(d.paths) == 0 {
			ui.Text(c.Part("empty"), uiText("当前项目无需配置运行工具。")).Muted()
			return
		}
		height := min(float32(len(d.paths))*66, min(430, max(140, c.Bounds().Height-155)))
		ui.Scroll(c.Part("paths")).FillWidth().Height(height).Scrollbars().Children(func() {
			ui.Column(c).FillWidth().Gap(8).PadRight(8).Children(func() {
				for index, item := range d.paths {
					m.ideRuntimeEditablePath(c.KeyInt(index), d, item.label, &d.fields[index])
				}
			})
		})
		if d.problem != "" {
			ui.Wrap(c.Part("problem"), d.problem).FillWidth().FontSize(12).Color(m.theme.Danger)
		}
	}, func() {
		canSave := len(d.paths) != 0
		closeLabel := "关闭"
		if canSave {
			closeLabel = "取消"
		}
		if ui.Button(c.Part("close"), uiText(closeLabel)).Ghost().Clicked() {
			c.After(dismiss)
		}
		if canSave && ui.Button(c.Part("save"), uiText("保存配置")).Disabled(d.request != nil).Clicked() {
			c.After(func() {
				if err := m.saveIDERuntimeEnvironment(d); err != nil {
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

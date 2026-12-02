package editor

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/vivaui/viva/ui"
)

type ideRuntimeChoices struct {
	paths     []string
	automatic string
}

type ideRuntimePicker struct {
	request *ui.EffectState[ideRuntimeChoices, int]
	paths   []string
	open    bool
}

func newIDERuntimePicker(kind, project string) ideRuntimePicker {
	return ideRuntimePicker{request: ui.NewEffect[ideRuntimeChoices, int](func(ctx context.Context) (ideRuntimeChoices, error) {
		var automatic string
		switch kind {
		case "JDK":
			automatic = ideProjectJDKPath(defaultProjectJavaPath())
		case "Python":
			automatic, _, _ = (idePythonSettings{}).interpreter(project)
		}
		return ideRuntimeChoices{paths: detectIDERuntimePaths(ctx, kind, project, automatic), automatic: automatic}, ctx.Err()
	})}
}

func (picker *ideRuntimePicker) update(c ui.C, field *ideAutomaticPath) {
	if picker.request == nil {
		return
	}
	ui.Effect(c, picker.request, 0)
	if choices, _, ready := picker.request.Take(); ready {
		picker.paths, picker.request = choices.paths, nil
		if field != nil {
			field.setDefault(choices.automatic)
		}
	}
}

func (picker *ideRuntimePicker) menu(c ui.C, field *ideAutomaticPath) {
	label := uiText("检测到的环境")
	button := ui.Button(c.Part("detected-environments"), label).Icon(chevronDownIcon).IconOnly().Secondary().Size(32, 30).
		Disabled(picker.request != nil && len(picker.paths) == 0 && field.automatic == "")
	if button.Clicked() {
		picker.open = !picker.open
	}
	ui.Menu(c.Part("runtime-menu"), button, &picker.open, func(menu *ui.MenuItems) {
		menu.RowHeight(28)
		menu.WidthRange(320, 615)
		if menu.Item(uiText("自动选择")).Checked(field.override() == "").Clicked() {
			c.After(func() {
				field.configured = ""
				field.SetText(field.automatic)
			})
		}
		paths := picker.paths
		if field.automatic != "" && !slices.Contains(paths, field.automatic) {
			paths = append([]string{field.automatic}, paths...)
		}
		if len(paths) == 0 {
			menu.Item(uiText("未检测到其他环境")).Disabled(true)
		} else {
			menu.Separator()
		}
		for _, path := range paths {
			if menu.Item(path).Checked(strings.EqualFold(field.override(), path)).Clicked() {
				c.After(func() {
					field.SetText(path)
					// Explicitly choosing the current default keeps that installation fixed.
					field.configured = path
				})
			}
		}
	})
}

func detectIDERuntimePaths(ctx context.Context, kind, project, automatic string) []string {
	paths := make([]string, 0, 8)
	seen := map[string]bool{}
	add := func(path string) {
		if len(paths) >= 24 || ctx.Err() != nil || !filepath.IsAbs(path) || strings.HasPrefix(filepath.VolumeName(path), `\\`) {
			return
		}
		path = filepath.Clean(path)
		binary := path
		if kind == "JDK" {
			path = ideProjectJDKPath(path)
			binary = filepath.Join(path, "bin", toolName("javac.exe"))
		}
		if kind == "Maven" {
			path = mavenInstallPath(path)
		}
		lower := strings.ToLower(filepath.ToSlash(path))
		if seen[lower] || kind == "Python" && strings.Contains(lower, "/microsoft/windowsapps/") {
			return
		}
		if info, err := os.Stat(binary); err != nil || !info.Mode().IsRegular() {
			return
		}
		seen[lower] = true
		paths = append(paths, path)
	}
	add(automatic)
	home, _ := os.UserHomeDir()
	local := os.Getenv("LOCALAPPDATA")
	var filename string
	var patterns []string
	switch kind {
	case "JDK":
		filename = toolName("java.exe")
		for _, name := range []string{"JAVA_HOME", "JDK_HOME"} {
			add(cleanRuntimeEnv(os.Getenv(name)))
		}
		for _, item := range os.Environ() {
			name, value, _ := strings.Cut(item, "=")
			if strings.HasPrefix(strings.ToUpper(name), "JAVA_HOME_") {
				add(cleanRuntimeEnv(value))
			}
		}
		patterns = []string{filepath.Join(home, ".jdks", "*"), filepath.Join(local, "Programs", "Java", "*")}
	case "Maven":
		filename = toolName("mvn.cmd")
		for _, name := range []string{"MAVEN_HOME", "M2_HOME"} {
			add(filepath.Join(cleanRuntimeEnv(os.Getenv(name)), "bin", filename))
		}
		for folder := project; folder != "" && ctx.Err() == nil; {
			add(filepath.Join(folder, toolName("mvnw.cmd")))
			parent := filepath.Dir(folder)
			if parent == folder {
				break
			}
			folder = parent
		}
	case "Python":
		filename = toolName("python.exe")
		for _, name := range []string{"VIRTUAL_ENV", "CONDA_PREFIX"} {
			folder := cleanRuntimeEnv(os.Getenv(name))
			add(filepath.Join(folder, pythonEnvironmentBin(), filename))
			add(filepath.Join(folder, filename))
		}
		for _, folder := range []string{".venv", "venv", "env"} {
			add(filepath.Join(project, folder, pythonEnvironmentBin(), filename))
		}
		if entries, err := os.ReadDir(project); err == nil {
			for _, entry := range entries {
				if ctx.Err() != nil || len(paths) >= 24 {
					break
				}
				if entry.IsDir() {
					folder := filepath.Join(project, entry.Name())
					if info, err := os.Stat(filepath.Join(folder, "pyvenv.cfg")); err == nil && info.Mode().IsRegular() {
						add(filepath.Join(folder, pythonEnvironmentBin(), filename))
					}
				}
			}
		}
		for _, folder := range []string{"Miniconda3", "Anaconda3", "miniforge3"} {
			add(filepath.Join(home, folder, filename))
			patterns = append(patterns, filepath.Join(home, folder, "envs", "*", filename))
		}
		patterns = append(patterns, filepath.Join(local, "Programs", "Python", "*", filename), filepath.Join(home, ".conda", "envs", "*", filename))
	default:
		return nil
	}
	for _, directory := range filepath.SplitList(os.Getenv("PATH")) {
		add(filepath.Join(cleanRuntimeEnv(directory), filename))
	}
	for _, path := range registeredIDERuntimes(kind) {
		add(path)
	}
	installDirs := []string{os.Getenv("ProgramFiles"), os.Getenv("ProgramFiles(x86)"), filepath.Join(local, "Programs")}
	for _, volume := range fixedRuntimeVolumes() {
		installDirs = append(installDirs, volume, filepath.Join(volume, "software"), filepath.Join(volume, "tools"))
	}
	for _, base := range installDirs {
		switch kind {
		case "JDK":
			for _, vendor := range []string{"Java", "Microsoft", "Eclipse Adoptium", "Amazon Corretto", "Azul", "BellSoft", "JDK"} {
				patterns = append(patterns, filepath.Join(base, vendor, "*"))
			}
			for _, pattern := range []string{"jdk*", "zulu*", "openjdk*", "graalvm*"} {
				patterns = append(patterns, filepath.Join(base, pattern))
			}
		case "Maven":
			for _, folder := range []string{"", "Maven", "Apache", "Apache Maven"} {
				patterns = append(patterns, filepath.Join(base, folder, "apache-maven*", "bin", filename))
			}
			patterns = append(patterns, filepath.Join(base, "Maven", "bin", filename))
		case "Python":
			patterns = append(patterns, filepath.Join(base, "Python*", filename))
		}
	}
	scoop := firstRuntimePath(os.Getenv("SCOOP"), filepath.Join(home, "scoop"))
	switch kind {
	case "JDK":
		patterns = append(patterns, filepath.Join(scoop, "apps", "*jdk*", "current"))
	case "Maven":
		add(filepath.Join(scoop, "apps", "maven", "current", "bin", filename))
		patterns = append(patterns, filepath.Join(os.Getenv("ChocolateyInstall"), "lib", "maven", "tools", "apache-maven*", "bin", filename))
	case "Python":
		patterns = append(patterns, filepath.Join(scoop, "apps", "python*", "current", filename))
	}
	for _, pattern := range patterns {
		if ctx.Err() != nil || len(paths) >= 24 {
			break
		}
		if !filepath.IsAbs(pattern) {
			continue
		}
		matches, _ := filepath.Glob(pattern)
		for _, path := range matches {
			add(path)
		}
	}
	return paths
}

func cleanRuntimeEnv(path string) string {
	return strings.Trim(strings.TrimSpace(path), "\x22")
}

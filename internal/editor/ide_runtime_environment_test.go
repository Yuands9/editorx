package editor

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
)

func TestIDEMixedProjectToolMenusKeepWorkspace(t *testing.T) {
	root := t.TempDir()
	for name, source := range map[string]string{"pom.xml": "<project/>", "package.json": "{}", "pyproject.toml": "[project]"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(source), 0600); err != nil {
			t.Fatal(err)
		}
	}
	m := newIDEEditorApp()
	m.dataDirectory = t.TempDir()
	m.addProjects(root)
	s := openTestSession(t, m)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(s.Resize(900, 650))
	check(s.WaitFor(func(app.Snapshot) bool {
		return m.ide.projectType.request == nil && m.ide.projectType.found == ideProjectJava|ideProjectPython|ideProjectFrontend|ideProjectBuild|ideProjectMaven
	}, 5*time.Second))
	if s.HasText("打开本地项目或克隆 Git 仓库。") {
		t.Fatal("an opened project still displayed the startup actions")
	}
	mainMenu, err := s.Locate("button:主菜单")
	check(err)
	projectTool, err := s.Locate("button:项目工具窗口")
	check(err)
	if mainMenu.Bounds.Y+mainMenu.Bounds.Height >= projectTool.Bounds.Y {
		t.Fatal("the left toolbar still reached into the header")
	}
	for _, hit := range s.Snapshot().Hits {
		if hit.Label == "代码" || hit.Label == "构建" {
			t.Fatalf("%s is still in the top toolbar", hit.Label)
		}
	}
	check(s.ClickLabel("button:主菜单"))
	check(s.ClickLabel("menuitem:代码"))
	for _, language := range []string{"Java", "Python", "前端"} {
		_, err := s.Locate("menuitem:" + language)
		check(err)
	}
	check(s.ClickLabel("menuitem:Java"))
	check(s.ClickLabel("menuitem:JDK 设置"))
	if _, err := s.Locate("textfield:项目 JDK"); err != nil {
		t.Fatal("Java menu did not open JDK settings", err)
	}
	check(s.Keys("Escape"))
	check(s.ClickLabel("button:设置"))
	check(s.ClickLabel("button:项目与构建"))
	check(s.ClickLabel("button:配置 Maven"))
	check(s.WaitFor(func(app.Snapshot) bool {
		config := m.ide.mavenConfig
		return config != nil && config.request == nil
	}, 5*time.Second))
	if _, err := s.Locate("textfield:Maven 安装目录"); err != nil {
		t.Fatal("Java settings did not directly display Maven paths", err)
	}
	if config := m.ide.mavenConfig; config.maven.Text() != config.maven.automatic || config.maven.override() != "" ||
		config.mavenSettings.Text() != config.mavenSettings.automatic || config.mavenSettings.override() != "" ||
		config.mavenRepo.Text() != config.mavenRepo.automatic || config.mavenRepo.override() != "" {
		t.Fatal("detected paths are not populated as selectable automatic values")
	}
	config := m.ide.mavenConfig
	for _, selector := range []string{"textfield:项目 JDK", "textfield:构建 Profiles", "checkbox:Maven 离线", "checkbox:跳过测试",
		"textfield:Maven 全局设置", "textfield:当前 Maven 模块"} {
		if _, err := s.Locate(selector); err == nil {
			t.Fatalf("the Maven dialog still displays %s", selector)
		}
	}
	check(s.ClickLabel("textfield:Maven 安装目录"))
	check(s.Keys("cmd+a"))
	selection := config.maven.GetEditor().Selection()
	if selection.Start != 0 || selection.End != config.maven.GetEditor().RuneCount() {
		t.Fatal("the default Maven path is not selectable")
	}
	if preview := os.Getenv("VIVA_PREVIEW_DIR"); preview != "" {
		check(s.Screenshot(filepath.Join(preview, "maven-settings.png")))
	}
	check(s.Keys("Escape"))
	check(s.ClickLabel("button:关闭设置页"))
	check(s.ClickLabel("button:运行"))
	for _, action := range []string{"Python 运行", "浏览器调试", "运行项目脚本…"} {
		_, err := s.Locate("menuitem:" + action)
		check(err)
	}
	check(s.ClickLabel("menuitem:运行环境…"))
	check(s.WaitFor(func(app.Snapshot) bool {
		return m.ide.runtime != nil && m.ide.runtime.request == nil
	}, 5*time.Second))
	labels := make([]string, 0, len(m.ide.runtime.paths))
	for _, item := range m.ide.runtime.paths {
		labels = append(labels, item.label)
	}
	if !slices.Equal(labels, []string{"项目 JDK", "Maven 安装目录", "Maven settings.xml", "Maven 本地仓库", "Python 解释器", "Node.js", "npm"}) {
		t.Fatalf("the runtime form displays unexpected fields: %v", labels)
	}
	if !slices.Contains(m.ide.runtime.paths, ideRuntimePath{"Node.js", runtimeExecutable(toolName("node.exe"))}) ||
		m.ide.java.cancel != nil || m.ide.frontend.cancel != nil || m.ide.python.cancel != nil {
		t.Fatal("environment overview did not show Node.js or started tools")
	}
	if preview := os.Getenv("VIVA_PREVIEW_DIR"); preview != "" {
		check(s.Screenshot(filepath.Join(preview, "runtime-environment-compact.png")))
	}
	check(s.Keys("Escape"))
	if m.ide.runtime != nil || m.currentToolbarProject() != root || !m.showFiles {
		t.Fatal("closing environment overview changed the workspace")
	}
}

func TestIDEMavenProfilesFromSettings(t *testing.T) {
	root := t.TempDir()
	home, project, install := filepath.Join(root, "home"), filepath.Join(root, "project"), filepath.Join(root, "maven")
	repository := filepath.Join(root, "custom repository")
	program := filepath.Join(install, "bin", toolName("mvn.cmd"))
	t.Setenv("USERPROFILE", home)
	t.Setenv("HOME", home)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	for path, content := range map[string]string{
		program: "@echo off",
		filepath.Join(install, "conf", "settings.xml"): "<settings><localRepository>" + repository + "</localRepository>" +
			"<profiles><profile><id>localRepository</id></profile></profiles>" +
			"<activeProfiles><activeProfile>localRepository</activeProfile></activeProfiles></settings>",
		filepath.Join(home, ".m2", "settings.xml"): "<settings><profiles><profile><id>user</id></profile></profiles></settings>",
		filepath.Join(project, "pom.xml"): "<project><artifactId>project</artifactId><profiles><profile>" +
			"<id>test</id><activation><activeByDefault>true</activeByDefault></activation></profile></profiles></project>",
	} {
		check(os.MkdirAll(filepath.Dir(path), 0700))
		check(os.WriteFile(path, []byte(content), 0600))
	}
	m := newIDEEditorApp()
	m.dataDirectory = t.TempDir()
	check((ideJavaSettings{Maven: program, ProjectJDK: root}).save(m.dataDirectory))
	m.addProjects(project)
	s := openTestSession(t, m)
	check(s.WaitFor(func(app.Snapshot) bool { return m.ideToolAvailable(ideMaven) }, 5*time.Second))
	check(s.ClickLabel("button:Maven"))
	check(s.WaitFor(func(app.Snapshot) bool {
		return m.ide.maven.runtimeProfiles.names["localRepository"]
	}, 5*time.Second))
	check(s.ClickLabel("button:配置档"))
	profile, err := s.Locate("checkbox:localRepository")
	check(err)
	group, err := s.Locate("button:配置档")
	check(err)
	if profile.Bounds.X <= group.Bounds.X || !m.mavenProfileActive("localRepository") ||
		!m.mavenProfileActive("test") || m.mavenProfileActive("user") {
		t.Fatal("external profiles or their indentation are incorrect")
	}
	if preview := os.Getenv("VIVA_PREVIEW_DIR"); preview != "" {
		check(s.Screenshot(filepath.Join(preview, "maven-profiles.png")))
	}
	check(s.ClickLabel("checkbox:localRepository"))
	if prefs := m.mavenBuildPreferences(m.ide.maven.selected, ideJavaSettings{}); prefs.mavenProfiles != "!localRepository" {
		t.Fatalf("deactivating settings.xml profile did not override Maven: %q", prefs.mavenProfiles)
	}
	check(s.ClickLabel("button:Maven 设置"))
	check(s.WaitFor(func(app.Snapshot) bool {
		return m.ide.mavenConfig != nil && m.ide.mavenConfig.request == nil
	}, 5*time.Second))
	config := m.ide.mavenConfig
	if defaults := resolveIDEJavaDefaults(m.ide.maven.selected, program, ""); defaults.repository != repository {
		t.Fatalf("the repository from Maven global settings was ignored: %q", defaults.repository)
	}
	installationSettings := filepath.Join(install, "conf", "settings.xml")
	if config.mavenSettings.Text() != installationSettings || config.mavenSettings.override() != "" || config.mavenRepo.Text() != repository {
		t.Fatal("the installed settings.xml and its repository were not shown automatically")
	}
	customSettings := filepath.Join(home, ".m2", "custom-settings.xml")
	check(os.WriteFile(customSettings, []byte("<settings/>"), 0600))
	config.mavenSettings.SetText(customSettings)
	check(s.Frame())
	check(s.WaitFor(func(app.Snapshot) bool { return config.request == nil }, 5*time.Second))
	check(s.ClickLabel("button:保存配置"))
	saved, err := readIDEJavaSettings(m.dataDirectory)
	check(err)
	if saved.ProjectJDK != root || saved.MavenSettings != customSettings || saved.Maven != program {
		t.Fatalf("Maven settings modified the JDK or pinned an automatic path: %+v", saved)
	}
}

func TestIDEMavenSettingsFollowInstallationAndPreserveOverrides(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(root, "home")
	firstInstall, secondInstall := filepath.Join(root, "Maven A"), filepath.Join(root, "Maven B")
	firstProgram := filepath.Join(firstInstall, "bin", toolName("mvn.cmd"))
	secondProgram := filepath.Join(secondInstall, "bin", toolName("mvn.cmd"))
	firstSettings := filepath.Join(firstInstall, "conf", "settings.xml")
	secondSettings := filepath.Join(secondInstall, "conf", "settings.xml")
	firstRepo, secondRepo := filepath.Join(root, "cache A"), filepath.Join(secondInstall, "cache B")
	userSettings := filepath.Join(home, ".m2", "settings.xml")
	customSettings := filepath.Join(root, "custom-settings.xml")
	customRepo, manualRepo := filepath.Join(root, "cache XML"), filepath.Join(root, "manual cache")
	t.Setenv("USERPROFILE", home)
	t.Setenv("HOME", home)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	write := func(path, content string) {
		t.Helper()
		check(os.MkdirAll(filepath.Dir(path), 0700))
		check(os.WriteFile(path, []byte(content), 0600))
	}
	repositorySettings := func(repository string) string {
		return "<settings><localRepository>" + repository + "</localRepository></settings>"
	}
	write(firstProgram, "@echo off")
	write(secondProgram, "@echo off")
	write(firstSettings, repositorySettings(firstRepo))
	write(secondSettings, repositorySettings("${maven.home}/cache B"))
	write(userSettings, "<settings/>")
	write(customSettings, repositorySettings(customRepo))
	project := filepath.Join(root, "project")
	write(filepath.Join(project, "pom.xml"), "<project/>")
	m := newIDEEditorApp()
	m.dataDirectory = t.TempDir()
	check((ideJavaSettings{Maven: firstProgram}).save(m.dataDirectory))
	m.addProjects(project)
	s := openTestSession(t, m)
	check(s.Resize(1000, 680))
	m.openIDEMavenSettings()
	waitPaths := func(settings, repository string) {
		t.Helper()
		check(s.Frame())
		check(s.WaitFor(func(app.Snapshot) bool {
			config := m.ide.mavenConfig
			return config != nil && config.request == nil && config.mavenSettings.Text() == settings && config.mavenRepo.Text() == repository
		}, 5*time.Second))
	}
	waitPaths(firstSettings, firstRepo)
	config := m.ide.mavenConfig
	config.maven.SetText(secondInstall)
	waitPaths(secondSettings, secondRepo)
	check(s.ClickLabel("button:保存配置"))
	saved, err := readIDEJavaSettings(m.dataDirectory)
	check(err)
	if saved.Maven != secondProgram || saved.MavenSettings != "" || saved.MavenRepo != "" || len(saved.mavenArguments()) != 0 {
		t.Fatalf("automatic paths unexpectedly became manual Maven options: %+v", saved)
	}
	if def := resolveIDEJavaDefaults(ideBuildTarget{project, "Maven"}, saved.Maven, ""); def.settings != secondSettings || def.repository != secondRepo {
		t.Fatalf("reopening settings would resolve different paths: %+v", def)
	}
	m.openIDEMavenSettings()
	waitPaths(secondSettings, secondRepo)
	config = m.ide.mavenConfig
	config.mavenSettings.SetText(customSettings)
	waitPaths(customSettings, customRepo)
	config.mavenRepo.SetText(manualRepo)
	config.maven.SetText(firstInstall)
	waitPaths(customSettings, manualRepo)
	check(s.ClickLabel("button:保存配置"))
	saved, err = readIDEJavaSettings(m.dataDirectory)
	check(err)
	if saved.Maven != firstProgram || saved.MavenSettings != customSettings || saved.MavenRepo != manualRepo ||
		!slices.Equal(saved.mavenArguments(), []string{"-s", customSettings, "-Dmaven.repo.local=" + manualRepo}) ||
		newMavenLocalReader(ideBuildTarget{project, "Maven"}, saved).repository != manualRepo {
		t.Fatalf("the overrides were lost or inconsistent with the build and dependency reader: %+v", saved)
	}
	if preview := os.Getenv("VIVA_PREVIEW_DIR"); preview != "" {
		m.openIDEMavenSettings()
		waitPaths(customSettings, manualRepo)
		check(s.Screenshot(filepath.Join(preview, "maven-settings-repository.png")))
		check(s.Keys("Escape"))
	}
	write(userSettings, repositorySettings(customRepo))
	if def := resolveIDEJavaDefaults(ideBuildTarget{project, "Maven"}, firstProgram, ""); def.settings != firstSettings || def.repository != customRepo {
		t.Fatalf("the user settings repository did not override the installation's repository: %+v", def)
	}
	m.openIDEMavenSettings()
	waitPaths(customSettings, manualRepo)
	m.ide.mavenConfig.mavenSettings.SetText("")
	m.ide.mavenConfig.mavenRepo.SetText("")
	waitPaths(firstSettings, customRepo)
	check(s.ClickLabel("button:保存配置"))
	saved, err = readIDEJavaSettings(m.dataDirectory)
	check(err)
	if saved.MavenSettings != "" || saved.MavenRepo != "" {
		t.Fatalf("clearing the manual path did not restore automatic detection: %+v", saved)
	}
}

func TestIDEJavaDefaultsMatchBuildAndMavenSettings(t *testing.T) {
	root := t.TempDir()
	jdk, home := filepath.Join(root, "jdk"), filepath.Join(root, "home")
	project := filepath.Join(root, "project")
	module := filepath.Join(project, "example")
	wrapper := filepath.Join(module, toolName("mvnw.cmd"))
	userSettings := filepath.Join(home, ".m2", "settings.xml")
	localRepo := filepath.Join(home, "development repo")
	t.Setenv("JAVA_HOME", jdk)
	t.Setenv("USERPROFILE", home)
	t.Setenv("HOME", home)
	for path, content := range map[string]string{
		filepath.Join(jdk, "bin", toolName("java.exe")): "", wrapper: "@echo off",
		filepath.Join(module, "pom.xml"): "<project/>",
		userSettings:                     `<settings><localRepository>${user.home}/development repo</localRepository></settings>`,
	} {
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	var legacy ideJavaSettings
	if err := json.Unmarshal([]byte(`{"mavenRepository":"deprecated","mavenProfiles":"deprecated","mavenOffline":true,"skipTests":true}`), &legacy); err != nil {
		t.Fatal(err)
	}
	if args := legacy.mavenArguments(); !slices.Equal(args, []string{"-Dmaven.repo.local=deprecated"}) {
		t.Fatalf("the saved repository was lost or obsolete overrides are still passed to Maven: %v", args)
	}
	target := ideBuildTarget{module, "Maven"}
	defaults := resolveIDEJavaDefaults(target, "", "")
	if defaults.maven != wrapper || defaultProjectJavaPath() != filepath.Join(jdk, "bin", toolName("java.exe")) ||
		filepath.Clean(defaults.repository) != localRepo || defaults.settings != userSettings {
		t.Fatalf("incorrect paths: %+v", defaults)
	}
	command, err := target.command(context.Background(), "package", ideJavaSettings{})
	if err != nil || command.Path != defaults.maven && !slices.Contains(command.Env, "EDITORX_BUILD_EXE="+defaults.maven) {
		t.Fatalf("build and settings selected different tools: %v", err)
	}
	config := filepath.Join(project, ".mvn")
	if err := os.Mkdir(config, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(config, "maven.config"), []byte("--settings\ncustom-settings.xml\n-Dmaven.repo.local=overridden repo\n"), 0600); err != nil {
		t.Fatal(err)
	}
	defaults = resolveIDEJavaDefaults(target, "", "")
	if defaults.settings != filepath.Join(module, "custom-settings.xml") || defaults.repository != filepath.Join(module, "overridden repo") {
		t.Fatalf("project Maven arguments were ignored: %+v", defaults)
	}
}

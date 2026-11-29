package editor

import (
	"context"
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
		return config != nil && config.ready && config.defaults.directory == root
	}, 5*time.Second))
	if _, err := s.Locate("textfield:Maven 程序"); err != nil {
		t.Fatal("Java settings did not directly display Maven paths", err)
	}
	if config := m.ide.mavenConfig; config.maven.Text() != config.defaults.maven || config.maven.override() != "" ||
		config.mavenSettings.Text() != config.defaults.settings || config.mavenRepo.Text() != config.defaults.repository {
		t.Fatal("detected paths are not populated as selectable automatic values")
	}
	config := m.ide.mavenConfig
	if _, err := s.Locate("textfield:项目 JDK"); err == nil {
		t.Fatal("the Maven dialog still includes JDK settings")
	}
	check(s.ClickLabel("textfield:Maven 程序"))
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
	if !slices.Contains(m.ide.runtime.paths, ideRuntimePath{"Node.js", runtimeExecutable("node.exe")}) ||
		m.ide.java.cancel != nil || m.ide.frontend.cancel != nil || m.ide.python.cancel != nil {
		t.Fatal("environment overview did not show Node.js or started tools")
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
	program := filepath.Join(install, "bin", "mvn.cmd")
	t.Setenv("USERPROFILE", home)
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
	if prefs := m.mavenBuildPreferences(m.ide.maven.selected, ideJavaSettings{}); prefs.MavenProfiles != "!localRepository" {
		t.Fatalf("deactivating settings.xml profile did not override Maven: %q", prefs.MavenProfiles)
	}
	check(s.ClickLabel("button:Maven 设置"))
	check(s.WaitFor(func(app.Snapshot) bool {
		return m.ide.mavenConfig != nil && m.ide.mavenConfig.ready
	}, 5*time.Second))
	config := m.ide.mavenConfig
	if config.mavenRepo.Text() != repository || config.mavenRepo.override() != "" {
		t.Fatalf("global settings repository is not visible: %q", config.mavenRepo.Text())
	}
	config.profiles.SetText("test")
	check(s.ClickLabel("button:保存配置"))
	saved, err := readIDEJavaSettings(m.dataDirectory)
	check(err)
	if saved.ProjectJDK != root || saved.MavenProfiles != "test" || saved.MavenRepo != "" {
		t.Fatalf("Maven settings modified the JDK or pinned an automatic path: %+v", saved)
	}
}

func TestIDEJavaDefaultsMatchBuildAndMavenSettings(t *testing.T) {
	root := t.TempDir()
	jdk, home := filepath.Join(root, "jdk"), filepath.Join(root, "home")
	project := filepath.Join(root, "project")
	module := filepath.Join(project, "example")
	wrapper := filepath.Join(module, "mvnw.cmd")
	userSettings := filepath.Join(home, ".m2", "settings.xml")
	localRepo := filepath.Join(home, "development repo")
	t.Setenv("JAVA_HOME", jdk)
	t.Setenv("USERPROFILE", home)
	for path, content := range map[string]string{
		filepath.Join(jdk, "bin", "java.exe"): "", wrapper: "@echo off",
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
	target := ideBuildTarget{module, "Maven"}
	defaults := resolveIDEJavaDefaults(target, "", "")
	if defaults.maven != wrapper || defaults.projectJDK != filepath.Join(jdk, "bin", "java.exe") ||
		filepath.Clean(defaults.repository) != localRepo || defaults.settings != userSettings {
		t.Fatalf("incorrect paths: %+v", defaults)
	}
	command, err := target.command(context.Background(), "package", ideJavaSettings{})
	if err != nil || !slices.Contains(command.Env, "EDITORX_BUILD_EXE="+defaults.maven) {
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

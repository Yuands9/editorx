package editor

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/vivaui/viva/gfx"
)

func TestSettingsModesRemainIndependent(t *testing.T) {
	dir := t.TempDir()
	store, err := openSessionStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	preferences, err := readApplicationPreferences(dir)
	if err != nil {
		t.Fatal(err)
	}
	desktop := &editorDesktop{store: store, preferences: preferences}
	editor, ide := newEditorApp(), newIDEEditorApp()
	for _, window := range []*editorApp{editor, ide} {
		store.attach(window)
		desktop.configureWindow(window)
	}
	editorSession := openTestSession(t, editor)
	ideSession := openTestSession(t, ide)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	editor.showSettings(settingsAppearance)
	ide.showSettings(settingsAppearance)
	check(ideSession.Frame())
	check(ideSession.ClickLabel("combobox:界面语言"))
	check(ideSession.ClickLabel("option:English"))
	check(editorSession.Frame())
	if editor.menuLanguage != menuChinese || ide.menuLanguage != menuEnglish {
		t.Fatal("one mode changed the other's display language")
	}
	if _, err := ideSession.Locate("combobox:Interface Language"); err != nil {
		t.Fatal(err)
	}
	if _, err := editorSession.Locate("combobox:界面语言"); err != nil {
		t.Fatal(err)
	}
	if _, shown := ideSession.AccessByRole(gfx.RoleButton, "Keymap"); !shown {
		t.Fatal("IDE did not use the English Keymap name")
	}
	if _, shown := editorSession.AccessByRole(gfx.RoleButton, "项目与构建"); shown {
		t.Fatal("IDE project settings leaked into the text editor")
	}

	editor.appSettings.draft.Sidebar.Position = "top"
	editor.saveApplicationSettings()
	ide.appSettings.draft.ProjectWindow = "current"
	ide.appSettings.draft.Sidebar.Position = "bottom"
	ide.saveApplicationSettings()
	check(ide.saveIDEToolPreferences(&ideJavaSettings{ProjectJDK: filepath.Join(dir, "jdk")}, map[string]idePythonSettings{
		dir: {Interpreter: ".venv/Scripts/python.exe"},
	}))
	ide.showSettings(settingsAbout)
	check(ideSession.Frame())

	path := filepath.Join(dir, "ide-backup.json")
	check(ideSession.ClickLabel("combobox:Import and Export Scope"))
	check(ideSession.ClickLabel("option:EditorX IDE"))
	check(ideSession.Driver().QueueSaveFile(path, nil))
	check(ideSession.ClickLabel("button:Export settings"))
	data, err := os.ReadFile(path)
	check(err)
	backup, scope, err := decodeSettingsExport(data)
	check(err)
	if scope != settingsIDEMode || backup.MenuLanguage != "" || backup.IDE.MenuLanguage != menuEnglish ||
		backup.ideTools().Java.ProjectJDK == "" || len(backup.ideTools().Python) != 1 {
		t.Fatalf("IDE-only backup contains the wrong settings: %#v", backup)
	}

	check(ideSession.ClickLabel("button:Restore default settings"))
	check(ideSession.ClickLabel("button:Confirm reset"))
	saved, err := readApplicationPreferences(dir)
	check(err)
	if saved.MenuLanguage != menuChinese || saved.Sidebar.Position != "top" || saved.IDE.MenuLanguage != menuChinese ||
		saved.IDE.Sidebar.Position != "right" || saved.IDE.ProjectWindow != "" || saved.ideTools().Java.ProjectJDK != "" || len(saved.ideTools().Python) != 0 {
		t.Fatalf("IDE reset did not restore only the IDE: %#v", saved)
	}

	editor.showSettings(settingsAbout)
	check(editorSession.Frame())
	check(editorSession.ClickLabel("combobox:导入与导出范围"))
	check(editorSession.ClickLabel("option:EditorX"))
	check(editorSession.Driver().QueueOpenFiles([]string{path}, nil))
	check(editorSession.ClickLabel("button:导入配置"))
	if editor.appSettings.importPreferences != nil || editor.appSettings.problem == "" {
		t.Fatal("IDE-only backup accepted for the text editor")
	}
	check(editorSession.ClickLabel("combobox:导入与导出范围"))
	check(editorSession.ClickLabel("option:EditorX IDE"))
	check(editorSession.Driver().QueueOpenFiles([]string{path}, nil))
	check(editorSession.ClickLabel("button:导入配置"))
	check(editorSession.ClickLabel("button:确认导入"))
	saved, err = readApplicationPreferences(dir)
	check(err)
	if saved.Sidebar.Position != "top" || saved.IDE.Sidebar.Position != "bottom" || saved.IDE.MenuLanguage != menuEnglish ||
		saved.IDE.ProjectWindow != "current" || saved.ideTools().Java.ProjectJDK != backup.ideTools().Java.ProjectJDK {
		t.Fatalf("scoped import overwrote another mode or lost IDE settings: %#v", saved)
	}
}

func TestSettingsLegacyExportMigratesBothModes(t *testing.T) {
	legacy := []byte(`{"format":"EditorX settings","version":1,"preferences":{"menuLanguage":"en","sidebar":{"position":"top"}}}`)
	preferences, scope, err := decodeSettingsExport(legacy)
	if err != nil || scope != settingsBothModes || preferences.MenuLanguage != menuEnglish || preferences.IDE == nil ||
		preferences.IDE.MenuLanguage != menuEnglish || preferences.IDE.Sidebar.Position != "top" {
		t.Fatalf("legacy preferences did not migrate: %#v, %s, %v", preferences, scope, err)
	}
}

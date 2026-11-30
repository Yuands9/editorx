package editor

import (
	"os"
	"path/filepath"
	"testing"
)

func TestTodoXDownloadEntry(t *testing.T) {
	for _, ide := range []bool{false, true} {
		name := "EditorX"
		if ide {
			name = "EditorX IDE"
		}
		t.Run(name, func(t *testing.T) {
			m := newEditorApp()
			if ide {
				m = newIDEEditorApp()
			}
			m.menuLanguage, m.dataDirectory = menuChinese, t.TempDir()
			m.setLightMode(false)
			m.showSettings(settingsAppearance)
			session := openTestSession(t, m)
			check := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			check(session.Resize(1120, 720))
			about, err := session.Locate("button:关于")
			check(err)
			other, err := session.Locate("button:其他")
			check(err)
			if other.Bounds.Y <= about.Bounds.Y {
				t.Fatal("Other should be below About")
			}
			check(session.ClickLabel("button:其他"))
			check(session.Frame())
			if !session.HasText("TodoX") {
				t.Fatal("Other did not show TodoX")
			}
			m.appSettings.query.SetText("TodoX")
			check(session.Frame())
			check(session.ClickLabel("button:打开 其他"))
			check(session.Frame())
			if m.appSettings.section != settingsOther || !session.HasText("TodoX") || session.HasText("同系列应用") {
				t.Fatal("TodoX is not visible from Other or settings search")
			}
			if _, err := session.Locate("button:TodoX"); err == nil {
				t.Fatal("TodoX sidebar button should be off by default")
			}
			if _, err := session.Locate("button:打开"); err != nil {
				t.Fatal("TodoX is missing its Open button", err)
			}
			for label, expected := range map[string]string{"GitHub 下载": todoxGitHubRelease, "CNB 镜像": todoxCNBRelease} {
				check(session.ClickLabel("button:下载"))
				check(session.ClickLabel("menuitem:" + label))
				if url, ok := session.Driver().LastOpenedURL(); !ok || url != expected {
					t.Fatalf("download channel %s opened %q", label, url)
				}
			}
			if output := os.Getenv("VIVA_PREVIEW_DIR"); output != "" && ide {
				check(session.Screenshot(filepath.Join(output, "todox-settings.png")))
				m.setLightMode(true)
				check(session.Frame())
				check(session.Screenshot(filepath.Join(output, "todox-settings-light.png")))
			}
		})
	}
}

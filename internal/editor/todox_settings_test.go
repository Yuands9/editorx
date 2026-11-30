package editor

import (
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/vivaui/viva/app"
	"path/filepath"
	"testing"
)

func TestTodoXDownloadEntry(t *testing.T) {
	stubTodoXDownload(t, http.StatusPartialContent)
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
			if !session.HasText("TodoX（独立版）") {
				t.Fatal("Other did not show TodoX")
			}
			m.appSettings.query.SetText("TodoX")
			check(session.Frame())
			check(session.ClickLabel("button:打开 其他"))
			check(session.Frame())
			if m.appSettings.section != settingsOther || !session.HasText("TodoX（独立版）") || session.HasText("同系列应用") {
				t.Fatal("TodoX is not visible from Other or settings search")
			}
			if _, err := session.Locate("button:TodoX"); err == nil {
				t.Fatal("TodoX sidebar button should be off by default")
			}
			if _, err := session.Locate("button:打开独立版"); err != nil {
				t.Fatal("TodoX is missing its Open button", err)
			}
			for _, channel := range []struct{ label, expected string }{
				{"GitHub 下载", todoxGitHubRelease}, {"CNB 镜像", todoxCNBRelease},
			} {
				check(session.ClickLabel("button:下载"))
				check(session.ClickLabel("menuitem:" + channel.label))
				check(session.WaitFor(func(app.Snapshot) bool {
					url, ok := session.Driver().LastOpenedURL()
					return ok && url == channel.expected
				}, 3*time.Second))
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

func stubTodoXDownload(t *testing.T, status int) {
	t.Helper()
	old := editorUpdateHTTP
	editorUpdateHTTP = &http.Client{Transport: updateTestTransport(func(request *http.Request) (*http.Response, error) {
		if !strings.HasSuffix(request.URL.Path, "/download/TodoX.exe") || request.Header.Get("Range") != "bytes=0-0" {
			t.Errorf("unexpected TodoX download probe: %s", request.URL)
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader("")), Request: request}, nil
	})}
	t.Cleanup(func() { editorUpdateHTTP = old })
}

func TestTodoXDownloadOffersCNBOnForbidden(t *testing.T) {
	stubTodoXDownload(t, http.StatusForbidden)
	m := newEditorApp()
	m.dataDirectory = t.TempDir()
	m.showSettings(settingsOther)
	session := openTestSession(t, m)
	if err := session.ClickLabel("button:下载"); err != nil {
		t.Fatal(err)
	}
	if err := session.ClickLabel("menuitem:GitHub 下载"); err != nil {
		t.Fatal(err)
	}
	if err := session.WaitFor(func(app.Snapshot) bool { return m.todoXDownload.open }, 3*time.Second); err != nil {
		t.Fatal(err)
	}
	if url, opened := session.Driver().LastOpenedURL(); opened {
		t.Fatalf("blocked GitHub download opened automatically: %s", url)
	}
	if err := session.ClickLabel("button:从 CNB 下载"); err != nil {
		t.Fatal(err)
	}
	if url, ok := session.Driver().LastOpenedURL(); !ok || url != todoxCNBRelease {
		t.Fatalf("CNB button opened %q", url)
	}
}

package editor

import (
	"bytes"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

func TestAIAndTodoXClipboardImageWorkflows(t *testing.T) {
	var chat, tasks atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		body, err := io.ReadAll(request.Body)
		if bytes.Contains(body, []byte("为 EditorX 选择用户要求的任务")) {
			writeTestAIResponse(w, "answer")
			return
		}
		if err != nil || !bytes.Contains(body, []byte("data:image/png;base64,")) {
			t.Error("clipboard image did not reach the API")
		}
		w.Header().Set("Content-Type", "application/json")
		switch {
		case bytes.Contains(body, []byte(`"model":"chat-vision"`)):
			chat.Add(1)
			_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"图中有一张清单"},"finish_reason":"stop"}]}`)
		case bytes.Contains(body, []byte(`"model":"task-vision"`)):
			tasks.Add(1)
			_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"{\"title\":\"核对截图任务\",\"notes\":\"待复核\"}"},"finish_reason":"stop"}]}`)
		default:
			t.Error("request did not use the selected profile")
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	defer server.Close()

	m := newIDEEditorApp()
	m.menuLanguage, m.dataDirectory = menuChinese, t.TempDir()
	m.localTodoWorkbench.directory = t.TempDir()
	t.Cleanup(m.localTodoWorkbench.close)
	profiles := aiProfiles{DefaultID: 1, Profiles: []aiSettings{
		{ID: 1, Name: "聊天识图", Provider: "custom", BaseURL: server.URL, Model: "chat-vision", Protocol: aiChat, Auth: aiAuthNone},
		{ID: 2, Name: "任务识图", Provider: "custom", BaseURL: server.URL, Model: "task-vision", Protocol: aiChat, Auth: aiAuthNone},
	}}
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(profiles.save(m.dataDirectory))
	var pngBytes bytes.Buffer
	check(png.Encode(&pngBytes, image.NewRGBA(image.Rect(0, 0, 12, 6))))
	m.addTab(document{saved: "sample"}, "draft.txt")
	session := openTestSession(t, m)
	paste := func() {
		t.Helper()
		handled, err := session.Driver().ShortcutChord(testPrimary, 'v')
		check(err)
		if !handled {
			t.Fatal("Ctrl+V did not reach the focused input")
		}
	}
	check(session.Resize(1200, 800))
	check(session.ClickLabel("button:AI 助手"))
	check(session.ClickLabel("textfield:AI 指令"))
	check(session.Type("解读这张截图"))
	check(session.Driver().SetClipboardImage(pngBytes.Bytes()))
	paste()
	if len(m.ai.clipboardImage) == 0 || chat.Load() != 0 {
		t.Fatal("pasting in chat should attach without sending")
	}
	check(session.ClickLabel("button:发送给模型"))
	check(session.WaitFor(func(app.Snapshot) bool { return !m.ai.responding() }, 4*time.Second))
	if chat.Load() != 1 || !session.HasText("图中有一张清单") {
		t.Fatal("the attachment or its reply did not reach chat", m.ai.message)
	}

	m.todoXEnabled = true
	m.openTodoXPanel()
	check(session.WaitFor(func(app.Snapshot) bool { return m.todoWorkbench().current != nil }, 4*time.Second))
	check(session.ClickLabel("button:新建任务"))
	form := m.todoPanel.detail
	check(session.ClickLabel("combobox:待办 AI 配置"))
	check(session.ClickLabel("option:任务识图"))
	check(session.ClickLabel("textfield:任务名称"))
	check(session.Driver().SetClipboardImage(pngBytes.Bytes()))
	paste()
	check(session.WaitFor(func(app.Snapshot) bool { return form.title.Text() == "核对截图任务" }, 4*time.Second))
	if tasks.Load() != 1 || chat.Load() != 1 || len(form.task.Attachments) != 1 ||
		form.notes.Text() != "待复核" || len(m.todoWorkbench().current.tasks) != 0 ||
		!session.HasText("截图已识别") {
		t.Fatal("TodoX did not organize one attachment into the current unsaved draft", form.problem, form.aiHint)
	}
	if preview := os.Getenv("VIVA_PREVIEW_DIR"); preview != "" {
		check(session.Screenshot(filepath.Join(preview, "todox-ai-clipboard.png")))
	}
}

func TestIDEProjectTabsSettingsAndRuntimeFolder(t *testing.T) {
	m := newIDEEditorApp()
	m.dataDirectory = t.TempDir()
	root := t.TempDir()
	first, second := filepath.Join(root, "one-project"), filepath.Join(root, "two-project")
	jdk := filepath.Join(root, "selected-jdk")
	java := filepath.Join(jdk, "bin", toolName("java.exe"))
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, directory := range []string{first, second, filepath.Dir(java)} {
		check(os.MkdirAll(directory, 0700))
	}
	check(os.WriteFile(java, nil, 0600))
	check(os.WriteFile(filepath.Join(first, "pom.xml"), []byte("<project/>"), 0600))
	m.addProjects(first, second)
	oldPath, latestPath, otherPath := filepath.Join(first, "older.txt"), filepath.Join(first, "latest.txt"), filepath.Join(second, "another.txt")
	for _, path := range []string{oldPath, latestPath, otherPath} {
		check(os.WriteFile(path, []byte("sample"), 0600))
	}
	session := openTestSession(t, m)
	check(session.Resize(1080, 800))
	m.load(oldPath)
	m.load(latestPath)
	latest := m.active
	m.load(otherPath)
	other := m.active
	check(session.Frame())
	projectTab := func(name string) gfx.Hit {
		t.Helper()
		for _, hit := range session.Snapshot().Hits {
			if hit.Label == name && hit.Role == gfx.RoleTab && !hit.IsLabel {
				return hit
			}
		}
		t.Fatalf("no top-level project tab for %q", name)
		return gfx.Hit{}
	}
	verifyToolbar := func() float32 {
		t.Helper()
		firstTab, secondTab := projectTab("one-project").Bounds, projectTab("two-project").Bounds
		search, err := session.Locate("button:全局搜索")
		check(err)
		git, err := session.Locate("button:Git 分支")
		check(err)
		if firstTab.Y != secondTab.Y || firstTab.Y+firstTab.Height > workspaceToolbarHeight ||
			search.Bounds.Y >= firstTab.Y+firstTab.Height || firstTab.Width < 240 ||
			max(firstTab.Width, secondTab.Width)-min(firstTab.Width, secondTab.Width) > 1 ||
			firstTab.X-git.Bounds.X-git.Bounds.Width > 8 ||
			search.Bounds.X-secondTab.X-secondTab.Width > 8 {
			t.Fatalf("project tabs did not fill one toolbar row: tabs=%+v %+v, git=%+v, search=%+v",
				firstTab, secondTab, git.Bounds, search.Bounds)
		}
		return firstTab.Width
	}
	wide := verifyToolbar()
	check(session.Resize(900, 760))
	if verifyToolbar() >= wide {
		t.Fatal("project tabs did not resize with the window")
	}
	check(session.Resize(1080, 800))
	clickProject := func(name string) {
		t.Helper()
		check(session.Frame())
		tab := projectTab(name)
		bounds := tab.Bounds
		close, err := session.Locate("button:关闭项目 " + name)
		check(err)
		x, y := close.Bounds.X-5, bounds.Y+bounds.Height/2
		if target, ok := session.Driver().HitTest(x, y); !ok || target != tab.ID {
			t.Fatalf("project tab %q did not stay clickable next to the close button: bounds=%+v, target=%v", name, bounds, target)
		}
		check(session.Click(x, y))
	}
	clickProject("one-project")
	if m.active != latest || m.currentToolbarProject() != first {
		t.Fatalf("project tab did not restore %q, current project %q", latest.name, m.currentToolbarProject())
	}
	check(session.WaitFor(func(app.Snapshot) bool {
		return m.activeIDEProjectType()&ideProjectJava != 0
	}, 5*time.Second))
	clickProject("two-project")
	if m.active != other || m.currentToolbarProject() != second {
		t.Fatalf("project tab did not switch to the other project: project=%q", m.currentToolbarProject())
	}
	if preview := os.Getenv("VIVA_PREVIEW_DIR"); preview != "" {
		check(session.Screenshot(filepath.Join(preview, "ide-project-tabs.png")))
	}
	check(session.ClickLabel("button:全局搜索"))
	if m.palette == nil || !m.palette.all {
		t.Fatal("the compact toolbar search did not open global search")
	}
	check(session.Keys("Escape"))
	check(session.WaitFor(func(app.Snapshot) bool { return m.palette == nil }, 5*time.Second))
	clickProject("one-project")
	// The Java index progress row moves the settings button while indexing.
	check(session.WaitFor(func(app.Snapshot) bool {
		gear, err := session.Locate("button:设置")
		return err == nil && !gear.Disabled && m.ide.java.warmRoot == first && m.ide.java.warmProgress == nil
	}, 5*time.Second))
	check(session.ClickLabel("button:设置"))
	check(session.WaitFor(func(app.Snapshot) bool {
		_, err := session.Locate("button:关闭设置页")
		return err == nil
	}, 5*time.Second))
	if preview := os.Getenv("VIVA_PREVIEW_DIR"); preview != "" {
		check(session.Screenshot(filepath.Join(preview, "ide-settings.png")))
	}
	check(session.ClickLabel("button:返回上一页"))
	if m.appSettings.open || m.active != latest {
		t.Fatal("settings back did not return to the active document")
	}
	check(session.WaitFor(func(app.Snapshot) bool { return m.activeIDEProjectType()&ideProjectJava != 0 }, 5*time.Second))
	m.openIDERuntimeEnvironment()
	check(session.WaitFor(func(app.Snapshot) bool { return m.ide.runtime != nil && m.ide.runtime.request == nil }, 5*time.Second))
	check(session.Driver().QueueOpenDirectory(jdk, nil))
	jdkField, err := session.Locate("textfield:项目 JDK")
	check(err)
	for _, hit := range session.Snapshot().Hits {
		center := hit.Bounds.Y + hit.Bounds.Height/2
		if hit.Role == gfx.RoleButton && hit.Label == "选文件夹" && !hit.IsLabel &&
			center >= jdkField.Bounds.Y && center < jdkField.Bounds.Y+jdkField.Bounds.Height {
			check(session.Click(hit.Bounds.X+hit.Bounds.Width/2, center))
			break
		}
	}
	if m.ide.runtime.fields[0].Text() != jdk {
		t.Fatal("the folder chooser did not populate the JDK field")
	}
	if preview := os.Getenv("VIVA_PREVIEW_DIR"); preview != "" {
		check(session.Screenshot(filepath.Join(preview, "ide-runtime-environment.png")))
	}
	check(session.ClickLabel("button:保存配置"))
	preferences, err := readIDEJavaSettings(m.dataDirectory)
	check(err)
	executable, err := javaExecutable(preferences.ProjectJDK)
	check(err)
	if preferences.ProjectJDK != jdk || executable != java || m.ide.runtime != nil {
		t.Fatal("the configured JDK folder did not persist and resolve java.exe", preferences.ProjectJDK, executable)
	}
}

func TestFileRefreshMenuAndIntervalProtectDraft(t *testing.T) {
	m := newEditorApp()
	m.dataDirectory = t.TempDir()
	m.watchFiles = false
	path := filepath.Join(t.TempDir(), "live.log")
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(os.WriteFile(path, []byte("start\n"), 0600))
	m.load(path)
	tab := m.active
	session := openTestSession(t, m)
	writer, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0600)
	check(err)
	defer writer.Close()
	_, err = writer.WriteString("new output\n")
	check(err)
	refresh, err := session.Locate("button:刷新文件")
	check(err)
	editor, err := session.Locate("textfield:代码编辑区")
	check(err)
	if refresh.Bounds.Y < editor.Bounds.Y+editor.Bounds.Height {
		t.Fatal("disk refresh appears above the editor footer")
	}
	check(session.ClickLabel("button:刷新文件"))
	check(session.WaitFor(func(app.Snapshot) bool {
		return strings.Contains(tab.source.text.String(), "new output")
	}, 3*time.Second))
	check(session.ClickLabel("button:自动刷新"))
	check(session.ClickLabel("menuitem:每 10 秒刷新"))
	ten, err := session.Locate("button:10 秒")
	check(err)
	check(session.WaitFor(func(app.Snapshot) bool {
		_, err := session.Locate("button:9 秒")
		return err == nil
	}, 3*time.Second))
	nine, err := session.Locate("button:9 秒")
	check(err)
	if ten.ID != nine.ID || ten.Bounds != nine.Bounds {
		t.Fatal("the countdown control moved or changed identity at the digit boundary")
	}
	check(session.ClickLabel("button:9 秒"))
	check(session.ClickLabel("menuitem:每 1 秒刷新"))
	_, err = writer.WriteString("more output\n")
	check(err)
	check(session.WaitFor(func(app.Snapshot) bool {
		return strings.Contains(tab.source.text.String(), "more output")
	}, 4*time.Second))
	tab.source.setResult("unsaved local draft")
	_, err = writer.WriteString("external content\n")
	check(err)
	deadline := tab.diskChange.refreshAt
	check(session.WaitFor(func(app.Snapshot) bool {
		return tab.diskChange.refreshAt.After(deadline)
	}, 4*time.Second))
	if tab.source.text.String() != "unsaved local draft" {
		t.Fatal("automatic refresh overwrote an unsaved edit")
	}
	if _, err := session.Locate("button:暂停"); err != nil {
		t.Fatal("automatic refresh did not explain why it was paused")
	}
	check(session.ClickLabel("button:刷新文件"))
	if !tab.diskChange.confirmReload || !session.HasText("重新读取会替换未保存内容") {
		t.Fatal("manual refresh did not request confirmation for a draft")
	}
}

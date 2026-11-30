package editor

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Yuands9/editorx/internal/todox/todo"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

func TestTodoXProjectCalendarAndAttachment(t *testing.T) {
	m := newIDEEditorApp()
	m.menuLanguage, m.dataDirectory = menuChinese, t.TempDir()
	m.localTodoWorkbench.directory = t.TempDir()
	t.Cleanup(m.localTodoWorkbench.close)
	session := openTestSession(t, m)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	click := func(label string) {
		t.Helper()
		check(session.ClickLabel("button:" + label))
	}
	service := m.todoWorkbench()
	wait := func(ready func() bool) {
		t.Helper()
		check(session.WaitFor(func(app.Snapshot) bool { return service.pending == nil && ready() }, 4*time.Second))
	}
	m.openTodoXPanel()
	wait(func() bool { return service.current != nil })
	p := m.todoPanel
	click("项目")
	click("新建项目")
	p.project.name.SetText("发版计划")
	p.project.phases.SetText("准备\n发布")
	check(session.Frame())
	click("保存项目")
	wait(func() bool { return len(service.current.projects) == 1 && len(p.project.events) > 0 })
	if phases := service.current.projects[0].Phases; len(phases) != 2 || phases[1].Name != "发布" {
		t.Fatalf("unexpected phases: %v", phases)
	}
	click("准备")
	p.project.phase.waiting.SetText("等待构建")
	check(session.Frame())
	click("保存阶段")
	wait(func() bool {
		return p.project.phase == nil && service.current.projects[0].Phases[0].WaitingFor == "等待构建"
	})
	click("新建项目任务")
	now := time.Now()
	p.detail.title.SetText("核对安装包")
	p.detail.due.SetText(now.Format(todo.DateLayout))
	path := filepath.Join(t.TempDir(), "清单.txt")
	check(os.WriteFile(path, []byte("版本验证清单"), 0600))
	check(session.Driver().QueueOpenFiles([]string{path}, nil))
	check(session.Frame())
	click("拖入或点击上传")
	wait(func() bool { return len(p.detail.task.Attachments) == 1 })
	click("保存任务")
	wait(func() bool { return p.detail == nil && len(service.current.tasks) == 1 })
	task := service.current.tasks[0]
	if task.AttachmentCount != 1 || task.ProjectID != service.current.projects[0].ID {
		t.Fatalf("task lacks attachment or project: %#v", task)
	}
	click("返回项目")
	click("日历")
	click(strconv.Itoa(now.Day()) + " ·")
	click("核对安装包")
	wait(func() bool { return p.detail != nil })
	check(session.Driver().QueueSaveFile(path+".copy", nil))
	click("另存附件")
	wait(func() bool {
		result, err := os.ReadFile(path + ".copy")
		return err == nil && string(result) == "版本验证清单"
	})
	if output := os.Getenv("VIVA_PREVIEW_DIR"); output != "" {
		click("返回待办")
		check(session.Screenshot(filepath.Join(output, "TodoX-Calendar.png")))
	}
}

func TestTodoXNewTaskClipboardAndDrop(t *testing.T) {
	var calls atomic.Int32
	canceled := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		call := calls.Add(1)
		content, err := io.ReadAll(r.Body)
		if err != nil || !bytes.Contains(content, []byte("data:image/png;base64,")) {
			t.Error("screenshot did not reach the model")
		}
		if call == 4 {
			select {
			case <-r.Context().Done():
				close(canceled)
			case <-time.After(6 * time.Second):
			}
			return
		}
		draft := `{"title":"整理发版清单","notes":"校对仓库","source":"发行项目","due":"2030-12-08","steps":["检查附件"]}`
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{
			"message": map[string]string{"role": "assistant", "content": draft}, "finish_reason": "stop",
		}}})
	}))
	defer server.Close()

	m := newIDEEditorApp()
	m.menuLanguage, m.dataDirectory = menuChinese, t.TempDir()
	m.localTodoWorkbench.directory = t.TempDir()
	t.Cleanup(m.localTodoWorkbench.close)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	session := openTestSession(t, m)
	m.openTodoXPanel()
	wait := func(ready func() bool) {
		t.Helper()
		check(session.WaitFor(func(app.Snapshot) bool { return ready() }, 4*time.Second))
	}
	wait(func() bool { return m.todoWorkbench().current != nil })
	check(session.ClickLabel("button:新建任务"))
	form := m.todoPanel.detail
	if form == nil {
		t.Fatal("new task button did not open the form")
	}
	var screenshot bytes.Buffer
	check(png.Encode(&screenshot, image.NewRGBA(image.Rect(0, 0, 2, 1))))
	check(session.Driver().SetClipboardImage(screenshot.Bytes()))
	check(session.ClickLabel("button:粘贴图片"))
	if len(form.task.Attachments) != 1 || calls.Load() != 0 {
		t.Fatal("paste image should attach it without calling AI")
	}
	control := func(key rune) {
		t.Helper()
		handled, err := session.Driver().ShortcutChord(gfx.ModifierControl, key)
		check(err)
		if !handled {
			t.Fatalf("native Ctrl+%c was not handled", key)
		}
	}
	check(session.ClickLabel("textfield:任务名称"))
	control('v')
	if len(form.task.Attachments) != 1 || form.problem != "" || calls.Load() != 0 {
		t.Fatal("Ctrl+V should keep one copy of the image without invoking AI")
	}
	check(session.ClickLabel("button:AI 整理附件"))
	if form.problem == "" {
		t.Fatal("explicit organization without a model should explain how to configure AI")
	}
	profile := aiSettings{ID: 1, Provider: "custom", BaseURL: server.URL, Model: "test-vision", Protocol: aiChat, Auth: aiAuthNone}
	check((aiProfiles{DefaultID: 1, Profiles: []aiSettings{profile}}).save(m.dataDirectory))
	check(session.Driver().SetClipboardImage(nil))
	check(session.ClickLabel("button:AI 整理附件"))
	wait(func() bool { return form.title.Text() == "整理发版清单" })
	if calls.Load() != 1 || form.source.Text() != "发行项目" || form.due.Text() != "2030-12-08" ||
		len(form.task.Steps) != 1 || len(form.task.Attachments) != 1 || len(m.todoWorkbench().current.tasks) != 0 {
		t.Fatal("AI should fill the current draft and retain one copy of the screenshot")
	}
	check(session.ClickLabel("button:AI 整理附件"))
	wait(func() bool { return calls.Load() == 2 && m.todoPanel.ai == nil })
	if len(form.task.Attachments) != 1 {
		t.Fatal("rerunning AI on the same screenshot added a duplicate attachment")
	}
	check(session.Driver().SetClipboardImage(nil))
	session.Driver().SetClipboard("手动备注")
	check(session.ClickLabel("textfield:备注"))
	control('a')
	control('v')
	if form.notes.Text() != "手动备注" || calls.Load() != 2 {
		t.Fatal("plain text paste should keep normal field editing")
	}
	path := filepath.Join(t.TempDir(), "发版清单.txt")
	check(os.WriteFile(path, []byte("release checklist"), 0600))
	upload, err := session.Locate("button:拖入或点击上传")
	check(err)
	accepted, err := session.Drop(gfx.FileDropEvent{
		Phase: gfx.FileDropDrop, X: upload.Bounds.X + upload.Bounds.Width/2, Y: upload.Bounds.Y + upload.Bounds.Height/2,
		Paths: []string{path},
	})
	check(err)
	if !accepted {
		t.Fatal("attachment target rejected the file")
	}
	wait(func() bool { return len(form.task.Attachments) == 2 })
	if output := os.Getenv("VIVA_PREVIEW_DIR"); output != "" {
		check(session.Screenshot(filepath.Join(output, "TodoX-New-Task.png")))
	}
	check(session.ClickLabel("button:保存任务"))
	wait(func() bool { return len(m.todoWorkbench().current.tasks) == 1 })
	if task := m.todoWorkbench().current.tasks[0]; task.AttachmentCount != 2 || task.Source != "发行项目" {
		t.Fatalf("task did not retain its attachments or source: %#v", task)
	}
	check(session.ClickLabel("button:待办"))
	check(session.ClickLabel("button:整理发版清单"))
	wait(func() bool { return m.todoPanel.detail != nil })
	check(session.ClickLabel("button:AI 整理附件"))
	wait(func() bool { return calls.Load() == 3 && m.todoPanel.ai == nil })
	savedForm := m.todoPanel.detail
	picture := slices.IndexFunc(savedForm.task.Attachments, todoXIsPictureAttachment)
	if picture < 0 {
		t.Fatal("saved task lost its image")
	}
	attachment := savedForm.task.Attachments[picture]
	check(session.ClickLabel("button:AI 整理附件"))
	wait(func() bool { return calls.Load() == 4 })
	check(session.ClickLabel("button:移除附件 " + attachment.Name))
	wait(func() bool {
		select {
		case <-canceled:
			return true
		default:
			return false
		}
	})
	if m.todoPanel.ai != nil || len(savedForm.task.Attachments) != 1 || savedForm.title.Text() != "整理发版清单" {
		t.Fatal("removing the image did not cancel organization and preserve the draft")
	}
}

func TestTodoXAdvancesOneStepAtATime(t *testing.T) {
	m := newIDEEditorApp()
	m.menuLanguage, m.dataDirectory = menuChinese, t.TempDir()
	m.localTodoWorkbench.directory = t.TempDir()
	t.Cleanup(m.localTodoWorkbench.close)
	session := openTestSession(t, m)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	wait := func(ready func() bool) {
		t.Helper()
		check(session.WaitFor(func(app.Snapshot) bool { return ready() }, 4*time.Second))
	}
	m.openTodoXPanel()
	service := m.todoWorkbench()
	wait(func() bool { return service.current != nil })
	m.submitTodoX(func(_ context.Context, store *todo.Store) error {
		now := time.Now()
		_, err := store.Save(todo.Task{Title: "发版流程", Source: "交付项目", Due: now.Format(todo.DateLayout),
			Steps: []todo.Step{{Title: "准备"}, {Title: "签字", Done: true}, {Title: "复核"}}}, now)
		return err
	}, nil)
	wait(func() bool { return len(service.current.tasks) == 1 })
	m.todoPanel.search.SetText("交付项目")
	check(session.ClickLabel("button:开始任务"))
	wait(func() bool { return service.current.tasks[0].State == todo.Active })
	for _, expected := range []int{2, 3} {
		check(session.ClickLabel("button:下一步"))
		wait(func() bool { return service.current.tasks[0].DoneStepCount == expected })
		task := service.current.tasks[0]
		if task.State != todo.Active || task.StageID != service.current.stages[0].ID {
			t.Fatal("completing a step changed the task's stage")
		}
	}
	if _, err := session.Locate("button:下一步"); err == nil {
		t.Fatal("next step remained available with every step completed")
	}
	check(session.ClickLabel("button:发版流程"))
	wait(func() bool { return m.todoPanel.detail != nil })
	for _, step := range m.todoPanel.detail.task.Steps {
		if !step.Done {
			t.Fatalf("step was not persisted: %#v", step)
		}
	}
}

func TestTodoXImportsAndExportsStandaloneZIP(t *testing.T) {
	ctx := context.Background()
	directory := t.TempDir()
	standalone, err := todo.Open(filepath.Join(directory, "standalone"))
	if err != nil {
		t.Fatal(err)
	}
	defer standalone.Close()
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now()
	id, err := standalone.SaveProject(todo.Project{Name: "独立版项目"}, []string{"进行中"}, now)
	check(err)
	_, err = standalone.Save(todo.Task{
		Title: "独立版任务", ProjectID: id,
		Attachments: []todo.Attachment{{Name: "in.txt", Data: []byte("attachment"), Size: 10}},
	}, now)
	check(err)
	input := filepath.Join(directory, "standalone.zip")
	check(standalone.Backup(ctx, input))

	m := newEditorApp()
	m.menuLanguage, m.dataDirectory = menuChinese, t.TempDir()
	m.localTodoWorkbench.directory = filepath.Join(directory, "embedded")
	t.Cleanup(m.localTodoWorkbench.close)
	session := openTestSession(t, m)
	m.openTodoXPanel()
	service := m.todoWorkbench()
	wait := func(ready func() bool) {
		t.Helper()
		check(session.WaitFor(func(app.Snapshot) bool { return service.pending == nil && ready() }, 4*time.Second))
	}
	wait(func() bool { return service.current != nil })
	m.todoPanel.entry.SetText("导入前的内置待办")
	m.todoXQuickAdd(m.todoPanel)
	wait(func() bool { return len(service.current.tasks) == 1 })
	check(session.Driver().QueueOpenFiles([]string{input}, nil))
	check(session.ClickLabel("button:待办操作"))
	check(session.ClickLabel("menuitem:导入待办备份…"))
	if service.current.tasks[0].Title != "导入前的内置待办" {
		t.Fatal("selecting an import overwrote tasks before confirmation")
	}
	check(session.ClickLabel("button:确认导入"))
	wait(func() bool {
		return len(service.current.tasks) == 1 && service.current.tasks[0].Title == "独立版任务"
	})
	recovery, err := filepath.Glob(filepath.Join(service.directory, "backups", "todox-before-restore-*.zip"))
	check(err)
	if len(recovery) != 1 || len(service.current.projects) != 1 || service.current.tasks[0].AttachmentCount != 1 {
		t.Fatalf("import lost data or did not create a recovery backup: %v", recovery)
	}

	output := filepath.Join(directory, "embedded.zip")
	check(session.Driver().QueueSaveFile(output, nil))
	check(session.ClickLabel("button:待办操作"))
	check(session.ClickLabel("menuitem:导出待办备份…"))
	wait(func() bool {
		_, err := os.Stat(output)
		return err == nil
	})
	backup, err := todo.PrepareRestore(output)
	check(err)
	defer backup.Close()
	check(standalone.ApplyRestore(ctx, backup))
	tasks, err := standalone.Tasks()
	check(err)
	if len(tasks) != 1 || tasks[0].Title != "独立版任务" || tasks[0].AttachmentCount != 1 || tasks[0].ProjectID == 0 {
		t.Fatalf("standalone could not restore the embedded backup: %#v", tasks)
	}
}

func TestTodoXLinkedTaskSurvivesBackupAndRestore(t *testing.T) {
	source := t.TempDir()
	target := t.TempDir()
	ctx := context.Background()
	store, release, err := openTodoXWorkbench(ctx, source, "")
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	defer store.Close()
	link := todo.EditorLink{Path: filepath.Join(source, "document.txt"), Line: 18}
	id, err := store.SaveEditorTask(todo.Task{Title: "关联任务"}, link, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "backup.zip")
	if err := store.Backup(ctx, path); err != nil {
		t.Fatal(err)
	}
	backup, err := todo.PrepareRestore(path)
	if err != nil {
		t.Fatal(err)
	}
	defer backup.Close()
	targetStore, err := todo.Open(target)
	if err != nil {
		t.Fatal(err)
	}
	defer targetStore.Close()
	if err := targetStore.ApplyRestore(ctx, backup); err != nil {
		t.Fatal(err)
	}
	if recovered, err := targetStore.EditorLink(id); err != nil || recovered != link {
		t.Fatalf("restored link = %#v, %v", recovered, err)
	}
}

func TestTodoXAIScreenshotUsesConfiguredModelAndCreatesDraft(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		request, err := io.ReadAll(r.Body)
		if err != nil || r.URL.Path != "/v1/chat/completions" ||
			!bytes.Contains(request, []byte("data:image/png;base64,")) || !bytes.Contains(request, []byte("报表说明")) ||
			bytes.Contains(request, []byte("私有文件正文")) {
			t.Error("wrong screenshot request")
		}
		w.Header().Set("Content-Type", "application/json")
		draft := `{"title":"核对报表","notes":"确认数据源","due":"2026-12-08","steps":["打开报表"]}`
		response := map[string]any{"choices": []any{map[string]any{
			"message": map[string]string{"role": "assistant", "content": draft}, "finish_reason": "stop",
		}}}
		_ = json.NewEncoder(w).Encode(response)
	}))
	defer server.Close()
	m := newEditorApp()
	m.dataDirectory = t.TempDir()
	m.localTodoWorkbench.directory = t.TempDir()
	t.Cleanup(m.localTodoWorkbench.close)
	profile := aiSettings{ID: 1, Provider: "custom", BaseURL: server.URL, Model: "todox-vision-test", Protocol: aiChat, Auth: aiAuthNone}
	if err := (aiProfiles{DefaultID: 1, Profiles: []aiSettings{profile}}).save(m.dataDirectory); err != nil {
		t.Fatal(err)
	}
	m.addTab(document{saved: "私有文件正文"}, "private.txt")
	session := openTestSession(t, m)
	m.openTodoXPanel()
	if err := session.WaitFor(func(app.Snapshot) bool { return m.todoWorkbench().current != nil }, 4*time.Second); err != nil {
		t.Fatal(err)
	}
	var screenshot bytes.Buffer
	if err := png.Encode(&screenshot, image.NewRGBA(image.Rect(0, 0, 2, 1))); err != nil {
		t.Fatal(err)
	}
	if err := session.Driver().SetClipboardImage(screenshot.Bytes()); err != nil {
		t.Fatal(err)
	}
	p := m.todoPanel
	p.entry.SetText("报表说明")
	if err := session.ClickLabel("button:待办操作"); err != nil {
		t.Fatal(err)
	}
	if err := session.ClickLabel("menuitem:AI 整理剪贴板截图"); err != nil {
		t.Fatal(err)
	}
	if err := session.WaitFor(func(app.Snapshot) bool { return p.detail != nil }, 4*time.Second); err != nil {
		t.Fatal(err, p.aiProblem)
	}
	if p.detail.title.Text() != "核对报表" || len(p.detail.task.Steps) != 1 || len(m.todoWorkbench().current.tasks) != 0 {
		t.Fatalf("AI response did not become an unsaved draft: %s", p.detail.title.Text())
	}
}

func TestEditorUpdate403OffersOfficialCNB(t *testing.T) {
	old := editorUpdateHTTP
	editorUpdateHTTP = &http.Client{Transport: updateTestTransport(func(request *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusForbidden, Body: io.NopCloser(strings.NewReader("")), Request: request}, nil
	})}
	t.Cleanup(func() { editorUpdateHTTP = old })
	m := newEditorApp()
	m.menuLanguage, m.dataDirectory = menuChinese, t.TempDir()
	session := openTestSession(t, m)
	m.checkEditorUpdate()
	if err := session.WaitFor(func(app.Snapshot) bool { return m.editorUpdates().mirrorOffered }, 4*time.Second); err != nil {
		t.Fatal(err)
	}
	if err := session.ClickLabel("button:从 CNB 下载"); err != nil {
		t.Fatal(err)
	}
	if url, ok := session.Driver().LastOpenedURL(); !ok || url != officialCNBRepository+"/-/releases" {
		t.Fatalf("unexpected official mirror: %q", url)
	}
}

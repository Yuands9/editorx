package editor

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/draw"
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
	"github.com/vivaui/viva/headless"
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
	m.todoXEnabled = true
	m.openTodoXPanel()
	wait(func() bool { return service.current != nil })
	p := m.todoPanel
	check(session.ClickLabel("tab:项目"))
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
	check(session.ClickLabel("tab:日历"))
	click(strconv.Itoa(now.Day()) + " ·")
	click("核对安装包")
	wait(func() bool { return p.detail != nil })
	click("附件 1")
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

func TestTodoXDatePickerAndDeleteConfirmation(t *testing.T) {
	m := newIDEEditorApp()
	m.menuLanguage = menuChinese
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
	m.todoXEnabled = true
	m.openTodoXPanel()
	wait(func() bool { return service.current != nil })
	p := m.todoPanel
	click("新建任务")
	p.detail.title.SetText("验证待办排期")
	check(session.Frame())
	click("日期与提醒")
	click("选择截止日期")
	check(session.Rest())
	click("下个月")
	check(session.Rest())
	click("15")
	check(session.Rest())
	click("确定")
	now := time.Now()
	expected := time.Date(now.Year(), now.Month()+1, 15, 0, 0, 0, 0, time.Local)
	if p.detail.due.Text() != expected.Format(todo.DateLayout) {
		t.Fatalf("date picker did not select the 15th: %s", p.detail.due.Text())
	}
	p.detail.reminder.SetText(expected.Format(todo.DateLayout) + " 14:25")
	check(session.Frame())
	click("选择提醒时间")
	if p.detail.datePicker == nil || p.detail.datePicker.hour != 14 || p.detail.datePicker.minute != 25 {
		t.Fatal("the reminder picker did not restore the selected time")
	}
	click("增加提醒时间小时")
	minute, err := session.Locate("button:增加提醒时间分钟")
	check(err)
	check(session.Scroll(gfx.ScrollEvent{X: minute.Bounds.X + minute.Bounds.Width/2,
		Y: minute.Bounds.Y + minute.Bounds.Height/2, DeltaY: -120}))
	click("确定")
	click("添加提醒")
	secondReminder := expected.AddDate(0, 0, 1).Format(todo.DateLayout) + " 09:30"
	p.detail.additionalReminders[0].SetText(secondReminder)
	check(session.ClickLabel("combobox:任务分类"))
	check(session.ClickLabel("option:工作"))
	click("保存任务")
	wait(func() bool { return p.detail == nil && len(service.current.tasks) == 1 })
	task := service.current.tasks[0]
	if task.Due != expected.Format(todo.DateLayout) || time.Unix(task.ReminderAt, 0).Format(todo.TimestampLayout) != task.Due+" 15:26" {
		t.Fatalf("schedule did not save: %+v", task)
	}
	check(session.ClickLabel("button:全屏显示面板"))
	wait(func() bool { return p.wide })
	click("全部")
	click("生活")
	if session.HasText(task.Title) {
		t.Fatal("the task appeared in the wrong category")
	}
	click("工作")
	if !session.HasText(task.Title) {
		t.Fatal("the task was missing from its category")
	}
	click("收起待办筛选栏")
	check(session.ClickLabel("combobox:任务分类"))
	check(session.ClickLabel("option:全部分类"))
	click("展开待办筛选栏")
	check(session.ClickLabel("button:还原面板大小"))

	m.todoXOpenTask(p, task.ID, todoXTaskContentTab)
	wait(func() bool { return p.detail != nil })
	preview := func(section string) {
		t.Helper()
		if output := os.Getenv("VIVA_PREVIEW_DIR"); output != "" {
			check(session.Screenshot(filepath.Join(output, "TodoX-Edit-"+section+".png")))
		}
	}
	p.detail.title.SetText("编辑待办排期")
	check(session.Frame())
	preview("Content")
	click("排期")
	preview("Schedule")
	if len(p.detail.additionalReminders) != 1 || p.detail.additionalReminders[0].Text() != secondReminder {
		t.Fatal("the second reminder was not restored in the task form")
	}
	click("选择截止日期")
	check(session.Rest())
	click("16")
	check(session.Rest())
	click("确定")
	click("步骤")
	click("添加步骤")
	check(session.Type("核对修改后的排期"))
	check(session.ClickLabel("checkbox:完成步骤"))
	preview("Steps")
	click("状态")
	preview("Status")
	click("开始任务")
	wait(func() bool { return p.detail.original.State == todo.Active })
	click("退回一步")
	wait(func() bool { return p.detail.original.State == todo.Pending && p.detail.original.StageID == 0 })
	click("开始任务")
	wait(func() bool { return p.detail.original.State == todo.Active })
	click("归档任务")
	wait(func() bool { return p.detail.original.Archived })
	click("取消归档")
	wait(func() bool { return !p.detail.original.Archived })
	click("保存任务")
	wait(func() bool { return p.detail == nil })
	updated, err := service.database.Task(task.ID)
	check(err)
	if updated.Title != "编辑待办排期" || updated.Due != expected.AddDate(0, 0, 1).Format(todo.DateLayout) ||
		updated.State != todo.Active || updated.Archived || updated.CategoryID != service.current.categories[0].ID ||
		len(updated.Reminders) != 2 || time.Unix(updated.Reminders[1], 0).Format(todo.TimestampLayout) != secondReminder ||
		len(updated.Steps) != 1 ||
		updated.Steps[0].Title != "核对修改后的排期" || !updated.Steps[0].Done {
		t.Fatalf("changes across tabs were not preserved: %+v", updated)
	}
	m.todoXOpenTask(p, task.ID, todoXTaskContentTab)
	wait(func() bool { return p.detail != nil })
	click("状态")
	remove := func() { click("删除任务…") }
	remove()
	click("取消")
	if len(service.current.tasks) != 1 {
		t.Fatal("cancel deleted the task")
	}
	remove()
	click("确认删除")
	wait(func() bool { return p.detail == nil && len(service.current.tasks) == 0 })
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
	m.todoXEnabled = true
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
	pictureFixture := image.NewRGBA(image.Rect(0, 0, 672, 336))
	draw.Draw(pictureFixture, pictureFixture.Bounds(), image.NewUniform(color.RGBA{R: 32, G: 105, B: 156, A: 255}), image.Point{}, draw.Src)
	draw.Draw(pictureFixture, image.Rect(52, 56, 320, 280), image.NewUniform(color.RGBA{R: 244, G: 201, B: 84, A: 255}), image.Point{}, draw.Src)
	check(png.Encode(&screenshot, pictureFixture))
	check(session.Driver().SetClipboardImage(screenshot.Bytes()))
	check(session.ClickLabel("button:粘贴图片"))
	if len(form.task.Attachments) != 1 || calls.Load() != 0 {
		t.Fatal("paste image should attach it without calling AI")
	}
	wait(func() bool {
		bitmap := form.thumbnails[todoXImageKey(form.task.Attachments[0])]
		return bitmap.Width == 560 && slices.ContainsFunc(session.Snapshot().Labels, func(label app.Label) bool { return label.BitmapID == bitmap.ID })
	})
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
	check(session.ClickLabel("button:全部"))
	check(session.ClickLabel("button:整理发版清单"))
	wait(func() bool { return m.todoPanel.detail != nil })
	check(session.ClickLabel("button:附件 2"))
	check(session.ClickLabel("button:AI 识图"))
	wait(func() bool { return calls.Load() == 3 && m.todoPanel.ai == nil })
	savedForm := m.todoPanel.detail
	picture := slices.IndexFunc(savedForm.task.Attachments, todoXIsPictureAttachment)
	if picture < 0 {
		t.Fatal("saved task lost its image")
	}
	attachment := savedForm.task.Attachments[picture]
	wait(func() bool {
		bitmap := savedForm.thumbnails[todoXImageKey(attachment)]
		return bitmap.Width == 560 && slices.ContainsFunc(session.Snapshot().Labels, func(label app.Label) bool { return label.BitmapID == bitmap.ID })
	})
	if output := os.Getenv("VIVA_PREVIEW_DIR"); output != "" {
		check(session.Screenshot(filepath.Join(output, "TodoX-Inline-Attachment.png")))
	}
	check(session.ClickLabel("button:查看原图 " + attachment.Name))
	wait(func() bool { return savedForm.imagePreview != nil && savedForm.imagePreview.picture != nil })
	if bitmap := savedForm.imagePreview.picture.bitmap; bitmap.Width != 672 || bitmap.Height != 336 {
		t.Fatalf("wrong image preview dimensions: %dx%d", bitmap.Width, bitmap.Height)
	}
	if output := os.Getenv("VIVA_PREVIEW_DIR"); output != "" {
		check(session.Screenshot(filepath.Join(output, "TodoX-Attachment.png")))
	}
	check(session.ClickLabel("button:关闭"))
	check(session.ClickLabel("button:AI 识图"))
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

func TestTodoXWorkflowAndTaskSorting(t *testing.T) {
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
	m.todoXEnabled = true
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
	p := m.todoPanel
	preview := func(name string) {
		t.Helper()
		if output := os.Getenv("VIVA_PREVIEW_DIR"); output != "" {
			check(session.Screenshot(filepath.Join(output, name+".png")))
		}
	}
	previewDropdowns := func(name string) {
		t.Helper()
		if os.Getenv("VIVA_PREVIEW_DIR") == "" {
			return
		}
		light := m.light
		m.setLightMode(false)
		check(session.Frame())
		preview(name + "-dark")
		m.setLightMode(true)
		check(session.Frame())
		preview(name + "-light")
		m.setLightMode(light)
		check(session.Frame())
	}
	check(session.ClickLabel("button:3/3"))
	wait(func() bool { return p.stepDialog != nil })
	preview("TodoX-Step-Dialog")
	check(session.ClickLabel("checkbox:准备"))
	wait(func() bool { return service.current.tasks[0].DoneStepCount == 2 && !p.stepDialog.task.Steps[0].Done })
	check(session.ClickLabel("checkbox:准备"))
	wait(func() bool { return service.current.tasks[0].DoneStepCount == 3 })
	check(session.ClickLabel("button:编辑步骤"))
	wait(func() bool { return p.detail != nil && p.detail.section == todoXTaskStepsTab })
	for _, step := range p.detail.task.Steps {
		if !step.Done {
			t.Fatalf("step was not persisted: %#v", step)
		}
	}
	click := func(label string) {
		t.Helper()
		check(session.ClickLabel("button:" + label))
	}
	click("返回待办")
	click("TodoX 设置")
	previewDropdowns("TodoX-Settings-Picker")
	click("交付时间")
	click("保存设置")
	wait(func() bool { return service.current.settings.SortByDue })
	selectTodoXSettingsSection(t, session, m, todoXSettingsStages)
	click("添加阶段")
	check(session.Type("验收"))
	click("保存")
	wait(func() bool { return len(service.current.stages) == 2 && m.activeTodoXSettings().stageEdit == nil })
	wheelUp := func(label string) {
		t.Helper()
		hit, err := session.Locate("button:" + label)
		check(err)
		check(session.Scroll(gfx.ScrollEvent{X: hit.Bounds.X + hit.Bounds.Width/2,
			Y: hit.Bounds.Y + hit.Bounds.Height/2, DeltaY: -120}))
	}
	selectTodoXSettingsSection(t, session, m, todoXSettingsReminders)
	click("增加专注分钟数")
	wheelUp("增加专注分钟数")
	click("减少稍后提醒分钟数")
	check(session.ClickLabel("switch:免打扰"))
	check(session.ClickLabel("combobox:免打扰开始小时"))
	check(session.ClickLabel("option:23"))
	wheelUp("增加免打扰开始分钟")
	preview("TodoX-Reminder-Settings")
	click("保存设置")
	wait(func() bool { return service.current.settings.QuietStart == "23:01" })
	selectTodoXSettingsSection(t, session, m, settingsStorage)
	click("增加保留备份数")
	wheelUp("增加保留备份数")
	preview("TodoX-Storage-Settings")
	click("保存设置")
	wait(func() bool { return service.current.settings.BackupKeep == 9 })
	click("返回上一页")
	if stages := service.current.stages; stages[1].Name != "验收" || !service.current.settings.SortByDue {
		t.Fatalf("stage or sorting option was not saved: %v", stages)
	}
	if settings := service.current.settings; settings.FocusMinutes != 27 || settings.SnoozeMinutes != 10 ||
		settings.QuietStart != "23:01" || settings.QuietEnd != "07:00" || settings.BackupKeep != 9 {
		t.Fatalf("reminder settings were not saved: %+v", settings)
	}
	check(session.ClickLabel("tab:看板"))
	click("下一阶段")
	wait(func() bool { return service.current.tasks[0].StageID == service.current.stages[1].ID })
	if !session.HasText("验收") {
		t.Fatal("the board did not display the new stage")
	}
	preview("TodoX-Board")
	click("更多任务操作")
	check(session.ClickLabel("menuitem:退回一步"))
	wait(func() bool { return service.current.tasks[0].StageID == service.current.stages[0].ID })
	if task := service.current.tasks[0]; task.State != todo.Active || task.DoneStepCount != 3 {
		t.Fatalf("stage rollback did not preserve completed checklist items: %+v", task)
	}
	click("下一阶段")
	wait(func() bool { return service.current.tasks[0].StageID == service.current.stages[1].ID })
	p.search.SetText("")
	check(session.ClickLabel("tab:列表"))
	click("全部")
	m.submitTodoX(func(_ context.Context, store *todo.Store) error {
		now := time.Now().Add(time.Second)
		for _, task := range []todo.Task{
			{Title: "加急任务", Source: "其他来源", Urgent: true},
			{Title: "新建任务示例", Source: "其他来源", Due: now.AddDate(0, 0, 2).Format(todo.DateLayout)},
		} {
			if _, err := store.Save(task, now); err != nil {
				return err
			}
		}
		return nil
	}, nil)
	wait(func() bool { return len(service.current.tasks) == 3 })
	position := func(title string) float32 {
		t.Helper()
		hit, err := session.Locate("button:" + title)
		check(err)
		return hit.Bounds.Y
	}
	if !(position("加急任务") < position("发版流程") && position("发版流程") < position("新建任务示例")) {
		t.Fatal("due-date sort did not preserve urgent priority")
	}
	preview("TodoX-Task-List")
	previewDropdowns("TodoX-List-Filters")
	click("全屏显示面板")
	wait(func() bool { return p.wide })
	preview("TodoX-Wide-Task-List")
	click("还原面板大小")
	wait(func() bool { return !p.wide })
	click("TodoX 设置")
	click("添加时间")
	click("保存设置")
	wait(func() bool { return !service.current.settings.SortByDue })
	selectTodoXSettingsSection(t, session, m, todoXSettingsReminders)
	check(session.ClickLabel("switch:免打扰"))
	click("保存设置")
	wait(func() bool { return service.current.settings.QuietStart == "" })
	selectTodoXSettingsSection(t, session, m, settingsStorage)
	form := m.activeTodoXSettings()
	if form.backupKeep.Text() != "9" {
		t.Fatal("the backup count did not reload")
	}
	form.backupKeep.SetText(strconv.Itoa(todoXMaxBackupKeep))
	check(session.Frame())
	wheelUp("增加保留备份数")
	if form.backupKeep.Text() != strconv.Itoa(todoXMaxBackupKeep) {
		t.Fatal("the backup count went above its upper limit")
	}
	form.backupKeep.SetText(strconv.Itoa(todoXMinBackupKeep))
	check(session.Frame())
	click("减少保留备份数")
	if form.backupKeep.Text() != strconv.Itoa(todoXMinBackupKeep) {
		t.Fatal("the backup count went below its lower limit")
	}
	click("保存设置")
	wait(func() bool { return service.current.settings.BackupKeep == todoXMinBackupKeep })
	click("返回上一页")
	if settings := service.current.settings; settings.QuietStart != "" || settings.QuietEnd != "" ||
		settings.BackupKeep != todoXMinBackupKeep {
		t.Fatalf("quiet hours or backup count did not save: %+v", settings)
	}
	if !(position("加急任务") < position("新建任务示例") && position("新建任务示例") < position("发版流程")) {
		t.Fatal("date-added sort did not preserve urgent priority")
	}
	check(session.ClickLabel("combobox:任务来源"))
	previewDropdowns("TodoX-Source-Open")
	check(session.ClickLabel("option:交付项目"))
	if _, err := session.Locate("button:加急任务"); err == nil {
		t.Fatal("source filter still showed an unrelated task")
	}
	click("完成任务")
	wait(func() bool {
		return slices.ContainsFunc(service.current.tasks, func(task todo.Task) bool {
			return task.Title == "发版流程" && task.State == todo.Done
		})
	})
	check(session.ClickLabel("tab:记录"))
	if !session.HasText("完成记录") || !session.HasText("发版流程") {
		t.Fatal("the completed task did not appear in records")
	}
	click("发版流程")
	wait(func() bool { return p.detail != nil })
	click("状态")
	click("退回一步")
	lastStage := service.current.stages[1].ID
	wait(func() bool { return p.detail.original.State == todo.Active && p.detail.original.StageID == lastStage })
}

func selectTodoXSettingsSection(t *testing.T, session *headless.Session, m *editorApp, section string) {
	t.Helper()
	if err := session.WaitFor(func(app.Snapshot) bool {
		form := m.activeTodoXSettings()
		return form != nil && form.section != "" && m.todoWorkbench().pending == nil
	}, 2*time.Second); err != nil {
		t.Fatal(err)
	}
	if m.activeTodoXSettings().wide {
		if err := session.ClickLabel("tab:" + section); err != nil {
			t.Fatal(err)
		}
		return
	}
	if err := session.ClickLabel("combobox:TodoX 设置"); err != nil {
		t.Fatal(err)
	}
	if err := session.ClickLabel("option:" + section); err != nil {
		t.Fatal(err)
	}
}

func TestTodoXTaskRollbackWhenStageIsUnavailable(t *testing.T) {
	stages := []todo.Stage{{ID: 1, Name: "进行中"}, {ID: 2, Name: "验收"}}
	for _, state := range []todo.State{todo.Active, todo.Done} {
		for _, missing := range []int64{0, 99} {
			task := todo.Task{State: state, StageID: missing}
			action := previousTodoXTaskAction(task, stages)
			if action.label == "" || action.state != todo.Pending || action.stage != 0 {
				t.Fatalf("state %d, missing stage %d: got %+v, want a rollback to pending", state, missing, action)
			}
		}
	}
	for _, task := range []todo.Task{
		{State: todo.Active, StageID: 2, Archived: true},
		{State: todo.Pending},
		{State: todo.Paused, StageID: 2},
	} {
		if action := previousTodoXTaskAction(task, stages); action.label != "" {
			t.Fatalf("task %+v should not offer rollback", task)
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
	m.todoXEnabled = true
	m.openTodoXPanel()
	service := m.todoWorkbench()
	wait := func(ready func() bool) {
		t.Helper()
		check(session.WaitFor(func(app.Snapshot) bool { return service.pending == nil && ready() }, 4*time.Second))
	}
	wait(func() bool { return service.current != nil })
	m.todoPanel.detail = m.todoPanel.newTaskForm()
	m.todoPanel.detail.title.SetText("导入前的内置待办")
	m.todoXSaveTask(m.todoPanel, m.todoPanel.detail)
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
			!bytes.Contains(request, []byte("data:image/png;base64,")) ||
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
	m.todoXEnabled = true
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
	if err := session.ClickLabel("button:待办操作"); err != nil {
		t.Fatal(err)
	}
	if err := session.ClickLabel("menuitem:AI 整理剪贴板截图"); err != nil {
		t.Fatal(err)
	}
	if err := session.WaitFor(func(app.Snapshot) bool { return p.detail != nil && p.detail.title.Text() == "核对报表" }, 4*time.Second); err != nil {
		t.Fatal(err)
	}
	if p.detail.title.Text() != "核对报表" || len(p.detail.task.Steps) != 1 || len(p.detail.task.Attachments) != 1 || len(m.todoWorkbench().current.tasks) != 0 {
		t.Fatalf("AI response did not become an unsaved draft: %s", p.detail.title.Text())
	}
}

func TestEditorUpdate403OffersOfficialCNB(t *testing.T) {
	old, oldMirror := editorUpdateHTTP, editorCNBHTTP
	editorCNBHTTP = unavailableUpdateMirror()
	editorUpdateHTTP = &http.Client{Transport: updateTestTransport(func(request *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusForbidden, Body: io.NopCloser(strings.NewReader("")), Request: request}, nil
	})}
	t.Cleanup(func() { editorUpdateHTTP, editorCNBHTTP = old, oldMirror })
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

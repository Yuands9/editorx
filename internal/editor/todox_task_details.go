package editor

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/Yuands9/editorx/internal/todox/todo"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

type todoXTaskForm struct {
	task, original                                                   todo.Task
	link                                                             todo.EditorLink
	title, source, notes, due, reminder                              ui.Field
	additionalReminders                                              []*ui.Field
	steps                                                            ui.Field
	focusTitle, focusNewStep, showSchedule, showSteps, confirmDelete bool
	section                                                          todoXTaskSection
	datePicker                                                       *todoXDatePicker
	imagePreview                                                     *todoXImagePreview
	thumbnailKey                                                     todoXAttachmentKey
	thumbnailRead                                                    *ui.EffectState[gfx.Bitmap, int]
	thumbnails                                                       map[todoXAttachmentKey]gfx.Bitmap
	defaultDue                                                       string
	dueEdited, reminderEdited                                        bool
	aiAttachmentIndex                                                int // One-based while AI is reading an attachment.
	pastedImageForAI                                                 int
	aiProfileChoices                                                 []todoXAIProfileOption
	aiHint                                                           string
	uploadID                                                         gfx.ID
	problem                                                          string
}

func (m *editorApp) todoXOpenTask(p *todoXPanel, id int64, section todoXTaskSection) {
	var task todo.Task
	var link todo.EditorLink
	m.submitTodoX(func(_ context.Context, store *todo.Store) (err error) {
		task, err = store.Task(id)
		if err != nil {
			return err
		}
		link, err = store.EditorLink(id)
		return err
	}, func(err error) {
		if err != nil || m.todoPanel != p {
			return
		}
		form := &todoXTaskForm{task: task, original: task, link: link, section: section}
		form.task.Steps = slices.Clone(task.Steps)
		form.task.Attachments = slices.Clone(task.Attachments)
		form.title.SetText(task.Title)
		form.source.SetText(task.Source)
		form.notes.SetText(task.Notes)
		form.due.SetText(task.Due)
		form.loadReminders(task.Reminders)
		p.detail = form
	})
}

func (form *todoXTaskForm) loadReminders(reminders []int64) {
	form.reminder.SetText("")
	form.additionalReminders = nil
	for index, at := range reminders {
		field := &form.reminder
		if index > 0 {
			field = &ui.Field{}
			form.additionalReminders = append(form.additionalReminders, field)
		}
		field.SetText(time.Unix(at, 0).Format(todo.TimestampLayout))
	}
}

func (m *editorApp) todoXTaskDetails(c ui.C, p *todoXPanel, data *todoXSnapshot, blocked bool) {
	f := p.detail
	f.uploadID = gfx.ID{}
	organizing := p.ai != nil && p.aiForm == f
	ui.Row(c).FillWidth().Gap(6).Items(ui.Center).Children(func() {
		if ui.Button(c.Part("back"), uiText("返回待办")).Icon(chevronLeftIcon).IconOnly().Ghost().Size(28, 28).Disabled(blocked).Clicked() {
			if organizing {
				p.clearAI()
			}
			p.detail = nil
		}
		label, fontSize := "新建任务", float32(14)
		if f.task.ID != 0 {
			label, fontSize = "编辑任务", 18
		}
		ui.Text(c, uiText(label)).Bold().FontSize(fontSize).Grow(1).MinWidth(0).Ellipsis()
		save := ui.Button(c.Part("save"), uiText("保存任务")).Height(30).Disabled(blocked || organizing || strings.TrimSpace(f.title.Text()) == "")
		if f.task.ID != 0 {
			save.Icon(todoXDoneIcon).Height(34).PadX(10).Radius(9).Shrink(0)
		}
		if save.Clicked() {
			c.After(func() { m.todoXSaveTask(p, f) })
		}
	})
	if f.problem != "" {
		ui.Wrap(c, uiText(f.problem)).FillWidth().Color(m.theme.Danger).FontSize(12)
	}
	m.todoXAIProfilePicker(c.Part("ai-model"), p, f, blocked || organizing)
	if f.aiHint != "" {
		ui.Wrap(c.Part("ai-hint"), f.aiHint).FillWidth().Muted().FontSize(12)
	} else if f.task.ID == 0 {
		ui.Wrap(c.Part("ai-hint"), uiText("粘贴截图即可自动整理，支持 Codex CLI 和视觉 API。")).FillWidth().Muted().FontSize(12)
	}
	if f.task.ID != 0 {
		m.todoXEditTaskTabs(c.Part("edit"), p, f, data, blocked)
	} else {
		ui.Scroll(c.Part("form")).FillWidth().Grow(1).MinHeight(0).Scrollbars().Children(func() {
			ui.Column(c).FillWidth().PadRight(5).Gap(8).Children(func() {
				m.todoXTaskContent(c, p, f, data, blocked)
			})
		})
	}
	m.todoXDateDialog(c.Part("date-dialog"), f)
	m.todoXImageDialog(c.Part("image-dialog"), f, blocked)
	m.todoXTaskRemoval(c.Part("delete-dialog"), p, f, blocked)
}

func (m *editorApp) todoXTaskContent(c ui.C, p *todoXPanel, f *todoXTaskForm, data *todoXSnapshot, blocked bool) {
	editing := f.task.ID != 0
	hint, titleHeight, notesHeight := "要完成什么？", float32(42), float32(84)
	if editing {
		ui.Text(c, uiText("标题")).Muted().FontSize(12)
	} else {
		hint, titleHeight, notesHeight = "例如 明天 9 点写周报", 34, 64
		ui.Row(c.Part("title-heading")).FillWidth().Items(ui.Center).Gap(4).Children(func() {
			ui.Text(c, uiText("任务内容")).Bold().Grow(1)
			label := uiText("步骤")
			if count := len(f.task.Steps); count > 0 {
				label += fmt.Sprintf(" · %d", count)
			}
			if ui.Button(c.Part("show-steps"), label).Ghost().Height(26).Disabled(blocked).Clicked() {
				f.showSteps = !f.showSteps
			}
		})
	}
	title := ui.TextField(c.Part("title"), &f.title, uiText("任务名称"), uiText(hint)).FillWidth().Height(titleHeight).Disabled(blocked)
	if title.Submitted() && !blocked && (p.ai == nil || p.aiForm != f) && strings.TrimSpace(f.title.Text()) != "" {
		c.After(func() { m.todoXSaveTask(p, f) })
	}
	if f.focusTitle {
		title.AutoFocus()
		f.focusTitle = false
	}
	if !editing && f.showSteps {
		m.todoXTaskSteps(c.Part("steps"), f, blocked)
	}
	ui.Checkbox(c.Part("urgent"), &f.task.Urgent, uiText("加急")).Height(28).Disabled(blocked || f.task.Archived)
	ui.Text(c, uiText("来源")).Muted().FontSize(12)
	ui.TextField(c.Part("source"), &f.source, uiText("来源"), uiText("客户或项目名称")).FillWidth().Height(32).Disabled(blocked)
	if f.link.Path != "" {
		label := fmt.Sprintf("%s:%d", filepath.Base(f.link.Path), f.link.Line)
		if ui.Button(c.Part("file"), label).Icon(externalLinkIcon).
			FillWidth().Height(30).Ghost().Justify(ui.Start).Ellipsis().Disabled(blocked).Clicked() {
			c.After(func() {
				m.openIDELocation(lspLocation{Range: lspRange{Start: lspPosition{Line: f.link.Line - 1}}}, f.link.Path)
			})
		}
	}
	if !editing {
		m.todoXTaskSchedule(c.Part("schedule"), f, blocked)
	}
	m.todoXTaskCategory(c.Part("category"), f, data.categories, blocked)
	m.todoXTaskProject(c.Part("project"), f, data, blocked)
	ui.Text(c, uiText("备注")).Muted().FontSize(12)
	ui.TextArea(c.Part("notes"), &f.notes, uiText("备注"), uiText("补充任务细节")).FillWidth().Height(notesHeight).Disabled(blocked)
	if editing {
		m.todoXEditTaskContentActions(c.Part("content-actions"), p, f, blocked)
	} else {
		m.todoXAttachments(c.Part("attachments"), p, f, blocked)
	}
}

func (m *editorApp) todoXTaskSchedule(c ui.C, f *todoXTaskForm, blocked bool) {
	editing := f.task.ID != 0
	if editing {
		ui.Grid(c.Part("date-fields"), 174).FillWidth().MaxWidth(460).Gap(8).Children(func() {
			if !f.task.ProjectFollowUp {
				m.todoXDateField(c.Part("due"), f, nil, blocked)
			}
			m.todoXDateField(c.Part("reminder"), f, &f.reminder, blocked)
		})
	} else {
		ui.Text(c, uiText("交付时间")).Muted().FontSize(12)
	}
	now := time.Now()
	ui.Flow(c.Part("dates")).FillWidth().Gap(4).LineGap(4).Children(func() {
		for offset, label := range []string{"今天", "明天", "后天"} {
			value := now.AddDate(0, 0, offset).Format(todo.DateLayout)
			button := ui.Button(c.Key(label), uiText(label)).Ghost().PadX(6).Height(27).FontSize(12).Disabled(blocked || f.task.ProjectFollowUp)
			if f.due.Text() == value && !f.task.ProjectFollowUp {
				button.Secondary()
			}
			if button.Clicked() {
				f.dueEdited = true
				f.due.SetText(value)
			}
		}
		if !editing && ui.Button(c.Part("details"), uiText("日期与提醒")).Icon(todoXCalendarIcon).Ghost().PadX(6).Height(27).FontSize(12).Disabled(blocked).Clicked() {
			f.showSchedule = !f.showSchedule
		}
	})
	if !editing && !f.showSchedule && !f.task.ProjectFollowUp {
		if date := f.due.Text(); date != "" && date != now.Format(todo.DateLayout) &&
			date != now.AddDate(0, 0, 1).Format(todo.DateLayout) && date != now.AddDate(0, 0, 2).Format(todo.DateLayout) {
			ui.Text(c.Part("selected-date"), date).FontSize(12).Muted()
		}
		return
	}
	if !editing {
		if !f.task.ProjectFollowUp {
			m.todoXDateField(c.Part("due"), f, nil, blocked)
		}
		m.todoXDateField(c.Part("reminder"), f, &f.reminder, blocked)
	}
	for index, field := range f.additionalReminders {
		row := c.Part("reminders").KeyInt(index)
		ui.Row(row).FillWidth().Items(ui.Center).Gap(5).Children(func() {
			ui.Column(row.Part("input")).Grow(1).MinWidth(0).Children(func() {
				m.todoXDateField(row, f, field, blocked)
			})
			if ui.Button(row.Part("remove"), uiText("移除提醒")).Icon(closeIcon).IconOnly().Ghost().Size(28, 28).Disabled(blocked).Clicked() {
				c.After(func() {
					f.additionalReminders = slices.Delete(f.additionalReminders, index, index+1)
					f.reminderEdited = true
				})
			}
		})
	}
	if !f.task.ProjectFollowUp && ui.Button(c.Part("add-reminder"), uiText("添加提醒")).Icon(plusIcon).Ghost().Small().Disabled(blocked || len(f.additionalReminders) >= 31).Clicked() {
		c.After(func() {
			f.additionalReminders = append(f.additionalReminders, &ui.Field{})
			f.reminderEdited = true
		})
	}
	repeats := []todo.Repeat{todo.NoRepeat, todo.Daily, todo.Weekly}
	if f.task.Repeat > todo.Weekly {
		repeats = append(repeats, f.task.Repeat)
	}
	ui.Select(c.Part("repeat"), &f.task.Repeat, repeats, func(repeat todo.Repeat) string {
		switch repeat {
		case todo.Daily:
			return uiText("每天")
		case todo.Weekly:
			return uiText("每周")
		case todo.Weekdays:
			return uiText("工作日")
		case todo.SelectedWeekdays:
			return uiText("指定星期")
		case todo.Monthly:
			return uiText("每月")
		case todo.EveryNDays:
			return fmt.Sprintf(uiText("每隔 %d 天"), f.task.RepeatInterval)
		default:
			return uiText("不重复")
		}
	}).Label(uiText("重复")).FillWidth().Height(30).Disabled(blocked || f.task.ProjectFollowUp)
}

func (m *editorApp) todoXTaskProject(c ui.C, f *todoXTaskForm, data *todoXSnapshot, blocked bool) {
	projectIDs := []int64{0}
	var project todo.Project
	projectNames := map[int64]string{0: uiText("无项目")}
	for _, item := range data.projects {
		projectIDs = append(projectIDs, item.ID)
		projectNames[item.ID] = item.Name
		if item.ID == f.task.ProjectID {
			project = item
		}
	}
	if len(projectIDs) <= 1 {
		return
	}
	prior := f.task.ProjectID
	ui.Select(c.Part("name"), &f.task.ProjectID, projectIDs, func(id int64) string { return projectNames[id] }).
		Label(uiText("任务项目")).FillWidth().Height(30).Disabled(blocked)
	if f.task.ProjectID != prior {
		f.task.ProjectPhaseID, f.task.ProjectFollowUp = 0, false
		return
	}
	if len(project.Phases) == 0 {
		return
	}
	phaseIDs := []int64{0}
	phaseNames := map[int64]string{0: uiText("无项目阶段")}
	for _, phase := range project.Phases {
		phaseIDs = append(phaseIDs, phase.ID)
		phaseNames[phase.ID] = phase.Name
	}
	ui.Select(c.Part("phase"), &f.task.ProjectPhaseID, phaseIDs, func(id int64) string { return phaseNames[id] }).
		Label(uiText("任务阶段")).FillWidth().Height(30).Disabled(blocked)
	ui.Checkbox(c.Part("follow-up"), &f.task.ProjectFollowUp, uiText("项目跟进提醒")).
		Height(28).Disabled(blocked || f.task.ProjectPhaseID == 0)
	if f.task.ProjectPhaseID == 0 {
		f.task.ProjectFollowUp = false
	}
}

func (m *editorApp) todoXTaskSteps(c ui.C, f *todoXTaskForm, blocked bool) {
	ui.Text(c, uiText("子任务")).Bold().FontSize(12)
	for index := range f.task.Steps {
		step := &f.task.Steps[index]
		ui.Row(c.Key(fmt.Sprintf("step-%d", index))).FillWidth().Items(ui.Center).Children(func() {
			ui.Checkbox(c.Part("done"), &step.Done, step.Title).Grow(1).MinWidth(0).Ellipsis().Disabled(blocked)
			if ui.Button(c.Part("remove"), uiText("移除子任务")).Icon(closeIcon).IconOnly().Ghost().Size(26, 26).Disabled(blocked).Clicked() {
				c.After(func() { f.task.Steps = slices.Delete(f.task.Steps, index, index+1) })
			}
		})
	}
	newStep := ui.TextField(c.Part("add"), &f.steps, uiText("添加子任务"), uiText("子任务 · Enter 添加")).FillWidth().Height(30).Disabled(blocked)
	if newStep.Submitted() && !blocked {
		if title := strings.TrimSpace(f.steps.Text()); title != "" {
			f.task.Steps = append(f.task.Steps, todo.Step{Position: -1, Title: title})
			f.steps.SetText("")
		}
	}
}

func (m *editorApp) todoXSaveTask(p *todoXPanel, f *todoXTaskForm) {
	task := f.task
	task.Title, task.Notes, task.Due = strings.TrimSpace(f.title.Text()), f.notes.Text(), strings.TrimSpace(f.due.Text())
	task.Source = strings.TrimSpace(f.source.Text())
	task.ReminderAt, task.Reminders = 0, []int64{}
	for index, field := range append([]*ui.Field{&f.reminder}, f.additionalReminders...) {
		value := strings.TrimSpace(field.Text())
		if value == "" {
			continue
		}
		reminder, err := time.ParseInLocation(todo.TimestampLayout, value, time.Local)
		if err != nil {
			f.problem = fmt.Sprintf(uiText("第 %d 条提醒的格式应为 YYYY-MM-DD HH:MM。"), index+1)
			f.showSchedule, f.section = true, todoXTaskScheduleTab
			return
		}
		at := reminder.Unix()
		for _, original := range f.original.Reminders {
			if time.Unix(original, 0).Format(todo.TimestampLayout) == value && !slices.Contains(task.Reminders, original) {
				at = original
				break
			}
		}
		task.Reminders = append(task.Reminders, at)
		if task.ReminderAt == 0 || at < task.ReminderAt {
			task.ReminderAt = at
		}
	}
	now := time.Now()
	if task.ID == 0 {
		if task.Source == "" {
			task.Source = "EditorX"
		}
		if f.link.Path == "" && !task.ProjectFollowUp {
			if parsed, ok := todo.ParseQuickEntry(task.Title, now); ok {
				task.Title = parsed.Title
				if !f.dueEdited && task.Due == f.defaultDue {
					task.Due = parsed.Due
				}
				if !f.reminderEdited && task.ReminderAt == 0 && !parsed.Reminder.IsZero() {
					task.ReminderAt = parsed.Reminder.Unix()
					task.Reminders = append(task.Reminders, task.ReminderAt)
				}
			}
		}
	}
	task.Steps = slices.Clone(task.Steps)
	if step := strings.TrimSpace(f.steps.Text()); step != "" {
		task.Steps = append(task.Steps, todo.Step{Position: -1, Title: step})
	}
	task.Attachments = slices.Clone(task.Attachments)
	link, original := f.link, f.original
	f.problem = ""
	m.submitTodoX(func(_ context.Context, store *todo.Store) error {
		if task.ID != 0 {
			latest, err := store.Task(task.ID)
			if err != nil {
				return err
			}
			if !reflect.DeepEqual(latest, original) {
				return errors.New("任务已更新，请返回列表后重新编辑。")
			}
		}
		if task.ID == 0 && link.Path != "" {
			_, err := store.SaveEditorTask(task, link, now)
			return err
		}
		_, err := store.SaveWithPriority(task, now)
		return err
	}, func(err error) {
		if err != nil {
			f.problem = err.Error()
			return
		}
		m.desktop.reactTodoX(todoXTaskSaveReaction(original, task))
		if p.detail == f {
			p.detail = nil
		}
	})
}

func (m *editorApp) todoXTaskRemoval(c ui.C, p *todoXPanel, f *todoXTaskForm, blocked bool) {
	ui.ModalWith(c, &f.confirmDelete, uiText("删除任务？"), ui.ModalSpec{Width: 400}, func() {
		ui.Wrap(c, f.original.Title).FillWidth().Bold()
		ui.Wrap(c, uiText("任务、步骤和附件将永久删除。")).FillWidth().Muted().FontSize(12)
	}, func() {
		if ui.Button(c.Part("cancel"), uiText("取消")).Ghost().AutoFocus().Clicked() {
			f.confirmDelete = false
		}
		if ui.Button(c.Part("confirm"), uiText("确认删除")).Destructive().Disabled(blocked).Clicked() {
			c.After(func() {
				f.confirmDelete = false
				p.clearAI()
				m.submitTodoX(func(_ context.Context, store *todo.Store) error { return store.Delete(f.task.ID) }, func(err error) {
					if err == nil && p.detail == f {
						p.detail = nil
					}
				})
			})
		}
	})
}

func (m *editorApp) todoXAttachments(c ui.C, p *todoXPanel, f *todoXTaskForm, blocked bool) {
	editing := f.task.ID != 0
	if !editing {
		ui.Row(c.Part("attachment-heading")).FillWidth().Items(ui.Center).Gap(4).Children(func() {
			label := uiText("附件")
			if count := len(f.task.Attachments); count > 0 {
				label += fmt.Sprintf(" · %d", count)
			}
			ui.Text(c, label).Bold().FontSize(12).Grow(1)
			if picture := slices.IndexFunc(f.task.Attachments, todoXIsPictureAttachment); picture >= 0 {
				if ui.Button(c.Part("organize"), uiText("AI 整理附件")).Icon(aiIcon).Ghost().
					Height(28).FontSize(12).Disabled(blocked || p.ai != nil).Clicked() {
					c.After(func() { m.todoXOrganizeAttachedPicture(p, f, picture) })
				}
			}
			if ui.Button(c.Part("paste"), uiText("粘贴图片")).Ghost().Height(28).Disabled(blocked).Clicked() {
				c.After(func() { m.todoXPaste(p, f, true) })
			}
		})
	}
	const uploadLabel = "拖入或点击上传"
	upload := ui.Row(c.Part("upload")).FillWidth().Height(36).Center().Gap(6).Radius(8).
		Border(1, m.theme.Border).Dashed()
	f.uploadID = ui.ID(c.Part("upload-action"))
	upload.HitWith(f.uploadID, uiText(uploadLabel), gfx.HitOptions{Role: gfx.RoleButton, Disabled: blocked}).
		Hover(ui.Look{}.Background(m.theme.Hover)).Focus(ui.Look{}.Background(m.theme.Hover)).
		Children(func() {
			ui.Icon(c, linkIcon).Size(15, 15).Color(m.theme.MutedForeground)
			ui.Text(c, uiText(uploadLabel)).FontSize(12).Muted()
		})
	if upload.Clicked() {
		c.After(func() { m.todoXAddAttachments(p, f) })
	}
	m.todoXLoadAttachmentThumbnails(c.Part("thumbnails"), f)
	for index, attachment := range f.task.Attachments {
		card := c.KeyInt(index)
		container := ui.Column(card).FillWidth().Radius(8).Pad(5).Gap(4).Background(m.theme.CardElevated)
		if editing {
			container.Pad(8).Gap(6).Border(1, m.theme.Border)
		}
		container.Children(func() {
			if todoXIsPictureAttachment(attachment) && attachment.Size > 0 {
				m.todoXInlineAttachment(card.Part("image"), p, f, attachment, blocked)
			}
			m.todoXAttachmentActions(card.Part("actions"), p, f, index, attachment, blocked)
		})
	}
}

func (m *editorApp) todoXAttachmentActions(row ui.C, p *todoXPanel, f *todoXTaskForm, index int, attachment todo.Attachment, blocked bool) {
	ui.Row(row).FillWidth().Items(ui.Center).Children(func() {
		icon := fileIcon
		if todoXIsPictureAttachment(attachment) {
			icon = imageIcon
		}
		ui.Icon(row, icon).Size(15, 15).Shrink(0).Muted()
		ui.Text(row, attachment.Name).Grow(1).MinWidth(0).Ellipsis().PadX(6).FontSize(12)
		if f.task.ID != 0 && todoXIsPictureAttachment(attachment) {
			if ui.Button(row.Part("organize"), uiText("AI 识图")).Ghost().Small().PadX(6).
				Shrink(0).Disabled(blocked || p.ai != nil).Clicked() {
				row.After(func() { m.todoXOrganizeAttachedPicture(p, f, index) })
			}
		}
		if ui.Button(row.Part("export"), uiText("另存附件")).Icon(downloadIcon).IconOnly().Ghost().
			Size(26, 26).Disabled(blocked).Clicked() {
			row.After(func() { m.todoXSaveAttachment(f, attachment) })
		}
		if ui.Button(row.Part("remove"), uiText("移除附件")+" "+attachment.Name).Icon(closeIcon).IconOnly().Ghost().
			Size(26, 26).Disabled(blocked).Clicked() {
			row.After(func() {
				f.task.Attachments = slices.Delete(f.task.Attachments, index, index+1)
				delete(f.thumbnails, todoXImageKey(attachment))
				if index+1 == f.aiAttachmentIndex {
					p.clearAI()
				} else if index+1 < f.aiAttachmentIndex {
					f.aiAttachmentIndex--
				}
				if index+1 == f.pastedImageForAI {
					f.pastedImageForAI, f.aiHint = 0, ""
				} else if index+1 < f.pastedImageForAI {
					f.pastedImageForAI--
				}
			})
		}
	})
}

func todoXAttachmentCapacity(attachments []todo.Attachment) int64 {
	remaining := int64(todo.MaxTaskAttachmentBytes)
	for _, attachment := range attachments {
		remaining -= attachment.Size
	}
	return max(0, min(remaining, todo.MaxAttachmentBytes))
}

func (m *editorApp) todoXAddAttachments(p *todoXPanel, f *todoXTaskForm) {
	paths, err := app.OpenFiles(app.OpenFileOptions{Title: uiText("添加任务附件"), AllowMultiple: true})
	if err != nil {
		if !errors.Is(err, app.ErrCanceled) {
			f.problem = err.Error()
		}
		return
	}
	m.todoXAddAttachmentPaths(p, f, paths)
}

func (m *editorApp) todoXAddAttachmentPaths(p *todoXPanel, f *todoXTaskForm, paths []string, pasted ...bool) {
	f.problem = ""
	existing := slices.Clone(f.task.Attachments)
	var added []todo.Attachment
	m.submitTodoX(func(ctx context.Context, _ *todo.Store) error {
		for _, path := range paths {
			if err := ctx.Err(); err != nil {
				return err
			}
			remaining := todoXAttachmentCapacity(existing)
			if remaining == 0 {
				return errors.New("任务附件累计不能超过 100 MB")
			}
			bytes, err := readTodoXAttachment(path, remaining)
			if err != nil {
				return err
			}
			attachment := todo.Attachment{Name: filepath.Base(path), Size: int64(len(bytes)), Data: bytes}
			existing = append(existing, attachment)
			added = append(added, attachment)
		}
		return nil
	}, func(err error) {
		if err != nil || m.todoPanel != p || p.detail != f {
			return
		}
		index := len(f.task.Attachments)
		f.task.Attachments = append(f.task.Attachments, added...)
		if len(pasted) != 0 && pasted[0] && len(added) == 1 && todoXIsPictureAttachment(added[0]) {
			m.todoXPastedImage(p, f, index)
		}
	})
}

func (m *editorApp) todoXSaveAttachment(f *todoXTaskForm, attachment todo.Attachment) {
	path, err := app.SaveFile(app.SaveFileOptions{Title: uiText("另存附件"), SuggestedName: filepath.Base(attachment.Name)})
	if err != nil || path == "" {
		if err != nil && !errors.Is(err, app.ErrCanceled) {
			f.problem = err.Error()
		}
		return
	}
	id := f.task.ID
	f.problem = ""
	m.submitTodoX(func(ctx context.Context, store *todo.Store) error {
		if err := checkTodoXExportDestination(store.Dir, path); err != nil {
			return err
		}
		if attachment.ID != 0 {
			var err error
			attachment, err = store.AttachmentContext(ctx, id, attachment.ID)
			if err != nil {
				return err
			}
		}
		file, cleanup, err := store.CreateExportFile(path, ".todox-attachment-*.tmp")
		if err != nil {
			return err
		}
		defer cleanup()
		if _, err = file.Write(attachment.Data); err != nil {
			return err
		}
		if err = file.Sync(); err != nil {
			return err
		}
		if err = file.Close(); err != nil {
			return err
		}
		if err = ctx.Err(); err != nil {
			return err
		}
		return replaceSavedFile(file.Name(), path)
	}, nil)
}

func readTodoXAttachment(path string, remaining int64) ([]byte, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("请选择普通文件")
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	info, err = file.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("请选择普通文件")
	}
	if info.Size() > remaining {
		return nil, fmt.Errorf("附件过大：%s（单个最多 25 MB，任务累计最多 100 MB）", filepath.Base(path))
	}
	// A single allocation per attachment bounds peak memory even for large batches.
	data := make([]byte, info.Size())
	if _, err := io.ReadFull(file, data); err != nil {
		return nil, err
	}
	var tail [1]byte
	if _, err := file.Read(tail[:]); err != io.EOF {
		return nil, errors.New("文件读取期间内容发生变化")
	}
	return data, nil
}

package editor

import (
	"bytes"
	"context"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/Yuands9/editorx/internal/todox/todo"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/window"
)

// TodoX's fields accept images and file paths alongside Viva's native text paste.
func (m *editorApp) withTodoXPaste(config app.Config) app.Config {
	textInput := config.TextInput
	config.TextInput = func(ctx window.TextInputContext) *window.TextInput {
		input := textInput(ctx)
		p := m.todoPanel
		if input == nil || input.Editor == nil || ctx.Secure || p == nil || p.detail == nil {
			return input
		}
		f := p.detail
		if ctx.ID != f.title.ID && ctx.ID != f.source.ID && ctx.ID != f.notes.ID &&
			ctx.ID != f.due.ID && ctx.ID != f.reminder.ID && ctx.ID != f.steps.ID {
			return input
		}
		editor := input.Editor
		wrapped := *input
		wrapped.Editor, wrapped.State = nil, app.TextStateOf(editor)
		wrapped.OnEvent = func(event window.TextEvent) (window.TextState, error) {
			paste := event.Kind == window.TextPaste || event.Kind == window.TextPasteNoText
			if paste && !editor.CompositionActive() && m.todoXPaste(p, f, false) {
				state := app.TextStateOf(editor)
				state.Redraw = true
				return state, nil
			}
			if input.OnEvent != nil {
				return input.OnEvent(event)
			}
			event.Apply(editor)
			return app.TextStateOf(editor), nil
		}
		return &wrapped
	}
	return config
}

func (m *editorApp) todoXPasteShortcut(event gfx.KeyEvent) bool {
	p := m.todoPanel
	return p != nil && p.detail != nil && !event.Release && !event.Repeat && event.Modifiers == gfx.ModifierControl &&
		strings.EqualFold(event.Text, "v") && !event.Target.IsZero() && event.Target == p.detail.uploadID &&
		m.todoXPaste(p, p.detail, false)
}

func (m *editorApp) todoXPaste(p *todoXPanel, f *todoXTaskForm, explicit bool) bool {
	if m.todoPanel != p || p.detail != f || m.appSettings.open || m.interactionBlocked() || m.todoWorkbench().pending != nil {
		return false
	}
	if paths, err := app.ClipboardFiles(); err == nil && len(paths) != 0 {
		m.todoXAddAttachmentPaths(p, f, paths)
		return true
	}
	if app.HasClipboardImage() {
		picture, err := app.ClipboardImagePNG()
		if err == nil && len(picture) == 0 {
			err = app.ErrNoImage
		}
		if err != nil {
			f.problem = err.Error()
			return true
		}
		f.problem = ""
		alreadyAttached := slices.ContainsFunc(f.task.Attachments, func(file todo.Attachment) bool {
			return len(file.Data) != 0 && bytes.Equal(file.Data, picture)
		})
		if !alreadyAttached {
			if int64(len(picture)) > todoXAttachmentCapacity(f.task.Attachments) {
				f.problem = uiText("截图超出任务的剩余附件空间")
				return true
			}
			f.task.Attachments = append(f.task.Attachments, todoXClipboardAttachment(picture))
		}
		return true
	}
	if !explicit {
		return false
	}
	f.problem = uiText("剪贴板里没有可用的图片或文件。")
	return true
}

func todoXClipboardAttachment(picture []byte) todo.Attachment {
	name := "截图-" + time.Now().Format("20060102-150405.000") + ".png"
	return todo.Attachment{Name: name, Size: int64(len(picture)), Data: picture}
}

func todoXIsPictureAttachment(file todo.Attachment) bool {
	switch strings.ToLower(filepath.Ext(file.Name)) {
	case ".png", ".jpg", ".jpeg", ".webp", ".gif", ".bmp":
		return file.Size > 0 && (file.ID != 0 || strings.HasPrefix(http.DetectContentType(file.Data), "image/"))
	}
	return false
}

func (m *editorApp) todoXOrganizeAttachedPicture(p *todoXPanel, f *todoXTaskForm, index int) {
	if m.todoPanel != p || p.detail != f || p.ai != nil {
		return
	}
	file := f.task.Attachments[index]
	start := func() {
		m.startTodoXOrganization(p, f, "", file.Data)
		if p.aiForm == f {
			f.aiAttachmentIndex = index + 1
		}
	}
	if file.ID == 0 {
		start()
		return
	}
	id := f.task.ID
	m.submitTodoX(func(_ context.Context, store *todo.Store) error {
		var err error
		file, err = store.Attachment(id, file.ID)
		return err
	}, func(err error) {
		if err == nil && m.todoPanel == p && p.detail == f {
			start()
		}
	})
}

func (m *editorApp) todoXAttachmentDrop(event gfx.FileDropEvent) bool {
	p := m.todoPanel
	if m.appSettings.open || p == nil || p.detail == nil || event.Target.IsZero() || event.Target != p.detail.uploadID {
		return false
	}
	if event.Phase == gfx.FileDropDrop && len(event.Paths) > 0 && m.todoWorkbench().pending == nil {
		m.todoXAddAttachmentPaths(p, p.detail, slices.Clone(event.Paths))
	}
	return event.Phase == gfx.FileDropOver || event.Phase == gfx.FileDropDrop
}

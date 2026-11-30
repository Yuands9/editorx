package editor

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"slices"

	"github.com/Yuands9/editorx/internal/todox/todo"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

type todoXAttachmentKey struct {
	id   int64
	data *byte
}

func todoXImageKey(attachment todo.Attachment) todoXAttachmentKey {
	if attachment.ID == 0 && len(attachment.Data) > 0 {
		return todoXAttachmentKey{data: &attachment.Data[0]}
	}
	return todoXAttachmentKey{id: attachment.ID}
}

func (m *editorApp) todoXLoadAttachmentThumbnails(c ui.C, form *todoXTaskForm) {
	if form.thumbnailRead != nil {
		ui.Effect(c, form.thumbnailRead, 0)
		bitmap, _, ready := form.thumbnailRead.Take()
		if !ready {
			return
		}
		if slices.ContainsFunc(form.task.Attachments, func(attachment todo.Attachment) bool {
			return todoXImageKey(attachment) == form.thumbnailKey
		}) {
			if form.thumbnails == nil {
				form.thumbnails = make(map[todoXAttachmentKey]gfx.Bitmap)
			}
			form.thumbnails[form.thumbnailKey] = bitmap
		}
		form.thumbnailRead = nil
	}
	if form.imagePreview != nil {
		return
	}
	store := m.todoWorkbench().database
	for _, attachment := range form.task.Attachments {
		if attachment.Size == 0 || !todoXIsPictureAttachment(attachment) {
			continue
		}
		key := todoXImageKey(attachment)
		if _, cached := form.thumbnails[key]; cached {
			continue
		}
		taskID := form.task.ID
		form.thumbnailKey = key
		form.thumbnailRead = ui.NewEffect[gfx.Bitmap, int](func(ctx context.Context) (gfx.Bitmap, error) {
			file, err := todoXImageAttachment(ctx, store, taskID, attachment)
			if err != nil {
				return gfx.Bitmap{}, err
			}
			picture, err := decodeImageAtSize(bytes.NewReader(file.Data), file.Size, image.Pt(560, 320))
			if err != nil {
				return gfx.Bitmap{}, err
			}
			return picture.bitmap, nil
		})
		ui.Effect(c, form.thumbnailRead, 0)
		return
	}
}

func (m *editorApp) todoXInlineAttachment(c ui.C, panel *todoXPanel, form *todoXTaskForm, attachment todo.Attachment, blocked bool) {
	bitmap, cached := form.thumbnails[todoXImageKey(attachment)]
	if !validImageBitmap(bitmap) {
		label, height := "正在加载图片…", float32(148)
		if cached {
			label, height = "无法预览此图片", 32
		}
		ui.Row(c).FillWidth().Height(height).Center().Children(func() {
			ui.Text(c, uiText(label)).FontSize(12).Muted()
		})
		return
	}
	button := ui.Row(c).FillWidth().Height(148).Radius(6).Clip().
		HitWith(ui.ID(c), uiText("查看原图")+" "+attachment.Name, gfx.HitOptions{Role: gfx.RoleButton, Disabled: blocked, Cursor: gfx.PointerCursorHand})
	button.Draw(func(d *ui.DrawContext) {
		zoom := min(d.Rect.Width/float32(bitmap.Width), d.Rect.Height/float32(bitmap.Height)) * d.Canvas.PixelScale()
		components.PaintImageView(d.Canvas, m.theme, d.Rect, components.ImageViewOptions{Bitmap: bitmap, Zoom: min(zoom, 1)})
	})
	if button.Clicked() {
		c.After(func() { m.todoXOpenImage(panel, form, attachment) })
	}
}

func todoXImageAttachment(ctx context.Context, store *todo.Store, taskID int64, attachment todo.Attachment) (todo.Attachment, error) {
	if err := ctx.Err(); err != nil {
		return todo.Attachment{}, err
	}
	if attachment.ID != 0 {
		return store.AttachmentContext(ctx, taskID, attachment.ID)
	}
	return attachment, nil
}

type todoXImagePreview struct {
	open       bool
	attachment todo.Attachment
	picture    *imageDocument
	problem    string
}

func (m *editorApp) todoXOpenImage(panel *todoXPanel, form *todoXTaskForm, attachment todo.Attachment) {
	preview := &todoXImagePreview{open: true, attachment: attachment}
	id := form.task.ID
	var picture *imageDocument
	if !m.submitTodoX(func(ctx context.Context, store *todo.Store) error {
		file, err := todoXImageAttachment(ctx, store, id, attachment)
		if err != nil {
			return err
		}
		picture, err = decodeImage(bytes.NewReader(file.Data), file.Size)
		return err
	}, func(err error) {
		if m.todoPanel != panel || panel.detail != form || form.imagePreview != preview {
			return
		}
		if err != nil {
			preview.problem = err.Error()
			return
		}
		preview.picture = picture
	}) {
		return
	}
	form.imagePreview = preview
}

func (m *editorApp) todoXImageDialog(c ui.C, form *todoXTaskForm, blocked bool) {
	preview := form.imagePreview
	if preview == nil {
		return
	}
	if ui.ModalWith(c, &preview.open, preview.attachment.Name, ui.ModalSpec{Width: 780, Height: 540}, func() {
		if preview.problem != "" {
			ui.Wrap(c, preview.problem).FillWidth().Color(m.theme.Danger)
			return
		}
		picture := preview.picture
		if picture == nil {
			ui.Text(c, uiText("正在加载图片…")).Muted()
			return
		}
		ui.Column(c).Fill().Gap(6).Children(func() {
			ui.Row(c.Part("controls")).FillWidth().Items(ui.Center).Gap(5).Children(func() {
				if ui.Button(c.Part("fit"), uiText("适应窗口")).Ghost().Height(28).Clicked() {
					picture.zoom, picture.pan = 0, gfx.Point{}
				}
				if ui.Button(c.Part("original"), uiText("原始尺寸")).Ghost().Height(28).Clicked() {
					picture.zoom, picture.pan = 1, gfx.Point{}
				}
				ui.Slot(c).Grow(1)
				ui.Text(c, fmt.Sprintf("%d × %d px", picture.bitmap.Width, picture.bitmap.Height)).FontSize(11).Muted()
			})
			m.imageViewport(c.Part("image"), picture)
		})
	}, func() {
		if ui.Button(c.Part("save"), uiText("另存附件")).Icon(downloadIcon).Ghost().Disabled(blocked).Clicked() {
			c.After(func() { m.todoXSaveAttachment(form, preview.attachment) })
		}
		if ui.Button(c.Part("close"), uiText("关闭")).Clicked() {
			form.imagePreview = nil
		}
	}) {
		form.imagePreview = nil
	}
}

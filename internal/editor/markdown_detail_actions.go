package editor

import (
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

func (input *markdownPreviewInput) markdownDetailAction(id gfx.ID) func() {
	for index, detail := range input.preview.View.Details() {
		if input.detailPart(index) != id {
			continue
		}
		return func() {
			if input.collapsedDetails == nil {
				input.collapsedDetails = make(map[int]bool)
			}
			if detail.Collapsed {
				delete(input.collapsedDetails, detail.Start)
			} else {
				input.collapsedDetails[detail.Start] = true
			}
			input.preview.Relayout()
		}
	}
	return nil
}

func (input *markdownPreviewInput) detailPart(index int) gfx.ID {
	return input.preview.TaskPart(len(input.preview.View.Tasks()) + 1 + index)
}

func (input *markdownPreviewInput) drawMarkdownDetails(d *ui.DrawContext) {
	for index, detail := range input.preview.View.Details() {
		bounds := detail.Bounds.Offset(d.Rect.X, d.Rect.Y-input.preview.Offset)
		if bounds.Y < d.Rect.Y || bounds.Bottom() > d.Rect.Bottom() || bounds.Right() > d.Rect.Right() {
			continue
		}
		icon, label := chevronDownIcon, "收起折叠块"
		if detail.Collapsed {
			icon, label = chevronRightIcon, "展开折叠块"
		}
		id := input.detailPart(index)
		if d.Canvas.Hovered() == id || d.Canvas.FocusVisible() == id {
			d.Canvas.Rounded(bounds, 4, d.Theme.Muted)
		}
		d.Canvas.DrawIcon(icon,
			gfx.Rect{X: bounds.X + (bounds.Width-12)/2, Y: bounds.Y + (bounds.Height-12)/2, Width: 12, Height: 12}, d.Theme.Foreground)
		d.Canvas.HitWithOptions(id, bounds, uiText(label), gfx.HitOptions{
			Role: gfx.RoleButton, Cursor: gfx.PointerCursorHand, Disabled: input.blocked,
		})
	}
}

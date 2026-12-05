package editor

import (
	"strings"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

const markdownCodeHeader = 25

func (input *markdownPreviewInput) drawCodeActions(d *ui.DrawContext) {
	if input.preview == nil || d.Rect.Width < 76 {
		return
	}
	look := components.MarkdownLookFor(*d.Theme)
	const side = 9
	const buttonWidth = 52
	for index, code := range input.preview.Codes() {
		bounds := code.Bounds.Offset(d.Rect.X, d.Rect.Y-input.preview.Offset)
		header := gfx.Rect{X: bounds.X + side, Y: bounds.Y + 5, Width: bounds.Width - 2*side, Height: 23}
		if header.Width < buttonWidth || header.Y < d.Rect.Y || header.Bottom() > d.Rect.Bottom() {
			continue
		}
		button := gfx.Rect{X: header.Right() - buttonWidth, Y: header.Y, Width: buttonWidth, Height: header.Height}
		id := input.preview.CodePart(index)
		fill := look.InlineCodeFill
		if d.Canvas.Hovered() == id && !input.blocked {
			fill = d.Theme.Hover
		}
		if d.Canvas.FocusVisible() == id {
			d.Canvas.RoundedBorder(button, 5, 1, d.Theme.Primary, fill)
		} else {
			d.Canvas.Rounded(button, 5, fill)
		}
		d.Canvas.LabelCenter(uiText("复制"), button, gfx.TextStyle{Size: 12, Weight: gfx.WeightMedium, Color: look.Text})
		d.Canvas.HitWithOptions(id, button, uiText("复制代码块"), gfx.HitOptions{
			Role: gfx.RoleButton, Cursor: gfx.PointerCursorHand, Disabled: input.blocked,
		})
		language, _, _ := strings.Cut(strings.TrimSpace(code.Info), " ")
		if language != "" {
			header.Width -= buttonWidth + side
			d.Canvas.Label(language, header, gfx.TextStyle{Size: 11, Weight: gfx.WeightMedium, Color: look.Muted})
		}
	}
}

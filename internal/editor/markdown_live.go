package editor

import (
	"strings"

	"github.com/Yuands9/editorx/internal/markdownoutput/markdownsyntax"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/window"
)

type markdownLiveInput struct {
	app              *editorApp
	tab              *editorTab
	enabled          bool
	dragging         bool
	revealAtCaret    bool
	follow           bool
	caret            gfx.Rect
	caretVisible     bool
	goalX            float32
	hasGoal          bool
	markedSource     text.Range
	compositionOwned bool
	textInput        window.TextInput
}

func (live *markdownLiveInput) available() bool {
	return live.enabled && live.app.active == live.tab && !live.app.interactionBlocked() &&
		!live.tab.source.readOnly && live.tab.protection == nil
}

// The text editor is shared with the source pane. Track input ownership so
// that pane can paint the committed text during this surface's preedit.
func (live *markdownLiveInput) ownsComposition() bool {
	return live.compositionOwned && live.tab.source.text.CompositionActive()
}

func (live *markdownLiveInput) OffsetAt(point gfx.Point) (int, bool) {
	if !live.available() || live.tab.markdownInput.source != live.tab.source.text.String() {
		return 0, false
	}
	return live.tab.markdown.View.SourceOffsetAt(point)
}

func (live *markdownLiveInput) CaretBounds() (gfx.Rect, bool) {
	return live.caret, live.caretVisible
}

func (live *markdownLiveInput) place(event gfx.PointerEvent) gfx.EventResult {
	if !live.available() {
		return gfx.EventResult{}
	}
	tab := live.tab
	editor := tab.source.text
	point := gfx.Point{X: event.X, Y: event.Y}
	switch {
	case event.Kind == gfx.PointerDown && event.Button == gfx.PointerButtonPrimary:
		offset, ok := live.OffsetAt(point)
		if editor.CompositionActive() {
			return gfx.EventResult{Handled: true}
		}
		if !ok {
			live.app.status = uiText("此处请在 Markdown 源码中编辑")
			return gfx.EventResult{Handled: true, Repaint: true}
		}
		if metadata, ok := markdownsyntax.Metadata(editor.String()); ok && offset < metadata.End {
			live.app.status = uiText("此处请在 Markdown 源码中编辑")
			return gfx.EventResult{Handled: true, Repaint: true}
		}
		editor.BreakUndoGroup()
		index := editor.RuneIndex(offset)
		if event.ClickCount == 2 {
			editor.SetSelection(text.WordRange(editor.String(), index))
		} else {
			editor.MoveTo(index, event.Modifiers&gfx.ModifierShift != 0)
		}
		live.dragging = event.ClickCount <= 1
		live.revealAtCaret = true
		live.follow, live.hasGoal = true, false
		return gfx.EventResult{Handled: true, Focus: tab.markdownInput.id, Repaint: true}
	case event.Kind == gfx.PointerMove && live.dragging && event.Captured:
		if offset, ok := live.OffsetAt(point); ok {
			editor.MoveTo(editor.RuneIndex(offset), true)
		}
		return gfx.EventResult{Handled: true, Repaint: true, PreferLatestFrame: true}
	case event.Kind == gfx.PointerUp || event.Kind == gfx.PointerExit:
		dragging := live.dragging
		live.dragging = false
		if event.Kind == gfx.PointerUp && tab.markdownInput.formatBrush != 0 {
			live.applyMarkdownFormat()
		}
		return gfx.EventResult{Handled: dragging, Repaint: dragging}
	}
	return gfx.EventResult{}
}

func (live *markdownLiveInput) jumpSource(offset int) {
	if !live.available() || live.tab.markdownInput.source != live.tab.source.text.CommittedString() ||
		live.tab.source.text.CompositionActive() {
		return
	}
	tab := live.tab
	if tab.markdownMode == "预览" {
		tab.markdownMode = "分屏"
	}
	tab.source.text.MoveTo(tab.source.text.RuneIndex(offset), false)
	tab.source.focus = true
	live.app.invalidator.Invalidate()
}

func (live *markdownLiveInput) native(context window.TextInputContext) *window.TextInput {
	if !live.available() || context.ID != live.tab.markdownInput.id {
		return nil
	}
	live.textInput.State = app.TextStateOf(live.tab.source.text)
	live.textInput.OnEvent = live.onText
	live.textInput.HideNativeOverlays = true
	live.textInput.NavigationKeys = true
	return &live.textInput
}

func (live *markdownLiveInput) document() *markdown.Document {
	live.tab.markdown.Source = live.tab.source.text.CommittedString()
	return live.tab.markdown.ParsedDocument()
}

func (live *markdownLiveInput) update(focused bool) {
	tab := live.tab
	preview := &tab.markdown
	preview.Style.Live = live.enabled
	preview.LiveFocused = focused && live.enabled
	preview.Style.Source = ""
	if !live.enabled {
		preview.Style.Reveal = markdown.InlineObject{}
		preview.Style.ActiveCode = 0
		live.dragging, live.caretVisible = false, false
		return
	}
	preview.Style.Source = preview.Source
	editor := tab.source.text
	if preview.Source != editor.String() {
		preview.LiveFocused = false
		return
	}
	at := editor.ByteOffset(editor.Caret())
	if !live.dragging {
		preview.Style.Reveal = markdown.InlineObject{}
		preview.Style.ActiveCode = 0
		if preview.LiveFocused && live.revealAtCaret {
			doc := markdownContentDocument(preview.ParsedDocument(), at)
			if object := doc.InlineObjectAt(at); at < object.End {
				preview.Style.Reveal = object
			}
			if block := markdownLiveBlock(doc, at); block != nil && block.Kind == markdown.Code {
				preview.Style.ActiveCode = block.Start + 1
			}
		}
	}
	preview.Composition = components.MarkdownSelection{}
	if marked, ok := editor.Composition(); ok {
		preview.Composition = components.MarkdownSelection{Anchor: editor.ByteOffset(marked.Start), Focus: editor.ByteOffset(marked.End)}
	}
	selected := editor.Selection()
	preview.LiveSelection = components.MarkdownSelection{Anchor: editor.ByteOffset(selected.Start), Focus: editor.ByteOffset(selected.End)}
}

func (live *markdownLiveInput) draw(d *ui.DrawContext) {
	tab := live.tab
	live.caretVisible = false
	if !live.enabled || d.Canvas.Focused() != tab.markdownInput.id || tab.markdown.Source != tab.source.text.String() {
		return
	}
	offset := tab.source.text.ByteOffset(tab.source.text.Caret())
	caret, ok := tab.markdown.View.CaretAtSource(offset)
	if !ok {
		return
	}
	if live.follow {
		if caret.Y < d.Rect.Y {
			tab.markdown.Offset = max(0, tab.markdown.Offset-(d.Rect.Y-caret.Y))
			d.Canvas.RequestFrame()
		} else if caret.Bottom() > d.Rect.Bottom() && tab.markdown.Offset < max(0, tab.markdown.Height()-d.Rect.Height) {
			tab.markdown.Offset = min(tab.markdown.Height()-d.Rect.Height, tab.markdown.Offset+caret.Bottom()-d.Rect.Bottom())
			d.Canvas.RequestFrame()
		}
		live.follow = false
	}
	if caret.X < d.Rect.X || caret.X >= d.Rect.Right() || caret.Y < d.Rect.Y || caret.Bottom() > d.Rect.Bottom() {
		return
	}
	live.caret, live.caretVisible = caret, true
	d.Canvas.Fill(caret, d.Theme.Foreground)
}

func (live *markdownLiveInput) undo(undo bool) {
	if !live.available() || live.tab.source.text.CompositionActive() {
		return
	}
	if undo {
		live.tab.source.text.Undo()
	} else {
		live.tab.source.text.Redo()
	}
	live.changed()
	live.tab.markdownInput.focus = true
}

func (live *markdownLiveInput) changed() {
	live.revealAtCaret = true
	live.follow, live.hasGoal = true, false
	tab := live.tab
	tab.markdown.Source = tab.source.text.String()
	tab.markdownPreviewAt = 0
	live.app.invalidator.Invalidate()
}

func (live *markdownLiveInput) key(event gfx.KeyEvent) gfx.EventResult {
	if !live.available() || event.Release || event.Target != live.tab.markdownInput.id {
		return gfx.EventResult{}
	}
	editor := live.tab.source.text
	if editor.CompositionActive() {
		return gfx.EventResult{}
	}
	if event.Key == gfx.KeyEscape && event.Modifiers == 0 && live.tab.markdownInput.formatBrush != 0 {
		live.tab.markdownInput.formatBrush = 0
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	if event.Key == gfx.KeyEnter && event.Modifiers&^gfx.ModifierShift == 0 {
		command := window.TextInsertNewline
		if event.Modifiers&gfx.ModifierShift != 0 {
			command = window.TextInsertLineBreak
		}
		_, _ = live.onText(window.TextEvent{Kind: window.TextCommandEvent, Command: command})
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	if event.Key == gfx.KeyTab && event.Modifiers&^gfx.ModifierShift == 0 {
		if live.tabStep(event.Modifiers&gfx.ModifierShift != 0) {
			return gfx.EventResult{Handled: true, Repaint: true}
		}
	}
	if event.Modifiers&^gfx.ModifierShift == 0 && (event.Key == gfx.KeyHome || event.Key == gfx.KeyEnd) {
		// On Windows, positioned editors receive Home and End as raw keys.
		shift := event.Modifiers&gfx.ModifierShift != 0
		var command window.TextCommand
		switch {
		case event.Key == gfx.KeyHome && shift:
			command = window.TextMoveLineStartAndModifySelection
		case event.Key == gfx.KeyHome:
			command = window.TextMoveLineStart
		case shift:
			command = window.TextMoveLineEndAndModifySelection
		default:
			command = window.TextMoveLineEnd
		}
		offset := editor.ByteOffset(editor.Caret())
		live.command(window.TextEvent{Kind: window.TextCommandEvent, Command: command}, editor.CommittedString(), offset, offset)
		live.changed()
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	if event.Modifiers&^gfx.ModifierShift == 0 && (event.Key == gfx.KeyUp || event.Key == gfx.KeyDown) {
		if caret, ok := live.CaretBounds(); ok {
			x := caret.X
			if live.hasGoal {
				x = live.goalX
			}
			y := caret.Y - 1
			if event.Key == gfx.KeyDown {
				y = caret.Bottom() + 1
			}
			if offset, found := live.OffsetAt(gfx.Point{X: x, Y: y}); found {
				editor.MoveTo(editor.RuneIndex(offset), event.Modifiers&gfx.ModifierShift != 0)
				live.changed()
				live.goalX, live.hasGoal = x, true
				return gfx.EventResult{Handled: true, Repaint: true}
			}
		}
	}
	return gfx.EventResult{}
}

func (live *markdownLiveInput) onText(event window.TextEvent) (window.TextState, error) {
	editor := live.tab.source.text
	if !live.available() {
		return app.TextStateOf(editor), nil
	}
	defer func() { live.compositionOwned = editor.CompositionActive() }()
	if !editor.CompositionActive() && (event.Kind == window.TextPasteNoText || event.Kind == window.TextPaste && event.Text == "") &&
		live.app.pasteMarkdownImage(live.tab, true) {
		live.changed()
		return app.TextStateOf(editor), nil
	}
	source := editor.CommittedString()
	selection := editor.Selection()
	if event.HasReplacement {
		selection = text.Range{Start: event.Replacement.Start, End: event.Replacement.End}
	}
	if event.HasReplacementUTF16 {
		selection = text.Range{Start: editor.UTF16ToRuneIndex(event.ReplacementUTF16.Start), End: editor.UTF16ToRuneIndex(event.ReplacementUTF16.Start + event.ReplacementUTF16.Length)}
	}
	start, end := editor.ByteOffset(min(selection.Start, selection.End)), editor.ByteOffset(max(selection.Start, selection.End))
	if editor.CompositionActive() {
		isCommit := event.Kind == window.TextInsert || event.Kind == window.TextUnmark ||
			event.CompositionPhase == text.CompositionResult || event.CompositionPhase == text.CompositionCommit
		if isCommit {
			value := strings.ReplaceAll(event.Text, "\r\n", "\n")
			if value == "" && event.Kind == window.TextUnmark {
				if marked, ok := editor.Composition(); ok {
					value = editor.String()[editor.ByteOffset(marked.Start):editor.ByteOffset(marked.End)]
				}
			}
			if !live.canReplace(source, live.markedSource.Start, live.markedSource.End, value) {
				editor.CancelComposition()
				live.changed()
				return app.TextStateOf(editor), nil
			}
		}
		event.Apply(editor)
		live.changed()
		return app.TextStateOf(editor), nil
	}
	switch {
	case event.Kind == window.TextInsert || event.Kind == window.TextPaste:
		live.insert(event, source, start, end)
	case event.Kind == window.TextSetMarked || event.CompositionPhase != text.CompositionNone:
		if live.canReplace(source, start, end, "") {
			live.markedSource = text.Range{Start: start, End: end}
			event.Apply(editor)
		}
	case event.Kind == window.TextCommandEvent:
		live.command(event, source, start, end)
	default:
		event.Apply(editor)
	}
	live.changed()
	return app.TextStateOf(editor), nil
}

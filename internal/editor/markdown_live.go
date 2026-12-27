package editor

import (
	"runtime"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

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
	app                  *editorApp
	tab                  *editorTab
	enabled              bool
	dragging             bool
	revealAtCaret        bool
	follow               bool
	caret                gfx.Rect
	caretVisible         bool
	goalX                float32
	hasGoal              bool
	markedSource         text.Range
	compositionOwned     bool
	textInput            window.TextInput
	frameTime, nextPaint time.Duration
	continueAt           int
	batch                bool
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
	if !live.available() {
		return 0, false
	}
	editor := live.tab.source.text
	base, edit := editor.PendingInsertion()
	if !live.batch || edit.Text == "" {
		base = editor.String()
	}
	if live.tab.markdownInput.source != base {
		return 0, false
	}
	view := &live.tab.markdown.View
	at, ok := view.SourceOffsetAt(point)
	if limit, partial := view.Partial(); partial && at > limit {
		return 0, false
	}
	if live.batch && edit.Text != "" {
		if at > edit.At {
			at += len(edit.Text)
		}
		live.flushTyping()
	}
	return at, ok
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
	live.textInput.State = live.nativeState()
	live.textInput.OnEvent = live.onText
	live.textInput.HideNativeOverlays = true
	live.textInput.NavigationKeys = true
	return &live.textInput
}

// The editor commits every character immediately. While adjacent inserts
// share a frame the native input service receives the exact insertion and
// original snapshot, without a full UTF-8 copy for each key.
func (live *markdownLiveInput) nativeState() window.TextState {
	e := live.tab.source.text
	if live.batch {
		base, edit := e.PendingInsertion()
		if edit.Text != "" {
			sel := e.Selection()
			return window.TextState{Value: base, Insertion: edit, Selection: window.TextRange{Start: sel.Start, End: sel.End}, Redraw: true}
		}
	}
	return app.TextStateOf(e)
}

const markdownTypingFrame = 48 * time.Millisecond

func (live *markdownLiveInput) continueInsert(event window.TextEvent) bool {
	t := live.tab
	e := t.source.text
	if runtime.GOOS != "windows" || live.nextPaint == 0 || live.frameTime >= live.nextPaint || t.markdownMode != "预览" ||
		e.Caret() != live.continueAt || e.Selection().Start != e.Selection().End || e.CompositionActive() ||
		event.Kind != window.TextInsert || event.CompositionPhase != text.CompositionNone || event.HasReplacement || event.HasReplacementUTF16 ||
		len(event.Text) == 0 || len(event.Text) > 64 || live.dragging || !utf8.ValidString(event.Text) {
		return false
	}
	for _, r := range event.Text {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			return false
		}
	}
	base, edit := e.PendingInsertion()
	if base != t.markdown.Source || live.batch != (edit.Text != "") || len(edit.Text) > 1024 {
		return false
	}
	e.TypeDeferred(event.Text)
	_, next := e.PendingInsertion()
	if next.Text == "" {
		live.batch = false
		live.nextPaint = 0
		live.changed()
		return true
	}
	live.continueAt = e.Caret()
	live.batch = true
	live.app.invalidator.Invalidate()
	return true
}

func (live *markdownLiveInput) flushTyping() {
	if !live.batch {
		return
	}
	live.batch = false
	editor := live.tab.source.text
	before, edit := editor.PendingInsertion()
	if edit.Text != "" && before == live.tab.markdown.Source {
		live.patchPlain(before, editor.String(), edit.At, edit.At, len(edit.Text))
	}
	live.changed()
}

func (live *markdownLiveInput) document() *markdown.Document {
	live.tab.markdown.Source = live.tab.source.text.CommittedString()
	return live.tab.markdown.ParsedDocument()
}

func (live *markdownLiveInput) update(focused bool) {
	tab := live.tab
	preview := &tab.markdown
	// Keep geometry and source offsets stable while a dialog owns input.
	preview.Style.Live = true
	preview.LiveFocused = focused && live.enabled
	preview.Style.Source = preview.Source
	if !live.enabled {
		preview.Style.Reveal = markdown.InlineObject{}
		preview.Style.ActiveCode = 0
		live.dragging, live.caretVisible = false, false
		return
	}
	editor := tab.source.text
	if live.batch {
		return
	}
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
	if !live.enabled || d.Canvas.Focused() != tab.markdownInput.id || !live.batch && tab.markdown.Source != tab.source.text.String() {
		return
	}
	offset := tab.source.text.ByteOffset(tab.source.text.Caret())
	if live.batch {
		offset = tab.markdown.LiveSelection.Focus
	}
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
	// Large scroll offsets round fractional heights to a fraction of a pixel.
	if caret.X < d.Rect.X || caret.X >= d.Rect.Right() || caret.Y < d.Rect.Y-0.5 || caret.Bottom() > d.Rect.Bottom()+0.5 {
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
	live.batch = false
	live.revealAtCaret = true
	live.follow, live.hasGoal = true, false
	tab := live.tab
	tab.markdown.Source = tab.source.text.String()
	if tab.search.markdown.blocked {
		tab.clearMarkdownSearchJump()
	}
	tab.previewBlocked, tab.previewJump, tab.previewDelta, tab.previewRestoreY = -1, -1, 0, 0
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
	if live.continueInsert(event) {
		return live.nativeState(), nil
	}
	live.flushTyping()
	live.nextPaint = 0
	source := editor.CommittedString()
	selection := editor.Selection()
	if event.HasReplacement {
		selection = text.Range{Start: event.Replacement.Start, End: event.Replacement.End}
	}
	if event.HasReplacementUTF16 {
		selection = text.Range{Start: editor.UTF16ToRuneIndex(event.ReplacementUTF16.Start), End: editor.UTF16ToRuneIndex(event.ReplacementUTF16.Start + event.ReplacementUTF16.Length)}
	}
	start, end := editor.ByteOffset(min(selection.Start, selection.End)), editor.ByteOffset(max(selection.Start, selection.End))
	if limit, partial := live.tab.markdown.View.Partial(); partial && end > limit && !editor.CompositionActive() {
		live.app.status = uiText("已到预览边界，请在源码中继续编辑")
		return app.TextStateOf(editor), nil
	}
	if !editor.CompositionActive() && (event.Kind == window.TextPasteNoText || event.Kind == window.TextPaste && event.Text == "") &&
		live.app.pasteMarkdownImage(live.tab, true) {
		live.changed()
		return app.TextStateOf(editor), nil
	}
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

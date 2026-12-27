// Package markdown is the opt-in page control for the Markdown renderer of
// package components. It owns the parsed document and the MarkdownView's layout
// caches, and paints through components.MarkdownView, so a page declares a
// Markdown document without parsing, laying out or painting it itself:
//
//	answer := &markdown.State{
//		Source: message,
//		Style:  markdown.Style{Size: c.Theme().Metrics.FontSizeM, LineHeight: 20},
//	}
//	...
//	markdown.View(c, "Assistant answer", answer).FillWidth().Height(420)
//
// Source is parsed when it changes; the document is laid out to the control's
// width when the source, the style's sizing fields or the width change. A warm
// paint with the same source, style and width therefore allocates nothing: the
// parse and layout caches live in the wrapper beside the caller's model.
//
// The caller owns the selection, the scroll offset and the view. Fill
// State.Selection to highlight text, set State.Offset to scroll, and read
// State.SelectedText, State.OffsetAt and State.CaretAt to build a
// selection gesture. Links are hit regions of the control itself: an event
// whose target is not the control can be turned back into a link number with
// State.LinkIndex, and the destination with State.Link.
//
// It is a separate package so an application that does not import it pays
// nothing for it, and it depends only on the public gfx, components, markdown
// and ui packages. Keep a State in the model: its handlers and draw function
// are made once, and do not copy it after View has declared it.
//
// The package shares its name with the root markdown parser; a file that
// imports both aliases one of them.
package markdown

import (
	"sort"
	"strings"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/window"
)

// Style sizes the text of a Markdown document. It is components.MarkdownStyle,
// named here so a page that declares a State reads through this package alone.
type Style = components.MarkdownStyle

// Look colors a Markdown document. It is components.MarkdownLook.
type Look = components.MarkdownLook

// Selection is a range of the rendered text, in byte offsets.
type Selection = components.MarkdownSelection

// Code is a laid-out fenced code block.
type Code = components.MarkdownCode

// CodeRun is a colored stretch of one line of highlighted code.
type CodeRun = components.MarkdownCodeRun

// CodeClass says what a stretch of code is.
type CodeClass = components.MarkdownCodeClass

// Code classes, as components.MarkdownCodeClass names them.
const (
	CodeComment  = components.CodeComment
	CodeString   = components.CodeString
	CodeNumber   = components.CodeNumber
	CodeKeyword  = components.CodeKeyword
	CodeFunction = components.CodeFunction
	CodeVariable = components.CodeVariable
	CodeFlag     = components.CodeFlag
	CodeKey      = components.CodeKey
	CodeAdded    = components.CodeAdded
	CodeRemoved  = components.CodeRemoved
	// CodeClasses is the size of Look.Code.
	CodeClasses = components.MarkdownCodeClasses
)

// State is one document's page control: the caller's source and
// presentation, the renderer's parse and layout caches, and the callbacks that
// take its input.
//
// Fill Source and the presentation fields from the model every paint. The
// cached Document and MarkdownView are owned by the wrapper; do not call their
// methods to paint at the call site, and do not copy a State after View has
// declared it.
type State struct {
	// Source is the Markdown text painted next. It is parsed when it changes.
	Source string
	// WikiHeadingLinks makes [[#Heading]] links available to Pointer.
	WikiHeadingLinks bool
	// WikiFileLink maps a [[file]] target to an application destination.
	WikiFileLink func(string) string
	// LocalLink optionally recognizes local destinations. Set it before first paint.
	LocalLink func(string) bool
	// Style sizes the text. It is applied on the next layout; a change to Size,
	// LineHeight, MonoFace or CodeInset re-lays the document out. A change to
	// Highlight or Image cannot be observed by comparison, so call Relayout
	// after replacing either function when the source and width stay the same.
	Style Style
	// Look colors the text. The zero value derives the look from the page's
	// theme with components.MarkdownLookFor.
	Look Look
	// View is the renderer's layout and paint cache. The wrapper keeps it
	// across paints; treat it as read-only.
	View components.MarkdownView
	// Selection is highlighted behind its text. It is clamped to the rendered
	// text when it is painted.
	Selection     Selection
	LiveSelection Selection
	Composition   Selection
	LiveFocused   bool
	// Search reads the rendered text and returns search highlights for the current layout.
	Search         func(*components.MarkdownView, uint64) components.MarkdownSearchHighlights
	layoutRevision uint64
	// Offset is the caller-owned vertical scroll offset in pixels. The document
	// is painted Offset pixels above the control's top and clipped to the
	// control.
	Offset float32

	// Pointer receives every pointer event aimed at the control or one of its
	// links. State.LinkIndex turns a link target back into a link number.
	Pointer func(gfx.PointerEvent) gfx.EventResult
	// Key receives the keys pressed while the control has the focus.
	Key func(gfx.KeyEvent) gfx.EventResult
	// Scroll receives the wheel over the control. A nil callback leaves it to
	// the page.
	Scroll func(gfx.ScrollEvent) gfx.EventResult
	// Text supplies the platform's text service while the control has the focus.
	// A document is not editable; it lets an application observe or extend the
	// text context.
	Text func(window.TextInputContext) *window.TextInput

	doc          markdown.Document
	handlers     ui.Handlers
	drawFn       func(*ui.DrawContext)
	prepared     bool
	parsed       bool
	parsedSource string
	layout       layoutKey
	laidOut      bool
	dirty        bool
	plainEdit    int // block index plus one
	splitEdit    bool
}

// layoutKey is the input that decides the document's layout, apart from the
// parsed source and callbacks whose function values cannot be compared.
type layoutKey struct {
	width                     float32
	size, line, inset, header float32
	face                      gfx.MonoFace
	highlight, imageSet       bool
	codePreview, tableCells   bool
	live                      bool
	reveal                    markdown.InlineObject
	activeCode                int
}

// View declares the Markdown document at c. Give it a height: the control lays
// the document out to the width it is given, clips what does not fit, and leaves
// the height to the caller (Height, Fill or the page's flow). label names the
// control for assistive technology.
//
// Declare the view on its own, not inside a Memo.
func View(c ui.C, label string, state *State) ui.Box {
	if state == nil {
		panic("markdown: View needs its State")
	}
	state.prepare()
	return ui.Control(c, label, &state.handlers).Draw(state.drawFn)
}

// Relayout lays the document out again on the next paint even when the source,
// the style's sizing fields and the width are unchanged. Call it after the
// answer of Style.Image changes or after replacing Style.Highlight or
// Style.Image with a different function.
func (m *State) Relayout() {
	m.dirty = true
	m.plainEdit = 0
}

// ReleaseLayout frees an inactive preview's geometry and parsed document.
// The next paint uses the same source and reading position.
func (m *State) ReleaseLayout() {
	m.View = components.MarkdownView{}
	m.doc = markdown.Document{}
	m.parsed, m.laidOut, m.dirty = false, false, false
	m.parsedSource, m.plainEdit = "", 0
}

// Height is the height of the document as last laid out, which may be larger
// than the control; use it to clamp Offset.
func (m *State) Height() float32 { return m.View.Height() }

// TextLen is the length in bytes of the rendered text that can be selected.
func (m *State) TextLen() int { return m.View.TextLen() }

// SelectedText is what a copy of Selection puts on the clipboard.
func (m *State) SelectedText() string { return m.View.SelectedText(m.Selection) }

// OffsetAt maps a window point to the nearest rendered text offset. It uses the
// geometry of the last paint, so it is valid from that paint until the next
// layout or paint.
func (m *State) OffsetAt(point gfx.Point) (int, bool) { return m.View.OffsetAt(point) }

// CaretAt is the window rectangle of a rendered byte offset after a paint.
func (m *State) CaretAt(offset int) (gfx.Rect, bool) { return m.View.CaretAt(offset) }

// Codes lists the fenced code blocks of the laid-out document, in reading
// order. Their bounds are relative to the painted document origin, which is the
// control's top-left less Offset.
func (m *State) Codes() []components.MarkdownCode { return m.View.Codes() }

// CodePart returns an application action ID for a rendered fenced block.
func (m *State) CodePart(index int) gfx.ID {
	return m.handlers.Parts().At(m.View.LinkCount() + index)
}

// CodePartIndex reports which fenced block owns a CodePart action.
func (m *State) CodePartIndex(target gfx.ID) (int, bool) {
	part, ok := target.In(m.handlers.Parts())
	part -= m.View.LinkCount()
	return part, ok && part >= 0 && part < len(m.View.Codes())
}

// TaskPart returns an application action ID for a rendered task checkbox.
func (m *State) TaskPart(index int) gfx.ID {
	return m.handlers.Parts().At(m.View.LinkCount() + len(m.View.Codes()) + index)
}

// TaskPartIndex reports which checkbox owns a TaskPart action.
func (m *State) TaskPartIndex(target gfx.ID) (int, bool) {
	part, ok := target.In(m.handlers.Parts())
	part -= m.View.LinkCount() + len(m.View.Codes())
	return part, ok && part >= 0 && part < len(m.View.Tasks())
}

// LinkCount is how many link fragments the document has.
func (m *State) LinkCount() int { return m.View.LinkCount() }

// Link is the destination of link fragment i, as LinkIndex numbers it, or "".
func (m *State) Link(i int) string { return m.View.Link(i) }

// LinkIndex returns the link fragment an event target names, and false for the
// control itself or any other target. The number is the one Link and LinkCount
// use.
func (m *State) LinkIndex(target gfx.ID) (int, bool) {
	if i, ok := target.In(m.handlers.Parts()); ok && i < m.View.LinkCount() {
		return i, true
	}
	return 0, false
}

func (m *State) prepare() {
	if m.prepared {
		return
	}
	m.prepared = true
	m.handlers.Pointer = m.pointer
	m.handlers.Key = m.key
	m.handlers.Scroll = m.scroll
	m.handlers.Text = m.text
	m.drawFn = m.draw
}

func (m *State) pointer(event gfx.PointerEvent) gfx.EventResult {
	if m.Pointer == nil {
		return gfx.EventResult{}
	}
	return m.Pointer(event)
}

func (m *State) key(event gfx.KeyEvent) gfx.EventResult {
	if m.Key == nil {
		return gfx.EventResult{}
	}
	return m.Key(event)
}

func (m *State) scroll(event gfx.ScrollEvent) gfx.EventResult {
	if m.Scroll == nil {
		return gfx.EventResult{}
	}
	return m.Scroll(event)
}

func (m *State) text(context window.TextInputContext) *window.TextInput {
	if m.Text == nil {
		return nil
	}
	return m.Text(context)
}

func (m *State) draw(d *ui.DrawContext) {
	width := d.Rect.Width
	if width <= 0 || d.Rect.Height <= 0 {
		return
	}
	m.ensureLayout(d.Canvas, width)
	look := m.Look
	if look == (components.MarkdownLook{}) {
		look = components.MarkdownLookFor(*d.Theme)
	}
	var search components.MarkdownSearchHighlights
	if m.Search != nil {
		search = m.Search(&m.View, m.layoutRevision)
	}
	m.View.Paint(d.Canvas, components.MarkdownPaint{
		Look:      look,
		X:         d.Rect.X,
		Y:         d.Rect.Y - m.Offset,
		Clip:      d.Rect,
		Links:     m.handlers.Parts(),
		Selection: m.Selection, Live: m.LiveFocused, SourceSelection: m.LiveSelection, Composition: m.Composition,
		Search: search,
	})
}

// ensureLayout parses a new source and lays the document out when its source,
// style or width changed. Both caches belong to the wrapper, so a repaint with
// the same input does no parse, no measurement and no allocation.
func (m *State) ensureLayout(canvas *gfx.Canvas, width float32) {
	m.ParsedDocument()
	// Splitter layout can round the same width differently between frames.
	// Keep measurements stable through changes smaller than a hundredth of a DIP.
	if m.laidOut && width-m.layout.width < .01 && m.layout.width-width < .01 {
		width = m.layout.width
	}
	key := layoutKey{
		width: width, size: m.Style.Size, line: m.Style.LineHeight,
		inset: m.Style.CodeInset, header: m.Style.CodeHeader, face: m.Style.MonoFace,
		highlight: m.Style.Highlight != nil, imageSet: m.Style.Image != nil,
		codePreview: m.Style.CodePreview != nil, tableCells: m.Style.TableCells,
		live: m.Style.Live, reveal: m.Style.Reveal, activeCode: m.Style.ActiveCode,
	}
	if m.dirty || !m.laidOut || key != m.layout {
		if m.plainEdit == 0 || key != m.layout || !m.View.ReflowPlain(canvas, m.Style, &m.doc, width, m.plainEdit-1, m.splitEdit) {
			m.View.Layout(canvas, m.Style, &m.doc, width)
		}
		m.layoutRevision++
		m.plainEdit, m.splitEdit = 0, false
		m.layout = key
		m.laidOut = true
		m.dirty = false
	}
}

// ReplacePlain keeps the parse and layout of unaffected blocks during a
// confirmed source edit. Structural edits are handled by the normal refresh.
func (m *State) ReplacePlain(before, after string, start, end, inserted int) bool {
	if !m.parsed || before != m.parsedSource || !m.Style.Live {
		return false
	}
	block, ok := m.doc.ReplacePlain(before, after, start, end, inserted)
	if !ok {
		return false
	}
	m.plainEdit, m.splitEdit = 0, false
	if m.laidOut && !m.dirty {
		m.plainEdit = block + 1
	}
	m.Source, m.parsedSource, m.dirty = after, after, true
	return true
}

// SplitParagraph keeps the existing geometry only when the parser confirms
// two ordinary paragraphs in place of one isolated single-line paragraph.
func (m *State) SplitParagraph(before, after string, at int) {
	if !m.laidOut || m.dirty || !m.Style.Live || before != m.parsedSource || len(after) != len(before)+2 {
		return
	}
	blocks := m.doc.Blocks
	index := sort.Search(len(blocks), func(i int) bool { return blocks[i].End >= at })
	if index == len(blocks) {
		return
	}
	old := blocks[index]
	simple := func(b *markdown.Block) bool {
		if b.Kind != markdown.Paragraph || b.Quote != 0 || b.Level != 0 || b.Alert != "" {
			return false
		}
		for _, span := range m.doc.Spans(b) {
			if span.Link != "" || span.Image != "" || span.Style&markdown.Mono != 0 {
				return false
			}
		}
		return true
	}
	if at <= old.Start || at >= old.End || !simple(&old) ||
		strings.ContainsAny(before[old.Start:old.End], "\n\r[]<>") ||
		(old.Start != 0 && !strings.HasSuffix(before[:old.Start], "\n\n")) ||
		(old.End != len(before) && !strings.HasPrefix(before[old.End:], "\n\n")) {
		return
	}
	for i := index + 1; i < len(blocks); i++ {
		if blocks[i].Kind == markdown.Columns {
			return
		}
	}
	m.Source = after
	next := m.ParsedDocument().Blocks
	if len(next) == len(blocks)+1 && next[index].Start == old.Start && next[index].End == at &&
		next[index+1].Start == at+2 && next[index+1].End == old.End+2 && simple(&next[index]) && simple(&next[index+1]) {
		m.plainEdit, m.splitEdit = index+1, true
	}
}

// ExpandGap applies a single inserted newline between unchanged paragraphs.
func (m *State) ExpandGap(before, after string, at int) {
	if !m.parsed || before != m.parsedSource || !m.Style.Live || m.dirty || !m.laidOut {
		return
	}
	if index, ok := m.doc.ExpandGap(before, after, at); ok {
		m.Source, m.parsedSource = after, after
		m.dirty = !m.View.ExpandGap(index, after)
		m.layoutRevision++
	}
}

// ParsedDocument shares the view's read-only parse with features such as an
// outline. Its contents are valid until Source is parsed again.
func (m *State) ParsedDocument() *markdown.Document {
	// Direct preview edits and source edits both reach this point. Drop
	// oversized parse and layout buffers without touching editor history.
	if len(m.parsedSource) >= 512<<10 && len(m.Source) < len(m.parsedSource)/8 {
		m.ReleaseLayout()
	}
	if !m.parsed || m.Source != m.parsedSource || m.WikiHeadingLinks != m.doc.WikiHeadingLinks || m.Style.Live != m.doc.EditBlankQuotes {
		m.doc.WikiHeadingLinks = m.WikiHeadingLinks
		m.doc.EditBlankQuotes = m.Style.Live
		m.doc.WikiFileLink = m.WikiFileLink
		m.doc.LocalLink = m.LocalLink
		m.doc.Parse(m.Source)
		m.plainEdit = 0
		m.parsedSource = m.Source
		m.parsed = true
		m.dirty = true
	}
	return &m.doc
}

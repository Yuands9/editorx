package editor

import (
	"slices"
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
)

const (
	minEditorFontSize = 10
	maxEditorFontSize = 32
)

var editorTabWidths = []int{2, 4, 8}

var editorWrapLanguages = func() []string {
	languages := slices.Concat(syntaxLanguages[:], dataSyntaxLanguages[:])
	for _, syntax := range codeSyntaxes {
		languages = append(languages, syntax.name)
	}
	return languages
}()

type editorPreferences struct {
	DisableGitLineHistory      bool     `json:"disableGitLineHistory,omitempty"`
	SyntaxScheme               string   `json:"syntaxScheme,omitempty"`
	FontFamily                 string   `json:"fontFamily,omitempty"`
	FontSize                   int      `json:"fontSize"`
	WrapFileTabs               bool     `json:"wrapFileTabs,omitempty"`
	OpenTabLimit               int      `json:"openTabLimit,omitempty"`
	TabWidth                   int      `json:"tabWidth"`
	HardTabs                   bool     `json:"hardTabs,omitempty"`
	WrapFileTypes              []string `json:"wrapFileTypes"`
	JSONIndent                 int      `json:"jsonIndent"`
	AutoSaveText               bool     `json:"autoSaveText,omitempty"`
	DisableIDEAutoSave         bool     `json:"disableIDEAutoSave,omitempty"`
	DisableFrontendDiagnostics bool     `json:"disableFrontendDiagnostics,omitempty"`
	FrontendFormatOnSave       bool     `json:"frontendFormatOnSave,omitempty"`
	AutomaticCompletion        bool     `json:"automaticCompletion"`
}

func defaultEditorPreferences() editorPreferences {
	return editorPreferences{FontSize: 16, TabWidth: 4, WrapFileTypes: []string{"JSON"}, JSONIndent: 4, AutomaticCompletion: true}
}

func (p editorPreferences) normalized() editorPreferences {
	defaults := defaultEditorPreferences()
	if !slices.Contains(editorSyntaxSchemes, p.SyntaxScheme) {
		p.SyntaxScheme = ""
	}
	p.FontFamily = strings.TrimSpace(p.FontFamily)
	if gfx.MonoFamily(p.FontFamily) == gfx.MonoSystem {
		p.FontFamily = ""
	}
	if p.FontSize < minEditorFontSize || p.FontSize > maxEditorFontSize {
		p.FontSize = defaults.FontSize
	}
	if !slices.Contains(editorTabWidths, p.TabWidth) {
		p.TabWidth = defaults.TabWidth
	}
	p.OpenTabLimit = max(0, p.OpenTabLimit)
	if p.WrapFileTypes == nil {
		p.WrapFileTypes = defaults.WrapFileTypes
	}
	selected := make([]string, 0, len(p.WrapFileTypes))
	for _, language := range editorWrapLanguages {
		if p.wraps(language) {
			selected = append(selected, language)
		}
	}
	p.WrapFileTypes = selected
	if p.JSONIndent != 2 && p.JSONIndent != 4 {
		p.JSONIndent = defaults.JSONIndent
	}
	return p
}

func (p editorPreferences) withChanges(original, draft editorPreferences) editorPreferences {
	if draft.SyntaxScheme != original.SyntaxScheme {
		p.SyntaxScheme = draft.SyntaxScheme
	}
	if draft.FontFamily != original.FontFamily {
		p.FontFamily = draft.FontFamily
	}
	if draft.FontSize != original.FontSize {
		p.FontSize = draft.FontSize
	}
	if draft.WrapFileTabs != original.WrapFileTabs {
		p.WrapFileTabs = draft.WrapFileTabs
	}
	if draft.OpenTabLimit != original.OpenTabLimit {
		p.OpenTabLimit = draft.OpenTabLimit
	}
	if draft.TabWidth != original.TabWidth {
		p.TabWidth = draft.TabWidth
	}
	if draft.HardTabs != original.HardTabs {
		p.HardTabs = draft.HardTabs
	}
	if draft.AutoSaveText != original.AutoSaveText {
		p.AutoSaveText = draft.AutoSaveText
	}
	if draft.DisableIDEAutoSave != original.DisableIDEAutoSave {
		p.DisableIDEAutoSave = draft.DisableIDEAutoSave
	}
	if draft.DisableGitLineHistory != original.DisableGitLineHistory {
		p.DisableGitLineHistory = draft.DisableGitLineHistory
	}
	if draft.DisableFrontendDiagnostics != original.DisableFrontendDiagnostics {
		p.DisableFrontendDiagnostics = draft.DisableFrontendDiagnostics
	}
	if draft.FrontendFormatOnSave != original.FrontendFormatOnSave {
		p.FrontendFormatOnSave = draft.FrontendFormatOnSave
	}
	if draft.AutomaticCompletion != original.AutomaticCompletion {
		p.AutomaticCompletion = draft.AutomaticCompletion
	}
	for _, language := range editorWrapLanguages {
		if enabled := draft.wraps(language); enabled != original.wraps(language) {
			p.setWrapFileType(language, enabled)
		}
	}
	if draft.JSONIndent != original.JSONIndent {
		p.JSONIndent = draft.JSONIndent
	}
	return p.normalized()
}

func (p editorPreferences) equal(other editorPreferences) bool {
	return p.SyntaxScheme == other.SyntaxScheme && p.FontFamily == other.FontFamily && p.FontSize == other.FontSize &&
		p.TabWidth == other.TabWidth && p.HardTabs == other.HardTabs &&
		p.WrapFileTabs == other.WrapFileTabs && p.OpenTabLimit == other.OpenTabLimit &&
		p.AutomaticCompletion == other.AutomaticCompletion && p.AutoSaveText == other.AutoSaveText && p.DisableIDEAutoSave == other.DisableIDEAutoSave &&
		p.DisableGitLineHistory == other.DisableGitLineHistory && p.DisableFrontendDiagnostics == other.DisableFrontendDiagnostics && p.FrontendFormatOnSave == other.FrontendFormatOnSave &&
		p.JSONIndent == other.JSONIndent && slices.Equal(p.WrapFileTypes, other.WrapFileTypes)
}

func (p editorPreferences) wraps(language string) bool {
	return slices.Contains(p.WrapFileTypes, language)
}

func (p *editorPreferences) setWrapFileType(language string, enabled bool) {
	if enabled {
		p.WrapFileTypes = append(slices.Clone(p.WrapFileTypes), language)
		return
	}
	p.WrapFileTypes = slices.DeleteFunc(slices.Clone(p.WrapFileTypes), func(value string) bool {
		return value == language
	})
}

func (m *editorApp) applyEditorPreferences(preferences editorPreferences) {
	if preferences.equal(m.editorPrefs) {
		return
	}
	if preferences.WrapFileTabs != m.editorPrefs.WrapFileTabs {
		m.tabReveal = true
	}
	m.editorPrefs = preferences
	for _, tab := range m.tabs {
		tab.applyEditorPreferences(preferences)
	}
	if state := m.historyCompare; state != nil {
		state.invalidator.Invalidate()
	}
}

func (t *editorTab) applyEditorPreferences(preferences editorPreferences) {
	for _, pane := range []*editorPane{t.result, t.comparison} {
		pane.applyEditorPreferences(preferences)
	}
	sourcePreferences := preferences
	rules := t.projectConfig
	if rules.indentStyle == "tab" || rules.indentStyle == "space" {
		sourcePreferences.HardTabs = rules.indentStyle == "tab"
	}
	if rules.indentSize > 0 {
		sourcePreferences.TabWidth = rules.indentSize
	}
	if rules.tabWidth > 0 && (sourcePreferences.HardTabs || rules.indentSize == 0) {
		sourcePreferences.TabWidth = rules.tabWidth
	}
	t.source.applyEditorPreferences(sourcePreferences)
	if !t.indentOverride {
		t.setJSONIndent(preferences.JSONIndent)
	}
	t.applyDefaultWrap(preferences)
}

func (p *editorPane) applyEditorPreferences(preferences editorPreferences) {
	p.automaticCompletion = preferences.AutomaticCompletion
	p.syntaxScheme = preferences.SyntaxScheme
	face := gfx.MonoFamily(preferences.FontFamily)
	p.input.MonoFace = face
	p.view.Snapshot.MonoFace = face
	p.view.Snapshot.FontSize = float32(preferences.FontSize)
	p.view.Snapshot.TabWidth = preferences.TabWidth
	p.text.SetCode(text.CodeOptions{TabWidth: preferences.TabWidth, HardTabs: preferences.HardTabs, AutoIndent: true})
}

func (t *editorTab) applyDefaultWrap(preferences editorPreferences) {
	if !t.wrapOverride && t.largeText == nil {
		t.setWrap(preferences.wraps(t.format()))
	}
}

func (t *editorTab) setWrap(wrap bool) {
	t.source.view.Snapshot.Wrap = wrap
	t.result.view.Snapshot.Wrap = wrap
	t.comparison.view.Snapshot.Wrap = wrap
	if t.protection != nil && t.protection.pane != nil {
		t.protection.pane.view.Snapshot.Wrap = wrap
	}
}

func (t *editorTab) toggleWrap() {
	t.wrapOverride = true
	t.setWrap(!t.source.view.Snapshot.Wrap)
}

func (t *editorTab) setJSONIndent(indent int) {
	if t.jsonIndent != indent {
		t.jsonIndent = indent
		t.resultReady = false
	}
}

package editor

import (
	"encoding/json"
	"io"
	"os"
	"reflect"
	"slices"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
)

const sessionLayoutSuffix = ".layout"
const maxSessionLayoutBytes = 2 << 20

// Layout-only saves reuse the last complete session and its backup. This
// companion file contains positions, never document or conversation content.
type sessionLayoutFile struct {
	Base    [32]byte
	Windows []sessionWindowLayout
}

type sessionWindowLayout struct {
	Frame                                                  gfx.Rect
	Active                                                 int
	Maximized, Light, ShowFiles, ShowOutline               bool
	FilesVisibilityChosen                                  bool
	FilesWidth, OutlineRatio, AIEditorRatio, AIPromptRatio float32
	Tabs                                                   []sessionTabLayout
}

type sessionTabLayout struct {
	Source, Comparison, Result          sessionPaneLayout
	SplitPos, SplitRatio, JSONDiffRatio float32
	MarkdownOffset, ImageZoom           float32
	MarkdownPosition                    *markdownReadingPosition `json:",omitempty"`
	HTMLScroll, ImagePan                gfx.Point
}

type sessionPaneLayout struct {
	Selection text.Range
	Caret     int
	Scroll    gfx.Point
}

func currentSessionLayout(window windowSession) sessionWindowLayout {
	layout := sessionWindowLayout{
		Frame: window.Frame, Active: window.Active, Maximized: window.Maximized, Light: window.Light,
		ShowFiles: window.ShowFiles, ShowOutline: window.ShowOutline, FilesWidth: window.FilesWidth,
		FilesVisibilityChosen: window.FilesVisibilityChosen,
		OutlineRatio:          window.OutlineRatio, AIEditorRatio: window.AIEditorRatio, AIPromptRatio: window.AIPromptRatio,
		Tabs: make([]sessionTabLayout, 0, len(window.Tabs)),
	}
	pane := func(value paneSession) sessionPaneLayout {
		return sessionPaneLayout{Selection: value.Selection, Caret: value.Caret, Scroll: value.Scroll}
	}
	for _, tab := range window.Tabs {
		layout.Tabs = append(layout.Tabs, sessionTabLayout{
			Source: pane(tab.Source), Comparison: pane(tab.Comparison), Result: pane(tab.Result),
			SplitPos: tab.SplitPos, SplitRatio: tab.SplitRatio, JSONDiffRatio: tab.JSONDiffRatio,
			MarkdownOffset: tab.MarkdownOffset, MarkdownPosition: tab.MarkdownPosition, HTMLScroll: tab.HTMLScroll, ImageZoom: tab.ImageZoom, ImagePan: tab.ImagePan,
		})
	}
	return layout
}

func (layout sessionWindowLayout) apply(window *windowSession) {
	window.Frame, window.Active, window.Maximized, window.Light = layout.Frame, layout.Active, layout.Maximized, layout.Light
	window.ShowFiles, window.ShowOutline = layout.ShowFiles, layout.ShowOutline
	window.FilesVisibilityChosen = layout.FilesVisibilityChosen
	window.FilesWidth, window.OutlineRatio = layout.FilesWidth, layout.OutlineRatio
	window.AIEditorRatio, window.AIPromptRatio = layout.AIEditorRatio, layout.AIPromptRatio
	pane := func(target *paneSession, value sessionPaneLayout) {
		target.Selection, target.Caret, target.Scroll = value.Selection, value.Caret, value.Scroll
	}
	for index, value := range layout.Tabs {
		tab := &window.Tabs[index]
		pane(&tab.Source, value.Source)
		pane(&tab.Comparison, value.Comparison)
		pane(&tab.Result, value.Result)
		tab.SplitPos, tab.SplitRatio, tab.JSONDiffRatio = value.SplitPos, value.SplitRatio, value.JSONDiffRatio
		tab.MarkdownOffset, tab.HTMLScroll = value.MarkdownOffset, value.HTMLScroll
		tab.MarkdownPosition = value.MarkdownPosition
		tab.ImageZoom, tab.ImagePan = value.ImageZoom, value.ImagePan
	}
}

func changedSessionLayout(saved, previous savedSession) ([]sessionWindowLayout, bool) {
	if len(saved.Windows) != len(previous.Windows) {
		return nil, false
	}
	layout := make([]sessionWindowLayout, len(saved.Windows))
	candidate := saved
	candidate.Windows = slices.Clone(saved.Windows)
	for index, window := range saved.Windows {
		old := previous.Windows[index]
		if len(window.Tabs) != len(old.Tabs) {
			return nil, false
		}
		layout[index] = currentSessionLayout(window)
		candidate.Windows[index].Tabs = slices.Clone(window.Tabs)
		currentSessionLayout(old).apply(&candidate.Windows[index])
	}
	return layout, reflect.DeepEqual(candidate, previous)
}

func sessionFileUnchanged(path string, previous os.FileInfo) bool {
	current, err := os.Stat(path)
	return err == nil && os.SameFile(previous, current) && previous.Size() == current.Size() &&
		previous.ModTime().Equal(current.ModTime())
}

func restoreSessionLayout(path string, digest [32]byte, saved *savedSession) {
	file, err := os.Open(path + sessionLayoutSuffix)
	if err != nil {
		return
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxSessionLayoutBytes+1))
	var layout sessionLayoutFile
	if err != nil || len(data) > maxSessionLayoutBytes || json.Unmarshal(data, &layout) != nil ||
		layout.Base != digest || len(layout.Windows) != len(saved.Windows) {
		return
	}
	for index, window := range layout.Windows {
		if len(window.Tabs) != len(saved.Windows[index].Tabs) {
			return
		}
	}
	for index, window := range layout.Windows {
		window.apply(&saved.Windows[index])
	}
}

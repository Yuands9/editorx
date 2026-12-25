package editor

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/text"
)

type aiReviewDecision uint8

const (
	aiReviewPending aiReviewDecision = iota
	aiReviewAccepted
	aiReviewRejected
)

// start is a UTF-8 byte offset. Original bytes double as a precondition.
type aiTextPatch struct {
	start         int
	before, after string
}

type aiPreparedEdit struct {
	tab          *editorTab
	doc          document
	draft        bool
	patches      []aiTextPatch
	replacements []text.Replacement
}

type aiAppliedFile struct {
	tabID      int
	path, name string
	draft      bool
	editor     *text.Editor
	revision   uint64
	digest     [32]byte
	undo       []aiTextPatch
}

func (change *aiChange) prepareReview() {
	if change.blocks != nil {
		return
	}
	if change.diff.Rows == nil {
		change.diff = components.DiffCodeLines(change.target.file.Text, change.value)
	}
	change.blocks = historyDiffBlocks(change.diff)
	if len(change.decisions) != len(change.blocks) {
		change.decisions = make([]aiReviewDecision, len(change.blocks))
	}
	for index, decision := range change.decisions {
		if decision > aiReviewRejected {
			change.decisions[index] = aiReviewPending
		}
	}
}

func (change *aiChange) proposedPatches(all bool) ([]aiTextPatch, string) {
	target := change.target
	if all {
		if target.file.Text == change.value {
			return nil, change.value
		}
		start, end, replacement := trimHistoryReplacement(target.file.Text, 0, len(target.file.Text), change.value)
		return []aiTextPatch{{target.start + start, target.file.Text[start:end], replacement}}, change.value
	}
	change.prepareReview()
	// History merge applies the left side to the right. Swap them to apply
	// proposals to the original with the same newline rules at EOF.
	reversed := historyDiff{full: components.CodeDiffResult{Left: change.diff.Right, Right: change.diff.Left}}
	var patches []aiTextPatch
	var output strings.Builder
	position := 0
	for i, block := range change.blocks {
		if change.decisions[i] != aiReviewAccepted {
			continue
		}
		block.historyFrom, block.currentFrom = block.currentFrom, block.historyFrom
		block.historyTo, block.currentTo = block.currentTo, block.historyTo
		start, end, replacement := reversed.replacement(block, len(target.file.Text))
		start, end, replacement = trimHistoryReplacement(target.file.Text, start, end, replacement)
		output.WriteString(target.file.Text[position:start])
		output.WriteString(replacement)
		position = end
		patch := aiTextPatch{target.start + start, target.file.Text[start:end], replacement}
		if len(patches) > 0 && patches[len(patches)-1].start == patch.start {
			// Two hunks can share the boundary of an unchanged empty EOF line.
			previous := &patches[len(patches)-1]
			previous.before += patch.before
			previous.after += patch.after
		} else {
			patches = append(patches, patch)
		}
	}
	output.WriteString(target.file.Text[position:])
	return patches, output.String()
}

func aiReviewableTab(tab *editorTab) bool {
	return aiTextTab(tab) && !tab.source.readOnly && tab.savingText == nil && !tab.comparingJSON() && !tab.jsonComposing() &&
		(tab.diskChange == nil || !tab.diskChange.changed && !tab.diskChange.missing)
}

func aiTextReplacements(editor *text.Editor, patches []aiTextPatch) ([]text.Replacement, error) {
	source := editor.CommittedString()
	replacements := make([]text.Replacement, 0, len(patches))
	for _, patch := range patches {
		end := patch.start + len(patch.before)
		if patch.start < 0 || end > len(source) || source[patch.start:end] != patch.before {
			return nil, errors.New(uiText("相关正文已变化，请核对文件后重试"))
		}
		replacements = append(replacements, text.Replacement{
			Range: text.Range{Start: editor.RuneIndex(patch.start), End: editor.RuneIndex(end)}, Text: patch.after,
		})
	}
	return replacements, editor.ValidateReplaceRanges(replacements, text.ReplaceRangesOptions{})
}

func (m *editorApp) prepareAIChange(change *aiChange, all bool) (aiPreparedEdit, error) {
	var edit aiPreparedEdit
	if change.error != "" {
		return edit, errors.New(change.error)
	}
	target := change.target
	patches, value := change.proposedPatches(all)
	edit.patches = patches
	edit.draft = target.file.ID == 0
	edit.tab = m.aiTab(target.file.ID)
	if target.file.ID < 0 {
		edit.tab = m.tabAtPath(target.path)
		if edit.tab == nil {
			doc, err := readDocument(target.path)
			if err != nil {
				return edit, fmt.Errorf(uiText("无法打开原文件：%w"), err)
			}
			edit.doc = doc
		}
	}
	if target.file.ID > 0 && edit.tab == nil || edit.tab != nil && (!aiReviewableTab(edit.tab) || !editorPathsEqual(edit.tab.doc.path, target.path)) {
		return edit, errors.New(uiText("原标签已关闭、另存或暂时无法编辑，请核对文件"))
	}
	var editor *text.Editor
	if edit.tab != nil {
		editor = edit.tab.source.text
	} else {
		editor = text.NewEditor(edit.doc.saved)
	}
	source := editor.CommittedString()
	if !edit.draft && !target.matchesSource(source) {
		return edit, errors.New(uiText("正文已改变，请用最新内容重新生成"))
	}
	target.base = source
	if err := validateAIChange(target, value); err != nil {
		return edit, err
	}
	var err error
	edit.replacements, err = aiTextReplacements(editor, patches)
	return edit, err
}

func (m *editorApp) commitAIEdit(edit aiPreparedEdit) (aiAppliedFile, error) {
	if len(edit.replacements) == 0 {
		return aiAppliedFile{}, nil
	}
	tab := edit.tab
	if edit.draft {
		m.newDocument()
		tab = m.active
	} else if tab == nil {
		tab = m.addTab(edit.doc, filepath.Base(edit.doc.path))
		m.rememberPath(edit.doc.path, false)
	}
	editor := tab.source.text
	if err := editor.ReplaceRanges(edit.replacements); err != nil {
		return aiAppliedFile{}, err
	}
	applied := aiAppliedFile{tabID: tab.id, path: tab.doc.path, name: tab.title(), draft: edit.draft, editor: editor,
		revision: editor.TrackEdits(), digest: sha256.Sum256([]byte(editor.CommittedString()))}
	shift := 0
	for _, patch := range edit.patches {
		applied.undo = append(applied.undo, aiTextPatch{patch.start + shift, strings.Clone(patch.after), strings.Clone(patch.before)})
		shift += len(patch.after) - len(patch.before)
	}
	if edit.draft {
		if kind := pastedFormat(editor.CommittedString()); kind != "纯文本" {
			tab.detectedFormat = kind
		}
		tab.htmlMode = "编辑"
		m.status = uiText("已生成草稿")
	} else {
		m.showAIEditedTab(tab)
		m.status = uiText("已应用 AI 修改 · 可撤销")
	}
	return applied, nil
}

func (m *editorApp) showAIEditedTab(tab *editorTab) {
	if tab.markdownMode == "预览" {
		tab.markdownMode = "分屏"
	}
	if tab.htmlMode == "预览" {
		tab.htmlMode = "分屏"
	}
	m.activate(tab)
	if tab.format() == "HTML" && tab.htmlMode != "编辑" {
		m.refreshHTML(tab)
	}
}

func (m *editorApp) applyAIReview(turn *aiTurn, all bool) error {
	var edits []aiPreparedEdit
	for i := range turn.changes {
		change := &turn.changes[i]
		if !all {
			accepted := false
			for _, decision := range change.decisions {
				accepted = accepted || decision == aiReviewAccepted
			}
			if !accepted {
				continue
			}
		}
		edit, err := m.prepareAIChange(change, all)
		if err != nil {
			return fmt.Errorf("%s · %w", change.target.file.Name, err)
		}
		edits = append(edits, edit)
	}
	// Validate every file before modifying the first editor.
	for _, edit := range edits {
		applied, err := m.commitAIEdit(edit)
		if err != nil {
			return err
		}
		if len(applied.undo) != 0 {
			if previous := m.ai.undoTurn; previous != nil && previous != turn {
				previous.applied = nil
			}
			m.ai.undoTurn = turn
			turn.applied = append(turn.applied, applied)
		}
	}
	return nil
}

func (applied aiAppliedFile) inversePatches(editor *text.Editor) ([]aiTextPatch, error) {
	patches := append([]aiTextPatch(nil), applied.undo...)
	if sha256.Sum256([]byte(editor.CommittedString())) == applied.digest {
		return patches, nil
	}
	if editor == applied.editor {
		if edits, _, ok := editor.EditsSince(applied.revision, nil); ok {
			for _, edit := range edits {
				for i := range patches {
					patch := &patches[i]
					if len(patch.before) == 0 && edit.Start == patch.start {
						return nil, errors.New(uiText("后续编辑触及了 AI 改动，不能安全撤销"))
					}
					if edit.Start+edit.Removed <= patch.start {
						patch.start += edit.Inserted - edit.Removed
					} else if edit.Start < patch.start+len(patch.before) {
						return nil, errors.New(uiText("后续编辑触及了 AI 改动，不能安全撤销"))
					}
				}
			}
			return patches, nil
		}
	}
	return nil, errors.New(uiText("文件已变化，无法安全撤销这轮 AI 改动"))
}

func (m *editorApp) undoAIReview(turn *aiTurn) error {
	if m.ai.undoTurn != turn || len(turn.applied) == 0 {
		return errors.New(uiText("这轮 AI 改动已无法撤销"))
	}
	type undoFile struct {
		tab          *editorTab
		doc          document
		removeDraft  bool
		replacements []text.Replacement
	}
	var files []undoFile
	for _, applied := range turn.applied {
		tab := m.aiTab(applied.tabID)
		var file undoFile
		if tab == nil && applied.path != "" {
			tab = m.tabAtPath(applied.path)
			if tab == nil {
				doc, err := readDocument(applied.path)
				if err != nil {
					return fmt.Errorf("%s · %w", applied.name, err)
				}
				file.doc = doc
			}
		}
		if tab == nil && file.doc.path == "" || tab != nil && (!aiReviewableTab(tab) || !editorPathsEqual(tab.doc.path, applied.path)) {
			return fmt.Errorf("%s · %s", applied.name, uiText("文件已关闭、另存或暂时无法编辑"))
		}
		var editor *text.Editor
		if tab != nil {
			editor = tab.source.text
		} else {
			editor = text.NewEditor(file.doc.saved)
		}
		patches, err := applied.inversePatches(editor)
		if err != nil {
			return fmt.Errorf("%s · %w", applied.name, err)
		}
		file.tab = tab
		file.removeDraft = applied.draft && sha256.Sum256([]byte(editor.CommittedString())) == applied.digest
		file.replacements, err = aiTextReplacements(editor, patches)
		if err != nil {
			return fmt.Errorf("%s · %w", applied.name, err)
		}
		files = append(files, file)
	}
	for _, file := range files {
		tab := file.tab
		if file.removeDraft {
			m.removeTab(tab)
			continue
		}
		if tab == nil {
			tab = m.addTab(file.doc, filepath.Base(file.doc.path))
		}
		if err := tab.source.text.ReplaceRanges(file.replacements); err != nil {
			return err
		}
		m.showAIEditedTab(tab)
	}
	turn.applied, m.ai.undoTurn = nil, nil
	turn.notice, m.ai.message = uiText("已撤销本轮改动"), ""
	m.status = turn.notice
	return nil
}

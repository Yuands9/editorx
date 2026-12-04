package editor

import (
	"fmt"
	"strings"

	"github.com/vivaui/viva/components"
)

type aiApprovalMode string

const (
	aiApprovalAssist   aiApprovalMode = ""
	aiApprovalReview   aiApprovalMode = "review"
	aiApprovalReadOnly aiApprovalMode = "read-only"
)

func (approval aiApprovalMode) taskMode(mode int) int {
	if approval == aiApprovalReadOnly && aiAgentMode(mode) {
		return aiAsk
	}
	return mode
}

// Automatically apply only a single local edit. All other proposals stay in the
// turn for the existing review dialog, including proposals from background chats.
func (m *editorApp) autoApplyAIChange(turn *aiTurn) bool {
	if turn.approval != aiApprovalAssist || len(turn.changes) != 1 || !m.ai.open || m.appSettings.open || m.interactionBlocked() {
		return false
	}
	tab := m.active
	if (tab == nil && turn.originTab != 0) || (tab != nil && tab.id != turn.originTab) {
		return false
	}
	change := &turn.changes[0]
	if change.error != "" {
		return false
	}
	if change.target.file.ID == 0 {
		if tab != nil && tab.jsonComposing() {
			return false
		}
		if err := m.applyAIReview(turn, true); err != nil {
			return false
		}
		turn.notice = uiText("已自动创建草稿 · 可撤销")
		return true
	}

	// Disk attachments, tabs discovered by folder search, and tabs with an
	// unresolved disk version are always presented for review.
	if !turn.originAttached || !aiTextTab(tab) || tab.id != change.target.file.ID || tab.source.readOnly || tab.savingText != nil || tab.comparingJSON() ||
		tab.diskChange != nil && (tab.diskChange.changed || tab.diskChange.missing) || !change.smallAIEdit() {
		return false
	}
	if change.target.file.Scope == "选区" {
		selection := tab.source.text.Selection()
		if tab.source.text.SelectionCount() != 1 || tab.source.text.ByteOffset(min(selection.Start, selection.End)) != change.target.start ||
			tab.source.text.ByteOffset(max(selection.Start, selection.End)) != change.target.end {
			return false
		}
	}
	if err := m.applyAIReview(turn, true); err != nil {
		return false
	}
	turn.notice = fmt.Sprintf(uiText("已自动应用到 %s · 可撤销"), tab.title())
	return true
}

// Use the already computed line and inline diff so that a small replacement in
// a long file is judged by the changed text, not the size of the attachment.
func (change *aiChange) smallAIEdit() bool {
	const maxLines = 8
	const maxChangedBytes = 2048
	diff := &change.diff
	if diff.Stats.Coarse || diff.Stats.Added > maxLines || diff.Stats.Removed > maxLines || strings.TrimSpace(change.value) == "" {
		return false
	}
	var added, removed int
	for _, row := range diff.Rows {
		switch row.Kind {
		case components.CodeDiffRemoved:
			return false
		case components.CodeDiffAdded:
			added += len(diff.Right[row.RightLine]) + 1
		}
	}
	for _, part := range diff.Inline {
		added += part.RightEnd - part.RightStart
		removed += part.LeftEnd - part.LeftStart
	}
	if added == 0 || max(added, removed) > maxChangedBytes || removed > 2*added {
		return false
	}
	// Replacing the whole document without retaining any of its content is
	// different from a small edit to an explicitly selected range.
	return change.target.file.Scope == "选区" || removed == 0 || removed < len(strings.TrimSpace(change.target.file.Text))
}

package editor

import (
	"path/filepath"
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

func (m *editorApp) closeGitInlineDiff() {
	if s := m.tools.git.review; s != nil && s.inline && s.apply == nil {
		m.tools.git.review = nil
	}
}

func (m *editorApp) inlineGitReview() *gitReviewState {
	s := m.tools.git.review
	if s == nil || !s.inline || s.revision == "" && !m.tools.gitOpen {
		return nil
	}
	return s
}

func (m *editorApp) gitInlineKey(event gfx.KeyEvent) bool {
	s := m.inlineGitReview()
	if s == nil || s.data == nil || s.read != nil || s.apply != nil || m.tools.git.request != nil || m.maximizedPanel != panelNone {
		return false
	}
	switch {
	case event.Key == gfx.KeyF4 && event.Modifiers == 0 && !strings.ContainsRune(s.change.status, 'D'):
		m.openGitInlineSource(s)
	case event.Key == gfx.KeyF7 && event.Modifiers == 0:
		s.moveDiff(1)
	case event.Key == gfx.KeyF7 && event.Modifiers == gfx.ModifierShift:
		s.moveDiff(-1)
	default:
		return false
	}
	return true
}

func (m *editorApp) openGitInlineSource(s *gitReviewState) {
	line := 1
	if len(s.data.hunks) > s.selected {
		line = max(1, s.data.hunks[s.selected].newLine)
	} else if blocks := s.data.comparison.diff.blocks; len(blocks) > s.selected {
		line = blocks[s.selected].currentFrom + 1
	}
	m.closeGitInlineDiff()
	m.loadTextFile(filepath.Join(s.root, s.change.path), "", func(tab *editorTab) {
		if tab != nil {
			_ = m.revealTextLine(tab, line)
		}
	})
}

func (m *editorApp) gitInlineDiff(c ui.C, s *gitReviewState, blocked bool) {
	busy := blocked || s.apply != nil || m.tools.git.request != nil
	ui.Column(c).FillWidth().Grow(1).MinHeight(0).Pad(6).Gap(4).Children(func() {
		ui.Row(c.Part("header")).FillWidth().Items(ui.Center).Gap(4).Children(func() {
			ui.Text(c, uiText("Git 差异")+" · "+filepath.Base(s.change.path)).Bold().FontSize(13).
				Grow(1).MinWidth(0).Ellipsis().Hit(ui.ID(c.Part("path-hint")), s.change.path).Tooltip(s.change.path)
			canOpen := !busy && s.data != nil && !strings.ContainsRune(s.change.status, 'D')
			if !s.auditOnly && s.change.status == " M" && ui.Button(c.Part("lines"), uiText("按行提交")).Ghost().Height(28).Disabled(busy).Clicked() {
				c.After(func() { m.openGitPartial(filepath.Join(s.root, s.change.path), 0, 0) })
			}
			if ui.Button(c.Part("source"), uiText("跳到源文件")).Icon(fileIcon).IconOnly().Ghost().Size(27, 28).
				Tooltip(uiText("跳到源文件") + " · F4").Disabled(!canOpen).Clicked() {
				c.After(func() { m.openGitInlineSource(s) })
			}
			if s.auditOnly && s.revision != "" && !strings.HasPrefix(s.change.status, "D") {
				label := uiText("还原到此历史版本…")
				if ui.Button(c.Part("restore-revision"), label).Icon(historyCompareIcon).IconOnly().Ghost().Size(27, 28).
					Tooltip(label).Disabled(busy).Clicked() {
					c.After(func() { m.openGitRevisionRestore(s, s.change) })
				}
			}
			if !s.staged && !s.auditOnly && s.revision == "" && s.change.canRestoreWorktree() &&
				ui.Button(c.Part("restore"), uiText(string(gitRestoreWorktree))+"…").Icon(historyCompareIcon).IconOnly().Ghost().
					Size(27, 28).Tooltip(uiText(string(gitRestoreWorktree))).Disabled(busy).Clicked() {
				c.After(func() { m.openGitRestoreDialog(s.root, s.change) })
			}
			if ui.Button(c.Part("reload"), uiText("刷新差异")).Icon(refreshIcon).IconOnly().Ghost().Size(27, 28).
				Tooltip(uiText("刷新差异")).Disabled(busy || s.read != nil).Clicked() {
				c.After(s.reload)
			}
			canClose := !blocked && s.apply == nil
			close := ui.Button(c.Part("close"), uiText("关闭差异预览")).Icon(closeIcon).IconOnly().Ghost().Size(27, 28).
				Tooltip(uiText("关闭差异预览") + " · Esc").Disabled(!canClose)
			if canClose {
				id := close.N().ID
				close.DrawOver(func(d *ui.DrawContext) { d.Canvas.SetEscapeTarget(id) })
			}
			if close.Clicked() {
				c.After(func() { m.closeGitInlineDiff(); m.focusActiveSource() })
			}
		})
		m.gitReviewBody(c.Part("preview"), s, busy)
	})
}

package editor

import (
	"path/filepath"
	"strings"

	"github.com/vivaui/viva/ui"
)

func (m *editorApp) openGitDockedLog(root, reference string) {
	m.gitActivity.page = ""
	if root == "" {
		return
	}
	s := m.tools.gitLogDock
	if s == nil || s.logQuery.first > 0 || !strings.EqualFold(s.root, root) {
		s = &gitReviewState{open: true, history: true, docked: true, root: root, logSplit: ui.SplitterState{Ratio: .62}}
		m.tools.gitLogDock = s
		s.logQuery.reference = reference
		s.loadLog(false)
	} else if reference != "" && reference != s.logQuery.reference {
		s.logQuery.reference = reference
		s.loadLog(false)
	}
	if m.ide != nil {
		height := &m.ide.dock.sizes[m.ide.dock.position(ideGitLog)]
		if height.Ratio == 0 && m.ide.dock.position(ideGitLog) == 0 {
			height.Ratio, height.Pos = .67, 500
		}
		m.showIDETool(ideGitLog)
	} else {
		m.revealWorkbenchPanel(panelNone)
		m.tools.terminalOpen, m.tools.gitLogDockOpen = false, true
	}
	m.invalidator.Invalidate()
}

func (m *editorApp) gitDockedLogTitle() string {
	if s := m.tools.gitLogDock; s != nil {
		if s.logQuery.first > 0 {
			return uiText("选区历史") + " · " + filepath.Base(s.logScope)
		}
		return uiText("Git 提交记录") + " · " + filepath.Base(s.root)
	}
	return uiText("Git 提交记录")
}

func (m *editorApp) openGitLineHistory(file string, first, last int) {
	m.openGitDockedLog(filepath.Dir(file), "")
	s := m.tools.gitLogDock
	s.logScope = file
	s.logQuery = gitLogQuery{first: first, last: last}
	s.logSearch.SetText("")
	s.logAuthor.SetText("")
	s.loadLog(false)
}

func (m *editorApp) gitClassicLogDock(c ui.C, blocked bool) {
	m.workspacePanel(c).FillWidth().Grow(1).MinHeight(0).MinWidth(0).Margin(4).Pad(4).Children(func() {
		ui.Row(c.Part("heading")).FillWidth().Height(28).Items(ui.Center).PadX(6).Children(func() {
			ui.Text(c, m.gitDockedLogTitle()).Bold().Grow(1).MinWidth(0).Ellipsis()
			if ui.Button(c.Part("hide"), uiText("收起 Git 提交记录")).Icon(minusIcon).IconOnly().Ghost().Size(28, 26).
				Tooltip(uiText("收起 Git 提交记录")).Disabled(blocked).Clicked() {
				c.After(func() { m.tools.gitLogDockOpen = false; m.focusActiveSource() })
			}
		})
		m.gitDockedLogBody(c.Part("log"))
	})
}

func (m *editorApp) gitDockedLogBody(c ui.C) {
	if m.gitActivity.picker != nil {
		return
	}
	if m.gitActivityBody(c.Part("activity")) {
		return
	}
	if s := m.tools.gitLogDock; s != nil {
		m.updateGitReview(c.Part("effects"), s, m.invalidator.Invalidate)
		m.gitLogBrowser(c.Part("browser"), s)
	}
}

func (m *editorApp) refreshChangedGitLog(root string) {
	s := m.tools.gitLogDock
	if s == nil || !editorPathsEqual(s.root, root) {
		return
	}
	s.logAnchor, s.logBack, s.logComparison = gitCommitRecord{}, nil, nil
	s.loadLog(false)
}

func (m *editorApp) openGitLogFile(s *gitReviewState, change gitChange) {
	if !s.docked {
		s.change, s.logDiff = change, true
		s.reload()
		return
	}
	if current := m.tools.git.review; current != nil {
		if current.apply != nil || current.inline && current.auditOnly && current.problem == "" &&
			current.root == s.root && current.revision == s.revision && current.parent == s.parent && current.change == change {
			return
		}
	}
	s.change = change
	preview := &gitReviewState{open: true, inline: true, auditOnly: true, root: s.root, revision: s.revision, parent: s.parent, change: change}
	m.tools.git.review = preview
	preview.reload()
}

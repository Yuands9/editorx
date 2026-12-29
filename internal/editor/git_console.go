package editor

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/vivaui/viva/ui"
)

type gitConsoleKey struct{}
type gitConsole struct {
	mu     sync.Mutex
	lines  []string
	search ui.Field
	list   ui.ListState
}

func (m *editorApp) gitCommandContext(ctx context.Context) context.Context {
	return context.WithValue(ctx, gitConsoleKey{}, &m.gitActivity.console)
}

// Never retain command arguments, environment, stdin or output. They can contain
// credentials, commit messages, private file contents and remote URLs.
func (l *gitConsole) record(root string, args []string, start time.Time, failed bool) {
	if len(args) < 1 {
		return
	}
	command := args[0]
	if command == "-c" && len(args) > 2 {
		command = args[2]
	}
	switch command {
	case "remote", "stash", "worktree", "submodule":
		if len(args) > 1 && !strings.HasPrefix(args[1], "-") {
			command += " " + args[1]
		}
	}
	status := "OK"
	if failed {
		status = "ERROR"
	}
	line := fmt.Sprintf("%s    %s    git %s    %s    %d ms", start.Format("15:04:05"), filepath.Base(root), command, status, time.Since(start).Milliseconds())
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.lines) == 300 {
		copy(l.lines, l.lines[1:])
		l.lines = l.lines[:299]
	}
	l.lines = append(l.lines, line)
}

func (m *editorApp) gitConsoleView(c ui.C) {
	l := &m.gitActivity.console
	ui.Row(c.Part("tools")).FillWidth().Gap(6).Items(ui.Center).Children(func() {
		ui.TextField(c.Part("query"), &l.search, uiText("搜索 Git 控制台"), uiText("仓库、命令或 ERROR")).Grow(1).Height(28)
		if ui.Button(c.Part("clear"), uiText("清空控制台")).Ghost().Height(28).Clicked() {
			l.mu.Lock()
			l.lines = nil
			l.mu.Unlock()
		}
	})
	l.mu.Lock()
	lines := slices.Clone(l.lines)
	l.mu.Unlock()
	if q := strings.ToLower(strings.TrimSpace(l.search.Text())); q != "" {
		lines = slices.DeleteFunc(lines, func(v string) bool { return !strings.Contains(strings.ToLower(v), q) })
	}
	if len(lines) == 0 {
		ui.Text(c, uiText("暂无记录")).Muted()
	}
	ui.List(c.Part("commands"), &l.list, len(lines), func(row ui.ListRow) {
		line := lines[len(lines)-1-row.Index]
		row.Element.Height(25).Children(func() {
			text := ui.Text(row.C, line).FillWidth().Ellipsis().FontSize(12)
			if strings.Contains(line, "    ERROR    ") {
				text.Color(m.theme.Danger)
			}
		})
	}).FillWidth().Grow(1).MinHeight(0).Scrollbars()
}

type gitProjectRecord struct {
	root   string
	when   time.Time
	record gitCommitRecord
}
type gitProjectHistory struct {
	read    *ui.EffectState[[]gitProjectRecord, int]
	rows    []gitProjectRecord
	list    ui.ListState
	query   ui.Field
	problem string
}

func (m *editorApp) loadGitProjectHistory() {
	a := &m.gitActivity
	a.page = "projects"
	roots := slices.Clone(m.gitPanelProjects())
	h := &a.projects
	h.problem = ""
	query := strings.TrimSpace(h.query.Text())
	h.read = ui.NewEffect[[]gitProjectRecord, int](func(ctx context.Context) ([]gitProjectRecord, error) {
		ctx, cancel := context.WithTimeout(ctx, time.Minute)
		defer cancel()
		var rows []gitProjectRecord
		for _, root := range roots {
			page, err := readGitLogPage(ctx, root, gitLogQuery{text: query})
			if err != nil {
				return nil, fmt.Errorf("%s: %w", root, err)
			}
			for _, r := range page.commits {
				when, _ := time.Parse(time.RFC3339, r.at)
				rows = append(rows, gitProjectRecord{root, when, r})
			}
		}
		slices.SortStableFunc(rows, func(a, b gitProjectRecord) int { return b.when.Compare(a.when) })
		return rows, nil
	})
}

func (m *editorApp) gitProjectHistoryView(c ui.C) {
	h := &m.gitActivity.projects
	if h.read != nil {
		ui.Effect(c.Part("load"), h.read, 0)
		if rows, err, done := h.read.Take(); done {
			h.rows, h.read, h.list = rows, nil, ui.ListState{}
			if err != nil {
				h.problem = err.Error()
			}
		}
	}
	ui.Row(c.Part("tools")).FillWidth().Gap(6).Items(ui.Center).Children(func() {
		search := ui.TextField(c.Part("filter"), &h.query, uiText("搜索全部仓库"), uiText("每个仓库最近 100 条匹配的提交")).Grow(1).Height(28)
		if ui.Button(c.Part("refresh"), uiText("搜索提交")).Ghost().Disabled(h.read != nil).Height(28).Clicked() || search.Submitted() {
			c.After(m.loadGitProjectHistory)
		}
	})
	if h.problem != "" {
		ui.Wrap(c, h.problem).FillWidth().Color(m.theme.Danger)
	}
	if h.read != nil {
		ui.Text(c, uiText("正在读取提交记录…")).Muted()
		return
	}
	if len(h.rows) == 0 {
		ui.Text(c, uiText("暂无记录")).Muted()
	}
	ui.List(c.Part("rows"), &h.list, len(h.rows), func(row ui.ListRow) {
		item := h.rows[row.Index]
		row.Element.Height(31).Children(func() {
			ui.Row(row.C).Fill().Gap(8).Items(ui.Center).Children(func() {
				ui.Text(row.C, gitLogTime(item.record.at)).Width(128).Muted().FontSize(12)
				ui.Text(row.C, m.gitRepositoryLabel(item.root)).Width(152).Ellipsis().Hit(ui.ID(row.C.Part("root")), item.root).Tooltip(item.root)
				ui.Text(row.C, item.record.subject).Grow(1).MinWidth(0).Ellipsis()
				ui.Text(row.C, item.record.author).Width(100).Ellipsis().Muted()
				if ui.Button(row.C.Part("view"), uiText("查看提交")).Ghost().Height(27).Clicked() {
					row.C.After(func() {
						m.openGitReport(gitOperationNotice{root: item.root, report: &gitSyncReport{branch: m.gitRepositoryLabel(item.root), kind: gitNoticeCommit, head: item.record.hash, revision: item.record.hash}})
					})
				}
			})
		})
	}).FillWidth().Grow(1).MinHeight(0).Scrollbars()
}

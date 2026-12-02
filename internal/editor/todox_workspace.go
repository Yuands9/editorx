package editor

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/Yuands9/editorx/internal/todox/todo"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

var todoXListFilters = [...]struct{ id, label string }{
	{"today", "今日"}, {"all", "全部"}, {"pending", "未开始"}, {"active", "进行中"},
	{"done", "已完成"}, {"paused", "已搁置"}, {"archived", "归档"},
}

func todoXTaskStateLabel(task todo.Task) string {
	if task.Archived {
		return "已归档"
	}
	return [...]string{"未开始", "进行中", "已完成", "已搁置"}[task.State]
}

func matchesTodoXListFilter(task todo.Task, filter string, now time.Time) bool {
	if task.Archived || filter == "archived" {
		return task.Archived && filter == "archived"
	}
	switch filter {
	case "today":
		return task.IsToday(now)
	case "pending":
		return task.State == todo.Pending
	case "active":
		return task.State == todo.Active
	case "done":
		return task.State == todo.Done
	case "paused":
		return task.State == todo.Paused
	default:
		return true
	}
}

func (m *editorApp) todoXWorkspace(c ui.C, p *todoXPanel, data *todoXSnapshot, blocked bool) {
	ui.Flow(c.Part("views")).FillWidth().Gap(3).LineGap(3).Pad(3).Radius(9).
		Border(1, m.theme.Border).Children(func() {
		for _, view := range []struct {
			id, label string
			icon      gfx.Icon
		}{
			{"list", "列表", todoXStepsIcon}, {"board", "看板", todoXBoardIcon}, {"calendar", "日历", todoXCalendarIcon},
			{"records", "记录", todoXClockIcon}, {"projects", "项目", folderIcon},
		} {
			item := c.Key(view.id)
			label := uiText(view.label)
			selected := p.page == view.id
			tab := ui.Row(item).Height(27).PadX(6).Gap(4).Items(ui.Center).Radius(6).
				HitWith(ui.ID(item), label, gfx.HitOptions{Role: gfx.RoleTab, Selected: selected, Disabled: blocked}).
				Hover(ui.Look{}.Background(m.theme.Hover)).Focus(ui.Look{}.Ring(1, m.theme.Ring))
			color := m.theme.MutedForeground
			if selected {
				tab.Background(m.theme.Secondary)
				color = m.theme.SecondaryForeground
			}
			tab.Children(func() {
				ui.Icon(item, view.icon).Size(13, 13).Color(color)
				ui.Text(item, label).FontSize(12).Color(color)
			})
			if tab.Clicked() && !selected {
				c.After(func() {
					p.page, p.calendarDay, p.cardMenu, p.list = view.id, "", false, ui.ListState{}
				})
			}
		}
	})
	if p.page == "projects" {
		m.todoXProjects(c.Part("projects"), p, data, blocked)
		return
	}

	m.todoXWorkspaceSearch(c.Part("search"), p, data.sources, blocked)
	now := time.Now()
	query := strings.ToLower(strings.TrimSpace(p.search.Text()))
	tasks := make([]todo.Task, 0, len(data.tasks))
	phoneticQuery := strings.Join(strings.Fields(query), "")
	for i, task := range data.tasks {
		if (p.source == "" || p.source == task.Source) && data.matchesTodoXQuery(i, query, phoneticQuery) {
			tasks = append(tasks, task)
		}
	}
	switch p.page {
	case "list":
		m.todoXListFilters(c.Part("categories"), p, tasks, now, blocked)
		tasks = slices.DeleteFunc(tasks, func(task todo.Task) bool { return !matchesTodoXListFilter(task, p.filter, now) })
	case "calendar":
		m.todoXCalendar(c.Part("calendar"), p, tasks, blocked)
		if p.calendarDay == "" {
			return
		}
		tasks = slices.DeleteFunc(tasks, func(task todo.Task) bool { return task.Archived || task.Due != p.calendarDay })
	case "board":
		tasks = slices.DeleteFunc(tasks, func(task todo.Task) bool { return task.Archived })
	case "records":
		tasks = slices.DeleteFunc(tasks, func(task todo.Task) bool { return task.State != todo.Done })
	}
	slices.SortFunc(tasks, func(a, b todo.Task) int { return compareTodoXTaskOrder(a, b, data.settings.SortByDue) })
	content := c.Key(p.page)
	if p.page == "board" {
		m.todoXBoard(content, p, data, tasks, blocked)
		return
	}
	m.todoXTaskList(content, p, data, tasks, blocked)
}

func (m *editorApp) todoXWorkspaceSearch(c ui.C, p *todoXPanel, sources []string, blocked bool) {
	if !slices.Contains(sources, p.source) {
		p.source = ""
	}
	ui.Row(c).FillWidth().Gap(6).Items(ui.Center).Children(func() {
		if ui.TextField(c.Part("query"), &p.search, uiText("搜索待办"), uiText("搜索标题、备注或来源")).
			Icon(searchIcon).Grow(1).MinWidth(0).Height(30).Disabled(blocked).Changed() {
			p.list, p.cardMenu = ui.ListState{}, false
		}
		if len(sources) > 1 {
			previous := p.source
			ui.Select(c.Part("source"), &p.source, sources, func(value string) string {
				if value == "" {
					return uiText("全部来源")
				}
				return value
			}).Width(100).Height(30).Label(uiText("任务来源")).Disabled(blocked)
			if previous != p.source {
				p.list, p.cardMenu = ui.ListState{}, false
			}
		}
	})
}

func (m *editorApp) todoXListFilters(c ui.C, p *todoXPanel, tasks []todo.Task, now time.Time, blocked bool) {
	ui.Flow(c).FillWidth().Gap(3).LineGap(3).Children(func() {
		for _, filter := range todoXListFilters {
			count := 0
			for _, task := range tasks {
				if matchesTodoXListFilter(task, filter.id, now) {
					count++
				}
			}
			item := c.Key(filter.id)
			selected := p.filter == filter.id
			label := uiText(filter.label)
			button := ui.Row(item).Height(24).PadX(7).Gap(5).Items(ui.Center).Radius(6).
				HitWith(ui.ID(item), label, gfx.HitOptions{Role: gfx.RoleButton, Selected: selected, Disabled: blocked, Value: fmt.Sprint(count)}).
				Hover(ui.Look{}.Background(m.theme.Hover)).Focus(ui.Look{}.Ring(1, m.theme.Ring))
			color := m.theme.MutedForeground
			if selected {
				button.Background(m.theme.Secondary)
				color = m.theme.SecondaryForeground
			}
			button.Children(func() {
				ui.Text(item, label).FontSize(12).Color(color)
				ui.Text(item, fmt.Sprint(count)).FontSize(11).Color(color)
			})
			if button.Clicked() && !selected {
				c.After(func() { p.filter, p.cardMenu, p.list = filter.id, false, ui.ListState{} })
			}
		}
	})
}

func (m *editorApp) todoXTaskList(c ui.C, p *todoXPanel, data *todoXSnapshot, tasks []todo.Task, blocked bool) {
	if p.page == "list" || p.page == "records" {
		heading := "完成记录"
		for _, filter := range todoXListFilters {
			if p.page == "list" && p.filter == filter.id {
				heading = filter.label
				break
			}
		}
		ui.Row(c.Part("heading")).FillWidth().Gap(8).Items(ui.Center).Children(func() {
			ui.Text(c, uiText(heading)).FontSize(16).Bold()
			ui.Text(c, fmt.Sprintf(uiText("%d 项"), len(tasks))).FontSize(12).Muted()
		})
	}
	if len(tasks) == 0 {
		ui.Text(c, uiText("没有匹配的待办")).Muted().FontSize(12).PadY(8)
		return
	}

	var completionDays []string
	if p.page == "records" {
		completionDays = make([]string, len(tasks))
		lastDay := "-"
		for index, task := range tasks {
			day := ""
			if task.CompletedAt > 0 {
				day = time.Unix(task.CompletedAt, 0).Format(todo.DateLayout)
			}
			if lastDay != day {
				completionDays[index] = day
				if day == "" {
					completionDays[index] = uiText("完成日期未记录")
				}
				lastDay = day
			}
		}
	}

	p.list.Key = func(index int) int { return int(tasks[index].ID) }
	ui.List(c.Part("cards"), &p.list, len(tasks), func(row ui.ListRow) {
		task := tasks[row.Index]
		row.Element.PadBottom(6).Children(func() {
			if len(completionDays) > 0 && completionDays[row.Index] != "" {
				ui.Text(row.C.Part("day"), completionDays[row.Index]).Muted().FontSize(12).PadY(5)
			}
			m.todoXTaskCard(row.C.Part("task"), p, task, data.stages, p.page != "calendar", blocked)
		})
	}).FillWidth().Grow(1).MinHeight(0).Scrollbars()
}

func (m *editorApp) todoXBoard(c ui.C, p *todoXPanel, data *todoXSnapshot, tasks []todo.Task, blocked bool) {
	stageGroups := make(map[int64]int, len(data.stages))
	headings := []string{uiText("未开始")}
	for _, stage := range data.stages {
		stageGroups[stage.ID] = len(headings)
		heading := stage.Name
		if heading == "进行中" {
			heading = uiText(heading)
		}
		headings = append(headings, heading)
	}
	if len(headings) == 1 {
		headings = append(headings, uiText("进行中"))
	}
	headings = append(headings, uiText("已完成"), uiText("已搁置"))
	groups := make([][]todo.Task, len(headings))
	for _, task := range tasks {
		group := 0
		switch task.State {
		case todo.Active:
			group = max(1, stageGroups[task.StageID])
		case todo.Done:
			group = len(headings) - 2
		case todo.Paused:
			group = len(headings) - 1
		}
		groups[group] = append(groups[group], task)
	}

	ui.Scroll(c.Part("board-scroll")).FillWidth().Grow(1).MinHeight(0).Scrollbars().Children(func() {
		ui.Grid(c.Part("columns"), 245).FillWidth().Gap(8).Children(func() {
			for index, tasks := range groups {
				column := c.KeyInt(index)
				ui.Column(column).FillWidth().Pad(8).Gap(6).Radius(9).Border(1, m.theme.Border).Children(func() {
					ui.Row(column.Part("stage")).FillWidth().Gap(6).Items(ui.Center).Children(func() {
						ui.Text(column, headings[index]).Bold().Grow(1).MinWidth(0).Ellipsis()
						ui.Text(column, fmt.Sprint(len(tasks))).Muted().FontSize(12)
					})
					for _, task := range tasks {
						m.todoXTaskCard(column.Key(fmt.Sprint(task.ID)), p, task, data.stages, true, blocked)
					}
				})
			}
		})
	})
}

func compareTodoXTaskOrder(a, b todo.Task, sortByDue bool) int {
	aDone, bDone := a.State == todo.Done, b.State == todo.Done
	if aDone != bDone {
		if aDone {
			return 1
		}
		return -1
	}
	if aDone {
		if order := cmp.Compare(b.CompletedAt, a.CompletedAt); order != 0 {
			return order
		}
	} else {
		if a.Urgent != b.Urgent {
			if a.Urgent {
				return -1
			}
			return 1
		}
		if sortByDue {
			if order := compareTodoXDue(a, b); order != 0 {
				return order
			}
		}
	}
	if order := cmp.Compare(b.CreatedAt, a.CreatedAt); order != 0 {
		return order
	}
	return cmp.Compare(b.ID, a.ID)
}

func compareTodoXDue(a, b todo.Task) int {
	if a.Due == "" && b.Due != "" {
		return 1
	}
	if b.Due == "" && a.Due != "" {
		return -1
	}
	return cmp.Compare(a.Due, b.Due)
}

// A snapshot owns its phonetic index. English-only and empty task lists do not
// need the pinyin table, and replacing the snapshot frees the old index.
func (data *todoXSnapshot) matchesTodoXQuery(i int, query, phoneticQuery string) bool {
	if query == "" {
		return true
	}
	task := data.tasks[i]
	if strings.Contains(strings.ToLower(task.Title+"\n"+task.Notes+"\n"+task.Source), query) {
		return true
	}
	if data.phonetics == nil {
		data.phonetics = make([]string, len(data.tasks))
	}
	if data.phonetics[i] == "" {
		data.phonetics[i] = todo.TaskPhonetics(task)
	}
	return strings.Contains(data.phonetics[i], phoneticQuery)
}

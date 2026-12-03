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

var todoXListFilters = [...]struct {
	id, label string
	icon      gfx.Icon
}{
	{"today", "今日", todoXCalendarIcon}, {"all", "全部", todoXStepsIcon},
	{"pending", "未开始", todoXPendingIcon}, {"active", "进行中", runTaskIcon},
	{"done", "已完成", todoXDoneIcon}, {"paused", "已搁置", todoXPauseIcon}, {"archived", "归档", folderIcon},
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
	ui.Row(c.Part("navigation")).FillWidth().Gap(10).Items(ui.Center).Children(func() {
		m.todoXWorkspaceTabs(c.Part("views"), p, blocked)
		if p.wide {
			m.todoXNewTaskButton(c.Part("new-task"), p, data, blocked)
		}
	})
	if p.page == "projects" {
		m.todoXProjects(c.Part("projects"), p, data, blocked)
		return
	}

	now := time.Now()
	if !slices.Contains(data.sources, p.source) {
		p.source = ""
	}
	if category := data.category(p.categoryID); category.ID == 0 || category.Hidden {
		p.categoryID = 0
	}
	tasks := make([]todo.Task, 0, len(data.tasks))
	query := strings.ToLower(strings.TrimSpace(p.search.Text()))
	phoneticQuery := strings.Join(strings.Fields(query), "")
	for i, task := range data.tasks {
		if (p.source == "" || p.source == task.Source) && data.matchesTodoXQuery(i, query, phoneticQuery) {
			tasks = append(tasks, task)
		}
	}
	if p.page == "list" && p.wide {
		ui.Row(c.Part("list-workspace")).FillWidth().Grow(1).MinHeight(0).Gap(12).Children(func() {
			if !p.filtersCollapsed {
				m.todoXFilterSidebar(c.Part("filters"), p, data.categories, tasks, now, blocked)
			}
			ui.Column(c.Part("tasks")).Grow(1).MinWidth(0).MinHeight(0).Gap(8).Children(func() {
				if p.filtersCollapsed {
					m.todoXCompactFilters(c.Part("compact-filters"), p, data, tasks, now, blocked)
				}
				m.todoXListContent(c.Part("list"), p, data, tasks, now, blocked)
			})
		})
		return
	}

	m.todoXWorkspaceSearch(c.Part("search"), p, data.sources, blocked)
	switch p.page {
	case "list":
		m.todoXCompactFilters(c.Part("compact-filters"), p, data, tasks, now, blocked)
		m.todoXListContent(c.Part("list"), p, data, tasks, now, blocked)
		return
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
		m.todoXListHeading(c.Part("heading"), "完成记录", len(tasks))
	}
	slices.SortFunc(tasks, func(a, b todo.Task) int { return compareTodoXTaskOrder(a, b, data.settings.SortByDue) })
	content := c.Key(p.page)
	if p.page == "board" {
		m.todoXBoard(content, p, data, tasks, blocked)
		return
	}
	m.todoXTaskList(content, p, data, tasks, blocked)
}

func (m *editorApp) todoXWorkspaceTabs(c ui.C, p *todoXPanel, blocked bool) {
	var layout ui.Box
	if p.wide {
		layout = ui.Row(c).Grow(1).MinWidth(0).Gap(4)
	} else {
		layout = ui.Flow(c).FillWidth().Gap(3).LineGap(3)
	}
	layout.Pad(4).Radius(12).Border(1, m.theme.Border).Background(m.theme.Card).Children(func() {
		for _, view := range []struct {
			id, label string
			icon      gfx.Icon
		}{
			{"list", "列表", todoXStepsIcon}, {"board", "看板", todoXBoardIcon}, {"calendar", "日历", todoXCalendarIcon},
			{"records", "记录", todoXClockIcon}, {"projects", "项目", folderIcon},
		} {
			item, label := c.Key(view.id), uiText(view.label)
			selected := p.page == view.id
			tab := ui.Row(item).Height(30).PadX(6).Gap(5).Center().Radius(8).
				HitWith(ui.ID(item), label, gfx.HitOptions{Role: gfx.RoleTab, Selected: selected, Disabled: blocked}).
				Hover(ui.Look{}.Background(m.theme.Hover)).Focus(ui.Look{}.Ring(1, m.theme.Ring))
			if p.wide {
				tab.Height(36).Grow(1).Basis(0).MinWidth(0)
			}
			color := m.theme.MutedForeground
			if selected {
				tab.Background(m.theme.Secondary)
				color = m.theme.SecondaryForeground
			}
			tab.Children(func() {
				ui.Icon(item.Part("icon"), view.icon).Size(14, 14).Color(color).Shrink(0)
				text := ui.Text(item.Part("label"), label).FontSize(13).Color(color)
				if selected {
					text.Bold()
				}
			})
			if tab.Clicked() && !selected {
				c.After(func() {
					p.page, p.calendarDay, p.cardMenu, p.list = view.id, "", false, ui.ListState{}
				})
			}
		}
	})
}

func (m *editorApp) todoXCompactFilters(c ui.C, p *todoXPanel, data *todoXSnapshot, tasks []todo.Task, now time.Time, blocked bool) {
	ui.Row(c.Part("category-row")).FillWidth().Gap(6).Items(ui.Center).Children(func() {
		if p.wide {
			m.todoXFilterSidebarToggle(c.Part("toggle"), p, blocked)
		}
		ui.Column(c.Part("category")).Grow(1).MinWidth(0).Children(func() {
			m.todoXCategoryFilters(c.Part("category"), p, data.categories, blocked)
		})
	})
	m.todoXListFilters(c.Part("statuses"), p, tasks, now, blocked)
}

func (m *editorApp) todoXListContent(c ui.C, p *todoXPanel, data *todoXSnapshot, tasks []todo.Task, now time.Time, blocked bool) {
	tasks = slices.DeleteFunc(tasks, func(task todo.Task) bool {
		return p.categoryID != 0 && task.CategoryID != p.categoryID || !matchesTodoXListFilter(task, p.filter, now)
	})
	slices.SortFunc(tasks, func(a, b todo.Task) int { return compareTodoXTaskOrder(a, b, data.settings.SortByDue) })
	heading := "全部"
	for _, filter := range todoXListFilters {
		if p.filter == filter.id {
			heading = filter.label
			break
		}
	}
	if category := data.category(p.categoryID); category.ID != 0 && p.filter == "all" {
		heading = category.Name
	}
	if p.wide {
		ui.Row(c.Part("toolbar")).FillWidth().Gap(12).Items(ui.Center).Children(func() {
			m.todoXListHeading(c.Part("heading"), heading, len(tasks))
			ui.Column(c.Part("search")).Grow(1).MinWidth(0).Children(func() {
				m.todoXWorkspaceSearch(c.Part("search"), p, data.sources, blocked)
			})
		})
	} else {
		m.todoXListHeading(c.Part("heading"), heading, len(tasks))
	}
	m.todoXTaskList(c.Part("cards"), p, data, tasks, blocked)
}

func (m *editorApp) todoXListHeading(c ui.C, heading string, count int) {
	ui.Row(c).MaxWidth(160).Gap(6).Items(ui.Center).Children(func() {
		ui.Text(c.Part("title"), uiText(heading)).FontSize(17).Bold().MinWidth(0).Ellipsis()
		ui.Text(c.Part("count"), fmt.Sprintf(uiText("%d 项"), count)).FontSize(12).Muted().Shrink(0)
	})
}

func (m *editorApp) todoXFilterSidebar(c ui.C, p *todoXPanel, categories []todo.Category, tasks []todo.Task, now time.Time, blocked bool) {
	ui.Column(c).Width(168).Shrink(0).MinHeight(0).Pad(8).Gap(6).Radius(12).Border(1, m.theme.Border).Background(m.theme.Card).Children(func() {
		ui.Scroll(c.Part("filters")).FillWidth().Grow(1).MinHeight(0).Gap(3).Scrollbars().Children(func() {
			for index, filter := range todoXListFilters {
				if index == 2 {
					ui.Text(c.Part("status-heading"), uiText("状态")).Muted().FontSize(12).PadLeft(8).PadTop(4)
				}
				count := 0
				for _, task := range tasks {
					if (p.categoryID == 0 || task.CategoryID == p.categoryID) && matchesTodoXListFilter(task, filter.id, now) {
						count++
					}
				}
				if m.todoXFilterRow(c.Key(filter.id), uiText(filter.label), filter.icon, 0, count, p.filter == filter.id, blocked) {
					p.filter, p.cardMenu, p.list = filter.id, false, ui.ListState{}
				}
			}
			if len(categories) == 0 {
				return
			}
			ui.Slot(c.Part("divider")).FillWidth().Height(1).MarginY(6).Background(m.theme.Border)
			ui.Text(c.Part("category-heading"), uiText("分类")).Muted().FontSize(12).PadLeft(8)
			counts := make(map[int64]int, len(categories))
			total := 0
			for _, task := range tasks {
				if matchesTodoXListFilter(task, p.filter, now) {
					counts[task.CategoryID]++
					total++
				}
			}
			if m.todoXFilterRow(c.Part("all-categories"), uiText("全部分类"), todoXCategoryIcon, 0, total, p.categoryID == 0, blocked) {
				p.categoryID, p.cardMenu, p.list = 0, false, ui.ListState{}
			}
			for _, category := range categories {
				if category.Hidden {
					continue
				}
				if m.todoXFilterRow(c.Part("category").KeyInt(int(category.ID)), category.Name, todoXCategoryIcon, category.Color, counts[category.ID], p.categoryID == category.ID, blocked) {
					p.categoryID, p.cardMenu, p.list = category.ID, false, ui.ListState{}
				}
			}
		})
		ui.Row(c.Part("footer")).FillWidth().Center().Children(func() {
			m.todoXFilterSidebarToggle(c.Part("toggle"), p, blocked)
		})
	})
}

func (m *editorApp) todoXFilterSidebarToggle(c ui.C, p *todoXPanel, blocked bool) {
	label := "收起待办筛选栏"
	if p.filtersCollapsed {
		label = "展开待办筛选栏"
	}
	if ui.Button(c, uiText(label)).Icon(leftPanelIcon).IconOnly().Ghost().Size(30, 30).Tooltip(uiText(label)).Disabled(blocked).Clicked() {
		c.After(func() { p.filtersCollapsed = !p.filtersCollapsed })
	}
}

func (m *editorApp) todoXFilterRow(c ui.C, label string, icon gfx.Icon, color uint32, count int, selected, blocked bool) bool {
	value := fmt.Sprint(count)
	row := ui.Row(c).FillWidth().Height(36).PadX(8).Gap(8).Items(ui.Center).Radius(8).
		HitWith(ui.ID(c), label, gfx.HitOptions{Role: gfx.RoleButton, Selected: selected, Disabled: blocked, Value: value}).
		Hover(ui.Look{}.Background(m.theme.Hover)).Focus(ui.Look{}.Ring(1, m.theme.Ring))
	iconColor, countFill := m.theme.MutedForeground, m.theme.Muted
	if selected {
		row.Background(m.theme.Secondary)
		iconColor, countFill = m.theme.Ring, m.theme.Selection
	}
	row.Children(func() {
		ui.Row(c.Part("marker")).Size(16, 16).Shrink(0).Center().Children(func() {
			if color != 0 {
				todoXCategoryDot(c.Part("dot"), color)
			} else {
				ui.Icon(c.Part("icon"), icon).Size(15, 15).Color(iconColor)
			}
		})
		text := ui.Text(c.Part("name"), label).Grow(1).MinWidth(0).Ellipsis().FontSize(13)
		if selected {
			text.Bold()
		}
		ui.Row(c.Part("counter")).MinWidth(22).Height(22).Shrink(0).PadX(4).Center().Radius(6).Background(countFill).Children(func() {
			ui.Text(c.Part("value"), value).Muted().FontSize(11)
		})
	})
	return row.Clicked()
}

func (m *editorApp) todoXWorkspaceSearch(c ui.C, p *todoXPanel, sources []string, blocked bool) {
	ui.Row(c).FillWidth().Gap(6).Items(ui.Center).Children(func() {
		if ui.TextField(c.Part("query"), &p.search, uiText("搜索待办"), uiText("搜索标题、备注或来源")).
			Icon(searchIcon).Grow(1).MinWidth(0).Height(30).Disabled(blocked).Changed() {
			p.list, p.cardMenu = ui.ListState{}, false
		}
		if p.search.Text() != "" && ui.Button(c.Part("clear-search"), uiText("清除搜索")).Icon(closeIcon).IconOnly().Ghost().Size(28, 28).Disabled(blocked).Clicked() {
			p.search.SetText("")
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
				if (p.categoryID == 0 || task.CategoryID == p.categoryID) && matchesTodoXListFilter(task, filter.id, now) {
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
			m.todoXTaskCard(row.C.Part("task"), p, task, data, p.page != "calendar", blocked)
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
						m.todoXTaskCard(column.Key(fmt.Sprint(task.ID)), p, task, data, true, blocked)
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

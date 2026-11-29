package editor

import (
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

var mavenSkipIcon = gfx.Icon{ViewBox: 24, Stroke: 1.7, Cap: gfx.CapRound, Join: gfx.JoinRound, Commands: []gfx.PathCommand{
	gfx.MoveTo(21, 12), gfx.CubicTo(21, 17, 17, 21, 12, 21), gfx.CubicTo(7, 21, 3, 17, 3, 12),
	gfx.CubicTo(3, 7, 7, 3, 12, 3), gfx.CubicTo(17, 3, 21, 7, 21, 12),
	gfx.MoveTo(5.7, 18.3), gfx.LineTo(18.3, 5.7),
}}

var mavenBatchIcon = gfx.Icon{ViewBox: 24, Stroke: 1.7, Cap: gfx.CapRound, Join: gfx.JoinRound, Commands: []gfx.PathCommand{
	gfx.MoveTo(3, 6), gfx.LineTo(12, 6), gfx.MoveTo(3, 12), gfx.LineTo(9, 12), gfx.MoveTo(3, 18), gfx.LineTo(12, 18),
	gfx.MoveTo(14, 8), gfx.LineTo(21, 12), gfx.LineTo(14, 16), gfx.LineTo(14, 8),
}}

type mavenTreeRow struct {
	key, label, kind string
	depth            int
	target           ideBuildTarget
	library          mavenLocalLibrary
}

func (state *mavenToolState) rows() []mavenTreeRow {
	rows := []mavenTreeRow{{key: "profiles", label: uiText("配置档"), kind: "group"}}
	if state.expanded["profiles"] {
		profiles := maps.Clone(state.tree.profiles)
		maps.Copy(profiles, state.runtimeProfiles.names)
		for _, id := range slices.Sorted(maps.Keys(profiles)) {
			rows = append(rows, mavenTreeRow{key: id, label: id, kind: "profile", depth: 1})
		}
		if len(profiles) == 0 && state.profileRequest == nil {
			rows = append(rows, mavenTreeRow{key: "no-profiles", label: uiText("暂无配置档"), kind: "note", depth: 1})
		}
	}
	var appendModule func(string, int)
	appendModule = func(path string, depth int) {
		module := state.tree.details[path]
		rows = append(rows, mavenTreeRow{key: path, label: module.name, kind: "module", depth: depth, target: module.target})
		if !state.expanded[path] {
			return
		}
		for _, group := range []struct{ key, label string }{{"lifecycle", "生命周期"}, {"plugins", "插件"}, {"dependencies", "依赖"}} {
			key := path + "|" + group.key
			rows = append(rows, mavenTreeRow{key: key, label: uiText(group.label), kind: "group", depth: depth + 1, target: module.target})
			if !state.expanded[key] {
				continue
			}
			child := mavenTreeRow{depth: depth + 2, target: module.target}
			switch group.key {
			case "lifecycle":
				for _, goal := range mavenLifecyclePhases {
					child.key, child.label, child.kind = key+"|"+goal, goal, "goal"
					rows = append(rows, child)
				}
			case "plugins":
				if state.selected != module.target {
					continue
				}
				if state.pluginLoad != nil || len(state.plugins) == 0 {
					child.key, child.label, child.kind = key+"|empty", uiText("POM 中暂无插件"), "note"
					if state.pluginLoad != nil {
						child.label = uiText("正在读取 Maven 插件…")
					}
					rows = append(rows, child)
				}
				for _, plugin := range state.plugins {
					pluginKey := key + "|" + plugin.key
					child.key, child.label, child.kind = pluginKey, plugin.key, "group"
					rows = append(rows, child)
					if state.expanded[pluginKey] {
						for _, goal := range plugin.goals {
							rows = append(rows, mavenTreeRow{key: pluginKey + "|" + goal, label: goal, kind: "goal", depth: depth + 3, target: module.target})
						}
						if len(plugin.goals) == 0 {
							rows = append(rows, mavenTreeRow{key: pluginKey + "|empty", label: uiText("本地未找到插件目标"), kind: "note", depth: depth + 3})
						}
					}
				}
			case "dependencies":
				if state.selected != module.target {
					continue
				}
				if state.dependency != nil || len(state.libraries) == 0 {
					child.key, child.label, child.kind = key+"|empty", uiText("暂无 Maven 依赖"), "note"
					if state.dependency != nil {
						child.label = uiText("正在读取本地依赖…")
					}
					rows = append(rows, child)
				}
				for _, dep := range state.libraries {
					label := strings.Join([]string{dep.Group, dep.Name, dep.Version}, ":")
					child.key, child.label, child.kind, child.library = key+"|"+dep.key(), label, "library", dep
					if dep.artifact == "" {
						child.label += " · " + uiText("本地未缓存")
					}
					rows = append(rows, child)
				}
			}
		}
		for _, child := range module.children {
			appendModule(child, depth+1)
		}
	}
	for _, root := range state.tree.roots {
		appendModule(root, 0)
	}
	return rows
}

func (m *editorApp) mavenToolPanel(c ui.C, blocked bool) {
	state := &m.ide.maven
	busy := state.discovery != nil
	prefs, settingsError := m.javaSettings()
	skipTests := prefs.SkipTests
	tasks := state.selectedMavenTasks()
	ui.Column(c).Fill().Pad(7).Gap(6).Children(func() {
		ui.Row(c.Part("actions")).FillWidth().Gap(3).Items(ui.Center).Children(func() {
			for index, command := range []struct {
				label    string
				icon     gfx.Icon
				disabled bool
				run      func()
			}{
				{"重新加载 Maven 项目", refreshIcon, state.project == "" || state.discovery != nil, m.discoverMavenTools},
				{"全部收起", collapseAllIcon, len(state.tree.modules) == 0, func() { clear(state.expanded) }},
				{"运行选中的 Maven 目标", runTaskIcon, busy || len(m.runnableMavenTasks(tasks)) == 0, func() { m.runMavenTasks(tasks) }},
				{"运行 Maven 目标…", shellIcon, busy || state.selected.directory == "", func() { state.goalInput = &ui.Field{} }},
			} {
				if index == 2 {
					ui.Slot(c.Part("run-gap")).Width(3)
				}
				label := uiText(command.label)
				if ui.Button(c.Key(command.label), label).Icon(command.icon).IconOnly().Ghost().Size(25, 27).
					Disabled(blocked || command.disabled).Clicked() {
					c.After(command.run)
				}
			}
			ui.Slot(c.Part("settings-gap")).Width(3)
			skipButton := ui.Button(c.Part("skip-tests"), uiText("跳过测试")).Icon(mavenSkipIcon).IconOnly().Ghost().Size(25, 27).
				Disabled(blocked || settingsError != nil)
			if skipTests {
				skipButton.Secondary()
			}
			if skipButton.Clicked() {
				c.After(func() { m.setMavenSkipTests(!skipTests) })
			}
			if ui.Button(c.Part("settings"), uiText("Maven 设置")).Icon(settingsIcon).IconOnly().Ghost().
				Size(25, 27).Disabled(blocked).Clicked() {
				c.After(m.openIDEMavenSettings)
			}
		})
		if len(state.tree.modules) == 0 {
			label := "未找到 Maven 模块"
			if state.discovery != nil {
				label = "正在读取 Maven 项目…"
			}
			ui.Text(c, uiText(label)).Muted().FontSize(12).Pad(5)
			return
		}
		ui.Row(c.Part("batch-actions")).FillWidth().Gap(5).Items(ui.Center).Children(func() {
			if ui.Button(c.Part("batch"), uiText("批量运行 Maven…")).
				Icon(mavenBatchIcon).Secondary().Height(25).Disabled(blocked || busy).Clicked() {
				c.After(m.openMavenBatch)
			}
			if len(state.multi) > 0 {
				ui.Text(c, fmt.Sprintf(uiText("已选 %d 项"), len(state.multi))).Muted().FontSize(11)
				if ui.Button(c.Part("clear"), uiText("清除选择")).Icon(closeIcon).IconOnly().Ghost().
					Size(22, 22).Disabled(blocked).Clicked() {
					c.After(func() { state.multi, state.goal = nil, mavenTask{} })
				}
			}
		})
		rows := state.rows()
		ui.List(c.Part("tree"), &state.list, len(rows), func(row ui.ListRow) {
			ui.Column(row.C).FillWidth().PadY(2).Children(func() {
				m.mavenTreeItem(row.C.Part("entry"), rows[row.Index], blocked, busy, prefs)
			})
		}).FillWidth().Grow(1).MinHeight(0).Scrollbars()
	})
}

func (m *editorApp) mavenTreeItem(c ui.C, item mavenTreeRow, blocked, busy bool, prefs ideJavaSettings) {
	state := &m.ide.maven
	task := mavenTask{item.target, item.label}
	if item.kind == "module" {
		task.goals = ""
	}
	lifecycle := item.kind == "group" && strings.HasSuffix(item.key, "|lifecycle")
	testDisabled := prefs.SkipTests && item.kind == "goal" && item.label == "test"
	goalSkipped := item.kind == "goal" && prefs.mavenGoalSkipped(item.target, item.label)
	skipped := testDisabled || goalSkipped
	indent := float32(6 + min(item.depth, 14)*13)
	selected := item.kind == "module" && state.selected == item.target ||
		item.kind == "goal" && state.goal == task
	if len(state.multi) > 0 {
		selected = (item.kind == "module" || item.kind == "goal") && slices.Contains(state.multi, task)
	}
	if item.kind == "profile" {
		active := m.mavenProfileActive(item.label)
		ui.Row(c).FillWidth().Height(25).PadLeft(indent + 13).Items(ui.Center).Children(func() {
			if ui.Checkbox(c.Part("enabled"), &active, item.label).FontSize(12).Height(24).Disabled(blocked || busy).Changed() {
				c.After(func() { m.setMavenProfile(item.label, active) })
			}
		})
		return
	}
	if item.kind == "note" {
		ui.Text(c, item.label).Muted().FontSize(12).PadLeft(indent).Height(25)
		return
	}
	entry := ui.Row(c).FillWidth().Height(25).PadLeft(indent).PadRight(5).Gap(5).Items(ui.Center).Radius(5).
		HitWith(ui.ID(c), item.label, gfx.HitOptions{Role: gfx.RoleButton, Disabled: blocked || testDisabled}).
		Hover(ui.Look{}.Background(m.theme.Hover)).Focus(ui.Look{}.Background(m.theme.Hover))
	if selected {
		entry.Background(m.theme.Selection)
	}
	entry.Children(func() {
		if item.kind == "group" || item.kind == "module" {
			icon := chevronRightIcon
			if state.expanded[item.key] {
				icon = chevronDownIcon
			}
			if item.kind == "module" || lifecycle {
				label := uiText("展开或收起 Maven 模块") + " · " + item.label
				if lifecycle {
					label = uiText("展开或收起生命周期") + " · " + filepath.Base(item.target.directory)
				}
				if ui.Button(c.Part("toggle"), label).Icon(icon).IconOnly().Ghost().Size(17, 23).Disabled(blocked).Clicked() {
					c.After(func() { state.expanded[item.key] = !state.expanded[item.key] })
				}
			} else {
				ui.Icon(c, icon).Size(10, 10).Color(m.theme.MutedForeground)
			}
		} else {
			ui.Slot(c).Width(10)
		}
		icon, ink := folderIcon, m.theme.MutedForeground
		switch item.kind {
		case "module":
			icon, ink = mavenToolIcon, m.theme.Ring
		case "goal":
			icon = settingsIcon
		case "library":
			icon = ideBuildIcon
		case "group":
			if item.key == "profiles" {
				ink = m.theme.Ring
			}
		}
		ui.Icon(c, icon).Size(13, 13).Color(ink)
		text := ui.Text(c, item.label).FontSize(12).Grow(1).MinWidth(0).Ellipsis()
		if item.kind == "module" {
			text.Bold()
		}
		if skipped {
			text.Muted().DrawOver(func(d *ui.DrawContext) {
				width := min(d.Rect.Width, d.Canvas.TextWidth(item.label, 12))
				d.Canvas.Fill(gfx.Rect{X: d.Rect.X, Y: d.Rect.Y + d.Rect.Height/2, Width: width, Height: 1}, d.Theme.MutedForeground)
			})
		}
		if item.kind == "goal" && (selected || goalSkipped) && !testDisabled {
			label := "跳过 Maven 目标"
			if goalSkipped {
				label = "恢复 Maven 目标"
			}
			if ui.Button(c.Part("skip-goal"), uiText(label)+" · "+item.label).Icon(mavenSkipIcon).
				IconOnly().Ghost().Size(22, 21).Disabled(blocked || busy).Clicked() {
				c.After(func() { m.toggleMavenGoalSkip(task) })
			}
		}
	})
	if blocked || testDisabled {
		return
	}
	if entry.Clicked() && entry.ClickModifiers()&(ui.Ctrl|gfx.ModifierMeta) != 0 && (item.kind == "module" || item.kind == "goal") {
		c.After(func() { state.toggleMavenSelection(task) })
		return
	}
	if lifecycle {
		if m.buildGoalActivated(entry, true) {
			c.After(func() { state.expanded[item.key] = !state.expanded[item.key] })
		}
		return
	}
	if item.kind == "goal" && !skipped && !busy && m.buildGoalActivated(entry, true) {
		c.After(func() {
			state.multi = nil
			m.runMavenTask(task)
		})
		return
	}
	if entry.DoubleClicked() {
		switch item.kind {
		case "module":
			c.After(func() {
				state.multi, state.goal = nil, mavenTask{}
				m.selectMavenModule(item.target)
				state.expanded[item.key] = !state.expanded[item.key]
			})
			return
		case "library":
			c.After(func() { m.openMavenLibrary(item.library) })
			return
		}
	}
	if entry.Clicked() {
		c.After(func() {
			switch item.kind {
			case "module":
				state.multi, state.goal = nil, mavenTask{}
				m.selectMavenModule(item.target)
			case "group":
				if strings.HasSuffix(item.key, "|plugins") {
					m.selectMavenModule(item.target)
					if !state.expanded[item.key] {
						m.loadMavenPlugins()
					}
				}
				if strings.HasSuffix(item.key, "|dependencies") {
					m.selectMavenModule(item.target)
					if !state.expanded[item.key] {
						m.loadMavenToolDependencies()
					}
				}
				state.expanded[item.key] = !state.expanded[item.key]
			case "goal":
				state.multi = nil
				m.selectMavenModule(item.target)
				state.goal = task
			}
		})
	}
	if item.kind == "goal" || item.kind == "module" || item.kind == "library" {
		ui.ContextMenu(c, entry, func(menu *ui.MenuItems) {
			switch item.kind {
			case "goal":
				if menu.Item(uiText("运行选中的 Maven 目标")).Icon(runTaskIcon).Disabled(busy || skipped).Clicked() {
					c.After(func() { m.runMavenTask(task) })
				}
				label := "跳过 Maven 目标"
				if goalSkipped {
					label = "恢复 Maven 目标"
				}
				if menu.Item(uiText(label)).Icon(mavenSkipIcon).Disabled(busy).Clicked() {
					c.After(func() { m.toggleMavenGoalSkip(task) })
				}
			case "module":
				if menu.Item(uiText("打开 pom.xml")).Icon(fileIcon).Clicked() {
					c.After(func() { m.load(mavenPomPath(item.target.directory)) })
				}
				if menu.Item(uiText("下载依赖源码")).Icon(exportIcon).Disabled(busy).Clicked() {
					c.After(func() { m.runMavenTask(mavenTask{item.target, "dependency:sources"}) })
				}
			case "library":
				if menu.Item(uiText("打开依赖 POM")).Icon(fileIcon).Disabled(item.library.pom == "").Clicked() {
					c.After(func() { m.openMavenLibrary(item.library) })
				}
				if menu.Item(uiText("打开依赖所在目录")).Icon(folderOpenIcon).Disabled(item.library.artifact == "").Clicked() {
					c.After(func() { m.openExplorerFolder(filepath.Dir(item.library.artifact)) })
				}
			}
		})
	}
}

func (state *mavenToolState) toggleMavenSelection(task mavenTask) {
	if len(state.multi) > 0 && (state.multi[0].goals == "") != (task.goals == "") {
		state.multi = nil
	} else if len(state.multi) == 0 {
		anchor := state.goal
		if task.goals == "" {
			anchor = mavenTask{target: state.selected}
		}
		if anchor.target.directory != "" && (task.goals == "" || len(strings.Fields(anchor.goals)) == 1) {
			state.multi = append(state.multi, anchor)
		}
	}
	state.goal = mavenTask{}
	if index := slices.Index(state.multi, task); index >= 0 {
		state.multi = slices.Delete(state.multi, index, index+1)
		return
	}
	state.multi = append(state.multi, task)
}

func (state *mavenToolState) selectedMavenTasks() []mavenTask {
	if len(state.multi) == 0 {
		return []mavenTask{state.goal}
	}
	var tasks []mavenTask
	indexes := make(map[ideBuildTarget]int)
	for _, choice := range state.multi {
		if choice.goals == "" {
			continue
		}
		if index, ok := indexes[choice.target]; ok {
			tasks[index].goals += " " + choice.goals
			continue
		}
		indexes[choice.target] = len(tasks)
		tasks = append(tasks, choice)
	}
	return tasks
}

func (m *editorApp) openMavenLibrary(library mavenLocalLibrary) {
	if library.pom == "" {
		if library.artifact != "" {
			m.openExplorerFolder(filepath.Dir(library.artifact))
		}
		return
	}
	pom, err := readDocument(library.pom)
	if err != nil {
		m.fail(err)
		return
	}
	pom.path = ""
	tab := m.addTab(pom, filepath.Base(library.pom))
	tab.linked, tab.source.readOnly, tab.source.view.Snapshot.ReadOnly = true, true, true
}

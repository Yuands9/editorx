package editor

import (
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"
)

func validMavenGoals(value string) bool {
	goals := strings.Fields(value)
	if len(goals) == 0 || len(goals) > 16 || len(value) > 256 {
		return false
	}
	for _, goal := range goals {
		if strings.HasPrefix(goal, "-") {
			return false
		}
		for _, char := range goal {
			if !(char >= 'a' && char <= 'z' || char >= 'A' && char <= 'Z' || char >= '0' && char <= '9' ||
				strings.ContainsRune("-_.:", char)) {
				return false
			}
		}
	}
	return true
}

func (prefs ideJavaSettings) mavenGoalSkipped(target ideBuildTarget, goal string) bool {
	return slices.Contains(prefs.MavenSkippedGoals[strings.ToLower(filepath.Clean(target.directory))], goal)
}

func (prefs ideJavaSettings) enabledMavenGoals(target ideBuildTarget, action string) string {
	goals := strings.Fields(action)
	goals = slices.DeleteFunc(goals, func(goal string) bool {
		return prefs.mavenGoalSkipped(target, goal)
	})
	return strings.Join(goals, " ")
}

func (m *editorApp) mavenGoalUnavailable(target ideBuildTarget, goal string) bool {
	prefs, _ := m.javaSettings()
	return prefs.enabledMavenGoals(target, goal) == ""
}

func (m *editorApp) toggleMavenGoalSkip(task mavenTask) {
	prefs, err := m.javaSettings()
	if err != nil {
		m.fail(err)
		return
	}
	prefs.MavenSkippedGoals = maps.Clone(prefs.MavenSkippedGoals)
	if prefs.MavenSkippedGoals == nil {
		prefs.MavenSkippedGoals = make(map[string][]string)
	}
	key := strings.ToLower(filepath.Clean(task.target.directory))
	goals := slices.Clone(prefs.MavenSkippedGoals[key])
	if index := slices.Index(goals, task.goals); index >= 0 {
		goals = slices.Delete(goals, index, index+1)
	} else {
		goals = append(goals, task.goals)
	}
	if len(goals) == 0 {
		delete(prefs.MavenSkippedGoals, key)
	} else {
		prefs.MavenSkippedGoals[key] = goals
	}
	m.saveMavenPreferences(prefs)
}

func (m *editorApp) saveMavenPreferences(prefs ideJavaSettings) {
	status := m.status
	if err := m.saveIDEToolPreferences(&prefs, nil); err != nil {
		m.fail(err)
		return
	}
	m.status = status
}

func (m *editorApp) runMavenTask(task mavenTask) {
	m.runMavenTasks([]mavenTask{task})
}

func (m *editorApp) runnableMavenTasks(tasks []mavenTask) []mavenTask {
	prefs, _ := m.javaSettings()
	var commands []mavenTask
	for _, task := range tasks {
		if task.target.directory == "" || m.projectRoot(task.target.directory) == "" || !validMavenGoals(task.goals) {
			continue
		}
		task.goals = prefs.enabledMavenGoals(task.target, task.goals)
		if task.goals != "" && !slices.Contains(commands, task) {
			commands = append(commands, task)
		}
	}
	return commands
}

type mavenRunTab struct {
	ideBuildOutput
	id        int
	tasks     []mavenTask
	commands  []mavenTask
	options   ideBuildOptions
	scroll    *gfx.Point
	selection text.Range
}

func (tab *mavenRunTab) releaseView() {
	if tab.mavenPane == nil {
		return
	}
	pane := tab.mavenPane
	code := &pane.view.Code
	selection := pane.text.Selection()
	tab.scroll = pane.restoreScroll
	if tab.scroll == nil && (code.MaxScrollY()-code.ScrollY() > 18 || code.ScrollX() != 0 || selection.Start != selection.End) {
		tab.scroll = &gfx.Point{X: code.ScrollX(), Y: code.ScrollY()}
	}
	tab.selection = selection
	tab.mavenPane, tab.field, tab.revision = nil, ui.Field{ReadOnly: true}, 0
}

func (tab *mavenRunTab) refreshOutput() {
	if tab.output == nil {
		return
	}
	if tab.mavenPane != nil {
		tab.updateOutput()
		return
	}
	pane := newEditorPane("", true)
	tab.mavenPane = pane
	tab.field.Bind(pane.text)
	tab.updateOutput()
	if tab.scroll != nil {
		length := pane.text.RuneCount()
		pane.text.SetSelection(text.Range{Start: min(tab.selection.Start, length), End: min(tab.selection.End, length)})
		pane.restoreScroll, tab.scroll = tab.scroll, nil
	}
}

func (tab *mavenRunTab) title() string {
	if tab.options.spring.Name != "" {
		if tab.options.springDebug {
			return uiText("调试 Spring Boot") + " · " + tab.options.spring.Name
		}
		return tab.options.spring.Name
	}
	if tab.options.testDebug {
		return uiText("调试测试") + " · " + tab.options.test.class + "#" + tab.options.test.method
	}
	if tab.options.testExplorer {
		return uiText("测试运行")
	}
	if len(tab.options.testBatch) > 0 {
		return uiText("重跑失败测试")
	}
	if failure := tab.options.test; failure.class != "" {
		return filepath.Base(failure.module) + " · " + failure.name
	}
	first := tab.commands[0]
	if len(tab.commands) == 1 {
		return filepath.Base(first.target.directory) + " [" + first.goals + "]"
	}
	name := fmt.Sprintf(uiText("%d 个 Maven 项目"), len(tab.commands))
	for _, command := range tab.commands[1:] {
		if command.goals != first.goals {
			return name
		}
	}
	return name + " [" + first.goals + "]"
}

func (m *editorApp) runMavenTasks(tasks []mavenTask) {
	m.runMavenInvocations(tasks, ideBuildOptions{})
}

func (m *editorApp) runMavenInvocations(tasks []mavenTask, options ideBuildOptions) *mavenRunTab {
	commands := m.runnableMavenTasks(tasks)
	if options.specialMavenRun() {
		if slices.ContainsFunc(tasks, func(task mavenTask) bool { return m.projectRoot(task.target.directory) == "" }) {
			return nil
		}
		commands = slices.Clone(tasks)
	}
	if len(commands) == 0 {
		return nil
	}
	build := &m.ide.build
	var tab *mavenRunTab
	for _, prior := range build.mavenTabs {
		if prior.options.testExplorer == options.testExplorer && prior.options.springDebug == options.springDebug && prior.options.testDebug == options.testDebug && prior.options.spring == options.spring && prior.options.test == options.test && slices.Equal(prior.options.testBatch, options.testBatch) && slices.Equal(prior.tasks, tasks) {
			tab = prior
			if prior.run != nil {
				m.showMavenRun(prior)
				return prior
			}
			break
		}
	}
	if window, prior, directory := m.activeMavenConflict(commands); prior != nil {
		if window == m {
			m.showMavenRun(prior)
		}
		m.status = fmt.Sprintf(uiText("%s 的 Maven 构建仍在运行"), filepath.Base(directory))
		return nil
	}
	if tab == nil {
		build.nextMavenTab++
		tab = &mavenRunTab{id: build.nextMavenTab, tasks: slices.Clone(tasks), options: options}
		build.mavenTabs = append(build.mavenTabs, tab)
	}
	tab.commands = commands
	if len(tasks) == 1 && tasks[0].target.tool == "Maven" && gitPathWithin(m.ide.maven.project, tasks[0].target.directory) {
		m.selectMavenModule(tasks[0].target)
		m.ide.maven.goal = tasks[0]
	}
	tab.scroll = nil
	m.startIDEBuild(&tab.ideBuildOutput, commands, options)
	m.showMavenRun(tab)
	return tab
}

func (m *editorApp) activeMavenConflict(commands []mavenTask) (*editorApp, *mavenRunTab, string) {
	windows := []*editorApp{m}
	if m.desktop != nil {
		windows = m.desktop.store.windows
	}
	for _, window := range windows {
		if window.ide == nil {
			continue
		}
		for _, prior := range window.ide.build.mavenTabs {
			if prior.run == nil {
				continue
			}
			for _, active := range prior.commands {
				for _, command := range commands {
					a, b := active.target.directory, command.target.directory
					if gitPathWithin(a, b) || gitPathWithin(b, a) {
						return window, prior, a
					}
				}
			}
		}
	}
	return nil, nil, ""
}

func (m *editorApp) showMavenRun(tab *mavenRunTab) {
	build := &m.ide.build
	if build.mavenActive != nil && build.mavenActive != tab {
		build.mavenActive.releaseView()
	}
	build.mavenActive, build.mavenConsole, build.open, build.revealMavenTab = tab, true, true, true
	m.showIDETool(ideBuild)
}

func (m *editorApp) closeMavenRun(tab *mavenRunTab) {
	build := &m.ide.build
	index := slices.Index(build.mavenTabs, tab)
	if index < 0 || tab.run != nil {
		return
	}
	if m.ide.tests.run == tab {
		m.ide.tests.run = nil
	}
	build.mavenTabs = slices.Delete(build.mavenTabs, index, index+1)
	if build.mavenActive != tab {
		return
	}
	if len(build.mavenTabs) == 0 {
		build.mavenActive, build.mavenConsole = nil, false
		return
	}
	m.showMavenRun(build.mavenTabs[min(index, len(build.mavenTabs)-1)])
}

func (m *editorApp) closeCompletedMavenRuns() {
	build := &m.ide.build
	build.mavenTabs = slices.DeleteFunc(build.mavenTabs, func(tab *mavenRunTab) bool {
		if tab.run != nil {
			return false
		}
		if m.ide.tests.run == tab {
			m.ide.tests.run = nil
		}
		return true
	})
	if build.mavenActive == nil || build.mavenActive.run != nil {
		return
	}
	build.mavenActive.releaseView()
	if len(build.mavenTabs) == 0 {
		build.mavenActive, build.mavenConsole = nil, false
		return
	}
	build.mavenActive = build.mavenTabs[len(build.mavenTabs)-1]
	build.revealMavenTab = true
}

const completedMavenRunLimit = 12

func (m *editorApp) pruneCompletedMavenRuns() {
	build := &m.ide.build
	if len(build.mavenTabs) <= completedMavenRunLimit {
		return
	}
	completed := 0
	for _, tab := range build.mavenTabs {
		if tab.run == nil {
			completed++
		}
	}
	remove := completed - completedMavenRunLimit
	if remove <= 0 {
		return
	}
	build.mavenTabs = slices.DeleteFunc(build.mavenTabs, func(tab *mavenRunTab) bool {
		if remove == 0 || tab.run != nil || tab == build.mavenActive {
			return false
		}
		remove--
		if m.ide.tests.run == tab {
			m.ide.tests.run = nil
		}
		return true
	})
}

func (m *editorApp) mavenRunTabs(c ui.C, blocked bool) {
	build := &m.ide.build
	if len(build.mavenTabs) == 0 {
		return
	}
	scroll := ui.Scroll(c).Sideways().Scrollbars().FillWidth().Height(37).Shrink(0)
	var activeLeft, activeRight float32
	scroll.Children(func() {
		ui.Row(c.Part("items")).Height(32).PadX(6).Gap(5).Items(ui.Center).Children(func() {
			label, icon := uiText("构建任务"), ideBuildIcon
			if build.python {
				label, icon = uiText("Python 运行"), runTaskIcon
			}
			controlWidth := c.Canvas().TextWidth(label, 12) + 36
			button := ui.Button(c.Part("build"), label).Icon(icon).Width(controlWidth).Height(27).Shrink(0).FontSize(12).Ghost().Disabled(blocked)
			if !build.mavenConsole {
				button.Secondary()
			}
			if button.Clicked() {
				c.After(func() { build.mavenConsole = false })
			}
			left := 6 + controlWidth + 5
			for _, tab := range build.mavenTabs {
				id := c.KeyInt(tab.id)
				title := tab.title()
				active := build.mavenConsole && tab == build.mavenActive
				width := min(340, c.Canvas().TextWidth(title, 12)+70)
				if active {
					activeLeft, activeRight = left, left+width
				}
				left += width + 5
				row := ui.Row(id).Width(width).Height(28).Shrink(0).Radius(6).Items(ui.Center)
				if active {
					row.Background(m.theme.Selection)
				}
				row.Children(func() {
					entry := ui.Row(id.Part("select")).Grow(1).MinWidth(0).Height(28).PadX(7).Gap(5).Radius(6).Items(ui.Center).
						HitWith(ui.ID(id.Part("select")), title, gfx.HitOptions{Role: gfx.RoleButton, Disabled: blocked}).
						Hover(ui.Look{}.Background(m.theme.Hover)).Focus(ui.Look{}.Background(m.theme.Hover))
					entry.Children(func() {
						ink := m.theme.MutedForeground
						if tab.run != nil {
							ink = gfx.RGB(83, 150, 105)
						} else if tab.failed {
							ink = m.diagnosticInk(false)
						}
						ui.Icon(id, mavenToolIcon).Size(15, 15).Color(ink)
						ui.Text(id, title).FontSize(12).Grow(1).MinWidth(0).Ellipsis()
					})
					if entry.Clicked() {
						c.After(func() { m.showMavenRun(tab) })
					}
					if ui.Button(id.Part("close"), uiText("关闭运行标签页")+" · "+title).Icon(closeIcon).IconOnly().
						Ghost().Size(24, 24).Disabled(blocked || tab.run != nil).Clicked() {
						c.After(func() { m.closeMavenRun(tab) })
					}
				})
			}
		})
	})
	if build.revealMavenTab && activeRight > activeLeft {
		state := scroll.ScrollState()
		if state.ViewportWidth == 0 || activeLeft < state.OffsetX {
			state.ScrollToX(activeLeft)
		} else if activeRight > state.OffsetX+state.ViewportWidth {
			state.ScrollToX(activeRight - state.ViewportWidth)
		}
		build.revealMavenTab = false
	}
}

func (m *editorApp) mavenConsolePanel(c ui.C, blocked bool) {
	tab := m.ide.build.mavenActive
	build := &tab.ideBuildOutput
	running := build.run != nil
	ui.Column(c).Fill().MinHeight(0).Pad(6).Gap(4).Children(func() {
		ui.Row(c.Part("controls")).FillWidth().Height(28).Gap(6).Items(ui.Center).DrawOver(func(d *ui.DrawContext) {
			if running {
				d.Canvas.RequestFrameIn(100 * time.Millisecond)
			}
		}).Children(func() {
			label := uiText("重新运行 Maven 目标")
			if tab.options.specialMavenRun() {
				label = uiText("重新运行")
			}
			if ui.Button(c.Part("rerun"), label).Icon(refreshIcon).IconOnly().Ghost().Size(27, 27).
				Disabled(blocked || running || !tab.options.specialMavenRun() && len(m.runnableMavenTasks(tab.tasks)) == 0).Clicked() {
				c.After(func() {
					if tab.options.springDebug {
						m.debugSpringBoot(m.projectRoot(tab.commands[0].target.directory), tab.options.spring)
						return
					}
					if tab.options.testDebug {
						m.debugMavenTest(tab.options.test)
						return
					}
					m.runMavenInvocations(tab.tasks, tab.options)
				})
			}
			label = uiText("停止构建")
			if ui.Button(c.Part("stop"), label).Icon(stopExpandingIcon).IconOnly().Ghost().Size(27, 27).
				Disabled(blocked || !running).Clicked() {
				c.After(build.cancelTask)
			}
			if group := m.ide.activeSpringGroup; group != nil && group.tabs[tab] != nil {
				if ui.Button(c.Part("stop-group"), uiText("停止运行组合")).Ghost().Height(27).Disabled(blocked).Clicked() {
					c.After(m.stopSpringGroup)
				}
			}
			ui.Slot(c).Grow(1)
			if build.output != nil && !build.output.python {
				m.mavenOutputSummary(c.Part("summary"), tab, blocked)
				m.copyIDETaskOutput(c.Part("copy"), build.output, blocked)
			}
		})
		if build.status != "" {
			status := ui.Wrap(c.Part("status"), build.status).FillWidth().FontSize(11).Muted()
			if build.failed {
				status.Color(m.diagnosticInk(false))
			}
		}
		m.mavenOutput(c.Part("output"), build, blocked)
	})
}

func (m *editorApp) mavenGoalDialog(c ui.C) {
	state := &m.ide.maven
	input := state.goalInput
	if input == nil {
		return
	}
	open, submit := true, false
	canRun := func() bool {
		return validMavenGoals(input.Text()) && !m.mavenGoalUnavailable(state.selected, input.Text())
	}
	dismissed := ui.ModalWith(c, &open, uiText("运行 Maven 目标…"), ui.ModalSpec{Width: 410}, func() {
		field := ui.TextField(c.Part("goals"), input, uiText("Maven 目标"), "clean package").
			FillWidth().Height(33).AutoFocus()
		submit = field.Submitted()
	}, func() {
		if ui.Button(c.Part("cancel"), uiText("取消")).Ghost().Clicked() {
			c.After(func() { state.goalInput = nil })
		}
		if ui.Button(c.Part("run"), uiText("运行")).Disabled(!canRun()).Clicked() {
			submit = true
		}
	})
	switch {
	case dismissed || !open:
		state.goalInput = nil
	case submit && canRun():
		task := mavenTask{state.selected, strings.Join(strings.Fields(input.Text()), " ")}
		c.After(func() { state.goalInput = nil; m.runMavenTask(task) })
	}
}

func (m *editorApp) mavenBuildPreferences(target ideBuildTarget, prefs ideJavaSettings) ideJavaSettings {
	project := m.currentToolbarProject()
	if !gitPathWithin(project, target.directory) {
		project = m.projectRoot(target.directory)
	}
	changes := m.ide.mavenProfiles[project]
	if len(changes) == 0 {
		return prefs
	}
	var options []string
	for _, name := range slices.Sorted(maps.Keys(changes)) {
		if changes[name] {
			options = append(options, name)
		} else {
			options = append(options, "!"+name)
		}
	}
	prefs.mavenProfiles = strings.Join(options, ",")
	return prefs
}

func (m *editorApp) setMavenProfile(id string, active bool) {
	state := &m.ide.maven
	if state.project == "" {
		return
	}
	if m.ide.mavenProfiles == nil {
		m.ide.mavenProfiles = make(map[string]map[string]bool)
	}
	changes := m.ide.mavenProfiles[state.project]
	if changes == nil {
		changes = make(map[string]bool)
		m.ide.mavenProfiles[state.project] = changes
	}
	changes[id] = active
	if state.expanded[state.selected.directory+"|plugins"] {
		m.loadMavenPlugins()
	}
	if state.expanded[state.selected.directory+"|dependencies"] {
		m.loadMavenToolDependencies()
	}
}

func (m *editorApp) mavenProfileActive(id string) bool {
	state := &m.ide.maven
	profiles := maps.Clone(state.runtimeProfiles.active)
	if profiles == nil {
		profiles = make(map[string]bool)
	}
	maps.Copy(profiles, m.ide.mavenProfiles[state.project])
	if active, configured := profiles[id]; configured {
		return active
	}
	if !state.tree.profiles[id] {
		return false
	}
	for _, module := range state.tree.details {
		hasDefault, anotherActive := false, false
		for name, enabledByDefault := range module.profiles {
			hasDefault = hasDefault || name == id && enabledByDefault
			anotherActive = anotherActive || profiles[name]
		}
		if hasDefault && !anotherActive {
			return true
		}
	}
	return false
}

package editor

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/vivaui/viva/ui"
)

type mavenBatchDialog struct {
	open              bool
	goals             ui.Field
	targets, selected []ideBuildTarget
	list              ui.ListState
	discovery         *ui.EffectState[[]ideBuildTarget, int]
}

func (m *editorApp) openMavenBatch() {
	state := &m.ide.maven
	projects := m.projectDirectories()
	repositories := make(map[string][]string, len(projects))
	for _, project := range projects {
		repositories[project] = slices.Clone(m.tools.repositories.byProject[project])
	}
	batch := &mavenBatchDialog{open: true}
	if len(state.multi) > 0 {
		for _, choice := range state.multi {
			if !slices.Contains(batch.selected, choice.target) {
				batch.selected = append(batch.selected, choice.target)
			}
		}
	} else if state.selected.directory != "" {
		batch.selected = []ideBuildTarget{state.selected}
	}
	if tasks := state.selectedMavenTasks(); len(tasks) == 1 {
		batch.goals.SetText(tasks[0].goals)
	}
	batch.discovery = ui.NewEffect[[]ideBuildTarget, int](func(ctx context.Context) ([]ideBuildTarget, error) {
		var targets []ideBuildTarget
		for _, project := range projects {
			modules, err := scanMavenModules(ctx, project, append([]string{project}, repositories[project]...))
			if err != nil {
				return nil, err
			}
			for _, module := range modules {
				if !slices.Contains(targets, module) {
					targets = append(targets, module)
				}
			}
		}
		return targets, ctx.Err()
	})
	state.batch = batch
}

func (m *editorApp) mavenBatchWindow(c ui.C) {
	state := &m.ide.maven
	batch := state.batch
	if batch == nil {
		return
	}
	if batch.discovery != nil {
		ui.Effect(c.Part("projects"), batch.discovery, 0)
		if targets, _, ready := batch.discovery.Take(); ready {
			batch.targets, batch.discovery = targets, nil
			batch.selected = slices.DeleteFunc(batch.selected, func(target ideBuildTarget) bool {
				return !slices.Contains(targets, target)
			})
		}
	}
	closeBatch := func() { state.batch = nil }
	var tasks []mavenTask
	for _, target := range batch.selected {
		tasks = append(tasks, mavenTask{target, batch.goals.Text()})
	}
	canRun := batch.discovery == nil && len(m.runnableMavenTasks(tasks)) != 0
	submit := false
	dismissed := ui.ModalWith(c, &batch.open, uiText("批量运行 Maven…"), ui.ModalSpec{Width: 550}, func() {
		field := ui.TextField(c.Part("goals"), &batch.goals, uiText("Maven 目标"), "clean package").
			FillWidth().Height(33).AutoFocus()
		submit = field.Submitted()
		goals := strings.Fields(batch.goals.Text())
		prefs, _ := m.javaSettings()
		ui.Row(c.Part("phases")).FillWidth().MarginTop(5).Items(ui.Center).Gap(5).Children(func() {
			for _, phase := range []string{"clean", "test", "package"} {
				index := slices.Index(goals, phase)
				button := ui.Button(c.Key(phase), phase).Height(25)
				if index >= 0 {
					button.Secondary()
				} else {
					button.Ghost()
				}
				if button.Clicked() {
					if index >= 0 {
						goals = slices.DeleteFunc(goals, func(goal string) bool { return goal == phase })
					} else {
						goals = append(goals, phase)
					}
					batch.goals.SetText(strings.Join(goals, " "))
				}
			}
			if prefs.SkipTests {
				ui.Text(c, uiText("已开启跳过测试")).FontSize(11).Muted()
			}
		})
		if len(batch.targets) == 0 {
			label := "未找到 Maven 模块"
			if batch.discovery != nil {
				label = "正在读取 Maven 项目…"
			}
			ui.Text(c, uiText(label)).Muted().FontSize(12)
			return
		}
		ui.Text(c, fmt.Sprintf(uiText("已选 %d/%d"), len(batch.selected), len(batch.targets))).MarginTop(8).Muted().FontSize(11)
		listHeight := min(float32(len(batch.targets))*27, min(230, max(80, c.Bounds().Height-310)))
		ui.List(c.Part("modules"), &batch.list, len(batch.targets), func(row ui.ListRow) {
			target := batch.targets[row.Index]
			project := m.projectRoot(target.directory)
			label := filepath.Base(target.directory)
			if rel, err := filepath.Rel(filepath.Dir(project), target.directory); err == nil {
				label = filepath.ToSlash(rel)
			}
			index := slices.Index(batch.selected, target)
			chosen := index >= 0
			if ui.Checkbox(row.C, &chosen, label).FillWidth().Height(27).Changed() {
				if chosen {
					batch.selected = append(batch.selected, target)
				} else {
					batch.selected = slices.Delete(batch.selected, index, index+1)
				}
			}
		}).FillWidth().Height(listHeight).Scrollbars()
		if !canRun && len(goals) > 0 && len(batch.selected) > 0 && batch.discovery == nil {
			ui.Text(c, uiText("没有可运行的 Maven 目标")).Muted().FontSize(11)
		}
	}, func() {
		if ui.Button(c.Part("cancel"), uiText("取消")).Ghost().Clicked() {
			c.After(closeBatch)
		}
		if ui.Button(c.Part("run"), uiText("运行")).Disabled(!canRun).Clicked() {
			submit = true
		}
	})
	switch {
	case dismissed || !batch.open:
		closeBatch()
	case submit && canRun:
		for index := range tasks {
			tasks[index].goals = strings.Join(strings.Fields(batch.goals.Text()), " ")
		}
		c.After(func() {
			closeBatch()
			m.runMavenTasks(tasks)
		})
	}
}

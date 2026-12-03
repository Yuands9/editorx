package editor

import (
	"context"
	"strings"

	"github.com/Yuands9/editorx/internal/todox/todo"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

type todoXCategoryEdit struct {
	category todo.Category
	name     ui.Field
	open     bool
	deleting bool
	problem  string
}

func (data *todoXSnapshot) category(id int64) todo.Category {
	for _, category := range data.categories {
		if category.ID == id {
			return category
		}
	}
	return todo.Category{}
}

func todoXCategoryDot(c ui.C, color uint32) {
	ui.Slot(c).Size(8, 8).Shrink(0).Radius(4).Background(gfx.RGB24(color))
}

func (m *editorApp) todoXTaskCategory(c ui.C, form *todoXTaskForm, categories []todo.Category, blocked bool) {
	if len(categories) == 0 {
		return
	}
	ui.Column(c).FillWidth().Gap(4).Children(func() {
		ui.Text(c, uiText("任务分类")).Muted().FontSize(12)
		choices := []int64{0}
		names := map[int64]string{0: uiText("未分类")}
		for _, category := range categories {
			choices = append(choices, category.ID)
			names[category.ID] = category.Name
		}
		ui.Row(c.Part("choice")).FillWidth().Items(ui.Center).Gap(6).Children(func() {
			for _, category := range categories {
				if category.ID == form.task.CategoryID {
					todoXCategoryDot(c.Part("selected"), category.Color)
					break
				}
			}
			ui.Select(c.Part("category"), &form.task.CategoryID, choices, func(id int64) string {
				return names[id]
			}).Label(uiText("任务分类")).Grow(1).MinWidth(0).Height(30).Disabled(blocked)
		})
	})
}

func (m *editorApp) todoXCategoryFilters(c ui.C, p *todoXPanel, categories []todo.Category, blocked bool) {
	choices := []int64{0}
	names := map[int64]string{0: uiText("全部分类")}
	for _, category := range categories {
		if !category.Hidden {
			choices = append(choices, category.ID)
			names[category.ID] = category.Name
		}
	}
	if _, found := names[p.categoryID]; !found {
		p.categoryID, p.list, p.cardMenu = 0, ui.ListState{}, false
	}
	if len(choices) == 1 {
		return
	}
	previous := p.categoryID
	ui.Select(c, &p.categoryID, choices, func(id int64) string {
		return names[id]
	}).Label(uiText("任务分类")).FillWidth().Height(28).Disabled(blocked)
	if p.categoryID != previous {
		p.list, p.cardMenu = ui.ListState{}, false
	}
}

func (m *editorApp) todoXCategorySettings(c ui.C, form *todoXPreferencesForm, categories []todo.Category, blocked bool) {
	ui.Column(c).FillWidth().MinHeight(0).Shrink(1).Gap(6).Pad(10).Radius(10).Border(1, m.theme.Border).Background(m.theme.Card).Children(func() {
		if len(categories) == 0 {
			ui.Text(c.Part("empty"), uiText("还没有任务分类")).Muted().FontSize(13)
			return
		}
		list := &form.categoryList
		list.Key = func(index int) int { return int(categories[index].ID) }
		list.Reorder = nil
		if !blocked && len(categories) > 1 {
			list.Reorder = func(rows []int, to int) {
				if len(rows) != 1 {
					return
				}
				id := categories[rows[0]].ID
				var before int64
				if to < len(categories) {
					before = categories[to].ID
				}
				m.submitTodoX(func(_ context.Context, store *todo.Store) error { return store.MoveCategory(id, before) }, nil)
			}
		}
		m.todoXSettingsList(c.Part("list"), list, len(categories), "任务分类", func(item ui.ListRow) {
			category, row := categories[item.Index], item.C
			todoXCategoryDot(row.Part("dot"), category.Color)
			name := ui.Text(row.Part("name"), category.Name).FontSize(13).Grow(1).MinWidth(0).Ellipsis()
			if category.Hidden {
				name.Muted()
			}
			if todoXSettingsIconButton(row.Part("edit"), "编辑分类", modelEditIcon, blocked).Clicked() {
				edit := &todoXCategoryEdit{category: category, open: true}
				edit.name.SetText(category.Name)
				form.categoryEdit = edit
			}
			if todoXSettingsIconButton(row.Part("delete"), "删除分类", storageClearIcon, blocked).Clicked() {
				form.categoryEdit = &todoXCategoryEdit{category: category, open: true, deleting: true}
			}
			label, icon := "隐藏分类", todoXVisibleIcon
			if category.Hidden {
				label, icon = "显示分类", todoXHiddenIcon
			}
			if todoXSettingsIconButton(row.Part("visibility"), label, icon, blocked).Clicked() {
				c.After(func() {
					m.submitTodoX(func(_ context.Context, store *todo.Store) error {
						return store.SetCategoryHidden(category.ID, !category.Hidden)
					}, nil)
				})
			}
			m.todoXSettingsGrip(row.Part("grip"), list, item.Index, category.Name)
		})
	})
	edit := form.categoryEdit
	if edit == nil {
		return
	}
	label := "编辑分类"
	if edit.category.ID == 0 {
		label = "添加分类"
	}
	if edit.deleting {
		label = "删除分类？"
	}
	if ui.ModalWith(c.Part("edit"), &edit.open, uiText(label), ui.ModalSpec{Width: 360}, func() {
		if edit.problem != "" {
			ui.Wrap(c.Part("problem"), uiText(edit.problem)).FillWidth().Color(m.theme.Danger)
		}
		if edit.deleting {
			ui.Wrap(c.Part("remove-detail"), uiText("该分类中的任务将保留，并移到未分类。")).FillWidth()
			return
		}
		ui.TextField(c.Part("name"), &edit.name, uiText("分类名称"), uiText("分类名称")).FillWidth().AutoFocus().Disabled(blocked)
		ui.Text(c.Part("color-label"), uiText("分类颜色")).Muted().FontSize(12)
		ui.Grid(c.Part("colors"), 32).FillWidth().Gap(5).Children(func() {
			for _, color := range todo.CategoryColors() {
				option := c.Key(color.Name)
				selected, label := color.Color == edit.category.Color, uiText(color.Name)
				button := ui.Row(option).FillWidth().Height(30).Center().Radius(6).Border(1, m.theme.Border).
					HitWith(ui.ID(option), label, gfx.HitOptions{Role: gfx.RoleButton, Selected: selected, Disabled: blocked}).
					Tooltip(label).Hover(ui.Look{}.Background(m.theme.Hover)).Focus(ui.Look{}.Ring(1, m.theme.Ring))
				if selected {
					button.Background(m.theme.Secondary).Border(1, m.theme.Ring)
				}
				button.Children(func() {
					ui.Slot(option.Part("swatch")).Size(14, 14).Radius(7).Background(gfx.RGB24(color.Color))
				})
				if button.Clicked() {
					edit.category.Color = color.Color
				}
			}
		})
	}, func() {
		if ui.Button(c.Part("cancel"), uiText("取消")).Ghost().Small().Clicked() {
			edit.open = false
		}
		var save ui.Box
		if edit.deleting {
			save = ui.Button(c.Part("confirm-delete"), uiText("确认删除")).Destructive().Small().Disabled(blocked)
		} else {
			save = ui.Button(c.Part("save"), uiText("保存")).Small().Disabled(blocked || strings.TrimSpace(edit.name.Text()) == "")
		}
		if save.Clicked() {
			category, deleting := edit.category, edit.deleting
			category.Name = edit.name.Text()
			c.After(func() {
				m.submitTodoX(func(_ context.Context, store *todo.Store) error {
					if deleting {
						return store.DeleteCategory(category.ID)
					}
					_, err := store.SaveCategory(category)
					return err
				}, func(err error) {
					if err != nil {
						edit.problem = err.Error()
						return
					}
					edit.open = false
				})
			})
		}
	}) || !edit.open {
		form.categoryEdit = nil
	}
}

package editor

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/ui"
)

type ideJavaConfig struct {
	open       bool
	problem    string
	projectJDK ideAutomaticPath
	picker     ideRuntimePicker
}

func (m *editorApp) openIDEJavaSettings() {
	prefs, err := m.javaSettings()
	d := &ideJavaConfig{open: true, picker: newIDERuntimePicker("JDK", m.currentToolbarProject())}
	d.projectJDK.load(prefs.ProjectJDK)
	if err != nil {
		d.problem = err.Error()
	}
	m.ide.java.config = d
	m.invalidator.Invalidate()
}

func (m *editorApp) ideJavaSettingsDialog(c ui.C) {
	state := &m.ide.java
	d := state.config
	if d == nil {
		return
	}
	d.picker.update(c.Part("detect"), &d.projectJDK)
	closeDialog := func() { state.config = nil }
	if ui.ModalWith(c, &d.open, uiText("JDK 设置"), ui.ModalSpec{Width: 610}, func() {
		m.ideToolPathRow(c.Part("project-jdk"), "项目 JDK", "未找到可用路径", &d.projectJDK.Field, true, &d.problem, &d.projectJDK, &d.picker)
		if d.problem != "" {
			ui.Wrap(c, d.problem).FontSize(12).Color(m.theme.Danger).FillWidth()
		}
	}, func() {
		if ui.Button(c.Part("cancel"), uiText("取消")).Outline().Clicked() {
			c.After(closeDialog)
		}
		if ui.Button(c.Part("save"), uiText("保存配置")).Disabled(state.debug.session != nil).Clicked() {
			c.After(func() {
				prefs, err := m.javaSettings()
				if err == nil {
					prefs.ProjectJDK = ideProjectJDKPath(d.projectJDK.override())
					if prefs.ProjectJDK != "" && !filepath.IsAbs(prefs.ProjectJDK) {
						d.problem = uiText("工具和配置文件请使用绝对路径")
						return
					}
					err = m.saveIDEToolPreferences(&prefs, nil)
				}
				if err != nil {
					d.problem = err.Error()
					return
				}
				closeDialog()
			})
		}
	}) {
		closeDialog()
	}
}

type ideAutomaticPath struct {
	ui.Field
	automatic, configured string
}

func (field *ideAutomaticPath) load(path string) {
	field.configured = strings.TrimSpace(path)
	field.SetText(field.configured)
}

func (field *ideAutomaticPath) setDefault(path string) {
	if field.override() == "" && field.Text() != path {
		field.SetText(path)
	}
	field.automatic = path
}

func (field *ideAutomaticPath) override() string {
	value := strings.TrimSpace(field.Text())
	if value == field.automatic && value != field.configured {
		return ""
	}
	return value
}

func ideProjectJDKPath(path string) string {
	bin := filepath.Dir(path)
	if strings.EqualFold(filepath.Base(path), "java.exe") && strings.EqualFold(filepath.Base(bin), "bin") {
		return filepath.Dir(bin)
	}
	return path
}

func ideResolvedPath(c ui.C, label string, field *ui.Field) {
	ui.Text(c, uiText(label)).FontSize(12).Bold()
	ui.TextField(c.Part("path"), field, uiText(label), uiText("未找到可用路径")).FillWidth().Height(31).ReadOnly(true)
}

func (m *editorApp) ideToolPath(c ui.C, label, hint string, field *ui.Field, directory bool, problem *string) {
	m.ideToolPathRow(c, label, hint, field, directory, problem, nil, nil)
}

func (m *editorApp) ideToolPathRow(c ui.C, label, hint string, field *ui.Field, directory bool, problem *string, automatic *ideAutomaticPath, picker *ideRuntimePicker) {
	ui.Text(c, uiText(label)).FontSize(12).Bold()
	ui.Row(c).FillWidth().Gap(6).Items(ui.Center).Children(func() {
		ui.TextField(c.Part("path"), field, uiText(label), uiText(hint)).Grow(1).MinWidth(0).Height(31)
		if picker != nil {
			picker.menu(c.Part("picker"), automatic)
		}
		if ui.Button(c.Part("browse"), uiText("浏览…")).Icon(folderOpenIcon).Secondary().Height(30).Clicked() {
			c.After(func() {
				title := fmt.Sprintf(uiText("选择 %s"), uiText(label))
				var path string
				var err error
				if directory {
					path, err = app.OpenDirectory(app.OpenDirectoryOptions{Title: title})
				} else {
					var paths []string
					paths, err = app.OpenFiles(app.OpenFileOptions{Title: title})
					if len(paths) > 0 {
						path = paths[0]
					}
				}
				if err == nil && path != "" {
					field.SetText(path)
				}
				if err != nil && !errors.Is(err, app.ErrCanceled) {
					*problem = err.Error()
				}
			})
		}
	})
}

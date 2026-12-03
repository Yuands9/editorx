package editor

import (
	"context"
	"crypto/sha256"
	"slices"
	"strings"

	"github.com/vivaui/viva/ui"
)

type javaStructureState struct {
	path, source string
	list         ui.ListState
	file         *javaSourceFile
	job          *ui.EffectState[*javaSourceFile, int]
	rows         []javaStructureRow
}

type javaStructureRow struct {
	label    string
	location lspLocation
	level    int
	kind     string
}

func (m *editorApp) toggleJavaStructure() {
	if m.ide == nil || !m.javaTab(m.active) || m.editorSplit != nil {
		return
	}
	m.revealWorkbenchPanel(panelStructure)
	m.ide.java.structureOpen = !m.ide.java.structureOpen
	if !m.ide.java.structureOpen {
		m.ide.java.structure = javaStructureState{}
	}
	m.focusActiveSource()
}

func javaStructureRows(file *javaSourceFile) []javaStructureRow {
	var rows []javaStructureRow
	for _, owner := range file.types {
		if owner.start < 0 {
			continue
		}
		name := strings.TrimPrefix(owner.fullName, file.packageName+".")
		level := strings.Count(name, ".")
		rows = append(rows, javaStructureRow{owner.kind + " " + owner.name, owner.location.in(file), level, "type"})
		for i := range owner.methods {
			method := &owner.methods[i]
			if !method.generated {
				rows = append(rows, javaStructureRow{javaMethodLabel(method), method.location.in(file), level + 1, "method"})
			}
		}
		for _, value := range owner.variables {
			if value.offset < 0 && value.location.length != 0 {
				rows = append(rows, javaStructureRow{value.name + ": " + value.typeName, value.location.in(file), level + 1, "field"})
			}
		}
	}
	slices.SortStableFunc(rows, func(left, right javaStructureRow) int {
		a, b := left.location.Range.Start, right.location.Range.Start
		if a.Line != b.Line {
			return a.Line - b.Line
		}
		return a.Character - b.Character
	})
	return rows
}

func (m *editorApp) javaStructurePanel(c ui.C, tab *editorTab, blocked bool) {
	state := &m.ide.java.structure
	source := tab.source.text.CommittedString()
	if state.path != tab.doc.path || state.source != source {
		list := state.list
		if state.path != tab.doc.path {
			list = ui.ListState{}
		}
		*state = javaStructureState{path: tab.doc.path, source: source, list: list}
		if index := m.ide.java.index; index != nil {
			file := index.files[index.paths.key(tab.doc.path)]
			if file != nil && file.digest == sha256.Sum256([]byte(source)) {
				state.file = file
				state.rows = javaStructureRows(file)
			}
		}
		if state.file == nil {
			path := state.path
			state.job = ui.NewEffect[*javaSourceFile, int](func(ctx context.Context) (*javaSourceFile, error) {
				if err := ctx.Err(); err != nil {
					return nil, err
				}
				return parseJavaSource(path, source), ctx.Err()
			})
		}
	}
	if state.job != nil {
		ui.Effect(c.Part("parse"), state.job, 0)
		if file, err, done := state.job.Take(); done {
			state.job = nil
			if err == nil {
				state.file, state.rows = file, javaStructureRows(file)
			}
		}
	}
	ui.Row(c.Part("heading")).FillWidth().Height(42).PadX(12).Items(ui.Center).Children(func() {
		ui.Text(c, uiText("Java 文件结构")).Bold().FontSize(13).Grow(1).Ellipsis()
		m.panelMaximizeButton(c.Part("maximize"), panelStructure, blocked)
		if ui.Button(c.Part("close"), uiText("关闭文件结构")).Icon(closeIcon).IconOnly().Ghost().Size(26, 27).Disabled(blocked).Clicked() {
			c.After(m.toggleJavaStructure)
		}
	})
	if len(state.rows) == 0 {
		hint := "没有找到类、方法或字段"
		if state.job != nil {
			hint = "正在读取 Java 文件结构…"
		}
		ui.Wrap(c, uiText(hint)).Pad(12).FillWidth().FontSize(12).Muted()
		return
	}
	ui.List(c.Part("members"), &state.list, len(state.rows), func(row ui.ListRow) {
		item := state.rows[row.Index]
		icon := javaFileIcon
		switch item.kind {
		case "method":
			icon = codeIcon
		case "field":
			icon = fileIcon
		}
		if ui.Button(row.C, item.label).Icon(icon).Ghost().FillWidth().Height(28).MarginLeft(float32(item.level) * 12).
			Tooltip(item.label).Disabled(blocked).Clicked() {
			row.C.After(func() { m.openJavaLocation(item.location) })
		}
	}).FillWidth().Grow(1).MinHeight(0).Scrollbars()
}

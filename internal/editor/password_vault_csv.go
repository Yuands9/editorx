package editor

import (
	"encoding/csv"
	"errors"
	"io"
	"strings"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/ui"
)

type passwordCSV struct {
	columns []passwordImportColumn
	records [][]string
}

func readPasswordCSV(source string) (*passwordCSV, error) {
	reader := csv.NewReader(strings.NewReader(strings.TrimPrefix(source, "\ufeff")))
	header, err := reader.Read()
	if err != nil || len(header) < 2 || len(header) > 32 {
		return nil, errors.New(uiText("CSV 首行需要 2 至 32 个列名"))
	}
	table := &passwordCSV{columns: make([]passwordImportColumn, len(header))}
	explicitLogin := false
	for _, name := range header {
		explicitLogin = explicitLogin || passwordImportField(name) == "loginAccount"
	}
	for i, name := range header {
		field := passwordImportField(name)
		switch {
		case field == "loginAccount":
			field = "account"
		case field == "accountNote" || explicitLogin && field == "account":
			field = "custom"
		case field == "":
			field = "ignore"
		}
		table.columns[i] = passwordImportColumn{field: field, label: strings.TrimSpace(name)}
	}
	for {
		record, err := reader.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, errors.New(uiText("CSV 各行必须与首行列数相同，请检查引号和分隔符"))
		}
		if len(table.records) == passwordImportRows {
			return nil, errors.New(uiText("CSV 一次最多导入 120 条"))
		}
		table.records = append(table.records, record)
	}
	return table, nil
}

func (table *passwordCSV) candidates() []passwordImportCandidate {
	var result []passwordImportCandidate
	for _, record := range table.records {
		entry := passwordEntry{Kind: vaultLogin}
		for index, column := range table.columns {
			value := record[index]
			switch column.field {
			case "name":
				entry.Name = strings.TrimSpace(value)
			case "site":
				entry.Site = normalizePasswordSite(value)
			case "account":
				entry.Account = strings.TrimSpace(value)
			case "secret":
				entry.Secret = value
			case "note":
				entry.Note = value
			case "custom":
				if value != "" {
					entry.Fields = append(entry.Fields, passwordCustomField{column.label, value})
				}
			}
		}
		if entry.Account == "" && entry.Secret == "" {
			continue
		}
		if entry.Name == "" {
			entry.Name = entry.Site
		}
		if entry.Name == "" {
			entry.Name = entry.Account
		}
		result = append(result, passwordImportCandidate{entry, "CSV"})
	}
	return result
}

func (m *editorApp) pickPasswordCSV(d *passwordVaultDialog) {
	paths, err := app.OpenFiles(app.OpenFileOptions{Title: uiText("导入 CSV"), Filters: []app.FileFilter{{Name: "CSV", Pattern: "*.csv"}}})
	if errors.Is(err, app.ErrCanceled) {
		return
	}
	if err != nil {
		d.problem = err.Error()
		return
	}
	if len(paths) == 0 {
		return
	}
	raw, err := readTextAsset(paths[0], passwordImportLimit)
	if err != nil {
		d.problem = uiText("无法读取 CSV，请选择不超过 64 KiB 的文件")
		return
	}
	defer clear(raw)
	doc, err := decodeDocument(paths[0], raw)
	if err != nil {
		d.problem = uiText("无法读取 CSV 的文本编码")
		return
	}
	table, err := readPasswordCSV(doc.saved)
	if err != nil {
		d.problem = err.Error()
		return
	}
	d.csv, d.problem = table, ""
	d.source = ui.Field{}
	d.importText = ""
	d.setPasswordImportRows(table.candidates())
	m.vaultTouch()
}

func (m *editorApp) passwordCSVColumns(c ui.C, d *passwordVaultDialog) {
	choices := []string{"ignore", "name", "site", "account", "secret", "note", "custom"}
	label := func(value string) string {
		switch value {
		case "name":
			return uiText("名称")
		case "site":
			return uiText("网站")
		case "account":
			return uiText("用户名")
		case "secret":
			return uiText("密码")
		case "note":
			return uiText("备注")
		case "custom":
			return uiText("自定义字段")
		}
		return uiText("忽略此列")
	}
	ui.Text(c, uiText("CSV 列映射")).Bold()
	ui.Scroll(c.Part("columns")).FillWidth().Height(245).Scrollbars().Children(func() {
		ui.Column(c).FillWidth().Gap(5).Children(func() {
			for i := range d.csv.columns {
				column := &d.csv.columns[i]
				ui.Row(c.KeyInt(i)).FillWidth().Items(ui.Center).Gap(7).Children(func() {
					ui.Text(c, column.label).Grow(1).MinWidth(0).Ellipsis()
					if ui.Select(c.Part("mapping"), &column.field, choices, label).Label(column.label).Width(132).Height(28).Changed() {
						d.setPasswordImportRows(d.csv.candidates())
						m.vaultTouch()
					}
				})
			}
		})
	})
}

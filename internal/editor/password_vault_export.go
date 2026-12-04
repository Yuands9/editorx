package editor

import (
	"crypto/sha256"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/ui"
)

type passwordExportFormat string

const (
	passwordExportEncrypted passwordExportFormat = "edxvault"
	passwordExportCSV       passwordExportFormat = "csv"
	passwordExportTSV       passwordExportFormat = "tsv"
	passwordExportJSON      passwordExportFormat = "json"
)

func (format passwordExportFormat) label() string {
	switch format {
	case passwordExportCSV:
		return "CSV"
	case passwordExportTSV:
		return "TSV"
	case passwordExportJSON:
		return "JSON"
	default:
		return uiText("加密备份 (.edxvault)")
	}
}

func (m *editorApp) requestPasswordVaultExport() {
	v := m.passwordVault
	v.dialog = &passwordVaultDialog{open: true, mode: passwordExportMode, returnToSettings: v.dialog,
		exportFormat: passwordExportEncrypted, master: ui.Field{Secure: true}, masterConfirmation: ui.Field{Secure: true}}
	v.revealed = false
	m.vaultTouch()
}

func (m *editorApp) passwordExportForm(c ui.C, v *passwordVaultView, d *passwordVaultDialog) bool {
	ui.Text(c, uiText("文件格式")).Bold()
	formats := []passwordExportFormat{passwordExportEncrypted, passwordExportCSV, passwordExportTSV, passwordExportJSON}
	if ui.Select(c.Part("format"), &d.exportFormat, formats, passwordExportFormat.label).
		Label(uiText("文件格式")).FillWidth().Height(34).Changed() {
		d.problem = ""
		d.master, d.masterConfirmation = ui.Field{Secure: true}, ui.Field{Secure: true}
		m.vaultTouch()
	}
	if d.exportFormat == passwordExportEncrypted {
		if v.windowsProtected {
			ui.Wrap(c, fmt.Sprintf(uiText("恢复备份时需要此密码，至少 %d 个字符。"), passwordVaultMinMasterLength)).
				FillWidth().Muted().FontSize(12)
			return m.passwordPair(c.Part("backup-password"), &d.master, &d.masterConfirmation, "备份密码", false, &d.problem)
		}
		ui.Wrap(c, uiText("恢复备份时使用当前密码本的主密码。")).FillWidth().Muted().FontSize(12)
		return false
	}
	ui.Wrap(c, uiText("明文文件包含当前条目的密码和其他敏感字段。请妥善保管，迁移后删除。")).
		FillWidth().Color(m.theme.Danger).FontSize(12)
	if d.exportFormat == passwordExportJSON {
		ui.Wrap(c, uiText("保留分组、标签和自定义字段。")).FillWidth().Muted().FontSize(12)
	} else {
		ui.Wrap(c, uiText("可在其他应用中把名称、网址、用户名、密码、备注等列映射到对应字段。")).
			FillWidth().Muted().FontSize(12)
	}
	return false
}

func (m *editorApp) exportPasswordVault() {
	v := m.passwordVault
	d, store := v.dialog, v.store
	format := d.exportFormat
	var portable *unlockedPasswordVault
	if format == passwordExportEncrypted && v.windowsProtected {
		if passwordComposing(&d.master, &d.masterConfirmation) {
			return
		}
		var err error
		portable, err = createConfirmedPasswordVault(d.master.Text(), d.masterConfirmation.Text())
		if err != nil {
			d.problem = err.Error()
			return
		}
		defer portable.clear()
	}
	extension := "." + string(format)
	filename := "EditorX-passwords" + extension
	if format == passwordExportEncrypted {
		filename = "EditorX-password-backup" + extension
	}
	target, err := app.SaveFile(app.SaveFileOptions{
		Title: uiText("导出密码"), SuggestedName: filename,
		Filters: []app.FileFilter{{Name: format.label(), Pattern: "*" + extension}},
	})
	if errors.Is(err, app.ErrCanceled) || v.store != store || v.dialog != d {
		return
	}
	if err == nil {
		if !strings.EqualFold(filepath.Ext(target), extension) {
			target += extension
		}
		target, err = filepath.Abs(target)
	}
	if err != nil {
		d.problem = err.Error()
		return
	}
	path := passwordVaultPath(m.dataDirectory)
	destination, targetErr := os.Stat(target)
	original, sourceErr := os.Stat(path)
	if strings.EqualFold(filepath.Clean(path), target) ||
		(targetErr == nil && sourceErr == nil && os.SameFile(destination, original)) {
		d.problem = uiText("请选择密码库之外的导出位置")
		return
	}
	encoded, err := readTextAsset(path, passwordVaultBytes)
	if err != nil || sha256.Sum256(encoded) != store.revision {
		d.problem = uiText("无法读取当前加密密码库，请重新解锁后再试")
		return
	}
	if format == passwordExportEncrypted {
		if portable != nil {
			encoded, err = portable.encode(store.data)
		}
		if err == nil {
			err = writeTextAsset(target, encoded, passwordVaultBytes)
		}
	} else {
		err = writeFileAtomically(target, func(output io.Writer) error {
			return writePasswordPlaintext(output, format, store.data)
		})
	}
	if err != nil {
		d.problem = err.Error()
		return
	}
	if format == passwordExportEncrypted {
		v.message = uiText("已导出加密备份")
	} else {
		v.message = fmt.Sprintf(uiText("已导出 %d 条到 %s"), len(store.data.Entries), filepath.Base(target))
	}
	v.dialog = nil
	m.vaultTouch()
}

func writePasswordPlaintext(output io.Writer, format passwordExportFormat, data passwordVaultData) error {
	switch format {
	case passwordExportJSON:
		document := struct {
			Version int             `json:"version"`
			Groups  []passwordGroup `json:"groups"`
			Entries []passwordEntry `json:"entries"`
		}{Version: 1, Groups: data.Groups, Entries: data.Entries}
		encoder := json.NewEncoder(output)
		encoder.SetIndent("", "  ")
		encoder.SetEscapeHTML(false)
		return encoder.Encode(document)
	case passwordExportCSV, passwordExportTSV:
		writer := csv.NewWriter(output)
		if format == passwordExportTSV {
			writer.Comma = '\t'
		}
		if err := writer.Write([]string{"name", "url", "username", "password", "notes", "group", "type", "favorite", "tags"}); err != nil {
			return err
		}
		for _, entry := range data.Entries {
			group := ""
			if entry.Group != passwordVaultNoGroup {
				group = data.groupPath(entry.Group)
			}
			record := []string{entry.Name, entry.Site, entry.Account, entry.Secret, entry.Note, group, entry.Kind,
				strconv.FormatBool(entry.Favorite), strings.Join(entry.Tags, ",")}
			if err := writer.Write(record); err != nil {
				return err
			}
		}
		writer.Flush()
		return writer.Error()
	}
	return errors.New(uiText("不支持此导出格式"))
}

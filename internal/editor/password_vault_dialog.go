package editor

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

func (m *editorApp) passwordVaultModal(c ui.C) {
	v := m.passwordVault
	if !m.vaultActive() || v.dialog == nil {
		return
	}
	d := v.dialog
	if d.mode == passwordArchiveResetMode || d.mode == passwordArchiveRestoreMode {
		m.passwordArchiveModal(c.Part("archive"), v, d)
		return
	}
	if v.store == nil {
		return
	}
	if d.mode == "trash" || d.mode == "history" || d.mode == "health" {
		m.passwordReviewModal(c, v, d)
		return
	}
	if d.confirmDelete || d.mode == passwordDeleteEntryMode || d.mode == passwordDeleteGroupMode ||
		d.mode == passwordBatchDeleteMode || d.mode == passwordPurgeMode {
		m.passwordDeleteConfirmation(c.Part("delete"), v, d)
		return
	}
	title, action, width := uiText("新建条目"), "保存条目", float32(570)
	switch d.mode {
	case "entry":
		if d.id != 0 {
			title = uiText("编辑条目")
		}

	case "group":
		title, action, width = uiText("新建分组"), "保存分组", 420
		if d.id != 0 {
			title = uiText("重命名分组")
		} else if d.parent != 0 {
			title = uiText("新建子分组")
		}
	case "settings":
		title, action, width = uiText("密码本设置"), "完成", 490
	case passwordBatchMoveMode:
		title, action, width = uiText("移到分组"), "确认移动", 420
	case passwordExportMode:
		title, action, width = uiText("导出密码"), "导出文件…", 470
	case "import":
		title, action, width = uiText("从文本识别"), "保存条目", 810
	}
	closeDialog := func() {
		v.dialog = d.returnToEntry
		if v.dialog == nil {
			v.dialog = d.returnToSettings
		}
		m.vaultTouch()
	}
	submitted := false
	dismissed := ui.ModalWith(c, &d.open, title, ui.ModalSpec{Width: width}, func() {
		ui.Column(c).FillWidth().Gap(8).Children(func() {
			switch d.mode {
			case "entry":
				submitted = m.passwordEntryForm(c.Part("entry-form"), v, d)
			case "group":
				if d.parent > 0 {
					ui.Wrap(c, uiText("上级分组 · ")+v.store.data.groupPath(d.parent)).FillWidth().Muted().FontSize(12)
				}
				name := ui.TextField(c.Part("group-name"), &d.name, uiText("分组名称"), uiText("例如个人账号")).AutoFocus().FillWidth().Height(35)
				submitted = name.Submitted()
				if name.Changed() {
					m.vaultTouch()
				}
			case "settings":
				submitted = m.passwordSettingsForm(c.Part("vault-settings"), v, d)
				if len(v.archives) > 0 && ui.Button(c, uiText("恢复旧密码本…")).Ghost().FontSize(12).Clicked() {
					c.After(m.openPasswordArchiveRestore)
				}
			case passwordBatchMoveMode:
				ui.Text(c, fmt.Sprintf(uiText("已选 %d 条"), len(d.entryIDs))).Muted().FontSize(12)
				m.passwordGroupSelect(c.Part("destination"), v.store.data, &d.group, "目标分组")
			case passwordExportMode:
				submitted = m.passwordExportForm(c.Part("export"), v, d)
			case "import":
				m.passwordImportForm(c.Part("import-form"), v, d)
			}
			if d.problem != "" {
				ui.Wrap(c, d.problem).FillWidth().Color(m.theme.Danger).FontSize(12)
			}
		})
	}, func() {
		if d.mode == "entry" && d.id != 0 && ui.Button(c, uiText("删除条目")).Ghost().Clicked() {
			c.After(func() { d.confirmDelete = true; d.secret.Secure = true; m.vaultTouch() })
		}
		if d.mode == "settings" && ui.Button(c, uiText("导出密码…")).Icon(exportIcon).Ghost().Clicked() {
			c.After(m.requestPasswordVaultExport)
		}
		dismissLabel := "取消"
		if d.mode == "import" && d.importSaved > 0 && len(d.importRows) == 0 {
			dismissLabel = "完成"
		}
		if ui.Button(c, uiText(dismissLabel)).Ghost().Clicked() {
			c.After(closeDialog)
		}
		count := 0
		invalid := false
		if d.mode == "import" {
			d.reviewPasswordImport(v.store.data)
			for i := range d.importRows {
				row := &d.importRows[i]
				if row.willImport() {
					count++
					invalid = invalid || row.issue != nil
				}
			}
			if count > 0 {
				action = fmt.Sprintf(uiText("保存 %d 条"), count)
			}
			if len(d.importRows) == 0 && d.importSaved > 0 {
				return
			}
			if ui.Button(c.Part("save-selected"), uiText(action)).Secondary().Disabled(count == 0 || invalid).Clicked() {
				c.After(func() { m.savePasswordImport(false) })
			}
			if len(d.importRows) > 0 {
				current := &d.importRows[d.id]
				if ui.Button(c.Part("save-current"), uiText("保存当前条目")).
					Disabled(current.issue != nil || !current.canImport()).Clicked() {
					c.After(func() { m.savePasswordImport(true) })
				}
			}
			return
		}
		if ui.Button(c, uiText(action)).Clicked() || submitted {
			c.After(func() {
				switch d.mode {
				case "entry":
					m.savePasswordEntry()
				case "group":
					m.savePasswordGroup()
				case "settings":
					m.savePasswordVaultSettings()
				case passwordBatchMoveMode:
					m.applyPasswordBatch(d.entryIDs, passwordBatchMove, d.group)
				case passwordExportMode:
					m.exportPasswordVault()
				}
			})
		}
	})
	if dismissed {
		closeDialog()
	}
}

func (m *editorApp) passwordDeleteConfirmation(c ui.C, v *passwordVaultView, d *passwordVaultDialog) {
	data := v.store.data
	groupDelete := d.mode == passwordDeleteGroupMode
	title, message, detail := uiText("删除条目"), "", ""
	action := "确认删除"
	switch {
	case d.mode == passwordPurgeMode:
		title = uiText("彻底删除")
		action = "确认彻底删除"
		detail = uiText("条目和关联的旧密码将从当前密码本移除。")
		if d.id == 0 {
			title, action = uiText("清空最近删除"), "确认清空"
			message = fmt.Sprintf(uiText("彻底删除最近删除中的 %d 条记录？"), len(data.Deleted))
		} else {
			for _, item := range data.Deleted {
				if item.Entry.ID == d.id {
					message = fmt.Sprintf(uiText("彻底删除「%s」？"), item.Entry.Name)
					break
				}
			}
		}
	case d.mode == passwordBatchDeleteMode:
		title = uiText("批量删除")
		message = fmt.Sprintf(uiText("将选中的 %d 条移到最近删除？"), len(d.entryIDs))
		detail = uiText("可在最近删除中恢复")
	case groupDelete:
		title = uiText("删除分组")
		message = "删除「" + data.groupPath(d.id) + "」？"
		removed, destination := data.groupRemoval(d.id)
		if len(removed) > 1 {
			detail = fmt.Sprintf(uiText("同时删除 %d 个子分组。"), len(removed)-1)
		}
		count := 0
		for _, entry := range data.Entries {
			if removed[entry.Group] {
				count++
			}
		}
		if count > 0 {
			detail += fmt.Sprintf(uiText("%d 个条目将移到「%s」。"), count, data.groupPath(destination))
		}
	default:
		entry, _ := data.entry(d.id)
		message = "删除「" + entry.Name + "」？"
		detail = uiText("可在最近删除中恢复") + " · " + data.groupPath(entry.Group)
		if entry.Account != "" {
			detail += " · " + entry.Account
		}
	}
	cancel := func() {
		if d.confirmDelete {
			d.open, d.confirmDelete, d.problem = true, false, ""
		} else {
			v.dialog = d.returnToReview
		}
		m.vaultTouch()
	}
	if ui.ModalWith(c, &d.open, title, ui.ModalSpec{Width: 420}, func() {
		ui.Column(c).FillWidth().Gap(6).Children(func() {
			ui.Wrap(c, message).FillWidth()
			if detail != "" {
				ui.Wrap(c, detail).FillWidth().Muted().FontSize(12)
			}
			if d.problem != "" {
				ui.Wrap(c, d.problem).FillWidth().Color(m.theme.Danger).FontSize(12)
			}
		})
	}, func() {
		if ui.Button(c, uiText("取消")).Ghost().Clicked() {
			c.After(cancel)
		}
		if ui.Button(c, uiText(action)).Destructive().Clicked() {
			switch {
			case d.mode == passwordPurgeMode:
				c.After(m.purgeDeletedPasswords)
			case groupDelete:
				c.After(m.deletePasswordGroup)
			default:
				c.After(m.deletePasswordEntry)
			}
		}
	}) {
		cancel()
	}
}

func (m *editorApp) passwordGroupSelect(c ui.C, data passwordVaultData, group *int, label string) {
	options := make([]int, 0, len(data.Groups)+1)
	if data.DefaultGroup == 0 || *group == 0 {
		options = append(options, passwordVaultNoGroup)
	}
	for _, item := range data.Groups {
		options = append(options, item.ID)
	}
	if ui.Select(c, group, options, data.groupPath).Label(label).FillWidth().Height(34).Changed() {
		m.vaultTouch()
	}
}

func (m *editorApp) passwordEntryForm(c ui.C, v *passwordVaultView, d *passwordVaultDialog) bool {
	submitted := false
	placeholder := "条目名称"
	if d.id == 0 {
		placeholder = "留空时自动生成"
	}
	ui.Row(c.Part("name-type")).FillWidth().Gap(8).Items(ui.Center).Children(func() {
		name := ui.TextField(c.Part("entry-name"), &d.name, uiText("名称"), uiText(placeholder)).Grow(1).MinWidth(0).Height(34).AutoFocus()
		if name.Changed() {
			d.problem = ""
			m.vaultTouch()
		}
		submitted = name.Submitted()
		if ui.Select(c.Part("entry-type"), &d.kind, []string{vaultLogin, vaultKey, vaultNote}, passwordKindLabel).Label(uiText("类型")).Width(135).Height(34).Changed() {
			d.secret.Secure = true
			m.vaultTouch()
		}
	})
	ui.Row(c.Part("entry-group-row")).FillWidth().Gap(8).Items(ui.Center).Children(func() {
		ui.Text(c, uiText("所属分组")).Muted().FontSize(12).Width(65)
		ui.Column(c).Grow(1).MinWidth(0).Children(func() {
			m.passwordGroupSelect(c.Part("entry-group"), v.store.data, &d.group, "所属分组")
		})
		if ui.Button(c, uiText("新建分组")).Icon(plusIcon).Ghost().Height(32).Shrink(0).Clicked() {
			c.After(func() {
				m.openPasswordGroup(0, 0)
				v.dialog.returnToEntry = d
			})
		}
	})
	if d.kind != vaultNote {
		if ui.TextField(c.Part("entry-site"), &d.site, uiText("网站"), uiText("网站地址（可选）")).FillWidth().Height(34).Changed() {
			m.vaultTouch()
		}
		if d.kind == vaultLogin && ui.TextField(c.Part("entry-account"), &d.account, uiText("用户名"), uiText("输入用户名")).FillWidth().Height(34).Changed() {
			d.problem = ""
			m.vaultTouch()
		}
		label := "密码"
		if d.kind == vaultKey {
			label = "密钥"
		}
		ui.Row(c.Part("entry-secret")).FillWidth().Gap(5).Items(ui.Center).Children(func() {
			m.passwordSecretInput(c.Part("input"), d, &d.secret, label).Grow(1).Basis(0)
			if d.kind == vaultLogin && ui.Button(c, uiText("密码生成器")).Ghost().Height(32).Clicked() {
				c.After(func() {
					d.generatorOpen = !d.generatorOpen
					if d.generatorLength.Text() == "" {
						d.generatorLength.SetText("24")
						d.generatorSets = [4]bool{true, true, true, true}
					}
					m.vaultTouch()
				})
			}
		})
	}
	if d.kind == vaultLogin && d.generatorOpen {
		m.passwordGeneratorForm(c.Part("generator"), d)
	}
	m.passwordCustomFieldsForm(c.Part("custom"), d)
	if ui.TextField(c.Part("entry-tags"), &d.tags, uiText("标签"), uiText("用逗号分隔标签（可选）")).FillWidth().Height(34).Changed() {
		m.vaultTouch()
	}
	if ui.TextArea(c.Part("entry-note"), &d.note, uiText("备注"), uiText("输入备注")).FillWidth().Height(69).Changed() {
		d.problem = ""
		m.vaultTouch()
	}
	return submitted
}

func (m *editorApp) passwordGeneratorForm(c ui.C, d *passwordVaultDialog) {
	ui.Row(c).FillWidth().Items(ui.Center).Gap(5).Children(func() {
		ui.TextField(c.Part("length"), &d.generatorLength, uiText("密码长度"), "24").Width(62).Height(29)
		for i, label := range []string{"大写", "小写", "数字", "符号"} {
			ui.Checkbox(c.Part("charset").KeyInt(i), &d.generatorSets[i], uiText(label)).FontSize(11)
		}
		if ui.Button(c, uiText("生成密码")).Secondary().Height(29).Clicked() {
			c.After(func() {
				length, _ := strconv.Atoi(strings.TrimSpace(d.generatorLength.Text()))
				value, err := generatePassword(length, d.generatorSets)
				if err != nil {
					d.problem = err.Error()
					return
				}
				d.secret.SetText(value)
				d.problem = ""
				m.vaultTouch()
			})
		}
	})
}

func (m *editorApp) passwordCustomFieldsForm(c ui.C, d *passwordVaultDialog) {
	ui.Row(c).FillWidth().Items(ui.Center).Gap(5).Children(func() {
		ui.Text(c, uiText("自定义字段")).Muted().Grow(1).FontSize(12)
		if ui.Button(c, uiText("添加字段")).Icon(plusIcon).Ghost().Height(26).Disabled(len(d.customFields) >= 12).Clicked() {
			c.After(func() { d.customFields = append(d.customFields, &passwordCustomDraft{}); m.vaultTouch() })
		}
	})
	if len(d.customFields) == 0 {
		return
	}
	ui.Scroll(c.Part("fields")).FillWidth().Height(float32(min(105, len(d.customFields)*34))).Scrollbars().Children(func() {
		ui.Column(c).FillWidth().Gap(4).Children(func() {
			for index, field := range d.customFields {
				ui.Row(c.KeyInt(index)).FillWidth().Items(ui.Center).Gap(5).Children(func() {
					name := ui.TextField(c.Part("name"), &field.name, uiText("字段名"), uiText("例如商户号")).Width(130).Height(30)
					value := ui.TextField(c.Part("value"), &field.value, uiText("字段值"), "").Grow(1).MinWidth(0).Height(30)
					if name.Changed() || value.Changed() {
						m.vaultTouch()
					}
					if ui.Button(c, uiText("移除字段")).Ghost().Height(26).Clicked() {
						c.After(func() { d.customFields = slices.Delete(d.customFields, index, index+1); m.vaultTouch() })
					}
				})
			}
		})
	})
}

func (m *editorApp) passwordSecretInput(c ui.C, d *passwordVaultDialog, field *ui.Field, label string) ui.Box {
	field.UseClipboardShortcuts()
	input := m.passwordInput(c, field, label, "输入"+label, 34, false, &d.problem)
	if input.Changed() {
		m.vaultTouch()
	}
	return input
}

func (m *editorApp) passwordSettingsForm(c ui.C, v *passwordVaultView, d *passwordVaultDialog) bool {
	if settingsSwitchRow(c.Part("master-switch"), "使用主密码", &d.useMaster) {
		d.master, d.masterConfirmation = ui.Field{Secure: true}, ui.Field{Secure: true}
		d.problem = ""
		m.vaultTouch()
	}
	submitted := false
	if d.useMaster && v.windowsProtected {
		ui.Wrap(c, fmt.Sprintf(uiText("设置至少 %d 个字符的主密码。"), passwordVaultMinMasterLength)).FillWidth().Muted().FontSize(12)
		submitted = m.passwordPair(c.Part("new-master"), &d.master, &d.masterConfirmation, "主密码", false, &d.problem)
	}
	idleSubmitted := m.passwordDurationSetting(c.Part("idle"), d, "闲置自动锁定", "闲置锁定时间", "分钟", &d.idleLock, &d.idleMinutes)
	clipboardSubmitted := m.passwordDurationSetting(c.Part("clipboard"), d, "复制后清理剪贴板", "剪贴板清理时间", "秒", &d.clearClipboard, &d.clipboardSeconds)

	return submitted || idleSubmitted || clipboardSubmitted
}

func (m *editorApp) passwordDurationSetting(c ui.C, d *passwordVaultDialog, label, fieldLabel, unit string, enabled *bool, amount *ui.Field) bool {
	submitted := false
	ui.Row(c).FillWidth().Height(36).PadX(4).Gap(8).Items(ui.Center).Children(func() {
		labelText := ui.Text(c, label).FontSize(13).Grow(1).MinWidth(0).Ellipsis()
		changed := false
		if *enabled {
			field := ui.TextField(c.Part("amount"), amount, fieldLabel, "").Width(88).Height(32)
			ui.Text(c, unit).Width(26).FontSize(12).Muted()
			submitted, changed = field.Submitted(), field.Changed()
		}
		toggle := ui.Switch(c.Part("enabled"), enabled, "").Label(label).Shrink(0)
		labelText.LabelFor(toggle.N().ID)
		if changed || toggle.Changed() {
			d.problem = ""
			m.vaultTouch()
		}
	})
	return submitted
}

func (m *editorApp) passwordImportForm(c ui.C, v *passwordVaultView, d *passwordVaultDialog) {
	ui.Row(c).FillWidth().Gap(13).Children(func() {
		ui.Column(c.Part("source")).Width(330).Shrink(0).Gap(7).Children(func() {
			ui.Row(c.Part("import-source")).FillWidth().Items(ui.Center).Gap(6).Children(func() {
				if ui.Button(c, uiText("打开 CSV…")).Ghost().Height(27).Clicked() {
					c.After(func() { m.pickPasswordCSV(d) })
				}
				if d.csv != nil && ui.Button(c, uiText("返回文本识别")).Ghost().Height(27).Clicked() {
					c.After(func() { d.csv, d.importRows, d.id, d.problem = nil, nil, 0, "" })
				}
			})
			if d.csv != nil {
				m.passwordCSVColumns(c.Part("mapping"), d)
			} else {
				d.source.UseClipboardShortcuts()
				if ui.TextArea(c.Part("source-text"), &d.source, uiText("待识别的原文"), uiText("粘贴账号密码文本或 Markdown 表格")).FillWidth().Height(245).AutoFocus().Changed() {
					m.vaultTouch()
				}
				d.parsePasswordImport()
			}
			d.reviewPasswordImport(v.store.data)
		})
		ui.Column(c.Part("review")).Grow(1).MinWidth(0).Gap(6).Children(func() {
			ui.Row(c.Part("review-header")).FillWidth().Items(ui.Center).Gap(4).Children(func() {
				caption := fmt.Sprintf(uiText("识别到 %d 条"), len(d.importRows))
				if d.importSaved > 0 {
					caption = fmt.Sprintf(uiText("待保存 %d 条 · 已保存 %d 条"), len(d.importRows), d.importSaved)
				}
				ui.Text(c, caption).Bold().FontSize(13).Grow(1).MinWidth(0).Ellipsis()
				if len(d.importRows) == 0 {
					return
				}
				selected := 0
				for i := range d.importRows {
					if d.importRows[i].included {
						selected++
					}
				}
				for _, option := range []struct {
					label             string
					include, disabled bool
				}{{"全选", true, selected == len(d.importRows)}, {"全不选", false, selected == 0}} {
					if ui.Button(c.Key(option.label), uiText(option.label)).Ghost().Height(26).Shrink(0).Disabled(option.disabled).Clicked() {
						c.After(func() {
							for i := range d.importRows {
								d.importRows[i].included = option.include
							}
							d.problem = ""
							m.vaultTouch()
						})
					}
				}
			})
			if len(d.importRows) == 0 {
				if d.importSaved > 0 {
					return
				}
				ui.Wrap(c, uiText("支持 Markdown、带标签的文本，以及按地址、账号、密码排列的列表。保存前可逐条核对。")).FillWidth().Muted().FontSize(12)
				return
			}
			problems := 0
			for i := range d.importRows {
				if d.importRows[i].issue != nil {
					problems++
				}
			}
			if problems > 0 {
				ui.Wrap(c.Part("validation-summary"), fmt.Sprintf(uiText("%d 条无法保存，修改对应条目或取消勾选后可保存其余条目。"), problems)).
					FillWidth().Color(m.theme.Danger).FontSize(12)
			}
			ui.Scroll(c.Part("matches")).FillWidth().Height(96).Scrollbars().Children(func() {
				ui.Column(c).FillWidth().Gap(3).Children(func() {
					for index := range d.importRows {
						row := &d.importRows[index]
						ui.Column(c.KeyInt(row.number)).FillWidth().Gap(2).Children(func() {
							ui.Row(c.Part("candidate")).FillWidth().Items(ui.Center).Gap(5).Children(func() {
								if ui.Checkbox(c.Part("include"), &row.included, fmt.Sprintf(uiText("选择第 %d 条"), row.number)).FontSize(11).Width(88).Shrink(0).Changed() {
									m.vaultTouch()
								}
								label := row.name.Text()
								if strings.TrimSpace(label) == "" {
									label = uiText("未命名条目")
								}
								if row.duplicate {
									label += " · " + uiText("重复账号")
								}
								choice := m.passwordListRow(c.Part("select"), label, gfx.Icon{}, 26, d.id == index, false).
									Grow(1).Basis(0).Tooltip(row.source)
								if choice.Clicked() {
									c.After(func() {
										d.importRows[d.id].secret.Secure = true
										d.id, d.problem = index, ""
										m.vaultTouch()
									})
								}
							})
							if row.issue != nil {
								ui.Wrap(c.Part("validation"), fmt.Sprintf(uiText("第 %d 条：%s"), row.number, row.issue.Error())).
									FillWidth().PadX(8).Color(m.theme.Danger).FontSize(12)
							}
						})
					}
				})
			})
			row := &d.importRows[d.id]
			c := c.Part("draft").KeyInt(row.number)
			before := validatePasswordEntry(row.entry(d.group))
			ui.Row(c.Part("name-and-site")).FillWidth().Gap(7).Children(func() {
				m.passwordImportField(c.Part("import-name"), &row.name, "名称", "条目名称")
				m.passwordImportField(c.Part("import-url"), &row.site, "网站", "网站地址")
			})
			ui.Row(c.Part("account-and-secret")).FillWidth().Gap(7).Children(func() {
				m.passwordImportField(c.Part("import-account"), &row.account, "用户名", "补齐用户名")
				ui.Column(c.Part("secret-column")).Grow(1).Basis(0).MinWidth(0).Gap(3).Children(func() {
					ui.Text(c, uiText("密码")).Muted().FontSize(12)
					m.passwordSecretInput(c.Part("import-secret").KeyInt(d.id), d, &row.secret, "密码")
				})
			})
			if row.note != nil {
				ui.Text(c, uiText("备注")).Muted().FontSize(12)
				if ui.TextArea(c.Part("import-note").KeyInt(d.id), row.note, uiText("备注"), uiText("输入备注")).FillWidth().Height(44).Changed() {
					m.vaultTouch()
				}
			}
			if len(row.fields) > 0 {
				ui.Scroll(c.Part("custom-preview").KeyInt(d.id)).FillWidth().Height(float32(min(58, len(row.fields)*20))).Scrollbars().Children(func() {
					ui.Column(c).FillWidth().Children(func() {
						for _, field := range row.fields {
							ui.Text(c, field.Name+" · "+field.Value).FillWidth().Muted().FontSize(12).Ellipsis()
						}
					})
				})
			}
			if row.duplicate {
				choices := []string{"跳过", "保留两条"}
				if row.existingID > 0 {
					choices = []string{"跳过", "更新已有", "保留两条"}
				}
				ui.Select(c.Part("duplicate-action").KeyInt(d.id), &row.decision, choices, uiText).
					Label(uiText("重复条目处理")).FillWidth().Height(30)
			}
			if before != nil && validatePasswordEntry(row.entry(d.group)) == nil {
				row.included = true
			}
		})
	})
	ui.Row(c.Part("import-destination")).FillWidth().Gap(8).Items(ui.Center).Children(func() {
		ui.Text(c, uiText("保存到")).Muted().FontSize(12).Width(54)
		ui.Column(c).Grow(1).MinWidth(0).Children(func() {
			m.passwordGroupSelect(c.Part("import-group"), v.store.data, &d.group, "保存到分组")
		})
	})
}

func (m *editorApp) passwordImportField(c ui.C, field *ui.Field, label, placeholder string) {
	ui.Column(c).Grow(1).Basis(0).MinWidth(0).Gap(3).Children(func() {
		ui.Text(c, label).Muted().FontSize(12)
		if ui.TextField(c.Part("input"), field, label, placeholder).FillWidth().Height(34).Changed() {
			m.vaultTouch()
		}
	})
}

package editor

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/vivaui/viva/ui"
)

const passwordRecoveryLimit = 100
const passwordRevisionLimit = 5
const passwordTrashLimit = passwordVaultMaxItems

type passwordRevision struct {
	EntryID int
	Secret  string
	At      time.Time
}

type deletedPasswordEntry struct {
	Entry passwordEntry
	At    time.Time
}

func (data *passwordVaultData) rememberPassword(previous, next passwordEntry) {
	if previous.Secret == "" || previous.Secret == next.Secret {
		return
	}
	count := 0
	data.History = slices.DeleteFunc(data.History, func(item passwordRevision) bool {
		if item.EntryID != previous.ID {
			return false
		}
		count++
		return count >= passwordRevisionLimit
	})
	data.History = append([]passwordRevision{{previous.ID, previous.Secret, time.Now()}}, data.History...)
	if len(data.History) > passwordRecoveryLimit {
		clear(data.History[passwordRecoveryLimit:])
		data.History = data.History[:passwordRecoveryLimit]
	}
}

func (data *passwordVaultData) trashPasswordEntries(ids map[int]bool) (int, error) {
	at := time.Now()
	moved := make([]deletedPasswordEntry, 0, len(ids))
	for _, entry := range data.Entries {
		if ids[entry.ID] {
			moved = append(moved, deletedPasswordEntry{entry, at})
		}
	}
	if len(moved)+len(data.Deleted) > passwordTrashLimit {
		return 0, errors.New(uiText("最近删除已满，请先彻底删除一些记录"))
	}
	data.Entries = slices.DeleteFunc(data.Entries, func(item passwordEntry) bool { return ids[item.ID] })
	data.Deleted = append(moved, data.Deleted...)
	return len(moved), nil
}

func (m *editorApp) confirmPasswordPurge(id int) {
	v := m.passwordVault
	v.dialog = &passwordVaultDialog{open: true, mode: passwordPurgeMode, id: id, returnToReview: v.dialog}
	m.vaultTouch()
}

func (m *editorApp) purgeDeletedPasswords() {
	v := m.passwordVault
	d := v.dialog
	data := v.store.data.clone()
	removed := make(map[int]bool)
	data.Deleted = slices.DeleteFunc(data.Deleted, func(item deletedPasswordEntry) bool {
		id := item.Entry.ID
		if d.id != 0 && id != d.id {
			return false
		}
		removed[id] = true
		return true
	})
	if len(removed) == 0 {
		return
	}
	data.History = slices.DeleteFunc(data.History, func(item passwordRevision) bool { return removed[item.EntryID] })
	if m.savePasswordData(data) {
		v.dialog = d.returnToReview
		m.releasePasswordClipboard()
		v.message = fmt.Sprintf(uiText("已彻底删除 %d 条"), len(removed))
	}
}

func (m *editorApp) restoreDeletedPasswordEntry(id int) {
	v := m.passwordVault
	data := v.store.data.clone()
	index := slices.IndexFunc(data.Deleted, func(item deletedPasswordEntry) bool { return item.Entry.ID == id })
	if index < 0 {
		return
	}
	entry := data.Deleted[index].Entry
	if data.group(entry.Group).ID != entry.Group {
		entry.Group = data.DefaultGroup
	}
	data.Deleted = slices.Delete(data.Deleted, index, index+1)
	data.Entries = append([]passwordEntry{entry}, data.Entries...)
	if m.savePasswordData(data) {
		v.selectSaved(entry)
		v.dialog = nil
	}
}

func (m *editorApp) restorePasswordRevision(revision passwordRevision) {
	v := m.passwordVault
	data := v.store.data.clone()
	index := slices.IndexFunc(data.Entries, func(entry passwordEntry) bool { return entry.ID == revision.EntryID })
	if index < 0 || data.Entries[index].Kind == vaultNote {
		return
	}
	next := data.Entries[index]
	next.Secret = revision.Secret
	data.rememberPassword(data.Entries[index], next)
	data.Entries[index] = next
	if m.savePasswordData(data) {
		v.selectSaved(next)
		v.dialog = nil
	}
}

type passwordHealthItem struct {
	id           int
	weak, reused bool
}

func inspectPasswordHealth(entries []passwordEntry) []passwordHealthItem {
	counts := make(map[[32]byte]int)
	for _, entry := range entries {
		if entry.Kind == vaultLogin {
			counts[sha256.Sum256([]byte(entry.Secret))]++
		}
	}
	var results []passwordHealthItem
	for _, entry := range entries {
		if entry.Kind != vaultLogin {
			continue
		}
		reused := counts[sha256.Sum256([]byte(entry.Secret))] > 1
		weak := weakPassword(entry.Secret, entry.Account)
		if weak || reused {
			results = append(results, passwordHealthItem{entry.ID, weak, reused})
		}
	}
	return results
}

func weakPassword(secret, account string) bool {
	if utf8.RuneCountInString(secret) < 12 || strings.EqualFold(secret, account) {
		return true
	}
	value := strings.ToLower(secret)
	for _, common := range []string{"password", "qwerty", "123456", "admin", "letmein", "welcome"} {
		if rest, ok := strings.CutPrefix(value, common); ok && strings.Trim(rest, "0123456789!@#$%^&*?_-") == "" {
			return true
		}
	}
	runes := []rune(value)
	for period := 1; period <= 3; period++ {
		matches := true
		for i := period; i < len(runes); i++ {
			if runes[i] != runes[i%period] {
				matches = false
				break
			}
		}
		if matches {
			return true
		}
	}
	return false
}

func (m *editorApp) openPasswordReview(mode string, id int) {
	v := m.passwordVault
	d := &passwordVaultDialog{open: true, mode: mode, id: id}
	if mode == "health" {
		d.health = inspectPasswordHealth(v.store.data.Entries)
	}
	v.dialog, v.revealed = d, false
	m.vaultTouch()
}

func (m *editorApp) passwordReviewModal(c ui.C, v *passwordVaultView, d *passwordVaultDialog) {
	title := map[string]string{"trash": "最近删除", "history": "密码历史", "health": "密码体检"}[d.mode]
	close := func() { v.dialog = nil; m.vaultTouch() }
	if ui.ModalWith(c, &d.open, uiText(title), ui.ModalSpec{Width: 555}, func() {
		data := v.store.data
		row := func(key int, label, detail, action string, onClick, purge func()) {
			ui.Row(c.KeyInt(key)).FillWidth().Items(ui.Center).Gap(8).PadY(3).Children(func() {
				ui.Column(c.Part("text")).Grow(1).MinWidth(0).Gap(2).Children(func() {
					ui.Text(c, label).Ellipsis().FillWidth()
					ui.Text(c, detail).Muted().FontSize(12).Ellipsis().FillWidth()
				})
				if ui.Button(c, uiText(action)).Ghost().Height(28).Clicked() {
					c.After(onClick)
				}
				if purge != nil && ui.Button(c.Part("purge"), uiText("彻底删除")).Ghost().Height(28).Clicked() {
					c.After(purge)
				}
			})
		}
		ui.Column(c).FillWidth().Gap(6).Children(func() {
			switch d.mode {
			case "trash":
				if len(data.Deleted) == 0 {
					ui.Text(c, uiText("没有已删除的条目")).Muted()
					break
				}
				d.reviewList.Key = func(index int) int { return data.Deleted[index].Entry.ID }
				ui.List(c.Part("deleted"), &d.reviewList, len(data.Deleted), func(listRow ui.ListRow) {
					item := data.Deleted[listRow.Index]
					listRow.Element.FillWidth().Height(46).Children(func() {
						row(item.Entry.ID, item.Entry.Name, item.At.Local().Format("2006-01-02 15:04"), "恢复条目",
							func() { m.restoreDeletedPasswordEntry(item.Entry.ID) },
							func() { m.confirmPasswordPurge(item.Entry.ID) })
					})
				}).FillWidth().Height(float32(min(len(data.Deleted)*46+6, 340)))
			case "history":
				entry, _ := data.entry(d.id)
				ui.Text(c, entry.Name).Bold().FillWidth().Ellipsis()
				count := 0
				for index, revision := range data.History {
					if revision.EntryID != d.id {
						continue
					}
					count++
					row(index, revision.At.Local().Format("2006-01-02 15:04:05"), "••••••••", "恢复此密码", func() {
						m.restorePasswordRevision(revision)
					}, nil)
				}
				if count == 0 {
					ui.Text(c, uiText("没有旧密码记录")).Muted()
				}
			case "health":
				if len(d.health) == 0 {
					ui.Text(c, uiText("未发现弱密码或重复密码")).Muted()
					break
				}
				ui.Text(c, fmt.Sprintf(uiText("%d 个条目需要检查"), len(d.health))).Bold()
				ui.List(c.Part("health"), &d.reviewList, len(d.health), func(listRow ui.ListRow) {
					item := d.health[listRow.Index]
					entry, _ := data.entry(item.id)
					detail := uiText("弱密码")
					if item.reused && item.weak {
						detail += " · " + uiText("重复密码")
					} else if item.reused {
						detail = uiText("重复密码")
					}
					listRow.Element.Height(46).FillWidth().Children(func() {
						row(entry.ID, entry.Name, detail, "查看条目", func() { v.selectSaved(entry); close() }, nil)
					})
				}).FillWidth().Height(float32(min(len(d.health)*46, 350)))
			}
			if d.problem != "" {
				ui.Wrap(c, d.problem).FillWidth().Color(m.theme.Danger)
			}
		})
	}, func() {
		if d.mode == "trash" && len(v.store.data.Deleted) > 0 && ui.Button(c, uiText("清空最近删除")).Ghost().Clicked() {
			c.After(func() { m.confirmPasswordPurge(0) })
		}
		if ui.Button(c, uiText("关闭")).Ghost().Clicked() {
			c.After(close)
		}
	}) {
		close()
	}
}

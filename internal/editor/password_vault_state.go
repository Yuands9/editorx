package editor

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"math/big"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/keymap"
	"github.com/vivaui/viva/ui"
)

type passwordVaultView struct {
	active, exists, favorites, revealed, focusSearch bool
	detailOpen, groupsOpen, batchOpen                bool
	split                                            ui.SplitterState
	useMaster, windowsProtected                      bool
	store                                            *unlockedPasswordVault
	password, confirmation, search                   ui.Field
	groupSearch                                      ui.Field
	resultList                                       ui.ListState
	groupTree                                        ui.TreeState
	closedGroups                                     map[int]bool
	group, selected                                  int
	checked                                          map[int]bool
	collapsed                                        map[string]bool
	message, problem, backupSource, pendingSource    string
	lastUse                                          time.Time
	idleTimer                                        *time.Timer
	dialog                                           *passwordVaultDialog
	archives                                         []passwordVaultArchive
	searchCache                                      passwordEntrySearch
	copiedField                                      string
	copiedEntry                                      int
	copyFeedbackUntil                                time.Time
}

type passwordEntrySearch struct {
	store     *unlockedPasswordVault
	query     string
	group     int
	favorites bool
	indexes   []int
}

const (
	passwordDeleteEntryMode    = "delete-entry"
	passwordDeleteGroupMode    = "delete-group"
	passwordBatchDeleteMode    = "batch-delete"
	passwordBatchMoveMode      = "batch-move"
	passwordPurgeMode          = "purge-trash"
	passwordExportMode         = "export"
	passwordArchiveResetMode   = "archive-reset"
	passwordArchiveRestoreMode = "archive-restore"
)

type passwordVaultDialog struct {
	open, confirmDelete, useMaster  bool
	master, masterConfirmation      ui.Field
	returnToSettings, returnToEntry *passwordVaultDialog
	returnToReview                  *passwordVaultDialog
	exportFormat                    passwordExportFormat
	entryIDs                        []int
	archive                         passwordVaultArchive
	mergeCurrent                    bool
	currentMaster                   ui.Field
	mode, problem                   string
	id, group, parent               int
	idleLock, clearClipboard        bool
	idleMinutes, clipboardSeconds   ui.Field

	kind                                            string
	name, account, site, secret, note, tags, source ui.Field
	importText                                      string
	importRows                                      []passwordImportDraft
	importSaved                                     int
	health                                          []passwordHealthItem
	reviewList                                      ui.ListState
	csv                                             *passwordCSV
	customFields                                    []*passwordCustomDraft
	generatorOpen                                   bool
	generatorLength                                 ui.Field
	generatorSets                                   [4]bool
}

type passwordImportDraft struct {
	number                      int
	name, site, account, secret ui.Field
	note                        *ui.Field
	fields                      []passwordCustomField
	source                      string
	included                    bool
	issue                       error
	conflict                    passwordImportIdentity
	duplicate                   bool
	existingID                  int
	decision                    string
}

func (m *editorApp) vaultActive() bool { return m.passwordVault != nil && m.passwordVault.active }

func (m *editorApp) togglePasswordVault() {
	if m.vaultActive() {
		m.closePasswordVault()
		return
	}
	m.openPasswordVault()
}

func (m *editorApp) openPasswordVault() {
	m.revealWorkbenchPanel(panelVault)
	m.closeTodoXPanel()
	if m.appSettings.open {
		m.closeSettings()
	}
	if m.passwordVault == nil {
		m.passwordVault = &passwordVaultView{group: passwordVaultAllGroups, collapsed: make(map[string]bool), useMaster: true, split: m.newAssetSplit()}
		m.passwordVault.lock()
	}
	v := m.passwordVault
	if v.active {
		return
	}
	if m.ai.open {
		m.toggleAIPanel()
	}
	m.tools.gitOpen = false
	m.translation, m.templatePanel = nil, nil
	v.active = true
	path := passwordVaultPath(m.dataDirectory)
	v.readProtection(path)
	v.archives = readPasswordVaultArchives(path)
	if v.windowsProtected {
		m.submitPasswordVault()
	}
}

func (v *passwordVaultView) readProtection(path string) {
	v.problem, v.windowsProtected = "", false
	file, err := os.Open(path)
	v.exists = !errors.Is(err, os.ErrNotExist)
	if err != nil {
		if v.exists {
			v.problem = err.Error()
		}
		return
	}
	defer file.Close()
	var prefix [len(passwordVaultMagic)]byte
	if _, err := io.ReadFull(file, prefix[:]); err != nil {
		v.problem = uiText("密码库格式无效或版本不受支持")
		return
	}
	v.windowsProtected = passwordVaultUsesWindows(prefix[:])
}

func (m *editorApp) closePasswordVault() {
	if v := m.passwordVault; v != nil {
		v.lock()
		m.passwordVault = nil
	}
	m.focusActiveSource()
}

func (m *editorApp) leavePasswordVault() bool {
	v := m.passwordVault
	if v == nil || !v.active {
		return false
	}
	v.lock()
	v.active = false
	return true
}

func (m *editorApp) lockPasswordVault() {
	m.releasePasswordClipboard()
	if v := m.passwordVault; v != nil {
		v.lock()
	}
}

func (v *passwordVaultView) lock() {
	if v.idleTimer != nil {
		v.idleTimer.Stop()
		v.idleTimer = nil
	}
	if v.store != nil {
		v.store.clear()
	}
	v.store = nil
	v.password, v.confirmation = ui.Field{Secure: true}, ui.Field{Secure: true}
	v.search, v.groupSearch = ui.Field{}, ui.Field{}
	v.resultList = ui.ListState{}
	v.searchCache = passwordEntrySearch{}
	v.copiedField, v.copiedEntry, v.copyFeedbackUntil = "", 0, time.Time{}
	v.groupTree = ui.TreeState{}
	v.closedGroups = make(map[int]bool)
	v.pendingSource, v.backupSource, v.problem, v.message = "", "", "", ""
	v.dialog = nil
	v.revealed, v.focusSearch = false, false
	v.detailOpen, v.groupsOpen, v.batchOpen = false, false, false
	v.checked = nil
}

func (m *editorApp) vaultTouch() {
	v := m.passwordVault
	if v == nil || v.store == nil {
		return
	}
	v.lastUse = time.Now()
	if v.idleTimer != nil {
		v.idleTimer.Stop()
		v.idleTimer = nil
	}
	if m.post == nil || v.store.data.DisableIdleLock {
		return
	}
	delay := time.Duration(v.store.data.IdleMinutes) * time.Minute
	v.idleTimer = time.AfterFunc(delay, func() {
		m.post(func() {
			if m.passwordVault == v && m.expirePasswordVault(time.Now()) {
				m.invalidator.Invalidate()
			}
		})
	})
}

func (m *editorApp) expirePasswordVault(now time.Time) bool {
	v := m.passwordVault
	if v.store == nil || v.store.data.DisableIdleLock || now.Sub(v.lastUse) < time.Duration(v.store.data.IdleMinutes)*time.Minute {
		return false
	}
	m.lockPasswordVault()
	return true
}

func (m *editorApp) openPasswordSelection(tab *editorTab) {
	target, err := captureTextTarget(tab, true, passwordImportLimit)
	if err != nil {
		m.fail(err)
		return
	}
	m.openPasswordVault()
	v := m.passwordVault
	if v.store == nil {
		v.pendingSource = strings.Clone(target.selected)
		return
	}
	m.openPasswordImport(target.selected)
}

func (m *editorApp) submitPasswordVault() {
	v := m.passwordVault
	if v == nil || v.store != nil || passwordComposing(&v.password, &v.confirmation) {
		return
	}
	if m.nativeWindow != nil && m.desktop != nil && (m.desktop.watchPasswordSession == nil || !m.desktop.watchPasswordSession()) {
		v.password, v.confirmation = ui.Field{Secure: true}, ui.Field{Secure: true}
		v.problem = uiText("暂时无法监听系统锁屏，请稍后重试")
		return
	}
	password := v.password.Text()
	confirmation := v.confirmation.Text()
	v.password, v.confirmation = ui.Field{Secure: true}, ui.Field{Secure: true}
	path := passwordVaultPath(m.dataDirectory)
	var unlocked *unlockedPasswordVault
	var err error
	switch {
	case v.backupSource != "" && !v.exists:
		unlocked, err = restorePasswordVault(path, v.backupSource, password)
	case v.exists:
		var encoded []byte
		encoded, err = readTextAsset(path, passwordVaultBytes)
		if err == nil {
			v.windowsProtected = passwordVaultUsesWindows(encoded)
			unlocked, err = unlockPasswordVault(encoded, password)
		}
	default:
		if v.useMaster {
			unlocked, err = createConfirmedPasswordVault(password, confirmation)
		} else {
			unlocked, err = createWindowsPasswordVault()
		}
		if err == nil {
			err = unlocked.save(path, unlocked.data)
			if err != nil {
				unlocked.clear()
			}
		}
	}
	if err != nil {
		if errors.Is(err, errVaultChanged) {
			v.readProtection(path)
			v.backupSource = ""
		}
		v.problem = err.Error()
		return
	}
	v.store, v.exists, v.problem, v.backupSource = unlocked, true, "", ""
	v.windowsProtected = passwordVaultUsesWindows(unlocked.header)
	m.lockOtherPasswordVaults()
	if v.group > 0 && unlocked.data.group(v.group).ID == 0 {
		v.group = passwordVaultAllGroups
	}
	m.vaultTouch()
	if source := v.pendingSource; source != "" {
		v.pendingSource = ""
		m.openPasswordImport(source)
	}
}

func (m *editorApp) lockOtherPasswordVaults() {
	if m.desktop == nil {
		return
	}
	for _, window := range m.desktop.store.windows {
		if window == m {
			continue
		}
		window.lockPasswordVault()
		if window.passwordVault != nil {
			window.passwordVault.exists = m.passwordVault.exists
			window.passwordVault.windowsProtected = m.passwordVault.windowsProtected
			window.passwordVault.archives = m.passwordVault.archives
			window.invalidator.Invalidate()
		}
	}
}

func createConfirmedPasswordVault(password, confirmation string) (*unlockedPasswordVault, error) {
	if password != confirmation {
		return nil, errors.New(uiText("两次输入的密码不同"))
	}
	return createPasswordVault(password)
}

func passwordComposing(fields ...*ui.Field) bool {
	for _, field := range fields {
		if editor := field.GetEditor(); editor != nil {
			if _, active := editor.Composition(); active {
				return true
			}
		}
	}
	return false
}

func (m *editorApp) savePasswordData(data passwordVaultData) bool {
	v := m.passwordVault
	if err := v.store.save(passwordVaultPath(m.dataDirectory), data); err != nil {
		if v.dialog != nil {
			v.dialog.problem = err.Error()
		} else {
			v.problem = err.Error()
		}
		return false
	}
	v.problem = ""
	v.searchCache = passwordEntrySearch{}
	m.vaultTouch()
	return true
}

func (m *editorApp) savePasswordVaultSettings() {
	v := m.passwordVault
	d := v.dialog
	data := v.store.data.clone()
	data.DisableIdleLock, data.DisableClipboardCleanup = !d.idleLock, !d.clearClipboard
	if d.idleLock {
		if passwordComposing(&d.idleMinutes) {
			return
		}
		minutes, err := strconv.Atoi(strings.TrimSpace(d.idleMinutes.Text()))
		if err != nil || !validPasswordVaultDuration(minutes, time.Minute) {
			d.problem = uiText("请输入有效的闲置锁定分钟数，至少 1 分钟")
			return
		}
		data.IdleMinutes = minutes
	}
	if d.clearClipboard {
		if passwordComposing(&d.clipboardSeconds) {
			return
		}
		seconds, err := strconv.Atoi(strings.TrimSpace(d.clipboardSeconds.Text()))
		if err != nil || !validPasswordVaultDuration(seconds, time.Second) {
			d.problem = uiText("请输入有效的剪贴板清理秒数，至少 1 秒")
			return
		}
		data.ClipboardSeconds = seconds
	}
	if d.useMaster == !v.windowsProtected {
		if m.savePasswordData(data) {
			if data.DisableClipboardCleanup {
				m.cancelPasswordClipboardCleanup()
			}
			v.dialog = nil
		}
		return
	}
	var next *unlockedPasswordVault
	var err error
	if d.useMaster {
		if passwordComposing(&d.master, &d.masterConfirmation) {
			return
		}
		next, err = createConfirmedPasswordVault(d.master.Text(), d.masterConfirmation.Text())
	} else {
		next, err = createWindowsPasswordVault()
	}
	if err != nil {
		d.problem = err.Error()
		return
	}
	next.revision = v.store.revision
	if err := next.save(passwordVaultPath(m.dataDirectory), data); err != nil {
		next.clear()
		d.problem = err.Error()
		return
	}
	v.store.clear()
	v.store, v.windowsProtected, v.dialog = next, !d.useMaster, nil
	if data.DisableClipboardCleanup {
		m.cancelPasswordClipboardCleanup()
	}
	m.lockOtherPasswordVaults()
	m.vaultTouch()
}

func (m *editorApp) choosePasswordVaultBackup() {
	v := m.passwordVault
	paths, err := app.OpenFiles(app.OpenFileOptions{Title: uiText("打开加密密码备份"), Filters: []app.FileFilter{{Name: uiText("EditorX 密码库"), Pattern: "*.edxvault"}}})
	if errors.Is(err, app.ErrCanceled) || err == nil && len(paths) == 0 {
		return
	}
	if err != nil {
		v.problem = err.Error()
		return
	}
	v.backupSource, v.problem = paths[0], ""
	v.password, v.confirmation = ui.Field{Secure: true}, ui.Field{Secure: true}
}

type passwordClipboardCleanup struct {
	clear   func() bool
	timer   *time.Timer
	stopped atomic.Bool
}

func (cleanup *passwordClipboardCleanup) try(attempts int) {
	if cleanup.stopped.Load() {
		return
	}
	if cleanup.clear() {
		cleanup.stopped.Store(true)
		return
	}
	if attempts > 0 {
		time.AfterFunc(150*time.Millisecond, func() { cleanup.try(attempts - 1) })
	}
}

func (m *editorApp) takePasswordClipboardCleanup() *passwordClipboardCleanup {
	cleanup := m.passwordClipboard
	m.passwordClipboard = nil
	if cleanup != nil && cleanup.timer != nil {
		cleanup.timer.Stop()
	}
	return cleanup
}

func (m *editorApp) cancelPasswordClipboardCleanup() {
	if cleanup := m.takePasswordClipboardCleanup(); cleanup != nil {
		cleanup.stopped.Store(true)
		m.passwordVault.message = ""
	}
}

func (m *editorApp) releasePasswordClipboard() {
	if cleanup := m.takePasswordClipboardCleanup(); cleanup != nil {
		cleanup.try(20)
	}
}

func (m *editorApp) passwordClipboardShortcut(event gfx.KeyEvent) gfx.EventResult {
	if !m.vaultActive() || m.passwordVault.store == nil || event.Release || event.Target.IsZero() ||
		event.Modifiers != keymap.Primary {
		return gfx.EventResult{}
	}
	chord, _ := keymap.FromEvent(event)
	if chord.Char != 'c' && chord.Char != 'x' {
		return gfx.EventResult{}
	}
	d := m.passwordVault.dialog
	if d == nil {
		return gfx.EventResult{}
	}
	field, label := &d.secret, "密码"
	if d.kind == vaultKey {
		label = "密钥"
	}
	switch d.mode {
	case "entry":
	case "import":
		field, label = &d.source, "原文"
		if event.Target != field.ID && d.id >= 0 && d.id < len(d.importRows) {
			field, label = &d.importRows[d.id].secret, "密码"
		}
	default:
		return gfx.EventResult{}
	}
	if event.Target != field.ID {
		return gfx.EventResult{}
	}
	result := gfx.EventResult{Handled: true, Repaint: true}
	editor := field.GetEditor()
	selection := editor.Selection()
	if field.Secure || editor.CompositionActive() || selection.Start == selection.End {
		return result
	}
	value := editor.String()[editor.ByteOffset(selection.Start):editor.ByteOffset(selection.End)]
	if m.copyPasswordField(value, label) && chord.Char == 'x' {
		editor.Paste("")
	}
	return result
}

func (m *editorApp) copyPasswordField(value, label string) bool {
	v := m.passwordVault
	m.releasePasswordClipboard()
	clearClipboard, err := setPasswordClipboard(value, m.nativeWindow != nil)
	if err != nil {
		v.problem = err.Error()
		if v.dialog != nil {
			v.dialog.problem = err.Error()
		}
		return false
	}
	v.copiedField, v.copiedEntry = label, v.selected
	v.copyFeedbackUntil = time.Now().Add(1800 * time.Millisecond)
	v.problem, v.message = "", fmt.Sprintf(uiText("已复制%s"), uiText(label))
	if !v.store.data.DisableClipboardCleanup {
		cleanup := &passwordClipboardCleanup{clear: clearClipboard}
		m.passwordClipboard = cleanup
		seconds := v.store.data.ClipboardSeconds
		if m.nativeWindow != nil {
			cleanup.timer = time.AfterFunc(time.Duration(seconds)*time.Second, func() { cleanup.try(20) })
		}
		v.message = fmt.Sprintf(uiText("已复制%s，%d 秒后清理剪贴板"), uiText(label), seconds)
	}
	m.vaultTouch()
	return true
}

func (v *passwordVaultView) matchingEntries(query string) []int {
	cache := &v.searchCache
	if cache.store == v.store && cache.group == v.group && cache.favorites == v.favorites && cache.query == query {
		return cache.indexes
	}
	cache.store, cache.group, cache.favorites, cache.query = v.store, v.group, v.favorites, query
	cache.indexes = cache.indexes[:0]
	terms := strings.Fields(query)
	for index, entry := range v.store.data.Entries {
		if v.group != passwordVaultAllGroups && v.group != entry.Group || v.favorites && !entry.Favorite {
			continue
		}
		if len(terms) > 0 {
			target := strings.ToLower(entry.Name + " " + entry.Account + " " + entry.Site + " " + strings.Join(entry.Tags, " "))
			if slices.ContainsFunc(terms, func(term string) bool { return !strings.Contains(target, term) }) {
				continue
			}
		}
		cache.indexes = append(cache.indexes, index)
	}
	return cache.indexes
}

func (m *editorApp) openPasswordEntry(entry passwordEntry) {
	v := m.passwordVault
	d := &passwordVaultDialog{open: true, mode: "entry", id: entry.ID, group: entry.Group, kind: entry.Kind, secret: ui.Field{Secure: true}}
	if d.kind == "" {
		d.kind = vaultLogin
	}
	d.name.SetText(entry.Name)
	d.account.SetText(entry.Account)
	d.site.SetText(entry.Site)
	d.secret.SetText(entry.Secret)
	d.note.SetText(entry.Note)
	d.tags.SetText(strings.Join(entry.Tags, "，"))
	for _, field := range entry.Fields {
		draft := &passwordCustomDraft{}
		draft.name.SetText(field.Name)
		draft.value.SetText(field.Value)
		d.customFields = append(d.customFields, draft)
	}
	v.revealed, v.dialog = false, d
	m.vaultTouch()
}

func (m *editorApp) savePasswordEntry() {
	v := m.passwordVault
	d := v.dialog
	if passwordComposing(&d.name, &d.account, &d.secret, &d.site, &d.tags, &d.note) {
		return
	}
	entry := passwordEntry{ID: d.id, Group: d.group, Name: strings.TrimSpace(d.name.Text()), Kind: d.kind, Note: d.note.Text()}
	if old, ok := v.store.data.entry(entry.ID); ok {
		entry.Favorite = old.Favorite
	}
	if d.kind == vaultLogin {
		entry.Account = strings.TrimSpace(d.account.Text())
	}
	if d.kind != vaultNote {
		entry.Site = strings.TrimSpace(d.site.Text())
		entry.Secret = d.secret.Text()
	}
	for _, tag := range strings.FieldsFunc(d.tags.Text(), func(r rune) bool { return r == ',' || r == '，' }) {
		if tag = strings.TrimSpace(tag); tag != "" {
			entry.Tags = append(entry.Tags, tag)
		}
	}
	for _, field := range d.customFields {
		if passwordComposing(&field.name, &field.value) {
			return
		}
		name, value := strings.TrimSpace(field.name.Text()), field.value.Text()
		if name != "" || value != "" {
			entry.Fields = append(entry.Fields, passwordCustomField{name, value})
		}
	}
	if entry.ID == 0 && entry.Name == "" {
		for _, name := range []string{passwordConnectionName(entry.Site), entry.Account} {
			if name = strings.TrimSpace(name); name != "" && utf8.ValidString(name) &&
				utf8.RuneCountInString(name) <= 80 && !strings.ContainsAny(name, "\x00\r\n") {
				entry.Name = name
				break
			}
		}
		if entry.Name == "" {
			entry.Name = fmt.Sprintf("%s %d", m.menuText(passwordKindLabel(entry.Kind)), v.store.data.Next+1)
		}
	}
	if err := validatePasswordEntry(entry); err != nil {
		d.problem = err.Error()
		return
	}
	data := v.store.data.clone()
	if entry.ID == 0 {
		data.Next++
		entry.ID = data.Next
		data.Entries = append([]passwordEntry{entry}, data.Entries...)
	} else {
		for i, item := range data.Entries {
			if item.ID == entry.ID {
				data.rememberPassword(item, entry)
				data.Entries[i] = entry
				break
			}
		}
	}
	if m.savePasswordData(data) {
		v.selectSaved(entry)
		v.dialog = nil
	}
}

func (v *passwordVaultView) selectSaved(entry passwordEntry) {
	v.checked = nil
	v.selected, v.revealed, v.favorites = entry.ID, false, false
	if v.group != passwordVaultAllGroups {
		v.selectGroup(entry.Group)
	}
	if site, _ := passwordSite(entry); site != "" {
		delete(v.collapsed, site)
	}
	v.search = ui.Field{}
	v.resultList.ScrollIntoView(0)
	v.detailOpen, v.groupsOpen = true, false
}

type passwordBatchAction uint8

const (
	passwordBatchMove passwordBatchAction = iota
	passwordBatchFavorite
	passwordBatchUnfavorite
)

func (m *editorApp) openPasswordBatchMove(ids []int) {
	v := m.passwordVault
	groups := v.store.data.Groups
	if len(groups) == 0 {
		return
	}
	group := v.entryGroup()
	if group == passwordVaultNoGroup {
		group = groups[0].ID
	}
	v.dialog = &passwordVaultDialog{open: true, mode: passwordBatchMoveMode, group: group, entryIDs: ids}
	v.revealed, v.batchOpen = false, false
	m.vaultTouch()
}

func (m *editorApp) applyPasswordBatch(ids []int, action passwordBatchAction, group int) {
	v := m.passwordVault
	data := v.store.data.clone()
	selected := make(map[int]bool, len(ids))
	for _, id := range ids {
		selected[id] = true
	}
	changed := 0
	for i := range data.Entries {
		entry := &data.Entries[i]
		if !selected[entry.ID] {
			continue
		}
		beforeGroup, beforeFavorite := entry.Group, entry.Favorite
		if action == passwordBatchMove {
			entry.Group = group
		} else {
			entry.Favorite = action == passwordBatchFavorite
		}
		if entry.Group != beforeGroup || entry.Favorite != beforeFavorite {
			changed++
		}
	}
	if changed > 0 && !m.savePasswordData(data) {
		return
	}
	if v.dialog != nil && v.dialog.mode == passwordBatchMoveMode {
		v.dialog = nil
	}
	clear(v.checked)
	v.revealed, v.batchOpen = false, false
	v.message = fmt.Sprintf(uiText("已更新 %d 条"), changed)
	m.vaultTouch()
}

func (m *editorApp) confirmPasswordDelete(mode string, id int) {
	v := m.passwordVault
	v.dialog = &passwordVaultDialog{open: true, mode: mode, id: id}
	v.revealed = false
	m.vaultTouch()
}

func (m *editorApp) deletePasswordEntry() {
	v := m.passwordVault
	d := v.dialog
	data := v.store.data.clone()
	ids := make(map[int]bool)
	if d.mode == passwordBatchDeleteMode {
		for _, id := range d.entryIDs {
			ids[id] = true
		}
	} else {
		ids[d.id] = true
	}
	count, err := data.trashPasswordEntries(ids)
	if err != nil {
		d.problem = err.Error()
		return
	}
	if count > 0 && m.savePasswordData(data) {
		v.revealed, v.detailOpen = false, false
		v.checked, v.dialog = nil, nil
		m.releasePasswordClipboard()
		v.message = fmt.Sprintf(uiText("已移到最近删除 · %d 条"), count)
	}
}

func (m *editorApp) deletePasswordGroup() {
	v := m.passwordVault
	data := v.store.data.clone()
	removed, destination := data.groupRemoval(v.dialog.id)
	data.Groups = slices.DeleteFunc(data.Groups, func(group passwordGroup) bool { return removed[group.ID] })
	for i := range data.Entries {
		if removed[data.Entries[i].Group] {
			data.Entries[i].Group = destination
		}
	}
	if removed[data.DefaultGroup] {
		data.DefaultGroup = destination
	}
	if !m.savePasswordData(data) {
		return
	}
	for id := range removed {
		delete(v.closedGroups, id)
	}
	if removed[v.group] {
		v.selectGroup(destination)
	}
	v.revealed = false
	v.dialog = nil
}

func (v *passwordVaultView) entryGroup() int {
	if v.group == passwordVaultAllGroups {
		return v.store.data.DefaultGroup
	}
	return v.group
}

func (v *passwordVaultView) selectGroup(id int) {
	if v.group != id {
		clear(v.checked)
	}
	v.group, v.revealed, v.detailOpen = id, false, false
	for parent := v.store.data.group(id).Parent; parent != 0; parent = v.store.data.group(parent).Parent {
		delete(v.closedGroups, parent)
	}
	v.resultList.ScrollIntoView(0)
}

func (m *editorApp) openPasswordGroup(id, parent int) {
	v := m.passwordVault
	group := v.store.data.group(id)
	d := &passwordVaultDialog{open: true, mode: "group", id: id, parent: parent}
	if id != 0 {
		d.parent = group.Parent
		d.name.SetText(group.Name)
		d.name.Select(0, d.name.GetEditor().RuneCount())
	}
	v.dialog, v.revealed = d, false
	m.vaultTouch()
}

func (m *editorApp) savePasswordGroup() {
	v := m.passwordVault
	d := v.dialog
	if passwordComposing(&d.name) {
		return
	}
	group := passwordGroup{ID: d.id, Parent: d.parent, Name: strings.TrimSpace(d.name.Text())}
	data := v.store.data.clone()
	if group.ID == 0 {
		data.Next++
		group.ID = data.Next
		data.Groups = append(data.Groups, group)
	} else {
		for i, item := range data.Groups {
			if item.ID == group.ID {
				group.Production = item.Production
				data.Groups[i] = group
				break
			}
		}
	}
	if m.savePasswordData(data) {
		if d.returnToEntry != nil {
			d.returnToEntry.group, d.returnToEntry.problem = group.ID, ""
			v.dialog = d.returnToEntry
			return
		}
		v.selectGroup(group.ID)
		v.favorites = false
		v.search = ui.Field{}
		v.dialog = nil
	}
}

func (m *editorApp) openPasswordImport(source string) {
	v := m.passwordVault
	v.dialog = &passwordVaultDialog{open: true, mode: "import", group: v.entryGroup()}
	v.dialog.source.SetText(strings.Clone(source))
	v.revealed = false
	m.vaultTouch()
}

func (d *passwordVaultDialog) parsePasswordImport() {
	if d.csv != nil {
		return
	}
	source := d.source.GetEditor().CommittedString()
	if d.importText == source {
		return
	}
	d.importText, d.problem = source, ""
	d.importRows = nil
	d.id = 0
	if len(source) > passwordImportLimit {
		d.problem = uiText("请一次粘贴不超过 64 KiB 的文本")
		return
	}
	candidates := detectPasswordEntries(source)
	if len(candidates) > passwordImportRows {
		d.problem = fmt.Sprintf(uiText("一次最多识别 %d 条，请分批粘贴"), passwordImportRows)
		return
	}
	d.setPasswordImportRows(candidates)
}

type passwordCustomDraft struct {
	name, value ui.Field
}

func (d *passwordVaultDialog) setPasswordImportRows(candidates []passwordImportCandidate) {
	d.id, d.importRows = 0, nil
	d.problem = ""
	for index, candidate := range candidates {
		entry := candidate.entry
		row := passwordImportDraft{number: index + 1, source: candidate.source, included: validatePasswordEntry(entry) == nil, secret: ui.Field{Secure: true}, fields: entry.Fields}
		row.name.SetText(entry.Name)
		row.site.SetText(entry.Site)
		row.account.SetText(entry.Account)
		row.secret.SetText(entry.Secret)
		if entry.Note != "" {
			row.note = &ui.Field{}
			row.note.SetText(entry.Note)
		}
		d.importRows = append(d.importRows, row)
	}
}

func (row *passwordImportDraft) entry(group int) passwordEntry {
	entry := passwordEntry{Group: group, Kind: vaultLogin, Name: strings.TrimSpace(row.name.Text()),
		Account: strings.TrimSpace(row.account.Text()), Site: strings.TrimSpace(row.site.Text()), Secret: row.secret.Text(), Fields: row.fields}
	if row.note != nil {
		entry.Note = row.note.Text()
	}
	return entry
}

func (m *editorApp) savePasswordImport(currentOnly bool) {
	v := m.passwordVault
	d := v.dialog
	d.parsePasswordImport()
	d.reviewPasswordImport(v.store.data)
	data := v.store.data.clone()
	var imported []passwordEntry
	var saved []int
	var selected passwordEntry
	for i := range d.importRows {
		row := &d.importRows[i]
		if currentOnly {
			if i != d.id || !row.canImport() {
				continue
			}
		} else if !row.willImport() {
			continue
		}
		if passwordComposing(&row.name, &row.site, &row.account, &row.secret) || row.note != nil && passwordComposing(row.note) {
			return
		}
		if row.issue != nil {
			d.id = i
			d.problem = fmt.Sprintf(uiText("第 %d 条：%s"), row.number, row.issue.Error())
			return
		}
		entry := row.entry(d.group)
		if row.duplicate && row.decision == "更新已有" {
			for index, existing := range data.Entries {
				if existing.ID != row.existingID {
					continue
				}
				next := mergePasswordImport(existing, entry)
				if err := validatePasswordEntry(next); err != nil {
					d.id = i
					d.problem = fmt.Sprintf(uiText("第 %d 条：%s"), row.number, err.Error())
					return
				}
				data.rememberPassword(existing, next)
				data.Entries[index] = next
				entry = next
				break
			}
		} else {
			data.Next++
			entry.ID = data.Next
			imported = append(imported, entry)
		}
		saved = append(saved, i)
		if selected.ID == 0 {
			selected = entry
		}
	}
	if selected.ID == 0 {
		return
	}
	data.Entries = append(imported, data.Entries...)
	if !m.savePasswordData(data) {
		return
	}
	for i := len(saved) - 1; i >= 0; i-- {
		index := saved[i]
		d.importRows = slices.Delete(d.importRows, index, index+1)
		if index < d.id {
			d.id--
		}
	}
	d.id = min(d.id, max(0, len(d.importRows)-1))
	d.importSaved += len(saved)
	d.problem = ""
	d.reviewPasswordImport(v.store.data)
	v.selectSaved(selected)
	v.detailOpen = false
}

func generatePassword(length int, enabled [4]bool) (string, error) {
	if length < 8 || length > 128 {
		return "", errors.New(uiText("密码长度须为 8 至 128 个字符"))
	}
	var alphabet string
	for i, set := range []string{"ABCDEFGHJKLMNPQRSTUVWXYZ", "abcdefghijkmnopqrstuvwxyz", "23456789", "!#$%&*+-=?"} {
		if enabled[i] {
			alphabet += set
		}
	}
	if alphabet == "" {
		return "", errors.New(uiText("至少选择一种字符"))
	}
	random := func(n int) (int, error) {
		value, err := rand.Int(rand.Reader, big.NewInt(int64(n)))
		if err != nil {
			return 0, errors.New(uiText("无法生成随机密码"))
		}
		return int(value.Int64()), nil
	}
	output := make([]byte, length)
	defer clear(output)
	cursor := 0
	for i, set := range []string{"ABCDEFGHJKLMNPQRSTUVWXYZ", "abcdefghijkmnopqrstuvwxyz", "23456789", "!#$%&*+-=?"} {
		if !enabled[i] {
			continue
		}
		index, err := random(len(set))
		if err != nil {
			return "", err
		}
		output[cursor] = set[index]
		cursor++
	}
	for i := cursor; i < length; i++ {
		index, err := random(len(alphabet))
		if err != nil {
			return "", err
		}
		output[i] = alphabet[index]
	}
	for i := len(output) - 1; i > 0; i-- {
		index, err := random(i + 1)
		if err != nil {
			return "", err
		}
		output[i], output[index] = output[index], output[i]
	}
	return string(output), nil
}

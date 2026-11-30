package editor

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

const (
	protectedIdleTimeout           = 5 * time.Minute
	protectedFileMinPasswordLength = 8
)

type protectedFileState struct {
	pane               *editorPane
	key                *protectedKey
	format             document
	original           []byte
	saved, observed    uint64
	restored           bool
	deadline, autosave time.Time
	pending            []byte
	message            string
}

func (s *protectedFileState) dirty() bool {
	return len(s.pending) > 0 || s.pane != nil && (s.restored || s.pane.text.TrackEdits() != s.saved)
}

func (s *protectedFileState) dropPlaintext() {
	if s.key != nil {
		clear(s.key.key[:])
	}
	clear(s.original)
	s.key, s.pane, s.original = nil, nil, nil
	s.format = document{}
	s.autosave = time.Time{}
}

type protectedFileDialog struct {
	tab                     *editorTab
	action                  string
	open                    bool
	password, next, confirm ui.Field
	job                     *ui.EffectState[*protectedKey, int]
	disk                    []byte
	usingDraft              bool
	problem                 string
}

func canProtectFile(tab *editorTab) bool {
	return tab != nil && tab.doc.path != "" && !tab.linked && !tab.readOnlyPreview() &&
		tab.office == nil && tab.largeText == nil && tab.protection == nil
}

func (m *editorApp) requestFileProtection(tab *editorTab, action string) {
	if m.protectedDialog != nil {
		return
	}
	if action == "encrypt" && !canProtectFile(tab) {
		return
	}
	m.activate(tab)
	m.protectedDialog = &protectedFileDialog{tab: tab, action: action, open: true,
		password: ui.Field{Secure: true}, next: ui.Field{Secure: true}, confirm: ui.Field{Secure: true}}
}

func (m *editorApp) protectedFileMenu(c ui.C, menu *ui.MenuItems, tab *editorTab) {
	if canProtectFile(tab) {
		if menu.Item(m.menuText("加密并锁定…")).Icon(fileLockIcon).Clicked() {
			c.After(func() { m.requestFileProtection(tab, "encrypt") })
		}
		return
	}
	if tab.protection == nil {
		return
	}
	if tab.protection.pane == nil {
		if menu.Item(m.menuText("解锁…")).Icon(fileLockIcon).Clicked() {
			c.After(func() { m.requestFileProtection(tab, "unlock") })
		}
	} else {
		if menu.Item(m.menuText("锁定文件")).Icon(fileLockIcon).Clicked() {
			c.After(func() { m.lockProtectedFile(tab) })
		}
		if menu.Item(m.menuText("更改文件密码…")).Icon(modelEditIcon).Clicked() {
			c.After(func() { m.requestFileProtection(tab, "password") })
		}
	}
	if menu.Item(m.menuText("移除文件加密…")).Icon(blankMenuIcon).Clicked() {
		c.After(func() { m.requestFileProtection(tab, "remove") })
	}
}

func (m *editorApp) protectedFileModal(c ui.C) {
	d := m.protectedDialog
	if d == nil {
		return
	}
	if d.job != nil {
		ui.Effect(c.Part("derive"), d.job, 0)
		if key, err, ready := d.job.Take(); ready {
			d.job = nil
			if err == nil && m.hasTab(d.tab) {
				err = m.finishFileProtection(d, key)
			}
			if err == nil {
				m.protectedDialog = nil
			} else {
				d.problem = err.Error()
			}
			if key != nil && (d.tab.protection == nil || d.tab.protection.key != key) {
				clear(key.key[:])
			}
			return
		}
	}
	title, action := "解锁文件", "解锁"
	switch d.action {
	case "encrypt":
		title, action = "加密并锁定", "加密并锁定"
	case "password":
		title, action = "更改文件密码", "更改密码"
	case "remove":
		title, action = "移除文件加密", "移除加密"
	}
	submit := false
	dismissed := ui.ModalWith(c, &d.open, uiText(title), ui.ModalSpec{Width: 480}, func() {
		ui.Column(c).FillWidth().Gap(10).Children(func() {
			ui.Label(c, d.tab.title()).FillWidth()
			if d.action == "encrypt" {
				ui.Wrap(c, uiText("原文件将保存为密文，并清除相关的 EditorX 本地历史、会话副本和关联的 AI 对话。旧副本及 Git 历史需另行处理。请保管密码。")).FillWidth().Muted().FontSize(12)
			}
			if d.action == "remove" {
				ui.Wrap(c, uiText("确认后，当前文件将保存为明文。")).FillWidth().Muted().FontSize(12)
			}
			if d.job != nil {
				ui.Label(c, uiText("正在处理…")).Muted()
				return
			}
			if d.action != "encrypt" {
				label := "文件密码"
				if d.action != "unlock" {
					label = "当前密码"
				}
				field := m.passwordInput(c.Part("current"), &d.password, label, label, 36, false, &d.problem).AutoFocus()
				submit = field.Submitted() && d.action != "password"
			}
			if d.action == "encrypt" || d.action == "password" {
				minimum := fmt.Sprintf(uiText("至少 %d 个字符"), protectedFileMinPasswordLength)
				field := m.passwordInput(c.Part("next"), &d.next, "新密码", minimum, 36, false, &d.problem)
				if d.action == "encrypt" {
					field.AutoFocus()
				}
				submit = m.passwordInput(c.Part("confirm"), &d.confirm, "确认密码", "确认密码", 36, false, &d.problem).Submitted()
			}
			if d.action == "remove" {
				submit = m.passwordInput(c.Part("confirm"), &d.confirm, "确认密码", "再次输入当前密码", 36, false, &d.problem).Submitted() || submit
			}
			if d.problem != "" {
				ui.Wrap(c, d.problem).FillWidth().Color(m.theme.Danger).FontSize(12)
			}
		})
	}, func() {
		if ui.Button(c, uiText("取消")).Ghost().Clicked() {
			c.After(func() { m.protectedDialog = nil })
		}
		if ui.Button(c, uiText(action)).Disabled(d.job != nil).Clicked() || submit {
			c.After(func() { m.startFileProtection(d) })
		}
	})
	if dismissed {
		c.After(func() { m.protectedDialog = nil })
	}
}

func (m *editorApp) startFileProtection(d *protectedFileDialog) {
	if m.protectedDialog != d || d.job != nil || !m.hasTab(d.tab) {
		return
	}
	tab := d.tab
	next := d.next.Text()
	if d.action == "encrypt" || d.action == "password" {
		if utf8.RuneCountInString(next) < protectedFileMinPasswordLength || len(next) > 4096 || strings.TrimSpace(next) == "" {
			d.problem = fmt.Sprintf(uiText("密码至少需要 %d 个字符，最多 4096 字节"), protectedFileMinPasswordLength)
			return
		}
		if next != d.confirm.Text() {
			d.problem = uiText("两次输入的密码不同")
			return
		}
	}
	if d.action != "encrypt" && (d.password.Text() == "" || len(d.password.Text()) > 4096) {
		d.problem = uiText("请输入有效的文件密码。")
		return
	}
	if d.action == "remove" && d.password.Text() != d.confirm.Text() {
		d.problem = uiText("两次输入的密码不同")
		return
	}
	if d.action == "encrypt" {
		if err := m.checkProtectionConversion(tab); err != nil {
			d.problem = err.Error()
			return
		}
	}
	var disk []byte
	d.usingDraft = false
	if d.action != "encrypt" {
		var err error
		disk, err = readProtectedBytes(tab.doc.path)
		if d.action == "unlock" && (err != nil || !hasProtectedMagic(disk)) {
			draft := tab.protection.pending
			if len(draft) == 0 {
				draft, _ = readProtectedBytes(protectedDraftPath(m.dataDirectory, tab.doc.path))
			}
			if len(draft) != 0 {
				disk, err, d.usingDraft = draft, nil, true
			}
		}
		if err != nil {
			d.problem = err.Error()
			return
		}
	}
	password, newPassword := []byte(d.password.Text()), []byte(next)
	d.password.SetText("")
	d.next.SetText("")
	d.confirm.SetText("")
	d.password.Secure, d.next.Secure, d.confirm.Secure = true, true, true
	diskDigest := sha256.Sum256(disk)
	if s := tab.protection; s != nil && d.action == "password" && (s.pane == nil || diskDigest != tab.doc.diskHash) {
		clear(password)
		clear(newPassword)
		d.problem = uiText("原文件已变化，请先另存为。")
		return
	}
	d.disk, d.problem = disk, ""
	action := d.action
	d.job = ui.NewEffect[*protectedKey, int](func(ctx context.Context) (*protectedKey, error) {
		defer clear(password)
		defer clear(newPassword)
		if action != "encrypt" {
			oldKey, err := deriveProtectedKey(ctx, disk, password)
			if err != nil {
				return nil, err
			}
			if action == "remove" {
				return oldKey, nil
			}
			raw, _, _, err := oldKey.open(disk)
			clear(raw)
			if action == "unlock" && err == nil {
				return oldKey, nil
			}
			clear(oldKey.key[:])
			if err != nil {
				return nil, err
			}
		}
		header, err := newProtectedHeader()
		if err != nil {
			return nil, err
		}
		return deriveProtectedKey(ctx, header[:], newPassword)
	})
}

func (m *editorApp) finishFileProtection(d *protectedFileDialog, key *protectedKey) error {
	tab := d.tab
	switch d.action {
	case "encrypt":
		return m.encryptOpenFile(tab, key)
	case "unlock":
		return m.unlockProtectedFile(tab, key, d.disk, d.usingDraft)
	case "remove":
		return m.removeFileProtection(tab, key, d.disk)
	}
	s := tab.protection
	if s == nil || s.pane == nil || sha256.Sum256(d.disk) != tab.doc.diskHash {
		return errors.New(uiText("请重新解锁文件后再试。"))
	}
	if s.composing() {
		return errors.New(uiText("请先完成当前输入。"))
	}
	raw, err := s.fileBytes()
	if err != nil {
		return err
	}
	defer clear(raw)
	data, err := key.seal(raw, s.format.encoding, [32]byte{})
	if err != nil {
		return err
	}
	if err := replaceProtectedFile(tab.doc.path, tab.doc.diskHash, data); err != nil {
		return err
	}
	m.removeProtectedDraft(tab)
	clear(s.pending)
	s.dropPlaintext()
	tab.protection = &protectedFileState{}
	tab.initSearch(m)
	tab.doc.diskHash = sha256.Sum256(data)
	m.status = uiText("密码已更改，文件已锁定")
	return nil
}

func (m *editorApp) removeFileProtection(tab *editorTab, key *protectedKey, disk []byte) error {
	s := tab.protection
	if s == nil || key == nil {
		return errProtectedFormat
	}
	if m.protectedTabInUse(tab, false) {
		return errors.New(uiText("此文件已在另一个窗口中解锁。"))
	}
	digest := sha256.Sum256(disk)
	raw, encoding, _, err := key.open(disk)
	if err != nil {
		return err
	}
	defer func() { clear(raw) }()
	if s.pane != nil {
		if digest != tab.doc.diskHash {
			return errDocumentChanged
		}
		if s.composing() {
			return errors.New(uiText("请先完成当前输入。"))
		}
		clear(raw)
		raw, err = s.fileBytes()
		encoding = s.format.encoding
		if err != nil {
			return err
		}
	} else {
		draft := s.pending
		if path := protectedDraftPath(m.dataDirectory, tab.doc.path); len(draft) == 0 && path != "" {
			draft, err = readProtectedBytes(path)
			if err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
		}
		if len(draft) != 0 {
			recovered, enc, baseline, draftErr := key.open(draft)
			if draftErr != nil {
				return errors.New(uiText("无法读取加密草稿，请先解锁文件处理草稿。"))
			}
			if baseline != digest {
				clear(recovered)
				return errors.New(uiText("原文件已变化，请先另存为。"))
			}
			clear(raw)
			raw, encoding = recovered, enc
		}
	}
	decoded, err := decodeDocumentAs(tab.doc.path, raw, encoding)
	if err != nil {
		return err
	}
	if err := replaceProtectedFile(tab.doc.path, digest, raw); err != nil {
		return err
	}
	m.removeProtectedDraft(tab)
	for _, window := range m.protectionWindows() {
		for _, open := range window.tabs {
			if open.protection == nil || protectedPathID(open.doc.path) != protectedPathID(decoded.path) {
				continue
			}
			clear(open.protection.pending)
			open.protection.dropPlaintext()
			open.protection, open.doc = nil, decoded
			open.source = newEditorPane(decoded.saved, false)
			open.initSearch(window)
			open.source.light = window.light
			open.applyEditorPreferences(window.editorPrefs)
			open.source.focus = open == window.active
			window.invalidator.Invalidate()
		}
	}
	protectedSessionPaths.Delete(protectedPathID(decoded.path))
	m.status = uiText("已移除文件加密")
	return nil
}

func (m *editorApp) unlockProtectedFile(tab *editorTab, key *protectedKey, disk []byte, usingDraft bool) error {
	if tab.protection == nil || tab.protection.pane != nil {
		return errProtectedFormat
	}
	if m.protectedTabInUse(tab, false) {
		return errors.New(uiText("此文件已在另一个窗口中解锁。"))
	}
	digest := sha256.Sum256(disk)
	if !usingDraft {
		if err := verifyProtectedVersion(tab.doc.path, digest); err != nil {
			return err
		}
	}
	raw, enc, draftBaseline, err := key.open(disk)
	if err != nil {
		return err
	}
	draft := tab.protection.pending
	if len(draft) == 0 {
		draft, _ = readProtectedBytes(protectedDraftPath(m.dataDirectory, tab.doc.path))
	}
	restored := usingDraft
	message := ""
	if usingDraft {
		digest = draftBaseline
		message = uiText("原文件已变化，加密草稿可另存为")
	} else if len(draft) > 0 {
		data, encoding, baseline, draftErr := key.open(draft)
		if draftErr != nil {
			message = uiText("加密草稿无法读取，已打开原文件")
		} else {
			clear(raw)
			raw, enc, restored = data, encoding, true
			message = uiText("已恢复加密草稿")
			if baseline != digest {
				// Keep the old baseline so saving to this path cannot overwrite
				// the changed file. Save As can preserve both versions.
				digest = baseline
				message = uiText("原文件已变化，加密草稿可另存为")
			}
		}
	}
	doc, err := decodeDocumentAs(tab.doc.path, raw, enc)
	if err != nil {
		clear(raw)
		return err
	}
	pane := newEditorPane(doc.saved, false)
	pane.focus, pane.light = true, m.light
	pane.view.Snapshot.Language = tab.format()
	pane.view.Snapshot.Wrap = tab.source.view.Snapshot.Wrap
	pane.input.CopyText = func() string { return "" }
	doc.saved = ""
	state := &protectedFileState{pane: pane, key: key, format: doc, original: raw, message: message}
	state.saved = pane.text.TrackEdits()
	state.observed = state.saved
	state.restored = restored
	state.touch()
	pane.view.Key = func(e gfx.KeyEvent) gfx.EventResult {
		state.touch()
		return pane.key(e)
	}
	pane.view.Pointer = func(e gfx.PointerEvent) gfx.EventResult {
		state.touch()
		return pane.pointer(e)
	}
	clear(tab.protection.pending)
	tab.protection = state
	tab.doc.diskHash = digest
	tab.search.target = pane
	tab.search.field.BlockClipboardCopy()
	tab.search.replaceField.BlockClipboardCopy()
	tab.bindSearchWindow(m)
	return nil
}

func (s *protectedFileState) touch() {
	s.deadline = time.Now().Add(protectedIdleTimeout)
}

func (s *protectedFileState) composing() bool {
	_, composing := s.pane.text.Composition()
	return composing
}

func (s *protectedFileState) fileBytes() ([]byte, error) {
	if s.pane.text.TrackEdits() == s.saved {
		return append([]byte(nil), s.original...), nil
	}
	value := s.pane.text.CommittedString()
	doc := s.format
	return doc.fileBytes(value)
}

func (m *editorApp) protectedFileView(c ui.C, t *editorTab, blocked bool) {
	s := t.protection
	if s.pane == nil {
		ui.Column(c).Fill().Center().Gap(12).Children(func() {
			ui.Label(c.Part("locked"), uiText("文件已锁定")).FontSize(17)
			if s.message != "" {
				ui.Wrap(c.Part("message"), s.message).Muted().FontSize(12)
			}
			ui.Row(c.Part("actions")).Gap(8).Children(func() {
				if ui.Button(c, uiText("解锁")).Icon(fileLockIcon).Disabled(blocked).Clicked() {
					c.After(func() { m.requestFileProtection(t, "unlock") })
				}
				m.removeFileProtectionButton(c.Part("remove"), t, blocked)
			})
		})
		return
	}
	ui.Column(c).Fill().Children(func() {
		ui.Row(c.Part("actions")).FillWidth().Pad(6).Gap(8).Children(func() {
			ui.Label(c, uiText("已加密")).Muted().FontSize(12)
			if s.message != "" {
				ui.Label(c, s.message).Muted().FontSize(12)
			}
			ui.Slot(c).Grow(1)
			m.removeFileProtectionButton(c.Part("remove"), t, blocked)
			if ui.Button(c, uiText("锁定文件")).Icon(fileLockIcon).Ghost().Disabled(blocked).Clicked() {
				c.After(func() { m.lockProtectedFile(t) })
			}
		})
		p := s.pane
		p.light = m.light
		p.applyEditorPreferences(m.editorPrefs)
		editor := p.declare(c.Part("content"), "加密文件内容", !blocked).FillWidth().Grow(1).MinHeight(0)
		if !blocked {
			ui.ContextMenu(c, editor, func(menu *ui.MenuItems) {
				if m.shortcutMenu(menu.Item(m.menuText("查找…")).Icon(searchIcon), shortcutFind).Clicked() {
					c.After(t.openSearch)
				}
				if m.shortcutMenu(menu.Item(m.menuText("替换…")), shortcutReplace).Clicked() {
					c.After(t.openReplace)
				}
				menu.Separator()
				m.protectedFileMenu(c, menu, t)
			})
		}
	})
}

func (m *editorApp) removeFileProtectionButton(c ui.C, tab *editorTab, blocked bool) {
	if ui.Button(c, uiText("移除加密…")).Ghost().Disabled(blocked).Clicked() {
		c.After(func() { m.requestFileProtection(tab, "remove") })
	}
}

var fileLockIcon = gfx.Icon{ViewBox: 24, Stroke: 1.6, Cap: gfx.CapRound, Join: gfx.JoinRound,
	Commands: []gfx.PathCommand{
		gfx.MoveTo(7, 10), gfx.LineTo(7, 7), gfx.CubicTo(7, 1, 17, 1, 17, 7), gfx.LineTo(17, 10),
		gfx.MoveTo(5, 10), gfx.LineTo(19, 10), gfx.LineTo(19, 21), gfx.LineTo(5, 21), gfx.ClosePath(),
		gfx.MoveTo(12, 14), gfx.LineTo(12, 17),
	}}

func (m *editorApp) removeProtectedDraft(tab *editorTab) {
	path := protectedDraftPath(m.dataDirectory, tab.doc.path)
	if path != "" {
		_ = os.Remove(path)
	}
}

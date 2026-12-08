package editor

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"
)

func TestPasswordVaultWideReviewAndBatchGrouping(t *testing.T) {
	m := newEditorApp()
	m.dataDirectory = t.TempDir()
	m.openPasswordVault()
	v := m.passwordVault
	v.password.SetText(testVaultMaster)
	v.confirmation.SetText(testVaultMaster)
	m.submitPasswordVault()
	if v.store == nil {
		t.Fatal(v.problem)
	}
	data := v.store.data.clone()
	data.Next++
	destination := data.Next
	data.Groups = append(data.Groups, passwordGroup{ID: destination, Name: "演示分组"})
	if !m.savePasswordData(data) {
		t.Fatal(v.problem)
	}

	s := openTestSession(t, m)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	click := func(label string) { t.Helper(); check(s.ClickLabel(label)) }
	check(s.Resize(1280, 790))
	click("button:全屏显示面板")
	if m.maximizedPanel != panelVault {
		t.Fatal("password vault was not maximized")
	}
	m.openPasswordImport("| 名称 | 用户名 | 密码 |\n| --- | --- | --- |\n" +
		"| 第一条 | demo-first | example-first-pass |\n| 第二条 | demo-second | example-second-pass |")
	check(s.Frame())
	dialog := v.dialog
	click("button:全不选")
	if dialog.importRows[0].included || dialog.importRows[1].included {
		t.Fatal("deselect all left an import row selected")
	}
	click("button:全选")
	if !dialog.importRows[0].included || !dialog.importRows[1].included {
		t.Fatal("select all left an import row unselected")
	}
	click("button:保存当前条目")
	if v.dialog != dialog || len(dialog.importRows) != 1 || dialog.importRows[0].number != 2 ||
		len(v.store.data.Entries) != 1 || v.store.data.Entries[0].Name != "第一条" {
		t.Fatal("saving the first entry should keep only the second entry in the same dialog")
	}
	click("button:保存当前条目")
	if v.dialog != dialog || len(dialog.importRows) != 0 || dialog.importSaved != 2 || len(v.store.data.Entries) != 2 {
		t.Fatal("saving the last entry should leave the completed review open")
	}
	click("button:完成")
	groupAction, err := s.Locate("button:新建分组")
	check(err)
	search, err := s.Locate("textfield:搜索密码本")
	check(err)
	detail, err := s.Locate("button:编辑条目")
	check(err)
	if groupAction.Bounds.Right() >= search.Bounds.X || search.Bounds.Right() >= detail.Bounds.X {
		t.Fatalf("group, entry, and detail panes did not sit side by side: %v %v %v", groupAction.Bounds, search.Bounds, detail.Bounds)
	}
	if dir := os.Getenv("VIVA_PREVIEW_DIR"); dir != "" {
		check(s.Screenshot(filepath.Join(dir, "password-vault-maximized.png")))
	}

	click("button:多选")
	selectAll := func() { click("button:全选当前结果"); click("button:批量操作") }
	selectAll()
	click("menuitem:移到分组…")
	click("combobox:目标分组")
	click("option:演示分组")
	click("button:确认移动")
	for _, entry := range v.store.data.Entries {
		if entry.Group != destination {
			t.Fatal("batch move did not persist the chosen group")
		}
	}
	selectAll()
	click("menuitem:批量收藏")
	for _, entry := range v.store.data.Entries {
		if !entry.Favorite {
			t.Fatal("batch favorite did not update the selected entries")
		}
	}
	selectAll()
	click("menuitem:移除分组")
	for _, entry := range v.store.data.Entries {
		if entry.Group != passwordVaultNoGroup || !entry.Favorite {
			t.Fatal("removing the group should keep entries and their favorite status")
		}
	}
	selectAll()
	click("menuitem:批量取消收藏")
	for _, entry := range v.store.data.Entries {
		if entry.Favorite {
			t.Fatal("batch unfavorite did not update the selected entries")
		}
	}
	click("button:还原面板大小")
	if _, err := s.Locate("button:新建分组"); err == nil {
		t.Fatal("restoring the panel did not return to the compact layout")
	}
}

func TestPasswordVaultManyGroupsInSidebar(t *testing.T) {
	m := newEditorApp()
	m.dataDirectory = t.TempDir()
	m.openPasswordVault()
	v := m.passwordVault
	v.password.SetText(testVaultMaster)
	v.confirmation.SetText(testVaultMaster)
	m.submitPasswordVault()
	if v.store == nil {
		t.Fatal(v.problem)
	}
	data := v.store.data.clone()
	for index := 2; index <= 36; index++ {
		data.Groups = append(data.Groups, passwordGroup{ID: index, Name: fmt.Sprintf("演示分组 %02d", index)})
	}
	data.Groups = append(data.Groups, passwordGroup{ID: 37, Parent: 35, Name: "只读账号"}, passwordGroup{ID: 38, Parent: 36, Name: "只读账号"})
	data.Next = 48
	for index := 39; index <= data.Next; index++ {
		data.Entries = append(data.Entries, passwordEntry{
			ID: index, Group: 38, Name: fmt.Sprintf("示例凭据 %02d", index-38),
			Kind: vaultLogin, Account: "demo-user", Secret: "fake-test-password",
		})
	}
	if !m.savePasswordData(data) {
		t.Fatal(v.problem)
	}
	v.closedGroups[35], v.closedGroups[36] = true, true

	s := openTestSession(t, m)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	click := func(label string) {
		t.Helper()
		check(s.ClickLabel(label))
		check(s.Frame())
	}
	check(s.Resize(900, 540))
	check(s.Frame())
	before := v.resultList.GetList().Scroll.Viewport
	first, last := v.resultList.Visible()
	if last-first < 4 {
		t.Fatalf("only %d credential rows fit before opening the group picker", last-first+1)
	}
	click("button:所有分组")
	if after := v.resultList.GetList().Scroll.Viewport; !v.groupsOpen || after != before {
		t.Fatalf("opening the group picker changed the entry viewport from %.1f to %.1f", before, after)
	}
	if v.groupTree.Scroll == nil || v.groupTree.Scroll.Max() <= 0 {
		t.Fatal("the many-group popover was not independently scrollable")
	}
	if output := os.Getenv("VIVA_PREVIEW_DIR"); output != "" {
		check(s.Screenshot(filepath.Join(output, "password-vault-many-groups.png")))
	}
	topGroup, err := s.Locate("全部条目")
	check(err)
	check(s.Scroll(gfx.ScrollEvent{X: topGroup.Bounds.X + 12, Y: topGroup.Bounds.Y + 8, DeltaY: 800, Precise: true}))
	check(s.Frame())
	if v.groupTree.Scroll.Offset <= 0 || v.resultList.GetList().Scroll.Offset != 0 {
		t.Fatalf("scrolling the group picker moved groups %.1f and entries %.1f", v.groupTree.Scroll.Offset, v.resultList.GetList().Scroll.Offset)
	}
	check(s.Keys("escape"))
	check(s.Frame())
	if v.groupsOpen || v.group != passwordVaultAllGroups {
		t.Fatal("dismissing the group picker changed the active group")
	}

	click("button:所有分组")
	check(s.Type("无匹配的演示名称"))
	check(s.Frame())
	if !s.HasText("没有匹配的分组。") {
		t.Fatal("an unmatched group search did not show the empty state")
	}
	check(s.Keys("escape"))
	click("button:所有分组")
	check(s.Type("36 / 只读"))
	check(s.Frame())
	path := "演示分组 36 / 只读账号"
	if s.HasText("演示分组 35 / 只读账号") {
		t.Fatal("group search returned the identical name from another parent")
	}
	if output := os.Getenv("VIVA_PREVIEW_DIR"); output != "" {
		check(s.Screenshot(filepath.Join(output, "password-vault-group-search.png")))
	}
	click(path)
	if v.groupsOpen || v.group != 38 || v.groupSearch.Text() != "" {
		t.Fatal("selecting the search result did not switch groups and dismiss the picker")
	}
	click("button:示例凭据 01 · demo-user")
	if !v.detailOpen || s.HasText("fake-test-password") {
		t.Fatal("the credential did not open with its password masked")
	}
	click("button:显示密码")
	if !s.HasText("fake-test-password") {
		t.Fatal("the credential password could not be revealed")
	}
	click("button:返回条目列表")
	if _, err := s.Locate("button:只读账号"); err != nil || v.groupsOpen {
		t.Fatal("returning from the credential did not preserve the active group", err)
	}
}

func TestPasswordVaultPlaintextExportFormats(t *testing.T) {
	m := newEditorApp()
	m.dataDirectory = t.TempDir()
	m.openPasswordVault()
	v := m.passwordVault
	v.password.SetText(testVaultMaster)
	v.confirmation.SetText(testVaultMaster)
	m.submitPasswordVault()
	if v.store == nil {
		t.Fatal(v.problem)
	}
	entry := passwordEntry{ID: 2, Group: 1, Name: "演示,名称", Site: "https://example.test", Kind: vaultLogin,
		Account: "sample-user", Secret: "Example,pass!", Note: "first line\nsecond line",
		Tags: []string{"demo"}, Fields: []passwordCustomField{{"参考", "sample"}}}
	data := v.store.data.clone()
	data.Next = entry.ID
	data.Entries = []passwordEntry{entry}
	if !m.savePasswordData(data) {
		t.Fatal(v.problem)
	}
	s := openTestSession(t, m)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	click := func(label string) { t.Helper(); check(s.ClickLabel(label)) }
	for _, format := range []passwordExportFormat{passwordExportCSV, passwordExportTSV, passwordExportJSON} {
		click("button:密码本设置")
		click("button:导出密码…")
		if v.dialog.exportFormat != passwordExportEncrypted {
			t.Fatal("encrypted backup is no longer the default")
		}
		click("combobox:文件格式")
		click("option:" + format.label())
		path := filepath.Join(t.TempDir(), "portable-passwords")
		check(s.Driver().QueueSaveFile(path, nil))
		click("button:导出文件…")
		if v.dialog != nil {
			t.Fatal(v.dialog.problem)
		}
		output, err := os.ReadFile(path + "." + string(format))
		check(err)
		if format == passwordExportJSON {
			var decoded struct {
				Groups  []passwordGroup
				Entries []passwordEntry
			}
			check(json.Unmarshal(output, &decoded))
			if len(decoded.Groups) != 1 || len(decoded.Entries) != 1 || len(decoded.Entries[0].Fields) != 1 ||
				decoded.Entries[0].Fields[0] != entry.Fields[0] || decoded.Entries[0].Secret != entry.Secret {
				t.Fatal("JSON export lost structured entry data")
			}
			continue
		}
		reader := csv.NewReader(bytes.NewReader(output))
		if format == passwordExportTSV {
			reader.Comma = '\t'
		}
		rows, err := reader.ReadAll()
		check(err)
		if len(rows) != 2 || rows[1][0] != entry.Name || rows[1][3] != entry.Secret || rows[1][4] != entry.Note {
			t.Fatal("delimited export did not preserve quoted fields or line breaks")
		}
	}
}

func TestPasswordVaultMarkdownWithoutHeadersAndFencedCredentials(t *testing.T) {
	input := strings.Join([]string{
		"| Directory Login | — | `directory-demo` | `Sample@2026` |",
		"| ---- | ---- | ---- | ---- |",
		"| Project Hosting | [Open](https://git.example.test/) | LDAP 账号 | LDAP 密码 |",
		"| Team Mail | [Sign in](https://mail.example.test/sign-in) | `team@example.test` | `SampleMail8` |",
		"",
		"##### Demo Studio", "```", "studio@example.test ", "SampleStudio@1", "```",
		"",
		"##### Demo API", "~~~text", "api@example.test", "lettersOnly", "~~~",
		"",
		"##### Personal Mail", "```", "reader@example.test", "sample.2026", "```",
	}, "\r\n")
	rows := detectPasswordEntries(input)
	if len(rows) != 6 {
		t.Fatalf("recognized %d rows, want 6", len(rows))
	}
	want := []struct{ name, site, account, secret, source string }{
		{"Directory Login", "", "directory-demo", "Sample@2026", passwordMarkdownTableSource},
		{"Project Hosting", "https://git.example.test/", "", "", passwordMarkdownTableSource},
		{"Team Mail", "https://mail.example.test/sign-in", "team@example.test", "SampleMail8", passwordMarkdownTableSource},
		{"Demo Studio", "", "studio@example.test", "SampleStudio@1", "Markdown 代码块"},
		{"Demo API", "", "api@example.test", "lettersOnly", "Markdown 代码块"},
		{"Personal Mail", "", "reader@example.test", "sample.2026", "Markdown 代码块"},
	}
	for index, expected := range want {
		row := rows[index]
		entry := row.entry
		if entry.Name != expected.name || entry.Site != expected.site || entry.Account != expected.account ||
			entry.Secret != expected.secret || row.source != expected.source {
			t.Fatalf("columns or section assignment did not match for row %d", index+1)
		}
		if index == 1 {
			if validatePasswordEntry(entry) == nil || !strings.Contains(entry.Note, "LDAP 账号") || !strings.Contains(entry.Note, "LDAP 密码") {
				t.Fatal("the reference must stay visible as a draft pending real credentials")
			}
		} else if err := validatePasswordEntry(entry); err != nil {
			t.Fatalf("valid row %d was rejected: %v", index+1, err)
		}
	}
}

func TestPasswordVaultMarkdownDoesNotPairUnstructuredCode(t *testing.T) {
	input := strings.Join([]string{
		"```", "unlabeled@example.test", "SampleA2026", "```",
		"### Shell sample", "```sh", "shell@example.test", "SampleB2026", "```",
		"### Unclosed sample", "```", "unclosed@example.test", "SampleC2026",
	}, "\n")
	if rows := detectPasswordEntries(input); len(rows) != 0 {
		t.Fatalf("unstructured code produced %d credential rows", len(rows))
	}
}

func TestPasswordVaultPlainTextConnectionLayouts(t *testing.T) {
	lines := []string{
		"https://portal.example.test/",
		"demo.user",
		"Example@2026",
		"",
		"https://mail.example.test/sign-in",
		"请用企业邮箱登录",
		"reader@example.test",
		"Mail8Example",
		"",
		"https://primary.example.test/",
		"https://alternate.example.test/",
		"01234567890",
		"012345",
		"",
		"示例服务 https://compact.example.test/admin shortuser sample#key",
		"https://next.example.test/",
		"other.user",
		"next.example2026",
		"",
		"演示库地址：jdbc:mysql://db.example.test:3306/inventory账号密码：demo_reader/Read!123",
		"示例堡垒机",
		"jump.example.test",
		"60022",
		"jump_reader",
		"Check.2026",
		"",
		"演示数据库",
		"192.0.2.35:3306",
		"账号：account_one",
		"密码：example-pass1",
		"账号：account_two",
		"密码：example-pass2",
		"",
		"业务环境",
		"db.example.test",
		"应用服务 billing_user/Example!3",
		"后台管理 portal_user/Example!4",
		"",
		"服务 https://review.example.test/",
		"登录用户名 reviewer@example.test",
		"登录密码 Candidate1!  Candidate2!",
	}
	input := strings.Join(lines, "\r\n")
	rows := detectPasswordEntries(input)
	want := []struct {
		site, account, secret string
	}{
		{"https://portal.example.test/", "demo.user", "Example@2026"},
		{"https://mail.example.test/sign-in", "reader@example.test", "Mail8Example"},
		{"https://primary.example.test/", "01234567890", "012345"},
		{"https://compact.example.test/admin", "shortuser", "sample#key"},
		{"https://next.example.test/", "other.user", "next.example2026"},
		{"jdbc:mysql://db.example.test:3306/inventory", "demo_reader", "Read!123"},
		{"jump.example.test:60022", "jump_reader", "Check.2026"},
		{"192.0.2.35:3306", "account_one", "example-pass1"},
		{"192.0.2.35:3306", "account_two", "example-pass2"},
		{"db.example.test", "billing_user", "Example!3"},
		{"db.example.test", "portal_user", "Example!4"},
		{"https://review.example.test/", "reviewer@example.test", ""},
	}
	if len(rows) != len(want) {
		for i, row := range rows {
			t.Logf("synthetic row %d: %s %s", i+1, row.entry.Site, row.entry.Account)
		}
		t.Fatalf("recognized %d rows, want %d", len(rows), len(want))
	}
	for i, expected := range want {
		entry := rows[i].entry
		if entry.Site != expected.site || entry.Account != expected.account || entry.Secret != expected.secret {
			t.Fatalf("row %d did not preserve the correct fields: %#v", i+1, entry)
		}
	}
	if len(rows[2].entry.Fields) != 1 || rows[2].entry.Fields[0].Value != "https://alternate.example.test/" ||
		rows[9].entry.Name != "应用服务" || validatePasswordEntry(rows[11].entry) == nil {
		t.Fatal("address aliases, named rows or ambiguous secret review were lost")
	}
}

func TestPasswordVaultPlainTextAvoidsUnrelatedLines(t *testing.T) {
	for _, input := range []string{
		"https://docs.example.test/guide\n\nbuild-worker\nBuild2026",
		"https://docs.example.test/guide\nMonday\nCompleted",
		"https://docs.example.test/guide\n部署说明：\n请检查日志和状态",
		"https://docs.example.test/guide\nalice\n198.51.100.1",
		"日志摘要\nworker_01\nBuild2026",
		"https://docs.example.test/guide\nhttps://portal.example.test/\n",
		"ftp://files.example.test/a\nworker\nPass2026!",
	} {
		if rows := detectPasswordEntries(input); len(rows) != 0 {
			t.Fatalf("non-credential text was interpreted as %d credential rows", len(rows))
		}
	}
}

func TestPasswordVaultBatchDeleteAndPurge(t *testing.T) {
	m := newEditorApp()
	m.dataDirectory = t.TempDir()
	m.openPasswordVault()
	v := m.passwordVault
	v.password.SetText(testVaultMaster)
	v.confirmation.SetText(testVaultMaster)
	m.submitPasswordVault()
	if v.store == nil {
		t.Fatal(v.problem)
	}
	data := v.store.data.clone()
	data.Next = 4
	data.Entries = []passwordEntry{
		{ID: 2, Group: 1, Kind: vaultLogin, Name: "演示甲", Site: "https://one.example.test/credential-check", Account: "sample-batch-a", Secret: "ExampleVault-a!"},
		{ID: 3, Group: 1, Kind: vaultLogin, Name: "演示乙", Site: "https://two.example.test/", Account: "sample-batch-b", Secret: "ExampleVault-b!"},
		{ID: 4, Group: 1, Kind: vaultLogin, Name: "保留项", Account: "sample-keep", Secret: "ExampleVault-keep!"},
	}
	first, second, third := data.Entries[0], data.Entries[1], data.Entries[2]
	old := first
	old.Secret = "ExampleVault-old-a!"
	data.rememberPassword(old, first)
	old = second
	old.Secret = "ExampleVault-old-b!"
	data.rememberPassword(old, second)
	old = third
	old.Secret = "ExampleVault-old-keep!"
	data.rememberPassword(old, third)
	if !m.savePasswordData(data) {
		t.Fatal(v.problem)
	}
	s := openTestSession(t, m)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(s.ClickLabel("搜索密码本"))
	check(s.Type("演示"))
	check(s.ClickLabel("button:多选"))
	check(s.ClickLabel("button:全选当前结果"))
	check(s.ClickLabel("button:批量删除"))
	check(s.ClickLabel("button:取消"))
	if len(v.store.data.Entries) != 3 || len(v.checked) != 2 {
		t.Fatal("cancel changed the selected entries")
	}
	check(s.ClickLabel("button:批量删除"))
	check(s.ClickLabel("button:确认删除"))
	if len(v.store.data.Entries) != 1 || v.store.data.Entries[0].ID != third.ID || len(v.store.data.Deleted) != 2 {
		t.Fatal("batch deletion did not preserve unselected results")
	}
	check(s.ClickLabel("button:最近删除"))
	check(s.ClickLabel("button:彻底删除"))
	check(s.ClickLabel("button:取消"))
	if v.dialog == nil || v.dialog.mode != "trash" || len(v.store.data.Deleted) != 2 {
		t.Fatal("cancel on permanent deletion discarded the trash view or data")
	}
	check(s.ClickLabel("button:彻底删除"))
	check(s.ClickLabel("button:确认彻底删除"))
	if len(v.store.data.Deleted) != 1 || len(v.store.data.History) != 2 {
		t.Fatal("permanent deletion did not remove exactly one item with its revision")
	}
	check(s.ClickLabel("button:清空最近删除"))
	check(s.ClickLabel("button:确认清空"))
	if len(v.store.data.Deleted) != 0 || len(v.store.data.History) != 1 || v.store.data.History[0].EntryID != third.ID {
		t.Fatal("purge did not preserve the active entry's history")
	}
	encoded, err := os.ReadFile(passwordVaultPath(m.dataDirectory))
	check(err)
	session, err := json.Marshal(m.snapshotSession())
	check(err)
	for _, item := range []passwordEntry{first, second, third} {
		for _, needle := range []string{item.Site, item.Account, item.Secret} {
			if needle != "" && (bytes.Contains(encoded, []byte(needle)) || bytes.Contains(session, []byte(needle))) {
				t.Fatal("vault field appeared in plaintext in the vault file or document session")
			}
		}
	}
	reopened, err := unlockPasswordVault(encoded, testVaultMaster)
	check(err)
	defer reopened.clear()
	if len(reopened.data.Deleted) != 0 || len(reopened.data.Entries) != 1 || len(reopened.data.History) != 1 {
		t.Fatal("password vault did not persist the purge")
	}
}

package editor

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"
)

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

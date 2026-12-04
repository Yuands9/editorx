package editor

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

func TestPasswordVaultProtectedSelectionAndDuplicateReview(t *testing.T) {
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
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	s := openTestSession(t, m)
	restore := "Demo\nhttps://example.test/login\n账号：demo-account 密码：example-first-pass"
	m.openPasswordImport(restore)
	check(s.Frame())
	check(s.ClickLabel("button:保存 1 条"))
	original := v.store.data.Entries[0]
	m.openPasswordEntry(original)
	check(s.Frame())
	check(s.ClickLabel("密码"))
	press := func(key rune) {
		t.Helper()
		handled, err := s.Driver().ShortcutChord(testPrimary, key)
		check(err)
		if !handled {
			t.Fatalf("Ctrl+%c did not reach the focused input", key)
		}
	}
	press('a')
	if selection := v.dialog.secret.GetEditor().Selection(); selection.Start != 0 ||
		selection.End != v.dialog.secret.GetEditor().RuneCount() {
		t.Fatal("Ctrl+A did not select the masked field")
	}
	s.Driver().SetClipboard("unchanged")
	press('c')
	press('x')
	if s.Driver().Clipboard() != "unchanged" || v.dialog.secret.Text() != original.Secret {
		t.Fatal("masked field exposed or removed its contents")
	}

	check(s.ClickLabel("button:显示密码"))
	check(s.ClickLabel("密码"))
	v.dialog.secret.Select(0, 7)
	check(s.Frame())
	press('c')
	if s.Driver().Clipboard() != "example" || v.clipboardCleanup == nil {
		t.Fatal("revealed field copy did not enter the password clipboard path")
	}
	press('x')
	if v.dialog.secret.Text() != strings.TrimPrefix(original.Secret, "example") || s.Driver().Clipboard() != "example" {
		t.Fatal("cut did not copy and remove the selected text")
	}
	press('v')
	if v.dialog.secret.Text() != original.Secret {
		t.Fatal("paste did not restore the cut text")
	}
	check(s.ClickLabel("button:取消"))
	m.openPasswordImport(strings.ReplaceAll(restore, "example-first-pass", "example-second-pass"))
	check(s.Frame())
	d := v.dialog
	if len(d.importRows) != 1 || d.importRows[0].existingID != original.ID || d.importRows[0].willImport() {
		t.Fatal("matched login was not skipped by default")
	}
	m.savePasswordImport(false)
	if len(v.store.data.Entries) != 1 || v.store.data.Entries[0].Secret != original.Secret {
		t.Fatal("default import changed an existing credential")
	}
	d.importRows[0].decision = "更新已有"
	m.savePasswordImport(false)
	if len(v.store.data.Entries) != 1 || v.store.data.Entries[0].ID != original.ID ||
		v.store.data.Entries[0].Secret != "example-second-pass" || len(v.store.data.History) != 1 {
		t.Fatal("explicit update did not preserve identity and history")
	}
	m.restorePasswordRevision(v.store.data.History[0])
	if v.store.data.Entries[0].Secret != original.Secret {
		t.Fatal("old password did not restore")
	}
	m.confirmPasswordDelete(passwordDeleteEntryMode, original.ID)
	m.deletePasswordEntry()
	if len(v.store.data.Deleted) != 1 || len(v.store.data.Entries) != 0 {
		t.Fatal("delete did not move the entry into recovery")
	}
	m.openPasswordReview("trash", 0)
	check(s.Frame())
	check(s.ClickLabel("button:恢复条目"))
	if len(v.store.data.Deleted) != 0 || len(v.store.data.Entries) != 1 || v.store.data.Entries[0].ID != original.ID {
		t.Fatal("trashing and restoring did not preserve the entry")
	}
	encoded, err := os.ReadFile(passwordVaultPath(m.dataDirectory))
	check(err)
	if bytes.Contains(encoded, []byte(original.Secret)) {
		t.Fatal("credential history was visible in the encrypted file")
	}
	reloaded, err := unlockPasswordVault(encoded, testVaultMaster)
	check(err)
	defer reloaded.clear()
	if len(reloaded.data.History) < 2 {
		t.Fatal("history was not durable")
	}
	csv := filepath.Join(t.TempDir(), "example.csv")
	check(os.WriteFile(csv, []byte("name,login_uri,login_username,login_password,商户号\nCSV example,https://example.test/login,another-account,another-example-pass,00123\n"), 0600))
	m.openPasswordImport("")
	check(s.Frame())
	check(s.Driver().QueueOpenFiles([]string{csv}, nil))
	check(s.ClickLabel("button:打开 CSV…"))
	if !s.HasText("CSV 列映射") || v.dialog.csv == nil || len(v.dialog.importRows) != 1 || !v.dialog.importRows[0].willImport() {
		t.Fatal("CSV file picker did not map the row or kept a different account out")
	}
	check(s.ClickLabel("button:保存 1 条"))
	imported := v.store.data.Entries[0]
	if len(v.store.data.Entries) != 2 || !slices.Equal(imported.Fields, []passwordCustomField{{"商户号", "00123"}}) {
		t.Fatal("CSV import did not save its mapped custom field")
	}
	check(s.ClickLabel("button:完成"))
	v.selectSaved(imported)
	check(s.Frame())
	check(s.ClickLabel("button:复制商户号"))
	if s.Driver().Clipboard() != "00123" || v.clipboardCleanup == nil {
		t.Fatal("copying a mapped field did not use the protected clipboard")
	}
}

func TestPasswordVaultAutomaticTitle(t *testing.T) {
	m := newEditorApp()
	m.menuLanguage, m.dataDirectory = menuChinese, t.TempDir()
	m.openPasswordVault()
	v := m.passwordVault
	v.password.SetText(testVaultMaster)
	v.confirmation.SetText(testVaultMaster)
	m.submitPasswordVault()
	if v.store == nil {
		t.Fatal(v.problem)
	}
	s := openTestSession(t, m)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, test := range []struct {
		entry passwordEntry
		title string
	}{
		{passwordEntry{Kind: vaultLogin, Name: "  ", Site: "https://portal.example.test/login", Account: "operator", Secret: "example-pass"}, "portal.example.test"},
		{passwordEntry{Kind: vaultLogin, Account: "demo-user", Secret: "example-pass"}, "demo-user"},
		{passwordEntry{Kind: vaultLogin, Name: "自定义名称", Site: "https://portal.example.test", Account: "another", Secret: "example-pass"}, "自定义名称"},
		{passwordEntry{Kind: vaultNote, Note: "example note"}, "安全备注"},
		{passwordEntry{Kind: vaultKey, Secret: "example key"}, "密钥"},
	} {
		test.entry.Group = v.store.data.DefaultGroup
		nextID := v.store.data.Next + 1
		m.openPasswordEntry(test.entry)
		check(s.Frame())
		check(s.ClickLabel("button:保存条目"))
		if v.dialog != nil {
			t.Fatal("could not save entry:", v.dialog.problem)
		}
		want := test.title
		if test.entry.Kind != vaultLogin {
			want = fmt.Sprintf("%s %d", want, nextID)
		}
		entry, ok := v.store.data.entry(nextID)
		if !ok || entry.Name != want {
			t.Fatalf("entry title = %q, want %q", entry.Name, want)
		}
	}
	entry := v.store.data.Entries[0]
	m.openPasswordEntry(entry)
	v.dialog.name.SetText("")
	check(s.Frame())
	check(s.ClickLabel("button:保存条目"))
	if v.dialog == nil || v.dialog.problem == "" || v.store.data.Entries[0].Name != entry.Name {
		t.Fatal("an empty title was accepted when editing an existing entry")
	}
}

func TestPasswordVaultImportShowsRowValidation(t *testing.T) {
	m := newEditorApp()
	m.menuLanguage, m.dataDirectory = menuChinese, t.TempDir()
	m.openPasswordVault()
	v := m.passwordVault
	v.password.SetText(testVaultMaster)
	v.confirmation.SetText(testVaultMaster)
	m.submitPasswordVault()
	if v.store == nil {
		t.Fatal(v.problem)
	}
	s := openTestSession(t, m)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	expectSave := func(label string, disabled bool) {
		t.Helper()
		button, err := s.Locate("button:" + label)
		check(err)
		if button.Disabled != disabled {
			t.Fatalf("%s disabled = %t, want %t", label, button.Disabled, disabled)
		}
	}
	check(s.Resize(900, 560))
	m.openPasswordImport("| 名称 | 用户名 | 密码 |\n| --- | --- | --- |\n" +
		"| 待补密码 | demo-one | |\n| 待补用户名 | | demo-two-pass |\n| 完整条目 | demo-three | demo-three-pass |")
	check(s.Frame())
	for _, issue := range []string{"2 条无法保存", "第 1 条：请填写密码", "第 2 条：请填写用户名"} {
		if !s.HasText(issue) {
			t.Fatalf("import list did not show %q", issue)
		}
	}
	expectSave("保存 1 条", false)
	check(s.ClickLabel("checkbox:选择第 1 条"))
	expectSave("保存 2 条", true)
	check(s.ClickLabel("textfield:密码"))
	check(s.Type("demo-one-pass"))
	if s.HasText("第 1 条：请填写密码") || !s.HasText("第 2 条：请填写用户名") {
		t.Fatal("editing one row did not update the matching validation message")
	}
	expectSave("保存 2 条", false)
	check(s.ClickLabel("button:保存 2 条"))
	if v.dialog == nil || len(v.dialog.importRows) != 1 || v.dialog.importRows[0].number != 2 ||
		len(v.store.data.Entries) != 2 || v.store.data.Entries[0].Name != "待补密码" ||
		v.store.data.Entries[1].Name != "完整条目" {
		t.Fatal("saving did not keep the repaired row and the valid row")
	}
}

func TestPasswordVaultImportValidatesCombinedUpdates(t *testing.T) {
	data := newPasswordVaultData()
	data.Entries = []passwordEntry{{ID: 2, Group: 1, Kind: vaultLogin, Name: "demo", Account: "sample", Secret: "old"}}
	for i := range 11 {
		data.Entries[0].Fields = append(data.Entries[0].Fields, passwordCustomField{Name: fmt.Sprintf("field-%d", i), Value: "sample"})
	}
	d := passwordVaultDialog{group: 1}
	d.setPasswordImportRows([]passwordImportCandidate{
		{entry: passwordEntry{Kind: vaultLogin, Name: "demo", Account: "sample", Secret: "new-one", Fields: []passwordCustomField{{"candidate-one", "sample"}}}},
		{entry: passwordEntry{Kind: vaultLogin, Name: "demo", Account: "sample", Secret: "new-two", Fields: []passwordCustomField{{"candidate-two", "sample"}}}},
	})
	d.reviewPasswordImport(data)
	for i := range d.importRows {
		d.importRows[i].decision = "更新已有"
	}
	d.reviewPasswordImport(data)
	if first, second := d.importRows[0].issue, d.importRows[1].issue; first != nil || second == nil ||
		!strings.Contains(second.Error(), "12") {
		t.Fatalf("combined update validation = %v, %v", first, second)
	}
	d.importRows[0].included = false
	d.reviewPasswordImport(data)
	if d.importRows[1].issue != nil || len(data.Entries[0].Fields) != 11 {
		t.Fatal("deselecting the first row did not resolve the second row's validation")
	}
}

func TestPasswordVaultCSVAndHealth(t *testing.T) {
	table, err := readPasswordCSV("名称,登录账号,密码,商户号,说明\r\n样例,operator,example-pass,00042,\"说明,包含逗号\"\r\n")
	if err != nil {
		t.Fatal(err)
	}
	rows := table.candidates()
	if len(rows) != 1 || rows[0].entry.Account != "operator" || rows[0].entry.Note != "说明,包含逗号" ||
		!slices.Equal(rows[0].entry.Fields, []passwordCustomField{{"商户号", "00042"}}) {
		t.Fatal("CSV column mapping did not preserve quoted values and custom fields")
	}
	entry := rows[0].entry
	entry.ID = 1
	other := entry
	other.ID, other.Account = 2, "reviewer"
	weak := passwordEntry{ID: 3, Kind: vaultLogin, Secret: "123"}
	result := inspectPasswordHealth([]passwordEntry{entry, other, weak})
	if len(result) != 3 || !result[0].reused || !result[1].reused || result[2].reused || !result[2].weak {
		t.Fatal("vault health did not distinguish reused and weak passwords")
	}
	value, err := generatePassword(30, [4]bool{true, false, true, false})
	if err != nil || len(value) != 30 || !strings.ContainsAny(value, "23456789") ||
		strings.Trim(value, "ABCDEFGHJKLMNPQRSTUVWXYZ23456789") != "" {
		t.Fatal("generator did not enforce selected groups and length", err)
	}
}

func TestEditorConfigIndentationAndSave(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "docs")
	path := filepath.Join(dir, "intro.md")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		filepath.Join(root, ".editorconfig"): "root=true\n[*]\nindent_size=4\n[docs/**.{md,txt}]\nend_of_line=crlf\ninsert_final_newline=true\n",
		filepath.Join(dir, ".editorconfig"):  "[*.md]\nindent_style=space\nindent_size=2\ntrim_trailing_whitespace=true\n",
		path:                                 "First line\nsecond",
	}
	for file, value := range files {
		if err := os.WriteFile(file, []byte(value), 0600); err != nil {
			t.Fatal(err)
		}
	}
	m := newEditorApp()
	m.load(path)
	tab := m.active
	options, _ := tab.source.text.Code()
	if options.TabWidth != 2 || options.HardTabs || tab.modified() || tab.doc.eol != "LF" {
		t.Fatal("opening should apply indentation and leave existing file content intact")
	}
	tab.source.replace("First line  \nsecond")
	if !m.saveTextTab(tab, false) {
		t.Fatal("editorconfig save failed")
	}
	content, err := os.ReadFile(path)
	if err != nil || string(content) != "First line\r\nsecond\r\n" || tab.modified() {
		t.Fatalf("save normalization failed: %q, %v", content, err)
	}
}

func TestMarkdownStandardAndRelativeAnchors(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "index.md")
	linked := filepath.Join(root, "另一个文档.md")
	const source = "# 导航\n\n[本页](#release-notes) · [下一页](%E5%8F%A6%E4%B8%80%E4%B8%AA%E6%96%87%E6%A1%A3.md#start-here-1)\n\n## Release Notes\n"
	const target = "# Start Here\n\n正文\n\n## Start Here\n"
	for file, value := range map[string]string{path: source, linked: target} {
		if err := os.WriteFile(file, []byte(value), 0600); err != nil {
			t.Fatal(err)
		}
	}
	m := newEditorApp()
	m.load(path)
	m.active.markdownMode = "预览"
	s := openTestSession(t, m)
	clickLink := func(label string) {
		t.Helper()
		for _, hit := range s.Snapshot().Hits {
			if hit.Label == label && hit.Role == gfx.RoleLink {
				if err := s.Click(hit.Bounds.X+hit.Bounds.Width/2, hit.Bounds.Y+hit.Bounds.Height/2); err != nil {
					t.Fatal(err)
				}
				return
			}
		}
		t.Fatal("missing link", label)
	}
	clickLink("本页")
	if got := m.active.source.text.ByteOffset(m.active.source.text.Caret()); got != strings.Index(source, "## Release Notes") {
		t.Fatal("standard Markdown slug did not jump")
	}
	if err := s.Frame(); err != nil {
		t.Fatal(err)
	}
	clickLink("下一页")
	if tab := m.active; tab.doc.path != linked || tab.source.text.ByteOffset(tab.source.text.Caret()) != strings.Index(target, "## Start Here") {
		t.Fatal("relative link did not open the correct duplicate heading")
	}
}

func TestIDEHTTPResponseComparisonHistory(t *testing.T) {
	requests := make(chan int, 1)
	requests <- 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := <-requests + 1
		requests <- n
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, "{\"count\":%d}", n)
	}))
	defer server.Close()
	m := newIDEEditorApp()
	tab := m.addTab(document{saved: "GET " + server.URL}, "compare.http")
	s := openTestSession(t, m)
	for i := 1; i <= 2; i++ {
		if err := s.ClickLabel("button:运行当前请求"); err != nil {
			t.Fatal(err)
		}
		if err := s.WaitFor(func(app.Snapshot) bool { return len(tab.httpRequest.runs) == i }, 4*time.Second); err != nil {
			t.Fatal(err)
		}
	}
	state := &tab.httpRequest
	state.runIndex = 1
	state.compareResponse()
	if err := s.WaitFor(func(app.Snapshot) bool {
		return state.comparison != nil && state.comparison.job == nil
	}, 4*time.Second); err != nil {
		t.Fatal(err)
	}
	diff := state.comparison.diff.Snapshot.Result
	if diff.Stats.Added+diff.Stats.Removed == 0 || !s.HasText("历史响应") && !s.HasText("HTTP 响应对比") {
		t.Fatal("response modal did not show the JSON delta")
	}
}

func TestIDEMavenSelectedMethodStopsAtBreakpoint(t *testing.T) {
	settings := testJavaToolSettings(t)
	if settings.DebugBundle == "" || settings.ProjectJDK == "" {
		t.Skip("requires Java debugger and project JDK")
	}
	root := t.TempDir()
	source := filepath.Join(root, "src", "test", "java", "MethodFixture.java")
	if err := os.MkdirAll(filepath.Dir(source), 0700); err != nil {
		t.Fatal(err)
	}
	java := filepath.Join(settings.ProjectJDK, "bin", "java.exe")
	code := "public class MethodFixture {\n public static void main(String[] args) { selected(); }\n" +
		" static void selected() {\n  int count = 7;\n  System.out.println(count);\n }\n}\n"
	for path, contents := range map[string]string{
		source:                          code,
		filepath.Join(root, "pom.xml"):  "<project><modelVersion>4.0.0</modelVersion><groupId>demo</groupId><artifactId>fixture</artifactId><version>1</version></project>",
		filepath.Join(root, "mvnw.cmd"): fmt.Sprintf("@echo off\r\necho %%*\r\n\"%s\" -agentlib:jdwp=transport=dt_socket,server=y,suspend=y,address=127.0.0.1:0 -cp \"%%~dp0.\" MethodFixture\r\n", java),
	} {
		if err := os.WriteFile(path, []byte(contents), 0600); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, filepath.Join(settings.ProjectJDK, "bin", "javac.exe"), "-g", "-d", root, source)
	configureCustomTool(command)
	if out, err := command.CombinedOutput(); err != nil {
		t.Fatalf("compile Java fixture: %v %s", err, out)
	}
	m := newIDEEditorApp()
	m.dataDirectory = t.TempDir()
	m.ide.java.settings, m.ide.java.settingsRead = settings, true
	m.addProjects(root)
	m.load(source)
	s := openTestSession(t, m)
	debug := &m.ide.java.debug
	debug.breakpoints = map[string][]int{source: {5}}
	defer debug.stop()
	m.debugMavenTest(mavenTestCase{module: root, class: "MethodFixture", method: "selected", source: source})
	run := debug.spring
	if run == nil {
		t.Fatal(debug.status)
	}
	if err := s.WaitFor(func(app.Snapshot) bool {
		return debug.session != nil && len(debug.frames) > 0 && debug.frames[0].Line == 5
	}, 75*time.Second); err != nil {
		t.Fatalf("selected test did not reach the breakpoint: %v (%s)", err, debug.status)
	}
	output, _, _ := run.snapshot(0, 4096)
	if !strings.Contains(output, "-Dtest=MethodFixture#selected") || !strings.Contains(output, "-Dmaven.surefire.debug=") {
		t.Fatal("test invocation did not send method selection and fork-debug settings")
	}
	debug.stop()
	select {
	case <-run.debugFinished:
	case <-time.After(10 * time.Second):
		t.Fatal("debug build did not stop")
	}
}

func TestMavenSelectedTestDebugArguments(t *testing.T) {
	one := mavenTestCase{module: "module", class: "example.FixtureTest", method: "testA"}
	task, selection := one.invocation()
	if !one.mavenDebuggable() || task.target.tool != "Maven" || selection != "-Dtest=example.FixtureTest#testA" {
		t.Fatal("Maven debug selection did not address exactly one test method")
	}
	unit, integration := mavenTestDebugArguments(false), mavenTestDebugArguments(true)
	if len(unit) != 2 || !strings.HasPrefix(unit[1], "-Dmaven.surefire.debug=") ||
		!strings.HasPrefix(integration[1], "-Dmaven.failsafe.debug=") || !strings.HasSuffix(unit[1], "address=127.0.0.1:0") {
		t.Fatal("debug startup is not restricted to the selected Maven test JVM")
	}
}

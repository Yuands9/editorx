package editor

import (
	"net"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

const passwordImportLimit = 64 << 10
const passwordImportRows = 120
const passwordMarkdownTableSource = "Markdown 表格"

var (
	passwordNumberedLine = regexp.MustCompile("^[0-9]{1,3}\\s*(?:[、)）]\\s*|\\.(?:\\s+|$))")
	passwordLabel        = regexp.MustCompile("(?i)(^|[\\s　,，;；])(?:\\*\\*)?(登录账号|登录帐号|登录账户|用户登录名称|登录用户名|登录名称|数据库账号|数据库用户名|账号|帐号|账户|用户名|用户|username|account|user|登录密码|初始密码|密码|口令|password|passwd|pwd|pass)(?:\\*\\*)?(?:\\s*[:：=](?:\\*\\*)?\\s*|[ \\t]+)")
	passwordURLLabel     = regexp.MustCompile("(?i)^(?:网站|网址|链接|地址|登录地址|url)\\s*[:：]\\s*")
	passwordMarkdownLink = regexp.MustCompile("(?i)^\\[[^\\]]*\\]\\((https?://[^[:space:]]+)\\)$")
	passwordTableDivider = regexp.MustCompile("^:?-{3,}:?$")
)

func normalizePasswordSite(value string) string {
	value = passwordURLLabel.ReplaceAllString(strings.TrimSpace(value), "")
	if link := passwordMarkdownLink.FindStringSubmatch(value); link != nil {
		value = link[1]
	}
	value = strings.TrimPrefix(strings.TrimSuffix(value, ">"), "<")
	if value == "" || strings.IndexFunc(value, unicode.IsSpace) >= 0 {
		return ""
	}
	explicit := strings.HasPrefix(strings.ToLower(value), "https://") || strings.HasPrefix(strings.ToLower(value), "http://")
	if !explicit {
		value = "https://" + value
	}
	site, err := url.Parse(value)
	if err != nil || site.Hostname() == "" || site.User != nil || (!explicit && !strings.ContainsAny(site.Hostname(), ".:")) {
		return ""
	}
	if strings.ContainsAny(site.Hostname(), "\\|{}[]<>\"`;,=") {
		return ""
	}
	return value
}

func passwordImportField(value string) string {
	value = strings.ReplaceAll(strings.Join(strings.Fields(value), ""), "／", "/")
	value = strings.ToLower(strings.Trim(value, "*_`"))
	switch value {
	case "名称", "应用", "服务", "系统", "标题", "项目", "项目名称", "地区", "地区/项目", "项目/地区", "数据库", "平台", "name", "title":
		return "name"
	case "网址", "网站", "登录地址", "地址", "链接", "入口", "url", "site", "website", "login_uri", "login_url":
		return "site"
	case "账号", "帐号", "账户", "用户名", "用户", "数据库账号", "数据库用户名", "username", "account", "user":
		return "account"
	case "登录账号", "登录帐号", "登录账户", "登录用户名", "用户登录名称", "登录名称", "loginaccount", "loginusername", "login_username":
		return "loginAccount"
	case "商户号", "商户编号", "商户账号", "商户号/账号", "商户号/帐号", "商户号/账户", "merchantid":
		return "accountNote"
	case "密码", "登录密码", "初始密码", "口令", "password", "passwd", "pwd", "pass", "login_password":
		return "secret"
	case "密码/登录方式", "登录方式/密码":
		return "secret"
	case "备注", "说明", "备注信息", "用途", "note", "notes":
		return "note"
	}
	if strings.HasSuffix(value, "备注") {
		return "note"
	}
	return ""
}

type passwordImportColumn struct {
	field, label string
}

func passwordTableHeader(cells []string) []passwordImportColumn {
	columns := make([]passwordImportColumn, len(cells))
	hasIdentity, hasExplicitLogin, hasSecret := false, false, false
	for index, cell := range cells {
		field := passwordImportField(cell)
		columns[index] = passwordImportColumn{field: field, label: strings.Trim(cell, "*_` ")}
		switch field {
		case "account", "accountNote":
			hasIdentity = true
		case "loginAccount":
			hasIdentity, hasExplicitLogin = true, true
		case "secret":
			hasSecret = true
		}
	}
	if !hasSecret || !hasIdentity {
		return nil
	}
	// Keep a separate account column in notes when the login column is explicit.
	if hasExplicitLogin {
		for index := range columns {
			if columns[index].field == "account" {
				columns[index].field = "accountNote"
			}
		}
	}
	return columns
}

func passwordPositionalTableColumns(cells []string) []passwordImportColumn {
	if len(cells) != 4 {
		return nil
	}
	site, quoted := passwordImportCell(cells[1])
	if passwordPlainAddress(site) == "" &&
		(quoted || !passwordImportPlaceholder(site) || passwordPositionalAccount(cells[2]) == "" || passwordPositionalSecret(cells[3], false) == "") {
		return nil
	}
	return []passwordImportColumn{{"name", "名称"}, {"site", "网站"}, {"account", "账号"}, {"secret", "密码"}}
}

func passwordImportCell(value string) (string, bool) {
	value = strings.TrimSpace(value)
	if leading := len(value) - len(strings.TrimLeft(value, "`")); leading > 0 && len(value) > leading*2 && strings.HasSuffix(value, strings.Repeat("`", leading)) {
		return value[leading : len(value)-leading], true
	}
	return value, false
}

func passwordImportPlaceholder(value string) bool {
	switch strings.ToLower(value) {
	case "", "-", "—", "–", "－", "/", "暂无", "未提供", "待补充", "不适用", "n/a":
		return true
	}
	return false
}

func passwordImportReference(value string) bool {
	switch strings.ToLower(value) {
	case "同上", "同前", "见上文", "见备注", "ldap 账号", "ldap 密码", "扫码登录", "单点登录", "短信验证码", "邮箱验证码", "免密", "无密码":
		return true
	}
	return false
}

func passwordTableSeparator(cells []string, width int) bool {
	if width < 2 || len(cells) != width {
		return false
	}
	for _, cell := range cells {
		if !passwordTableDivider.MatchString(cell) {
			return false
		}
	}
	return true
}

func passwordTableCells(line string) []string {
	if !strings.Contains(line, "|") {
		return nil
	}
	line = strings.TrimPrefix(strings.TrimSuffix(line, "|"), "|")
	var cells []string
	var cell strings.Builder
	for index := 0; index < len(line); index++ {
		switch {
		case line[index] == '\\' && index+1 < len(line) && line[index+1] == '|':
			cell.WriteByte('|')
			index++
		case line[index] == '|':
			cells = append(cells, strings.TrimSpace(cell.String()))
			cell.Reset()
		default:
			cell.WriteByte(line[index])
		}
	}
	return append(cells, strings.TrimSpace(cell.String()))
}

type passwordImportIdentity struct {
	site, name, account string
}

func passwordIdentity(entry passwordEntry) passwordImportIdentity {
	key := passwordImportIdentity{account: strings.TrimSpace(entry.Account)}
	site, _ := url.Parse(normalizePasswordSite(entry.Site))
	prefix := ""
	if address := passwordDatabaseURL(entry.Site); address != nil {
		site, prefix = address, "jdbc:"
	}
	if site != nil && site.Hostname() != "" {
		host, port := strings.ToLower(strings.TrimSuffix(site.Hostname(), ".")), site.Port()
		if port == "443" && strings.EqualFold(site.Scheme, "https") || port == "80" && strings.EqualFold(site.Scheme, "http") {
			port = ""
		}
		site.Host = host
		if port != "" {
			site.Host = net.JoinHostPort(host, port)
		} else if strings.Contains(host, ":") {
			site.Host = "[" + host + "]"
		}
		site.Scheme = strings.ToLower(site.Scheme)
		if site.Path == "/" {
			site.Path = ""
		}
		key.site = prefix + site.String()
	} else {
		key.name = strings.ToLower(strings.TrimSpace(entry.Name))
	}
	return key
}

func (d *passwordVaultDialog) reviewPasswordImport(data passwordVaultData) {
	matches := make(map[passwordImportIdentity]int, len(data.Entries)+len(d.importRows))
	for _, entry := range data.Entries {
		if entry.Kind != vaultLogin {
			continue
		}
		key := passwordIdentity(entry)
		if _, exists := matches[key]; exists {
			matches[key] = 0 // Several existing entries require an explicit choice to keep both.
		} else {
			matches[key] = entry.ID
		}
	}
	updated := make(map[int]passwordEntry)
	for index := range d.importRows {
		row := &d.importRows[index]
		entry := row.entry(d.group)
		row.issue = validatePasswordEntry(entry)
		key := passwordIdentity(entry)
		existing, duplicate := matches[key]
		if row.conflict != key || row.existingID != existing || !duplicate {
			row.decision = "跳过"
		}
		row.conflict, row.existingID, row.duplicate = key, existing, duplicate
		if !row.willImport() || row.issue != nil {
			continue
		}
		if duplicate && row.decision == "更新已有" {
			prior, ok := updated[existing]
			if !ok {
				prior, _ = data.entry(existing)
			}
			next := mergePasswordImport(prior, entry)
			row.issue = validatePasswordEntry(next)
			if row.issue == nil {
				updated[existing] = next
			}
		} else if !duplicate && key.account != "" {
			matches[key] = 0
		}
	}
}

func mergePasswordImport(existing, entry passwordEntry) passwordEntry {
	existing.Secret = entry.Secret
	if existing.Note == "" {
		existing.Note = entry.Note
	}
	existing.Fields = slices.Clone(existing.Fields)
	for _, field := range entry.Fields {
		index := slices.IndexFunc(existing.Fields, func(prior passwordCustomField) bool { return strings.EqualFold(prior.Name, field.Name) })
		if index >= 0 {
			existing.Fields[index] = field
		} else {
			existing.Fields = append(existing.Fields, field)
		}
	}
	return existing
}

func (row *passwordImportDraft) willImport() bool {
	return row.included && row.canImport()
}

func (row *passwordImportDraft) canImport() bool {
	return !row.duplicate || row.decision == "保留两条" ||
		row.decision == "更新已有" && row.existingID > 0
}

type passwordImportCandidate struct {
	entry  passwordEntry
	source string
}

// Rows with missing fields remain drafts for review.
func detectPasswordEntries(input string) []passwordImportCandidate {
	if len(input) > passwordImportLimit || !utf8.ValidString(input) || strings.ContainsRune(input, 0) {
		return nil
	}
	var results []passwordImportCandidate
	var plain passwordEntry
	var columns []passwordImportColumn
	var section, fence string
	inTable := false
	add := func(entry passwordEntry, source string) {
		if len(results) > passwordImportRows {
			return
		}
		entry.Kind = vaultLogin
		entry.Site = passwordPlainAddress(entry.Site)
		if entry.Account == "" && entry.Secret == "" && (source != passwordMarkdownTableSource || entry.Site == "" || entry.Note == "") {
			return
		}
		if entry.Name == "" {
			entry.Name = section
			if entry.Name == "" {
				entry.Name = passwordConnectionName(entry.Site)
			}
			if entry.Name == "" {
				entry.Name = "未命名条目"
			}
		}
		results = append(results, passwordImportCandidate{entry, source})
	}
	addressUsed := false
	flush := func() {
		add(plain, "纯文本")
		plain, addressUsed = passwordEntry{}, false
	}
	flushCredentials := func() {
		add(plain, "纯文本")
		plain.Account, plain.Secret, plain.Note = "", "", ""
		addressUsed = true
	}
	lines := strings.Split(strings.TrimPrefix(input, "\ufeff"), "\n")
	for index := 0; index < len(lines) && len(results) <= passwordImportRows; index++ {
		line := strings.TrimSpace(lines[index])
		if marker := passwordMarkdownFence(line); marker != "" {
			flush()
			inTable = false
			if fence != "" {
				if line == marker && strings.HasPrefix(marker, fence) {
					fence = ""
				}
				continue
			}
			if section != "" {
				entry, end := passwordMarkdownCredentials(lines, index, marker)
				if end > index {
					add(entry, "Markdown 代码块")
					index = end
					continue
				}
			}
			fence = marker
			continue
		}
		if title := strings.TrimLeft(line, "#"); fence == "" && title != line && strings.HasPrefix(title, " ") {
			flush()
			inTable = false
			section = strings.TrimSpace(strings.TrimRight(title, "#"))
			if utf8.RuneCountInString(section) > 80 {
				section = ""
			}
			continue
		}
		if number := passwordNumberedLine.FindStringIndex(line); number != nil {
			flush()
			inTable = false
			line = line[number[1]:]
		}
		cells := passwordTableCells(line)
		if len(cells) >= 2 {
			if index+1 < len(lines) && passwordTableSeparator(passwordTableCells(strings.TrimSpace(lines[index+1])), len(cells)) {
				flush()
				columns = passwordTableHeader(cells)
				inTable = true
				index++
				if columns != nil {
					continue
				}
				// A pasted table can have its first data row in the header position.
				columns = passwordPositionalTableColumns(cells)
			}
			rowColumns := columns
			if !inTable {
				rowColumns = passwordPositionalTableColumns(cells)
			}
			if len(rowColumns) == len(cells) {
				flush()
				entry := passwordEntry{}
				for columnIndex, column := range rowColumns {
					setPasswordImportValue(&entry, column, cells[columnIndex])
				}
				add(entry, passwordMarkdownTableSource)
				continue
			}
			if inTable {
				continue
			}
			if strings.HasPrefix(line, "|") {
				continue
			}
		}
		inTable = false
		if line == "" {
			flush()
			continue
		}
		if strings.HasPrefix(line, ">") || line == "---" {
			flush()
			continue
		}
		line = strings.TrimPrefix(strings.TrimPrefix(line, "- "), "* ")
		if strings.HasPrefix(line, "[[") {
			continue
		}
		if marker := passwordTextPairMarker.FindStringIndex(line); marker != nil {
			if name, account, secret := passwordInlinePair(line[marker[1]:], true); account != "" {
				prefix := strings.TrimSpace(line[:marker[0]])
				entry := plain
				if addressName, address, _ := passwordReadAddress(prefix); address != "" {
					if plain.Account != "" || plain.Secret != "" {
						flush()
					}
					if plain.Site != "" && plain.Site != address {
						plain = passwordEntry{}
					}
					passwordSetAddress(&plain, addressName, address)
					entry = plain
				} else if name == "" {
					name = strings.Trim(prefix, " 	　:：")
				}
				if name != "" && utf8.RuneCountInString(name) <= 80 {
					entry.Name = name
				}
				entry.Account, entry.Secret = account, secret
				add(entry, "纯文本")
				addressUsed = true
				plain.Account, plain.Secret, plain.Note = "", "", ""
				continue
			}
		}
		if match := passwordTextPort.FindStringSubmatch(line); match != nil {
			passwordSetPort(&plain, match[1])
			continue
		}
		labels := passwordLabel.FindAllStringSubmatchIndex(line, -1)
		if len(labels) == 0 && plain.Site != "" && plain.Account == "" && plain.Secret == "" {
			entry := plain
			if name, account, secret := passwordInlinePair(line, false); account != "" && passwordPlainAddress(line) == "" {
				if name != "" && utf8.RuneCountInString(name) <= 80 {
					entry.Name = name
				}
				entry.Account, entry.Secret = account, secret
				add(entry, passwordLooseSource)
				addressUsed = true
				continue
			}
			if account, secret, port, consumed := passwordTextRecord(lines, index, plain.Site); consumed > 0 {
				passwordSetPort(&plain, port)
				entry = plain
				entry.Account, entry.Secret = account, secret
				add(entry, passwordLooseSource)
				addressUsed = true
				index += consumed - 1
				continue
			}
		}
		name, address, tail := "", "", ""
		if len(labels) == 0 || labels[0][0] > 0 {
			name, address, tail = passwordReadAddress(line)
		}
		if address != "" && (tail == "" || passwordLabel.MatchString(tail)) {
			if plain.Account != "" || plain.Secret != "" || addressUsed && plain.Site != address {
				flush()
			}
			passwordSetAddress(&plain, name, address)
			if tail == "" {
				continue
			}
			line = tail
			labels = passwordLabel.FindAllStringSubmatchIndex(line, -1)
		}
		if len(labels) > 0 {
			for labelIndex, label := range labels {
				name := line[label[4]:label[5]]
				field := passwordImportField(name)
				if (field == "account" || field == "loginAccount") && plain.Account != "" || field == "secret" && plain.Secret != "" {
					flushCredentials()
				}
				end := len(line)
				if labelIndex+1 < len(labels) {
					end = labels[labelIndex+1][0]
				}
				raw := line[label[1]:end]
				if field == "secret" && passwordSecretAlternatives(raw) {
					plain.Note = uiText("原文包含多个密码值，请核对")
					continue
				}
				setPasswordImportValue(&plain, passwordImportColumn{field: field, label: name}, raw)
			}
			continue
		}
		if address != "" && tail != "" {
			if _, account, secret := passwordInlinePair(tail, false); account != "" {
				if plain.Account != "" || plain.Secret != "" || addressUsed && plain.Site != address {
					flush()
				}
				passwordSetAddress(&plain, name, address)
				entry := plain
				entry.Account, entry.Secret = account, secret
				add(entry, passwordLooseSource)
				addressUsed = true
				continue
			}
		}
		if utf8.RuneCountInString(line) <= 80 && !strings.ContainsAny(line, ":：|") {
			if plain.Account != "" || plain.Secret != "" {
				flush()
			}
			if plain.Name == "" {
				plain.Name = strings.TrimLeft(line, "*- ")
			}
		}
	}
	flush()
	return results
}

func setPasswordImportValue(entry *passwordEntry, column passwordImportColumn, raw string) {
	value, quoted := passwordImportCell(raw)
	if !quoted && passwordImportPlaceholder(value) {
		return
	}
	field := column.field
	if !quoted && (field == "account" || field == "loginAccount" || field == "secret") && passwordImportReference(value) {
		field = "note"
	}
	switch field {
	case "name":
		entry.Name = value
	case "site":
		entry.Site = value
	case "account", "loginAccount":
		entry.Account = value
	case "secret":
		entry.Secret = value
	case "accountNote":
		entry.Fields = append(entry.Fields, passwordCustomField{column.label, value})
	case "note":
		if entry.Note != "" {
			entry.Note += "\n"
		}
		value = strings.NewReplacer("<br>", "\n", "<br/>", "\n", "<br />", "\n").Replace(value)
		entry.Note += column.label + "：" + value
	}
}

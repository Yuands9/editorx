package editor

import (
	"net"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

const passwordLooseSource = "按地址和顺序识别"

var (
	passwordTextAddressMarker = regexp.MustCompile("(?i)(?:连接地址|访问地址|登录地址|服务器地址|地址|网址|网站|跳板机|主机|IP|URL)(?:[ \t]*[:：=][ \t]*|[ \t]+)")
	passwordTextPairMarker    = regexp.MustCompile("(?:账号|帐号|账户|用户名)\\s*[/／]?\\s*密码(?:\\*\\*)?(?:[ \\t]*[:：=][ \\t]*|[ \\t]+)")
	passwordTextAccount       = regexp.MustCompile("^[a-zA-Z0-9_][a-zA-Z0-9_.@%+\\-]*$")
	passwordTextHost          = regexp.MustCompile("(?i)^[a-z0-9][a-z0-9-]*(?:\\.[a-z0-9][a-z0-9-]*)+(?::[0-9]{1,5})?(?:/[^\\s]*)?$")
	passwordTextPort          = regexp.MustCompile("(?i)^(?:端口|port|post)\\s*[:：=]?\\s*([0-9]{1,5})$")
	passwordTextFields        = regexp.MustCompile("\x60[^\x60]+?\x60|[^\\s　]+")
)

func passwordDatabaseURL(value string) *url.URL {
	raw, ok := strings.CutPrefix(value, "jdbc:")
	if !ok {
		return nil
	}
	address, err := url.Parse(raw)
	if err != nil || address.User != nil || address.Hostname() == "" {
		return nil
	}
	switch address.Scheme {
	case "mysql", "mariadb", "postgresql", "sqlserver", "oracle":
		return address
	}
	return nil
}

func passwordPlainAddress(value string) string {
	value, _ = passwordImportCell(value)
	if address := passwordDatabaseURL(value); address != nil {
		return value
	}
	lower := strings.ToLower(value)
	if strings.HasPrefix(lower, "https://") || strings.HasPrefix(lower, "http://") || passwordMarkdownLink.MatchString(value) {
		return normalizePasswordSite(value)
	}
	ip := value
	if host, port, err := net.SplitHostPort(value); err == nil {
		if !validPasswordPort(port) {
			return ""
		}
		ip = host
	}
	if net.ParseIP(strings.Trim(ip, "[]")) != nil {
		return value
	}
	if passwordTextHost.MatchString(value) {
		if strings.Contains(value, "/") {
			return normalizePasswordSite(value)
		}
		return value
	}
	return ""
}

func validPasswordPort(value string) bool {
	port, err := strconv.Atoi(value)
	return err == nil && port > 0 && port <= 65535
}

func passwordConnectionName(site string) string {
	if address := passwordDatabaseURL(site); address != nil {
		if database := strings.Trim(address.Path, "/"); database != "" {
			return database
		}
		return address.Hostname()
	}
	if address, err := url.Parse(normalizePasswordSite(site)); err == nil {
		return address.Hostname()
	}
	return ""
}

func passwordReadAddress(line string) (name, address, tail string) {
	if address = passwordPlainAddress(line); address != "" {
		return "", address, ""
	}
	if marker := passwordTextAddressMarker.FindStringIndex(line); marker != nil {
		name = strings.Trim(line[:marker[0]], " \t　:：,，;；")
		line = line[marker[1]:]
	}
	parts := passwordTextFields.FindAllStringIndex(line, -1)
	for i, part := range parts {
		value := line[part[0]:part[1]]
		if i > 0 && !strings.Contains(value, "://") {
			continue
		}
		if address = passwordPlainAddress(value); address != "" {
			if i > 0 {
				name = strings.TrimSpace(line[:part[0]])
			}
			return name, address, strings.TrimSpace(line[part[1]:])
		}
	}
	return "", "", ""
}

func passwordPositionalAccount(raw string) string {
	value, _ := passwordImportCell(raw)
	if len(value) > 512 || !passwordTextAccount.MatchString(value) || passwordImportReference(value) ||
		passwordImportField(value) != "" || net.ParseIP(value) != nil ||
		!strings.Contains(value, "@") && strings.Count(value, ".") > 1 && passwordTextHost.MatchString(value) {
		return ""
	}
	return value
}

func passwordPositionalSecret(raw string, explicit bool) string {
	value, quoted := passwordImportCell(raw)
	if passwordImportPlaceholder(value) || passwordImportReference(value) || len(value) > 4096 ||
		strings.Contains(value, "://") || passwordImportField(value) != "" {
		return ""
	}
	if quoted || explicit {
		return value
	}
	if passwordLabel.MatchString(value) || passwordTextPort.MatchString(value) {
		return ""
	}
	if utf8.RuneCountInString(value) < 4 || strings.IndexFunc(value, unicode.IsSpace) >= 0 {
		return ""
	}
	if strings.IndexFunc(value, func(r rune) bool { return r >= '0' && r <= '9' }) < 0 &&
		strings.IndexFunc(value, func(r rune) bool { return unicode.IsPunct(r) || unicode.IsSymbol(r) }) < 0 {
		return ""
	}
	// Keep prose and standalone IP addresses from becoming credentials.
	if net.ParseIP(value) != nil || !strings.ContainsAny(value, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789") {
		return ""
	}
	return value
}

func passwordInlinePair(line string, explicit bool) (name, account, secret string) {
	line = strings.TrimSpace(line)
	if accountEnd := strings.IndexByte(line, '/'); accountEnd > 0 {
		before, after := strings.TrimSpace(line[:accountEnd]), strings.TrimSpace(line[accountEnd+1:])
		if account, secret := passwordPositionalAccount(before), passwordPositionalSecret(after, explicit); account != "" && secret != "" {
			return "", account, secret
		}
	}
	parts := passwordTextFields.FindAllStringIndex(line, -1)
	if len(parts) == 0 {
		return "", "", ""
	}
	last := parts[len(parts)-1]
	value := line[last[0]:last[1]]
	if rawAccount, rawSecret, ok := strings.Cut(value, "/"); ok {
		if account, secret = passwordPositionalAccount(rawAccount), passwordPositionalSecret(rawSecret, explicit); account != "" && secret != "" {
			return strings.TrimSpace(line[:last[0]]), account, secret
		}
	}
	if len(parts) == 2 {
		account = passwordPositionalAccount(line[parts[0][0]:parts[0][1]])
		if secret = passwordPositionalSecret(value, explicit); account != "" && secret != "" {
			return "", account, secret
		}
	}
	return "", "", ""
}

func passwordSecretAlternatives(raw string) bool {
	value, quoted := passwordImportCell(raw)
	if quoted || !strings.Contains(value, "  ") && !strings.Contains(value, "	") {
		return false
	}
	fields := strings.Fields(value)
	return len(fields) > 1 && passwordPositionalSecret(fields[0], false) != "" &&
		passwordPositionalSecret(fields[1], false) != ""
}

func passwordSetAddress(entry *passwordEntry, name, address string) {
	if name != "" && utf8.RuneCountInString(name) <= 80 {
		entry.Name = name
	}
	if entry.Site == "" {
		entry.Site = address
		return
	}
	if entry.Site == address || len(entry.Fields) >= 12 {
		return
	}
	for _, field := range entry.Fields {
		if field.Value == address {
			return
		}
	}
	entry.Fields = append(entry.Fields, passwordCustomField{uiText("备用地址"), address})
}

func passwordSetPort(entry *passwordEntry, port string) {
	if !validPasswordPort(port) || entry.Site == "" || len(entry.Fields) >= 12 {
		return
	}
	if !strings.Contains(entry.Site, "://") {
		if _, _, err := net.SplitHostPort(entry.Site); err != nil {
			entry.Site = net.JoinHostPort(strings.Trim(entry.Site, "[]"), port)
			return
		}
	}
	for _, field := range entry.Fields {
		if field.Name == uiText("端口") && field.Value == port {
			return
		}
	}
	entry.Fields = append(entry.Fields, passwordCustomField{uiText("端口"), port})
}

func passwordMarkdownFence(line string) string {
	if line == "" || line[0] != '`' && line[0] != '~' {
		return ""
	}
	length := len(line) - len(strings.TrimLeft(line, line[:1]))
	if length < 3 {
		return ""
	}
	return line[:length]
}

func passwordMarkdownCredentials(lines []string, start int, fence string) (passwordEntry, int) {
	info := strings.ToLower(strings.TrimSpace(strings.TrimSpace(lines[start])[len(fence):]))
	switch info {
	case "", "text", "plaintext", "txt":
	default:
		return passwordEntry{}, start
	}
	var values [2]string
	count := 0
	for index := start + 1; index < len(lines); index++ {
		line := strings.TrimSpace(lines[index])
		if line == "" {
			continue
		}
		if marker := passwordMarkdownFence(line); line == marker && strings.HasPrefix(marker, fence) {
			if count != len(values) {
				break
			}
			account := passwordPositionalAccount(values[0])
			secret := passwordPositionalSecret(values[1], strings.Contains(account, "@"))
			if account != "" && secret != "" {
				return passwordEntry{Account: account, Secret: secret}, index
			}
			break
		}
		if count == len(values) {
			break
		}
		values[count] = line
		count++
	}
	return passwordEntry{}, start
}

func passwordTextRecord(lines []string, index int, address string) (account, secret, port string, consumed int) {
	if index+2 < len(lines) {
		value := strings.TrimSpace(lines[index])
		if !strings.HasPrefix(address, "http://") && !strings.HasPrefix(address, "https://") && validPasswordPort(value) {
			candidate := passwordPositionalAccount(strings.TrimSpace(lines[index+1]))
			if password := passwordPositionalSecret(strings.TrimSpace(lines[index+2]), false); candidate != "" && password != "" {
				return candidate, password, value, 3
			}
		}
	}
	if index+1 >= len(lines) {
		return "", "", "", 0
	}
	account = passwordPositionalAccount(strings.TrimSpace(lines[index]))
	if account == "" {
		return "", "", "", 0
	}
	secret = passwordPositionalSecret(strings.TrimSpace(lines[index+1]), false)
	if secret == "" {
		return "", "", "", 0
	}
	return account, secret, "", 2
}

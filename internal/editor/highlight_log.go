package editor

import (
	"regexp"
	"strings"
)

var logTimestamp = regexp.MustCompile(`^\d{4}-\d\d-\d\d[T ]\d\d:\d\d:\d\d(?:[.,]\d+)?(?:Z|[+-]\d\d:?\d\d)?`)
var logURL = regexp.MustCompile(`^` + syntaxURL)

// Log records can be painted out of order in large files. Each line is independent.
func (h *syntaxLine) log(line string) {
	at := skipSyntaxSpace(line, 0)
	for _, label := range [...]string{"Caused by:", "Suppressed:"} {
		if strings.HasPrefix(line[at:], label) {
			h.add(at, at+len(label)-1, h.alert)
			at += len(label)
			break
		}
	}
	var columns, parameters bool
	for at < len(line) {
		start := at
		tail := line[start:]
		character := line[at]
		switch {
		case strings.HasPrefix(tail, "==>"), strings.HasPrefix(tail, "<=="):
			h.add(at, at+3, h.punctuation)
			at = skipSyntaxSpace(line, at+3)
			// Only treat these labels as structured output after a MyBatis marker.
			if end := logWordEnd(line, at); end < len(line) && line[end] == ':' {
				label := line[at:end]
				switch label {
				case "Preparing", "Executing", "Parameters", "Columns", "Row", "Total", "Updates":
					h.add(at, end, h.key)
					at = skipSyntaxSpace(line, end+1)
					if label == "Preparing" || label == "Executing" {
						h.scanSegment("SQL", line[at:], configLexState{}, at)
						return
					}
					columns, parameters = label == "Columns", label == "Parameters"
				}
			}
			continue
		case (character == '"' || character == '\'') && (at == 0 || line[at-1] != '\\' && !logLetter(line[at-1])):
			if end, closed := assignmentQuoteEnd(line, at+1, character, 1); closed {
				h.add(at, end, h.value)
				at = end
				continue
			}
		case character == '<':
			tag := at + 1
			if tag < len(line) && line[tag] == '/' {
				tag++
			}
			if tag < len(line) && logLetter(line[tag]) {
				at = logWordEnd(line, tag)
				h.add(start, at, h.key)
				continue
			}
		case character == '@':
			at = logWordEnd(line, at+1)
			if logHex(line[start+1 : at]) {
				h.add(start+1, at, h.metadata)
			}
			continue
		case character == 'h' && (strings.HasPrefix(tail, "https://") || strings.HasPrefix(tail, "http://")):
			if link := logURL.FindString(tail); link != "" {
				h.add(at, at+len(strings.TrimRight(link, ".,!?;")), h.call)
				at += len(link)
				continue
			}
		}
		if !logLetter(character) && !logDigit(character) &&
			!((character == '-' || character == '+') && len(tail) > 1 && logDigit(tail[1])) {
			at++
			continue
		}
		if logDigit(character) && len(tail) >= 19 && tail[4] == '-' && tail[7] == '-' {
			if timestamp := logTimestamp.FindString(tail); timestamp != "" {
				at += len(timestamp)
				h.add(start, at, h.metadata)
				continue
			}
		}
		at = logWordEnd(line, start+1)
		end := start + len(strings.TrimRight(line[start:at], "."))
		word := line[start:end]
		after := line[end:]
		switch {
		case strings.HasPrefix(after, "=") && !strings.HasPrefix(after, "=="):
			h.add(start, end, h.key)
		case columns:
			h.add(start, end, h.key)
		case parameters && start > 0 && line[start-1] == '(' && strings.HasPrefix(after, ")") && logLetter(character):
			h.add(start, end, h.symbol)
		default:
			switch word {
			case "FATAL", "ERROR", "CRITICAL":
				h.add(start, end, h.alert)
			case "WARN", "WARNING":
				h.add(start, end, h.warning)
			case "INFO", "NOTICE":
				h.add(start, end, h.symbol)
			case "DEBUG", "TRACE":
				h.add(start, end, h.metadata)
			case "null", "true", "false":
				h.add(start, end, h.literal)
			case "GET", "POST", "PUT", "DELETE", "PATCH", "HEAD", "OPTIONS", "SELECT", "INSERT", "UPDATE":
				h.add(start, end, h.keyword)
			case "JDBC", "SqlSession":
				h.add(start, end, h.symbol)
			default:
				switch {
				case strings.HasSuffix(word, "Exception"), strings.HasSuffix(word, "Error"):
					h.add(start, end, h.alert)
				case logIdentifier(word), strings.Count(word, ".") >= 2:
					h.add(start, end, h.metadata)
				case logNumber(word):
					h.add(start, end, h.number)
				}
			}
		}
	}
}

func logIdentifier(word string) bool {
	if len(word) == 36 && word[8] == '-' && word[13] == '-' && word[18] == '-' && word[23] == '-' {
		return logHex(word[:8]) && logHex(word[9:13]) && logHex(word[14:18]) &&
			logHex(word[19:23]) && logHex(word[24:])
	}
	return len(word) >= 16 && len(word) <= 64 && logHex(word)
}

func logNumber(word string) bool {
	word = strings.TrimLeft(word, "+-")
	return len(word) > 0 && logDigit(word[0]) && codeNumber.FindString(word) == word
}

func logDigit(character byte) bool {
	return '0' <= character && character <= '9'
}

func logLetter(character byte) bool {
	return 'a' <= character && character <= 'z' || 'A' <= character && character <= 'Z' || character == '_' || character == '$'
}

func logWordEnd(line string, at int) int {
	for at < len(line) {
		character := line[at]
		if !logLetter(character) && !logDigit(character) && character != '.' && character != '-' && character != '+' {
			break
		}
		at++
	}
	return at
}

func logHex(value string) bool {
	if value == "" {
		return false
	}
	for i := range len(value) {
		character := value[i]
		if !logDigit(character) && (character|0x20 < 'a' || character|0x20 > 'f') {
			return false
		}
	}
	return true
}

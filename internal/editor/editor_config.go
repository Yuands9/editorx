package editor

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

const editorConfigLimit = 64 << 10

type editorConfig struct {
	indentStyle, endOfLine     string
	indentSize, tabWidth       int
	finalNewline, trimTrailing bool
}

func readEditorConfig(path string) editorConfig {
	if path == "" {
		return editorConfig{}
	}
	properties := make(map[string]string)
	for dir := filepath.Dir(path); ; dir = filepath.Dir(dir) {
		config, err := os.Open(filepath.Join(dir, ".editorconfig"))
		if err == nil {
			content, err := io.ReadAll(io.LimitReader(config, editorConfigLimit+1))
			config.Close()
			if err == nil && len(content) <= editorConfigLimit {
				relative, _ := filepath.Rel(dir, path)
				local, root := editorConfigProperties(content, filepath.ToSlash(relative))
				for key, value := range local {
					if _, exists := properties[key]; !exists {
						properties[key] = value
					}
				}
				if root {
					break
				}
			}
		}
		if filepath.Dir(dir) == dir {
			break
		}
	}
	rules := editorConfig{
		indentStyle:  properties["indent_style"],
		indentSize:   editorConfigWidth(properties["indent_size"]),
		tabWidth:     editorConfigWidth(properties["tab_width"]),
		finalNewline: properties["insert_final_newline"] == "true",
		trimTrailing: properties["trim_trailing_whitespace"] == "true",
	}
	switch properties["end_of_line"] {
	case "lf", "crlf", "cr":
		rules.endOfLine = strings.ToUpper(properties["end_of_line"])
	}
	return rules
}

func editorConfigWidth(value string) int {
	width, err := strconv.Atoi(value)
	if err != nil || width < 1 || width > 32 {
		return 0
	}
	return width
}

func editorConfigProperties(content []byte, relative string) (map[string]string, bool) {
	properties := make(map[string]string)
	inSection, matches, root := false, false, false
	scanner := bufio.NewScanner(bytes.NewReader(content))
	for scanner.Scan() {
		line := strings.TrimSpace(strings.TrimPrefix(scanner.Text(), "\ufeff"))
		if line == "" || line[0] == '#' || line[0] == ';' {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			inSection = true
			pattern := line[1 : len(line)-1]
			target := relative
			if !strings.Contains(pattern, "/") {
				target = filepath.Base(relative)
			}
			matches = editorConfigMatch(strings.TrimPrefix(pattern, "/"), target)
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key, value = strings.ToLower(strings.TrimSpace(key)), strings.ToLower(strings.TrimSpace(value))
		if !inSection && key == "root" {
			root = value == "true"
		}
		if matches {
			properties[key] = value
		}
	}
	return properties, root
}

func editorConfigMatch(pattern, target string) bool {
	if len(pattern) > 512 {
		return false
	}
	var expression strings.Builder
	expression.WriteByte('^')
	groups := 0
	for index := 0; index < len(pattern); index++ {
		if expression.Len() > 8192 {
			return false
		}
		switch pattern[index] {
		case '\\':
			if index+1 < len(pattern) {
				index++
			}
			expression.WriteString(regexp.QuoteMeta(pattern[index : index+1]))
		case '*':
			if index+1 < len(pattern) && pattern[index+1] == '*' {
				index++
				if index+1 < len(pattern) && pattern[index+1] == '/' {
					index++
					expression.WriteString("(?:.*/)?")
				} else {
					expression.WriteString(".*")
				}
			} else {
				expression.WriteString("[^/]*")
			}
		case '?':
			expression.WriteString("[^/]")
		case '[':
			end := strings.IndexByte(pattern[index+1:], ']')
			if end < 1 {
				expression.WriteString("\\[")
				continue
			}
			end += index + 1
			class := pattern[index+1 : end]
			if tail, negated := strings.CutPrefix(class, "!"); negated {
				class = "^/" + tail
			} else if strings.HasPrefix(class, "^") {
				class = "\\" + class
			}
			expression.WriteString("[" + class + "]")
			index = end
		case '{':
			if end := strings.IndexByte(pattern[index+1:], '}'); end >= 0 {
				inside := pattern[index+1 : index+1+end]
				if first, last, ok := strings.Cut(inside, ".."); ok {
					start, startErr := strconv.Atoi(first)
					stop, stopErr := strconv.Atoi(last)
					if startErr == nil && stopErr == nil && start >= -1000000 && stop <= 1000000 && stop >= start && stop-start <= 1000 {
						expression.WriteString("(?:")
						for number := start; number <= stop; number++ {
							if number != start {
								expression.WriteByte('|')
							}
							fmt.Fprint(&expression, number)
						}
						expression.WriteByte(')')
						index += end + 1
						continue
					}
				}
				if strings.Contains(inside, ",") {
					expression.WriteString("(?:")
					groups++
					continue
				}
			}
			expression.WriteString("\\{")
		case '}':
			if groups > 0 {
				groups--
				expression.WriteByte(')')
			} else {
				expression.WriteString("\\}")
			}
		case ',':
			if groups > 0 {
				expression.WriteByte('|')
			} else {
				expression.WriteByte(',')
			}
		default:
			expression.WriteString(regexp.QuoteMeta(pattern[index : index+1]))
		}
	}
	expression.WriteByte('$')
	matched, _ := regexp.MatchString(expression.String(), target)
	return matched
}

func (rules editorConfig) saveValue(value string) string {
	if rules.endOfLine != "" {
		value = strings.ReplaceAll(strings.ReplaceAll(value, "\r\n", "\n"), "\r", "\n")
	}
	if rules.trimTrailing {
		lines := strings.Split(value, "\n")
		for i, line := range lines {
			text, hadCR := strings.CutSuffix(line, "\r")
			lines[i] = strings.TrimRight(text, " \t")
			if hadCR {
				lines[i] += "\r"
			}
		}
		value = strings.Join(lines, "\n")
	}
	if rules.finalNewline && value != "" && !strings.HasSuffix(value, "\n") && !strings.HasSuffix(value, "\r") {
		value += "\n"
	}
	return value
}

func (t *editorTab) configForSave(path string) editorConfig {
	rules := t.projectConfig
	if path != t.projectConfigPath || filepath.Base(path) == ".editorconfig" {
		rules = readEditorConfig(path)
	}
	if t.eolOverride {
		rules.endOfLine = ""
	}
	return rules
}

func (rules editorConfig) applyLineEnding(doc *document) {
	if rules.endOfLine != "" && rules.endOfLine != doc.eol {
		doc.eol, doc.formatDirty = rules.endOfLine, true
	}
}

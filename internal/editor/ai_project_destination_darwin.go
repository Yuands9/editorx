package editor

import (
	"errors"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Accept a complete literal destination from the user's message, or the one
// selected folder. A model's partial match must never choose a different parent.
func aiProjectDestination(prompt string, route aiTaskRoute, folders []string) (string, string, error) {
	invalid := errors.New(uiText("请用引号写出项目的绝对路径，或附加一个目标文件夹"))
	if route.Kind != "" && route.Kind != "parent" && route.Kind != "target" {
		return "", "", invalid
	}
	var paths []string
	for pos := 0; pos < len(prompt); {
		r, n := utf8.DecodeRuneInString(prompt[pos:])
		if r != '/' {
			pos += n
			continue
		}
		prev, _ := utf8.DecodeLastRuneInString(prompt[:pos])
		quote := aiPathQuotes[prev]
		if pos > 0 && quote == 0 && !unicode.IsSpace(prev) && !unicode.Is(unicode.Han, prev) {
			pos += n
			continue
		}
		end := len(prompt)
		if quote != 0 {
			tail := strings.IndexRune(prompt[pos:], quote)
			if tail < 0 {
				return "", "", invalid
			}
			end = pos + tail
		} else if i := strings.IndexFunc(prompt[pos:], func(r rune) bool { return unicode.IsSpace(r) || strings.ContainsRune("，。；,;", r) }); i >= 0 {
			end = pos + i
		}
		paths = append(paths, prompt[pos:end])
		pos = end
	}
	if len(paths) == 0 && route.Destination == "" && len(folders) == 1 && filepath.IsAbs(folders[0]) && !strings.ContainsAny(prompt, "/\\") && !strings.Contains(prompt, "盘") {
		return folders[0], "", nil
	}
	if len(paths) != 1 || route.Destination != "" && route.Destination != paths[0] {
		return "", "", invalid
	}
	location := paths[0]
	if filepath.Clean(location) != location || strings.IndexByte(location, 0) >= 0 {
		return "", "", invalid
	}
	return aiProjectDestinationAt(location, route.Kind)
}

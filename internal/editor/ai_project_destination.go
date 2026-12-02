package editor

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

type aiTaskRoute struct {
	Action      string `json:"action"`
	Destination string `json:"destination"`
	Kind        string `json:"kind"`
}

func parseAITaskRoute(reply string) aiTaskRoute {
	reply = aiProtocolText(reply)
	var route aiTaskRoute
	if strings.HasPrefix(reply, "{") {
		if err := json.Unmarshal([]byte(reply), &route); err != nil {
			return aiTaskRoute{Action: "answer"}
		}
	} else {
		route.Action = reply
	}
	route.Action = strings.ToLower(strings.TrimSpace(route.Action))
	return route
}

var aiDriveMention = regexp.MustCompile(`(?i)[a-z](?:[ \t]*盘|:[\\/])`)
var aiDriveRelative = regexp.MustCompile(`(?i)\b[a-z]:`)
var aiPathQuotes = map[rune]rune{'"': '"', '\'': '\'', '`': '`', '“': '”', '「': '」'}

// A model may identify the destination, but the location must come from the
// current user message or a single attached directory. Do not infer it from chat history.
func aiProjectDestination(prompt string, route aiTaskRoute, folders []string) (string, string, error) {
	ambiguous := errors.New(uiText("请写明项目保存位置，例如 D盘 或带引号的完整项目路径，也可以只附加一个目标文件夹"))
	location := strings.TrimSpace(route.Destination)
	mentions := aiDriveMention.FindAllStringIndex(prompt, -1)
	if route.Kind != "" && route.Kind != "parent" && route.Kind != "target" {
		return "", "", ambiguous
	}
	// Qwen can normalize “D 盘” to “d:\” even when asked to quote the prompt.
	if len(mentions) == 1 {
		mention := prompt[mentions[0][0]:mentions[0][1]]
		if strings.HasSuffix(mention, "盘") {
			drive := strings.ToUpper(mention[:1])
			switch strings.ToUpper(filepath.FromSlash(location)) {
			case drive + ":", drive + `:\`, drive + "盘":
				location = mention
			}
		}
	}
	if location == "" {
		switch len(mentions) {
		case 0:
			if len(folders) == 1 && !strings.Contains(prompt, `\\`) && !aiDriveRelative.MatchString(prompt) {
				return folders[0], "", nil
			}
			return "", "", ambiguous
		case 1:
			start, end := mentions[0][0], mentions[0][1]
			location = prompt[start:end]
			if strings.Contains(location, ":") {
				// A plain-word router can still support an unambiguous, delimited path.
				rest := prompt[end:]
				before, _ := utf8.DecodeLastRuneInString(prompt[:start])
				closeQuote := aiPathQuotes[before]
				if closeQuote != 0 {
					tail, _, found := strings.Cut(rest, string(closeQuote))
					if !found {
						return "", "", ambiguous
					}
					location += tail
				} else if stop := strings.IndexFunc(rest, func(r rune) bool { return unicode.IsSpace(r) || strings.ContainsRune("，。；,;\n", r) }); stop >= 0 {
					location += rest[:stop]
				} else {
					location += rest
				}
			}
		default:
			return "", "", ambiguous
		}
	}
	// Reject a shortened model-supplied path such as D:\\ when the user wrote D:\\work.
	validLiteral := false
	for _, match := range mentions {
		if !strings.HasPrefix(prompt[match[0]:], location) {
			continue
		}
		tail := prompt[match[0]+len(location):]
		next, _ := utf8.DecodeRuneInString(tail)
		before, _ := utf8.DecodeLastRuneInString(prompt[:match[0]])
		if before < utf8.RuneSelf && (unicode.IsLetter(before) || unicode.IsDigit(before)) {
			continue
		}
		if closing := aiPathQuotes[before]; closing != 0 && next != closing {
			continue
		}
		if tail == "" || unicode.IsSpace(next) || strings.ContainsRune("。，、；：！？()（）,;'\"\x60”」", next) || location == prompt[match[0]:match[1]] && strings.HasSuffix(location, "盘") ||
			strings.HasPrefix(tail, "下创建") || strings.HasPrefix(tail, "创建") || strings.HasPrefix(tail, "中创建") || strings.HasPrefix(tail, "下新建") {
			validLiteral = true
			break
		}
	}
	if !validLiteral {
		return "", "", ambiguous
	}
	if m := aiDriveMention.FindString(location); m == location && strings.HasSuffix(location, "盘") {
		return strings.ToUpper(location[:1]) + `:\`, "", nil
	}
	location = filepath.FromSlash(location)
	volume := filepath.VolumeName(location)
	if len(volume) != 2 || !filepath.IsAbs(location) {
		return "", "", ambiguous
	}
	parts := strings.Trim(location[len(volume):], `\`)
	if parts == "" {
		return volume + `\`, "", nil
	}
	if err := validateAIProjectPath(parts); err != nil {
		return "", "", err
	}
	path := filepath.Clean(location)
	info, err := os.Lstat(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", "", err
	}
	if route.Kind == "parent" || route.Kind == "" && err == nil && info.IsDir() {
		if err == nil && !info.IsDir() {
			return "", "", fmt.Errorf(uiText("项目父路径不是目录：%s"), path)
		}
		return path, "", nil
	}
	if err == nil {
		return "", "", fmt.Errorf(uiText("项目路径已存在：%s"), path)
	}
	return filepath.Dir(path), filepath.Base(path), nil
}

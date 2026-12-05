package editor

import (
	"errors"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

var aiDriveMention = regexp.MustCompile(`(?i)[a-z](?:[ \t]*盘|:[\\/])`)
var aiDriveRelative = regexp.MustCompile(`(?i)\b[a-z]:`)
var aiDriveFolder = regexp.MustCompile(`^[ \t]*([^[:space:]，。；,;！？!?“”「」]+?)[ \t]*(?:(文件夹|目录)[ \t]*)?(?:底下|下(?:面)?|里(?:面)?|中)[ \t]*(?:创建|新建|生成|搭|建|写|起|弄|搞|[，。；,;]|$)`)

var aiFolderAfterDrive = regexp.MustCompile(`^[ \t]*(?:(?:上的|下的|的)[ \t]*)?("[^"\r\n]+"|“[^”\r\n]+”|「[^」\r\n]+」|[^，。；、！？,;!?\r\n]+?)[ \t]*(?:文件夹|目录)`)

const aiProjectDestinationHint = "请写明项目保存位置，例如 D盘 或带引号的完整项目路径，也可以只附加一个目标文件夹"

// Match a folder described immediately after the drive, for example “D盘tmp文件夹下”.
// A recognized but invalid folder must fail rather than redirect creation to the drive root.
func aiSpokenProjectFolder(prompt, location string, mention []int) (string, bool) {
	start, end := mention[0], mention[1]
	before, _ := utf8.DecodeLastRuneInString(prompt[:start])
	if !strings.HasSuffix(prompt[start:end], "盘") || before < utf8.RuneSelf && (unicode.IsLetter(before) || unicode.IsDigit(before)) {
		return "", false
	}
	rest := prompt[end:]
	match := aiFolderAfterDrive.FindStringSubmatch(rest)
	if match == nil {
		return "", false
	}
	folder := strings.TrimSpace(match[1])
	first, size := utf8.DecodeRuneInString(folder)
	if closeQuote := aiPathQuotes[first]; closeQuote != 0 {
		name, closed := strings.CutSuffix(folder[size:], string(closeQuote))
		if !closed {
			return "", true
		}
		folder = name
	} else {
		for _, verb := range []string{"创建", "新建", "生成", "写个", "写一个", "做个", "做一个"} {
			if strings.HasPrefix(folder, verb) {
				return "", false
			}
		}
		if strings.IndexFunc(folder, unicode.IsSpace) >= 0 {
			return "", true
		}
	}
	folderPhrase := prompt[start : end+len(match[0])]
	folderLiteral := strings.TrimSpace(strings.TrimSuffix(strings.TrimSuffix(folderPhrase, "文件夹"), "目录"))
	tail := strings.TrimLeftFunc(rest[len(match[0]):], unicode.IsSpace)
	if strings.HasPrefix(tail, "之外") || strings.HasPrefix(tail, "以外") || strings.HasPrefix(tail, "外") {
		return "", true
	}
	if folder == "根" && strings.HasSuffix(match[0], "根目录") {
		return "", false
	}
	if folder == "" || strings.HasPrefix(folder, `\`) || strings.HasPrefix(folder, "/") {
		return "", true
	}
	drive := strings.ToUpper(prompt[start : start+1])
	path := drive + `:\` + folder
	if location == "" || strings.EqualFold(strings.TrimRight(filepath.FromSlash(location), `\`), filepath.FromSlash(path)) {
		return path, true
	}
	compact := strings.ReplaceAll(location, " ", "")
	for _, candidate := range []string{drive + ":", drive + `:\`, drive + "盘", drive + "盘" + folder, folder, folderLiteral, folderPhrase, folderPhrase + "下", folderPhrase + "里", folderPhrase + "内", folderPhrase + "中"} {
		if strings.EqualFold(filepath.FromSlash(compact), filepath.FromSlash(strings.ReplaceAll(candidate, " ", ""))) {
			return path, true
		}
	}
	return "", true
}

// A model may identify the destination, but the location must come from the
// current user message or a single attached directory. Do not infer it from chat history.
func aiProjectDestination(prompt string, route aiTaskRoute, folders []string) (string, string, error) {
	ambiguous := errors.New(uiText("请写明项目保存位置，例如 D盘 或带引号的完整项目路径，也可以只附加一个目标文件夹"))
	location := strings.TrimSpace(route.Destination)
	mentions := aiDriveMention.FindAllStringIndex(prompt, -1)
	if route.Kind != "" && route.Kind != "parent" && route.Kind != "target" {
		return "", "", ambiguous
	}
	for _, mention := range mentions {
		if folder, found := aiSpokenProjectFolder(prompt, location, mention); found {
			if folder == "" || len(mentions) != 1 {
				return "", "", ambiguous
			}
			parts := strings.Trim(folder[len(filepath.VolumeName(folder)):], `\`)
			if err := validateAIProjectPath(parts); err != nil {
				return "", "", err
			}
			return aiProjectDestinationAt(folder, "parent")
		}
	}
	if len(mentions) == 1 {
		start, end := mentions[0][0], mentions[0][1]
		mention := prompt[start:end]
		before, _ := utf8.DecodeLastRuneInString(prompt[:start])
		drive := strings.ToUpper(mention[:1])
		// A folder followed by a placement cue is a parent named by the user.
		if folder := aiDriveFolder.FindStringSubmatch(prompt[end:]); folder != nil && aiPathQuotes[before] == 0 {
			if before < utf8.RuneSelf && (unicode.IsLetter(before) || unicode.IsDigit(before)) {
				return "", "", ambiguous
			}
			if strings.HasSuffix(mention, "盘") && folder[1] == "根" && folder[2] == "目录" {
				return drive + `:\`, "", nil
			}
			if err := validateAIProjectPath(folder[1]); err != nil {
				return "", "", err
			}
			return aiProjectDestinationAt(drive+`:\`+filepath.FromSlash(folder[1]), "parent")
		}
		// Qwen can normalize “D 盘” to “d:\” even when asked to quote the prompt.
		if strings.HasSuffix(mention, "盘") {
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
		driveOnly := location == prompt[match[0]:match[1]] && strings.HasSuffix(location, "盘")
		if driveOnly && next < utf8.RuneSelf && (unicode.IsLetter(next) || unicode.IsDigit(next) || next == '/' || next == '\\') {
			continue
		}
		if tail == "" || unicode.IsSpace(next) || strings.ContainsRune("。，、；：！？()（）,;'\"\x60”」", next) || driveOnly ||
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
	return aiProjectDestinationAt(location, route.Kind)
}

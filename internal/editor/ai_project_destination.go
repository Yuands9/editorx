package editor

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

type aiTaskRoute struct {
	Action       string `json:"action"`
	Destination  string `json:"destination"`
	Kind         string `json:"kind"`
	NeedsDetails bool   `json:"needs_details"`
}

func parseAITaskRoute(reply string) aiTaskRoute {
	reply = aiProtocolText(reply)
	var route aiTaskRoute
	if strings.HasPrefix(reply, "{") {
		if err := json.Unmarshal([]byte(reply), &route); err != nil {
			return aiTaskRoute{}
		}
	} else {
		route.Action = reply
	}
	route.Action = strings.ToLower(strings.TrimSpace(route.Action))
	route.Kind = strings.ToLower(strings.TrimSpace(route.Kind))
	return route
}

var aiPathQuotes = map[rune]rune{'"': '"', '\'': '\'', '`': '`', '“': '”', '「': '」'}

func aiProjectDestinationAt(location, kind string) (string, string, error) {
	path := filepath.Clean(location)
	info, err := os.Lstat(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", "", err
	}
	if kind == "parent" || kind == "" && err == nil && info.IsDir() {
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

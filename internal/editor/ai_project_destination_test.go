package editor

import (
	"path/filepath"
	"runtime"
	"testing"
)

func TestAIProjectDestinationUsesCurrentInstruction(t *testing.T) {
	parent := t.TempDir()
	target := filepath.Join(parent, "demo with spaces")
	drive := ""
	if runtime.GOOS == "windows" {
		drive = `D:\`
	}
	tests := []struct {
		prompt               string
		route                aiTaskRoute
		folders              []string
		wantParent, wantName string
	}{
		{"在D盘写个SpringBoot项目", aiTaskRoute{}, nil, drive, ""},
		{"在 D 盘写个 Spring Boot 项目", aiTaskRoute{Destination: `d:\`, Kind: "parent"}, nil, drive, ""},
		{"在SSD盘创建", aiTaskRoute{}, nil, "", ""},
		{"在 d 盘 写个 API 项目", aiTaskRoute{Destination: "d 盘", Kind: "parent"}, nil, drive, ""},
		{"在「" + target + "」创建项目", aiTaskRoute{Destination: target, Kind: "target"}, nil, parent, "demo with spaces"},
		{"创建项目 \"" + target + "\"", aiTaskRoute{}, nil, parent, "demo with spaces"},
		{"Create project: a web server", aiTaskRoute{}, []string{parent}, parent, ""},
		{"只使用附件", aiTaskRoute{Destination: `D:\`}, []string{parent}, "", ""},
		{"在D:\\work 创建", aiTaskRoute{Destination: `D:\`}, nil, "", ""},
		{"在「" + target + "」创建", aiTaskRoute{Destination: filepath.Join(parent, "demo")}, nil, "", ""},
		{"创建项目于 " + parent, aiTaskRoute{Destination: parent, Kind: "target"}, nil, "", ""},
		{"新建项目", aiTaskRoute{}, []string{parent, target}, "", ""},
		{`写入 D:\work\..\demo`, aiTaskRoute{}, nil, "", ""},
		{`写入 \\server\share`, aiTaskRoute{}, []string{parent}, "", ""},
	}
	for _, tt := range tests {
		gotParent, gotName, err := aiProjectDestination(tt.prompt, tt.route, tt.folders)
		if (err != nil) != (tt.wantParent == "") || gotParent != tt.wantParent || gotName != tt.wantName {
			t.Errorf("%q: got (%q,%q,%v), want (%q,%q)", tt.prompt, gotParent, gotName, err, tt.wantParent, tt.wantName)
		}
	}
	route := parseAITaskRoute("<think>reason</think>\n```json\n{\"action\":\"project\",\"destination\":\"D盘\",\"kind\":\"parent\"}\n```")
	if route.Action != "project" || route.Destination != "D盘" || route.Kind != "parent" {
		t.Fatalf("lost project route in Qwen response: %+v", route)
	}
}

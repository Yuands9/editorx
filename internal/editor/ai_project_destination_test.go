package editor

import (
	"path/filepath"
	"runtime"
	"testing"
)

func TestAIProjectDestinationUsesWindowsFolderPhrases(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows drive notation")
	}

	const prompt = "帮我在D盘tmp文件夹下创建一个sprinboot项目"
	tests := []struct {
		prompt string
		route  aiTaskRoute
		parent string
	}{
		{prompt, aiTaskRoute{Destination: "D盘tmp文件夹", Kind: "parent"}, `D:\tmp`},
		{prompt, aiTaskRoute{Destination: `d:\tmp`, Kind: "target"}, `D:\tmp`},
		{prompt, aiTaskRoute{}, `D:\tmp`},
		{"帮我在D盘tmp下搭个SpringBoot项目", aiTaskRoute{}, `D:\tmp`},
		{"在 D 盘 tmp 目录底下起个 Spring Boot 项目", aiTaskRoute{}, `D:\tmp`},
		{"在 E 盘 sandbox 下面弄一个小服务", aiTaskRoute{Destination: "E盘", Kind: "parent"}, `E:\sandbox`},
		{"帮我在D盘根目录下建个项目", aiTaskRoute{Destination: "D盘根目录", Kind: "parent"}, `D:\`},
		{"在 d 盘 tmp 目录里新建一个项目", aiTaskRoute{Destination: `D:\`, Kind: "parent"}, `D:\tmp`},
		{`在 D:\tmp文件夹下创建项目`, aiTaskRoute{Destination: `D:\tmp`, Kind: "parent"}, `D:\tmp`},
		{"在D盘tmp创建项目", aiTaskRoute{}, ""},
		{`在 D盘tmp\nested 目录下创建项目`, aiTaskRoute{}, `D:\tmp\nested`},
		{`在 D盘tmp\..\outside 目录下创建项目`, aiTaskRoute{}, ""},
		{"在 SSD盘tmp文件夹下创建项目", aiTaskRoute{}, ""},
		{"在 D盘tmp文件夹下或 E盘tmp文件夹下创建项目", aiTaskRoute{Destination: "D盘", Kind: "parent"}, ""},
	}
	for _, tt := range tests {
		parent, name, err := aiProjectDestination(tt.prompt, tt.route, nil)
		if parent != tt.parent || name != "" || (err != nil) != (tt.parent == "") {
			t.Errorf("%q / %+v: got (%q, %q, %v), want parent %q", tt.prompt, tt.route, parent, name, err, tt.parent)
		}
	}
}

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

func TestAIProjectDestinationAcceptsSpokenFolder(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows drive notation")
	}
	const prompt = "帮我在D盘tmp文件夹下创建一个sprinboot项目"
	for _, location := range []string{`D:\tmp`, `d:/TMP`, "D盘tmp", "D盘tmp文件夹", "D盘tmp文件夹下", "D盘", `D:\`, ""} {
		parent, name, err := aiProjectDestination(prompt, aiTaskRoute{Destination: location, Kind: "parent"}, nil)
		if err != nil || parent != `D:\tmp` || name != "" {
			t.Errorf("model returned %q: got (%q, %q, %v), want D:\\tmp as parent", location, parent, name, err)
		}
	}
	for _, tt := range []struct {
		prompt, modelPath, parent string
	}{
		{"在D盘tmp文件夹下创建项目", `D:\tmp\other`, ""},
		{"在D盘tmp文件夹下创建项目", `C:\tmp`, ""},
		{"在 D 盘的「项目目录 资料」目录里创建项目", `D:\项目目录 资料`, `D:\项目目录 资料`},
		{"在D盘tmp/sub目录下创建项目", "", `D:\tmp\sub`},
		{"在D盘tmp文件夹和C盘docs文件夹下创建项目", `D:\tmp`, ""},
		{"在D盘../escape文件夹下创建项目", "", ""},
		{"在D盘tmp:ads文件夹下创建项目", "", ""},
		{"在D盘tmp文件夹以外创建项目", "", ""},
		{"在D盘创建项目，稍后打开日志文件夹", "D盘", `D:\`},
	} {
		parent, name, err := aiProjectDestination(tt.prompt, aiTaskRoute{Destination: tt.modelPath}, nil)
		if parent != tt.parent || name != "" || (err != nil) != (tt.parent == "") {
			t.Errorf("%q: got (%q, %q, %v), want parent %q", tt.prompt, parent, name, err, tt.parent)
		}
	}
}

package editor

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

func BenchmarkRestoreJSONSession(b *testing.B) {
	state := windowSession{Active: 0}
	content := "[" + strings.Repeat(`{"名称":"测试配置","port":3000,"enabled":true},`, 1199) + `{"port":3001}]`
	for index := 0; index < 12; index++ {
		state.Tabs = append(state.Tabs, tabSession{
			Name: fmt.Sprintf("example-%d.json", index), EOL: "LF", Source: paneSession{Content: content}, SavedMatchesSource: true,
		})
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		model := newEditorApp()
		if err := model.restoreSessionWithProgress(context.Background(), state, nil); err != nil {
			b.Fatal(err)
		}
	}
}

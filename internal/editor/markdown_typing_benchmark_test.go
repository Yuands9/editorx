package editor

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/headless"
	"github.com/vivaui/viva/ui"
)

func BenchmarkMarkdownSplitTyping(b *testing.B) {
	for _, size := range []int{192 << 10, 1 << 20} {
		b.Run(fmt.Sprintf("%d KiB", size>>10), func(b *testing.B) {
			const paragraph = "A paragraph containing **styled words** and 中文.\n\n"
			source := "# Section\n\n" + strings.Repeat(paragraph, size/len(paragraph))
			m := newEditorApp()
			tab := m.addTab(document{saved: source, eol: "LF"}, "typing.md")
			tab.markdownMode = "分屏"
			page := ui.NewPage(ui.PageConfig{View: m.page, Theme: &m.theme, Styles: &editorControlStyles})
			session, err := headless.Open(ui.Configure(page, app.Config{
				Width: 1440, Height: 900, Invalidator: &m.invalidator,
			}), nil, headless.Options{Scale: 1})
			if err != nil {
				b.Fatal(err)
			}
			defer session.Close()
			if err := session.ClickLabel("代码编辑区"); err != nil {
				b.Fatal(err)
			}
			tab.source.text.MoveTo(15, false)
			if err := session.Frame(); err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			for b.Loop() {
				if err := session.Type("x"); err != nil {
					b.Fatal(err)
				}
				if err := session.Driver().Advance(16 * time.Millisecond); err != nil {
					b.Fatal(err)
				}
			}
			if err := session.Driver().Advance(100 * time.Millisecond); err != nil {
				b.Fatal(err)
			}
			if tab.markdown.Source != tab.source.text.CommittedString() {
				b.Fatal("preview did not catch up with the edits")
			}
		})
	}
}

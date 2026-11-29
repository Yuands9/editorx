package editor

import "github.com/vivaui/viva/gfx"

func (m *editorApp) projectTreeIconSize() float32 {
	if m.ide != nil {
		return 18
	}
	return 16
}

var hiddenFileIcon = gfx.Icon{ViewBox: 24, Stroke: 1.7, Cap: gfx.CapRound, Join: gfx.JoinRound, Commands: []gfx.PathCommand{
	gfx.MoveTo(2, 12), gfx.CubicTo(7, 4, 17, 4, 22, 12), gfx.CubicTo(17, 20, 7, 20, 2, 12), gfx.ClosePath(),
	gfx.MoveTo(15, 12), gfx.CubicTo(15, 8, 9, 8, 9, 12), gfx.CubicTo(9, 16, 15, 16, 15, 12), gfx.ClosePath(),
}}

func (m *editorApp) projectFileTint(light, dark uint32) gfx.Color {
	color := dark
	if m.light {
		color = light
	}
	return gfx.RGB(uint8(color>>16), uint8(color>>8), uint8(color))
}

var testFolderIcon = gfx.Icon{ViewBox: 24, Stroke: 1.6, Cap: gfx.CapRound, Join: gfx.JoinRound, Commands: []gfx.PathCommand{
	gfx.MoveTo(3, 6), gfx.LineTo(9, 6), gfx.LineTo(11, 8), gfx.LineTo(21, 8), gfx.LineTo(21, 19), gfx.LineTo(3, 19), gfx.ClosePath(),
	gfx.MoveTo(8, 13), gfx.LineTo(11, 16), gfx.LineTo(16, 11),
}}

var xmlFileIcon = gfx.Icon{ViewBox: 24, Stroke: 1.7, Cap: gfx.CapRound, Join: gfx.JoinRound, Commands: []gfx.PathCommand{
	gfx.MoveTo(7, 7), gfx.LineTo(2, 12), gfx.LineTo(7, 17),
	gfx.MoveTo(17, 7), gfx.LineTo(22, 12), gfx.LineTo(17, 17), gfx.MoveTo(14, 5), gfx.LineTo(10, 19),
}}

var yamlFileIcon = gfx.Icon{ViewBox: 24, Stroke: 1.7, Cap: gfx.CapRound, Join: gfx.JoinRound, Commands: []gfx.PathCommand{
	gfx.MoveTo(6, 4), gfx.LineTo(6, 18), gfx.LineTo(11, 18), gfx.MoveTo(6, 11), gfx.LineTo(11, 11),
	gfx.MoveTo(14, 7), gfx.LineTo(20, 7), gfx.MoveTo(14, 11), gfx.LineTo(20, 11), gfx.MoveTo(14, 18), gfx.LineTo(20, 18),
}}

var textFileIcon = gfx.Icon{ViewBox: 24, Stroke: 1.6, Cap: gfx.CapRound, Join: gfx.JoinRound, Commands: []gfx.PathCommand{
	gfx.MoveTo(5, 3), gfx.LineTo(15, 3), gfx.LineTo(19, 7), gfx.LineTo(19, 21), gfx.LineTo(5, 21), gfx.ClosePath(),
	gfx.MoveTo(8, 10), gfx.LineTo(16, 10), gfx.MoveTo(8, 14), gfx.LineTo(16, 14), gfx.MoveTo(8, 18), gfx.LineTo(13, 18),
}}

var javaFileIcon = gfx.Icon{ViewBox: 24, Stroke: 1.6, Cap: gfx.CapRound, Join: gfx.JoinRound, Commands: []gfx.PathCommand{
	gfx.MoveTo(5, 10), gfx.LineTo(16, 10), gfx.LineTo(16, 16), gfx.LineTo(13, 19), gfx.LineTo(8, 19), gfx.LineTo(5, 16), gfx.ClosePath(),
	gfx.MoveTo(16, 11), gfx.LineTo(20, 11), gfx.LineTo(20, 14), gfx.LineTo(16, 15),
	gfx.MoveTo(4, 22), gfx.LineTo(18, 22), gfx.MoveTo(10, 7), gfx.LineTo(12, 4), gfx.LineTo(11, 2),
}}

var javascriptFileIcon = gfx.Icon{ViewBox: 24, Stroke: 1.8, Cap: gfx.CapRound, Join: gfx.JoinRound, Commands: []gfx.PathCommand{
	gfx.MoveTo(9, 6), gfx.LineTo(9, 16), gfx.LineTo(7, 18), gfx.LineTo(5, 18), gfx.LineTo(3, 16),
	gfx.MoveTo(21, 6), gfx.LineTo(14, 6), gfx.LineTo(14, 12), gfx.LineTo(20, 12), gfx.LineTo(20, 18), gfx.LineTo(13, 18),
}}

var cssFileIcon = gfx.Icon{ViewBox: 24, Stroke: 1.8, Cap: gfx.CapRound, Join: gfx.JoinRound, Commands: []gfx.PathCommand{
	gfx.MoveTo(10, 4), gfx.LineTo(7, 20), gfx.MoveTo(17, 4), gfx.LineTo(14, 20),
	gfx.MoveTo(4, 9), gfx.LineTo(21, 9), gfx.MoveTo(3, 15), gfx.LineTo(20, 15),
}}

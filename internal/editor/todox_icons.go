package editor

import "github.com/vivaui/viva/gfx"

var todoXDoneIcon = gfx.Icon{ViewBox: 24, Stroke: 1.8, Cap: gfx.CapRound, Join: gfx.JoinRound,
	Commands: []gfx.PathCommand{gfx.MoveTo(5, 12), gfx.LineTo(10, 17), gfx.LineTo(19, 7)}}
var todoXUrgentIcon = gfx.Icon{ViewBox: 24, Stroke: 1.7, Cap: gfx.CapRound, Join: gfx.JoinRound,
	Commands: []gfx.PathCommand{gfx.MoveTo(13, 3), gfx.LineTo(5, 14), gfx.LineTo(11, 14), gfx.LineTo(10, 21),
		gfx.LineTo(19, 10), gfx.LineTo(13, 10), gfx.ClosePath()}}
var todoXPauseIcon = gfx.Icon{ViewBox: 24, Stroke: 1.6, Cap: gfx.CapRound, Join: gfx.JoinRound,
	Commands: []gfx.PathCommand{gfx.MoveTo(20, 12), gfx.CubicTo(20, 16.42, 16.42, 20, 12, 20),
		gfx.CubicTo(7.58, 20, 4, 16.42, 4, 12), gfx.CubicTo(4, 7.58, 7.58, 4, 12, 4),
		gfx.CubicTo(16.42, 4, 20, 7.58, 20, 12), gfx.MoveTo(6.5, 6.5), gfx.LineTo(17.5, 17.5)}}
var todoXStepsIcon = gfx.Icon{ViewBox: 24, Stroke: 1.6, Cap: gfx.CapRound, Join: gfx.JoinRound,
	Commands: []gfx.PathCommand{
		gfx.MoveTo(4, 7), gfx.LineTo(6, 9), gfx.LineTo(9, 5), gfx.MoveTo(12, 7), gfx.LineTo(20, 7),
		gfx.MoveTo(4, 16), gfx.LineTo(6, 18), gfx.LineTo(9, 14), gfx.MoveTo(12, 16), gfx.LineTo(20, 16),
	}}

var todoXBoardIcon = gfx.Icon{ViewBox: 24, Stroke: 1.6, Cap: gfx.CapRound, Join: gfx.JoinRound,
	Commands: []gfx.PathCommand{
		gfx.MoveTo(4, 5), gfx.LineTo(20, 5), gfx.LineTo(20, 19), gfx.LineTo(4, 19), gfx.ClosePath(),
		gfx.MoveTo(4, 9), gfx.LineTo(20, 9), gfx.MoveTo(10, 9), gfx.LineTo(10, 19),
	}}
var todoXClockIcon = gfx.Icon{ViewBox: 24, Stroke: 1.6, Cap: gfx.CapRound, Join: gfx.JoinRound,
	Commands: []gfx.PathCommand{
		gfx.MoveTo(21, 12), gfx.CubicTo(21, 16.97, 16.97, 21, 12, 21),
		gfx.CubicTo(7.03, 21, 3, 16.97, 3, 12), gfx.CubicTo(3, 7.03, 7.03, 3, 12, 3),
		gfx.CubicTo(16.97, 3, 21, 7.03, 21, 12), gfx.MoveTo(12, 7), gfx.LineTo(12, 12), gfx.LineTo(16, 14),
	}}

var todoXCalendarIcon = gfx.Icon{ViewBox: 24, Stroke: 1.6, Cap: gfx.CapRound, Join: gfx.JoinRound,
	Commands: []gfx.PathCommand{
		gfx.MoveTo(4, 6), gfx.LineTo(20, 6), gfx.LineTo(20, 21), gfx.LineTo(4, 21), gfx.ClosePath(),
		gfx.MoveTo(8, 3), gfx.LineTo(8, 8), gfx.MoveTo(16, 3), gfx.LineTo(16, 8),
		gfx.MoveTo(4, 11), gfx.LineTo(20, 11),
	}}

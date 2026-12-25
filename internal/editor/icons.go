package editor

import "github.com/vivaui/viva/gfx"

var updateAvailableIcon = gfx.Icon{
	ViewBox: 24, Stroke: 1.8, Cap: gfx.CapRound, Join: gfx.JoinRound,
	Commands: []gfx.PathCommand{
		gfx.MoveTo(21, 12), gfx.CubicTo(21, 16.97, 16.97, 21, 12, 21),
		gfx.CubicTo(7.03, 21, 3, 16.97, 3, 12), gfx.CubicTo(3, 7.03, 7.03, 3, 12, 3),
		gfx.CubicTo(16.97, 3, 21, 7.03, 21, 12),
		gfx.MoveTo(12, 7), gfx.LineTo(12, 16), gfx.MoveTo(8.5, 12.5), gfx.LineTo(12, 16), gfx.LineTo(15.5, 12.5),
	},
}

var externalLinkIcon = gfx.Icon{
	ViewBox: 24, Stroke: 1.7, Cap: gfx.CapRound, Join: gfx.JoinRound,
	Commands: []gfx.PathCommand{
		gfx.MoveTo(11, 5), gfx.LineTo(5, 5), gfx.LineTo(5, 19), gfx.LineTo(19, 19), gfx.LineTo(19, 13),
		gfx.MoveTo(14, 4), gfx.LineTo(20, 4), gfx.LineTo(20, 10),
		gfx.MoveTo(20, 4), gfx.LineTo(11, 13),
	},
}

var openTextWindowIcon = gfx.Icon{
	ViewBox: 24, Stroke: 1.7, Cap: gfx.CapRound, Join: gfx.JoinRound,
	Commands: []gfx.PathCommand{
		gfx.MoveTo(11, 4), gfx.LineTo(5, 4), gfx.LineTo(5, 20), gfx.LineTo(18, 20), gfx.LineTo(18, 13),
		gfx.MoveTo(8, 12), gfx.LineTo(11, 12), gfx.MoveTo(8, 16), gfx.LineTo(15, 16),
		gfx.MoveTo(15, 4), gfx.LineTo(20, 4), gfx.LineTo(20, 9),
		gfx.MoveTo(20, 4), gfx.LineTo(13, 11),
	},
}

var addOpenWithIcon = gfx.Icon{
	ViewBox: 24, Stroke: 1.7, Cap: gfx.CapRound, Join: gfx.JoinRound,
	Commands: []gfx.PathCommand{
		gfx.MoveTo(13, 21), gfx.LineTo(5, 21), gfx.LineTo(5, 3), gfx.LineTo(13, 3), gfx.LineTo(18, 8), gfx.LineTo(18, 11),
		gfx.MoveTo(13, 3), gfx.LineTo(13, 8), gfx.LineTo(18, 8),
		gfx.MoveTo(18, 14), gfx.LineTo(18, 22), gfx.MoveTo(14, 18), gfx.LineTo(22, 18),
	},
}

var pinIcon = gfx.Icon{
	ViewBox: 24, Stroke: 1.6, Cap: gfx.CapRound, Join: gfx.JoinRound,
	Commands: []gfx.PathCommand{
		gfx.MoveTo(8, 3), gfx.LineTo(16, 3),
		gfx.MoveTo(10, 3), gfx.LineTo(10, 9), gfx.LineTo(6, 14), gfx.LineTo(18, 14), gfx.LineTo(14, 9), gfx.LineTo(14, 3),
		gfx.MoveTo(12, 14), gfx.LineTo(12, 21),
	},
}

var tiltedPinIcon = gfx.Icon{
	ViewBox: 24, Stroke: 1.6, Cap: gfx.CapRound, Join: gfx.JoinRound,
	Commands: []gfx.PathCommand{
		gfx.MoveTo(14.5, 3.5), gfx.LineTo(20.5, 9.5),
		gfx.MoveTo(16, 5), gfx.LineTo(12, 9), gfx.LineTo(6.5, 10.5), gfx.LineTo(13.5, 17.5), gfx.LineTo(15, 12), gfx.LineTo(19, 8),
		gfx.MoveTo(10, 14), gfx.LineTo(5, 19),
	},
}

func pinStateIcon(pinned bool) gfx.Icon {
	if pinned {
		return pinIcon
	}
	return tiltedPinIcon
}

var closeIcon = gfx.Icon{
	ViewBox: 24, Stroke: 1.6, Cap: gfx.CapRound,
	Commands: []gfx.PathCommand{gfx.MoveTo(7, 7), gfx.LineTo(17, 17), gfx.MoveTo(17, 7), gfx.LineTo(7, 17)},
}

// A move without a stroke uses the menu's icon column without drawing a glyph.
var storageClearIcon = gfx.Icon{ViewBox: 24, Stroke: 1.7, Cap: gfx.CapRound, Join: gfx.JoinRound, Commands: []gfx.PathCommand{
	gfx.MoveTo(4, 6), gfx.LineTo(20, 6), gfx.MoveTo(9, 6), gfx.LineTo(9, 3), gfx.LineTo(15, 3), gfx.LineTo(15, 6),
	gfx.MoveTo(6, 6), gfx.LineTo(7, 21), gfx.LineTo(17, 21), gfx.LineTo(18, 6),
	gfx.MoveTo(10, 10), gfx.LineTo(10, 17), gfx.MoveTo(14, 10), gfx.LineTo(14, 17),
}}

var blankMenuIcon = gfx.Icon{ViewBox: 24, Commands: []gfx.PathCommand{gfx.MoveTo(0, 0)}}

var historyCompareIcon = gfx.Icon{ViewBox: 24, Stroke: 1.6, Cap: gfx.CapRound, Join: gfx.JoinRound,
	Commands: []gfx.PathCommand{
		gfx.MoveTo(4, 11), gfx.CubicTo(4.6, 6.9, 8, 4, 12, 4), gfx.CubicTo(16.4, 4, 20, 7.6, 20, 12),
		gfx.CubicTo(20, 16.4, 16.4, 20, 12, 20), gfx.CubicTo(9.2, 20, 6.8, 18.6, 5.4, 16.5),
		gfx.MoveTo(3.5, 7), gfx.LineTo(3.5, 12), gfx.LineTo(8.5, 12),
		gfx.MoveTo(12, 8), gfx.LineTo(12, 12), gfx.LineTo(15, 14),
	},
}

var historyUpIcon = gfx.Icon{ViewBox: 24, Stroke: 1.8, Cap: gfx.CapRound, Join: gfx.JoinRound,
	Commands: []gfx.PathCommand{gfx.MoveTo(6, 10), gfx.LineTo(12, 4), gfx.LineTo(18, 10), gfx.MoveTo(12, 4), gfx.LineTo(12, 20)},
}
var historyDownIcon = gfx.Icon{ViewBox: 24, Stroke: 1.8, Cap: gfx.CapRound, Join: gfx.JoinRound,
	Commands: []gfx.PathCommand{gfx.MoveTo(6, 14), gfx.LineTo(12, 20), gfx.LineTo(18, 14), gfx.MoveTo(12, 20), gfx.LineTo(12, 4)},
}

var chevronDownIcon = gfx.Icon{
	ViewBox: 24, Stroke: 1.6, Cap: gfx.CapRound, Join: gfx.JoinRound,
	Commands: []gfx.PathCommand{gfx.MoveTo(7, 10), gfx.LineTo(12, 15), gfx.LineTo(17, 10)},
}
var chevronUpIcon = gfx.Icon{
	ViewBox: 24, Stroke: 1.6, Cap: gfx.CapRound, Join: gfx.JoinRound,
	Commands: []gfx.PathCommand{gfx.MoveTo(7, 14), gfx.LineTo(12, 9), gfx.LineTo(17, 14)},
}
var markdownCheckIcon = gfx.Icon{
	ViewBox: 24, Stroke: 2, Cap: gfx.CapRound, Join: gfx.JoinRound,
	Commands: []gfx.PathCommand{gfx.MoveTo(5, 12), gfx.LineTo(10, 17), gfx.LineTo(19, 7)},
}

var markdownTaskIcon = gfx.Icon{
	ViewBox: 24, Stroke: 1.7, Cap: gfx.CapRound, Join: gfx.JoinRound,
	Commands: []gfx.PathCommand{
		gfx.MoveTo(5, 4), gfx.LineTo(19, 4), gfx.QuadTo(20, 4, 20, 5), gfx.LineTo(20, 19),
		gfx.QuadTo(20, 20, 19, 20), gfx.LineTo(5, 20), gfx.QuadTo(4, 20, 4, 19),
		gfx.LineTo(4, 5), gfx.QuadTo(4, 4, 5, 4), gfx.MoveTo(8, 12), gfx.LineTo(11, 15), gfx.LineTo(16, 9),
	},
}

var markdownBulletsIcon = gfx.Icon{
	ViewBox: 24, Stroke: 1.7, Cap: gfx.CapRound,
	Commands: []gfx.PathCommand{
		gfx.MoveTo(4, 6), gfx.LineTo(5, 6), gfx.MoveTo(9, 6), gfx.LineTo(20, 6),
		gfx.MoveTo(4, 12), gfx.LineTo(5, 12), gfx.MoveTo(9, 12), gfx.LineTo(20, 12),
		gfx.MoveTo(4, 18), gfx.LineTo(5, 18), gfx.MoveTo(9, 18), gfx.LineTo(20, 18),
	},
}

var markdownNumberedIcon = gfx.Icon{
	ViewBox: 24, Stroke: 1.6, Cap: gfx.CapRound, Join: gfx.JoinRound,
	Commands: []gfx.PathCommand{
		gfx.MoveTo(3, 5), gfx.LineTo(5, 4), gfx.LineTo(5, 9), gfx.MoveTo(10, 6), gfx.LineTo(21, 6),
		gfx.MoveTo(3, 13), gfx.QuadTo(6, 11, 7, 14), gfx.LineTo(3, 18), gfx.LineTo(7, 18),
		gfx.MoveTo(10, 12), gfx.LineTo(21, 12), gfx.MoveTo(10, 18), gfx.LineTo(21, 18),
	},
}

var markdownQuoteIcon = gfx.Icon{
	ViewBox: 24, Stroke: 1.7, Cap: gfx.CapRound, Join: gfx.JoinRound,
	Commands: []gfx.PathCommand{
		gfx.MoveTo(9, 6), gfx.CubicTo(5, 7, 4, 10, 4, 16), gfx.LineTo(9, 16), gfx.LineTo(9, 12), gfx.LineTo(5, 12),
		gfx.MoveTo(19, 6), gfx.CubicTo(15, 7, 14, 10, 14, 16), gfx.LineTo(19, 16), gfx.LineTo(19, 12), gfx.LineTo(15, 12),
	},
}

var markdownSuperscriptIcon = gfx.Icon{
	ViewBox: 24, Stroke: 1.6, Cap: gfx.CapRound, Join: gfx.JoinRound,
	Commands: []gfx.PathCommand{
		gfx.MoveTo(4, 9), gfx.LineTo(12, 20), gfx.MoveTo(12, 9), gfx.LineTo(4, 20),
		gfx.MoveTo(15, 6), gfx.QuadTo(19, 3, 20, 7), gfx.LineTo(15, 11), gfx.LineTo(20, 11),
	},
}

var markdownSubscriptIcon = gfx.Icon{
	ViewBox: 24, Stroke: 1.6, Cap: gfx.CapRound, Join: gfx.JoinRound,
	Commands: []gfx.PathCommand{
		gfx.MoveTo(4, 5), gfx.LineTo(12, 16), gfx.MoveTo(12, 5), gfx.LineTo(4, 16),
		gfx.MoveTo(15, 14), gfx.QuadTo(19, 11, 20, 15), gfx.LineTo(15, 19), gfx.LineTo(20, 19),
	},
}

var markdownTextColorIcon = gfx.Icon{
	ViewBox: 24, Stroke: 1.7, Cap: gfx.CapRound, Join: gfx.JoinRound,
	Commands: []gfx.PathCommand{
		gfx.MoveTo(6, 15), gfx.LineTo(12, 4), gfx.LineTo(18, 15), gfx.MoveTo(8, 12), gfx.LineTo(16, 12),
		gfx.MoveTo(4, 20), gfx.LineTo(20, 20),
	},
}

var markdownHighlighterIcon = gfx.Icon{
	ViewBox: 24, Stroke: 1.7, Cap: gfx.CapRound, Join: gfx.JoinRound,
	Commands: []gfx.PathCommand{
		gfx.MoveTo(4, 17), gfx.LineTo(6, 12), gfx.LineTo(15, 4), gfx.LineTo(20, 9),
		gfx.LineTo(12, 17), gfx.LineTo(4, 17), gfx.MoveTo(6, 12), gfx.LineTo(12, 17),
		gfx.MoveTo(4, 21), gfx.LineTo(17, 21),
	},
}

var markdownPaintRollerIcon = gfx.Icon{
	ViewBox: 24, Stroke: 1.7, Cap: gfx.CapRound, Join: gfx.JoinRound,
	Commands: []gfx.PathCommand{
		gfx.MoveTo(4, 4), gfx.LineTo(16, 4), gfx.LineTo(16, 10), gfx.LineTo(4, 10), gfx.ClosePath(),
		gfx.MoveTo(16, 7), gfx.LineTo(20, 7), gfx.LineTo(20, 13), gfx.LineTo(12, 13), gfx.LineTo(12, 16),
		gfx.MoveTo(10, 16), gfx.LineTo(14, 16), gfx.LineTo(14, 21), gfx.LineTo(10, 21), gfx.ClosePath(),
	},
}

var markdownEraserIcon = gfx.Icon{
	ViewBox: 24, Stroke: 1.7, Cap: gfx.CapRound, Join: gfx.JoinRound,
	Commands: []gfx.PathCommand{
		gfx.MoveTo(3, 14), gfx.LineTo(13, 4), gfx.QuadTo(14, 3, 15, 4), gfx.LineTo(21, 10),
		gfx.QuadTo(22, 11, 21, 12), gfx.LineTo(13, 20), gfx.LineTo(8, 20), gfx.LineTo(3, 15), gfx.ClosePath(),
		gfx.MoveTo(7, 10), gfx.LineTo(15, 18), gfx.MoveTo(13, 20), gfx.LineTo(21, 20),
	},
}

var settingsBackIcon = gfx.Icon{ViewBox: 24, Stroke: 1.8, Cap: gfx.CapRound, Join: gfx.JoinRound, Commands: []gfx.PathCommand{
	gfx.MoveTo(19, 12), gfx.LineTo(5, 12), gfx.MoveTo(11, 6), gfx.LineTo(5, 12), gfx.LineTo(11, 18),
}}

var chevronLeftIcon = gfx.Icon{ViewBox: 24, Stroke: 1.8, Cap: gfx.CapRound, Join: gfx.JoinRound, Commands: []gfx.PathCommand{
	gfx.MoveTo(15, 6), gfx.LineTo(9, 12), gfx.LineTo(15, 18),
}}

var chevronRightIcon = gfx.Icon{
	ViewBox: 24, Stroke: 1.6, Cap: gfx.CapRound, Join: gfx.JoinRound,
	Commands: []gfx.PathCommand{gfx.MoveTo(10, 7), gfx.LineTo(15, 12), gfx.LineTo(10, 17)},
}

var menuIcon = gfx.Icon{ViewBox: 24, Stroke: 1.6, Cap: gfx.CapRound,
	Commands: []gfx.PathCommand{gfx.MoveTo(5, 6), gfx.LineTo(19, 6), gfx.MoveTo(5, 12), gfx.LineTo(19, 12), gfx.MoveTo(5, 18), gfx.LineTo(19, 18)},
}
var leftPanelIcon = gfx.Icon{ViewBox: 24, Stroke: 1.6, Join: gfx.JoinRound,
	Commands: []gfx.PathCommand{gfx.MoveTo(4, 4), gfx.LineTo(20, 4), gfx.LineTo(20, 20), gfx.LineTo(4, 20), gfx.LineTo(4, 4), gfx.MoveTo(10, 4), gfx.LineTo(10, 20), gfx.MoveTo(7, 8), gfx.LineTo(7, 16)},
}
var keyboardIcon = gfx.Icon{ViewBox: 24, Stroke: 1.6, Join: gfx.JoinRound, Cap: gfx.CapRound,
	Commands: []gfx.PathCommand{
		gfx.MoveTo(3, 6), gfx.LineTo(21, 6), gfx.LineTo(21, 18), gfx.LineTo(3, 18), gfx.LineTo(3, 6),
		gfx.MoveTo(7, 10), gfx.LineTo(8, 10), gfx.MoveTo(11, 10), gfx.LineTo(12, 10),
		gfx.MoveTo(16, 10), gfx.LineTo(17, 10), gfx.MoveTo(8, 14), gfx.LineTo(16, 14),
	},
}
var infoIcon = gfx.Icon{ViewBox: 24, Stroke: 1.7, Cap: gfx.CapRound, Join: gfx.JoinRound,
	Commands: []gfx.PathCommand{
		gfx.MoveTo(12, 3), gfx.LineTo(18, 5), gfx.LineTo(21, 12), gfx.LineTo(18, 19),
		gfx.LineTo(12, 21), gfx.LineTo(6, 19), gfx.LineTo(3, 12), gfx.LineTo(6, 5), gfx.LineTo(12, 3),
		gfx.MoveTo(12, 8), gfx.LineTo(12, 8.4), gfx.MoveTo(12, 11.5), gfx.LineTo(12, 16),
	},
}
var folderIcon = gfx.Icon{ViewBox: 24, Stroke: 1.6, Cap: gfx.CapRound, Join: gfx.JoinRound,
	Commands: []gfx.PathCommand{gfx.MoveTo(3, 6), gfx.LineTo(10, 6), gfx.LineTo(12, 8), gfx.LineTo(21, 8), gfx.LineTo(21, 19), gfx.LineTo(3, 19), gfx.LineTo(3, 6)},
}
var revealFileIcon = gfx.Icon{ViewBox: 24, Stroke: 1.7, Cap: gfx.CapRound, Join: gfx.JoinRound,
	Commands: []gfx.PathCommand{
		gfx.MoveTo(20, 12), gfx.CubicTo(20, 16.4, 16.4, 20, 12, 20),
		gfx.CubicTo(7.6, 20, 4, 16.4, 4, 12), gfx.CubicTo(4, 7.6, 7.6, 4, 12, 4),
		gfx.CubicTo(16.4, 4, 20, 7.6, 20, 12), gfx.ClosePath(),
		gfx.MoveTo(12, 4), gfx.LineTo(12, 8), gfx.MoveTo(12, 16), gfx.LineTo(12, 20),
		gfx.MoveTo(4, 12), gfx.LineTo(8, 12), gfx.MoveTo(16, 12), gfx.LineTo(20, 12),
	},
}

var stopExpandingIcon = gfx.Icon{ViewBox: 24, Commands: []gfx.PathCommand{
	gfx.MoveTo(7, 7), gfx.LineTo(17, 7), gfx.LineTo(17, 17), gfx.LineTo(7, 17), gfx.ClosePath(),
}}

var expandAllIcon = gfx.Icon{ViewBox: 24, Stroke: 1.7, Cap: gfx.CapRound, Join: gfx.JoinRound, Commands: []gfx.PathCommand{
	gfx.MoveTo(7, 9), gfx.LineTo(12, 4), gfx.LineTo(17, 9), gfx.MoveTo(7, 15), gfx.LineTo(12, 20), gfx.LineTo(17, 15),
}}
var collapseAllIcon = gfx.Icon{ViewBox: 24, Stroke: 1.7, Cap: gfx.CapRound, Join: gfx.JoinRound, Commands: []gfx.PathCommand{
	gfx.MoveTo(7, 5), gfx.LineTo(12, 10), gfx.LineTo(17, 5), gfx.MoveTo(7, 19), gfx.LineTo(12, 14), gfx.LineTo(17, 19),
}}

var folderOpenIcon = gfx.Icon{ViewBox: 24, Stroke: 1.6, Cap: gfx.CapRound, Join: gfx.JoinRound,
	Commands: []gfx.PathCommand{
		gfx.MoveTo(3, 19), gfx.LineTo(3, 6), gfx.LineTo(10, 6), gfx.LineTo(12, 8), gfx.LineTo(20, 8), gfx.LineTo(20, 11),
		gfx.MoveTo(3, 19), gfx.LineTo(7, 11), gfx.LineTo(22, 11), gfx.LineTo(18, 19), gfx.LineTo(3, 19),
	},
}
var sourceFolderIcon = gfx.Icon{ViewBox: 24, Stroke: 1.6, Cap: gfx.CapRound, Join: gfx.JoinRound, Commands: []gfx.PathCommand{
	gfx.MoveTo(3, 19), gfx.LineTo(3, 6), gfx.LineTo(10, 6), gfx.LineTo(12, 8), gfx.LineTo(21, 8), gfx.LineTo(21, 19), gfx.ClosePath(),
	gfx.MoveTo(10, 11), gfx.LineTo(7, 14), gfx.LineTo(10, 17), gfx.MoveTo(14, 11), gfx.LineTo(17, 14), gfx.LineTo(14, 17),
}}
var resourceFolderIcon = gfx.Icon{ViewBox: 24, Stroke: 1.6, Cap: gfx.CapRound, Join: gfx.JoinRound, Commands: []gfx.PathCommand{
	gfx.MoveTo(3, 19), gfx.LineTo(3, 6), gfx.LineTo(10, 6), gfx.LineTo(12, 8), gfx.LineTo(21, 8), gfx.LineTo(21, 19), gfx.ClosePath(),
	gfx.MoveTo(8, 12), gfx.LineTo(11, 12), gfx.LineTo(11, 16), gfx.LineTo(8, 16), gfx.ClosePath(),
	gfx.MoveTo(14, 12), gfx.LineTo(17, 12), gfx.MoveTo(14, 16), gfx.LineTo(17, 16),
}}
var hiddenFolderIcon = gfx.Icon{ViewBox: 24, Stroke: 1.6, Cap: gfx.CapRound, Join: gfx.JoinRound, Commands: []gfx.PathCommand{
	gfx.MoveTo(3, 14), gfx.LineTo(3, 6), gfx.LineTo(10, 6), gfx.LineTo(12, 8), gfx.LineTo(21, 8), gfx.LineTo(21, 13),
	gfx.MoveTo(3, 18), gfx.LineTo(3, 19), gfx.LineTo(6, 19), gfx.MoveTo(10, 19), gfx.LineTo(13, 19),
	gfx.MoveTo(17, 19), gfx.LineTo(21, 19), gfx.LineTo(21, 17),
}}

var fileIcon = gfx.Icon{ViewBox: 24, Stroke: 1.5, Cap: gfx.CapRound, Join: gfx.JoinRound,
	Commands: []gfx.PathCommand{gfx.MoveTo(6, 3), gfx.LineTo(14, 3), gfx.LineTo(19, 8), gfx.LineTo(19, 21), gfx.LineTo(6, 21), gfx.LineTo(6, 3), gfx.MoveTo(14, 3), gfx.LineTo(14, 8), gfx.LineTo(19, 8)},
}
var jsonIcon = gfx.Icon{ViewBox: 24, Stroke: 1.7, Cap: gfx.CapRound, Join: gfx.JoinRound,
	Commands: []gfx.PathCommand{gfx.MoveTo(9, 4), gfx.LineTo(6, 4), gfx.LineTo(6, 10), gfx.LineTo(3, 12), gfx.LineTo(6, 14), gfx.LineTo(6, 20), gfx.LineTo(9, 20), gfx.MoveTo(15, 4), gfx.LineTo(18, 4), gfx.LineTo(18, 10), gfx.LineTo(21, 12), gfx.LineTo(18, 14), gfx.LineTo(18, 20), gfx.LineTo(15, 20)},
}
var markdownBlockGripIcon = gfx.Icon{ViewBox: 24, Stroke: 2.7, Cap: gfx.CapRound, Commands: []gfx.PathCommand{
	gfx.MoveTo(9, 6), gfx.LineTo(9.1, 6), gfx.MoveTo(15, 6), gfx.LineTo(15.1, 6),
	gfx.MoveTo(9, 12), gfx.LineTo(9.1, 12), gfx.MoveTo(15, 12), gfx.LineTo(15.1, 12),
	gfx.MoveTo(9, 18), gfx.LineTo(9.1, 18), gfx.MoveTo(15, 18), gfx.LineTo(15.1, 18),
}}

var markdownColumnsGripIcon = gfx.Icon{ViewBox: 24, Stroke: 1.7, Cap: gfx.CapRound, Join: gfx.JoinRound, Commands: []gfx.PathCommand{
	gfx.MoveTo(4, 5), gfx.LineTo(20, 5), gfx.LineTo(20, 19), gfx.LineTo(4, 19), gfx.ClosePath(),
	gfx.MoveTo(12, 5), gfx.LineTo(12, 19),
}}

var markdownIcon = gfx.Icon{ViewBox: 24, Stroke: 1.7, Cap: gfx.CapRound, Join: gfx.JoinRound,
	Commands: []gfx.PathCommand{gfx.MoveTo(3, 18), gfx.LineTo(3, 6), gfx.LineTo(8, 12), gfx.LineTo(13, 6), gfx.LineTo(13, 18), gfx.MoveTo(19, 6), gfx.LineTo(19, 18), gfx.MoveTo(16, 15), gfx.LineTo(19, 18), gfx.LineTo(22, 15)},
}
var tableViewIcon = gfx.Icon{ViewBox: 24, Stroke: 1.6, Cap: gfx.CapRound, Join: gfx.JoinRound, Commands: []gfx.PathCommand{
	gfx.MoveTo(3, 5), gfx.LineTo(21, 5), gfx.LineTo(21, 19), gfx.LineTo(3, 19), gfx.ClosePath(),
	gfx.MoveTo(3, 10), gfx.LineTo(21, 10), gfx.MoveTo(3, 14.5), gfx.LineTo(21, 14.5),
	gfx.MoveTo(10, 5), gfx.LineTo(10, 19),
}}

var markdownAddTableRowIcon = gfx.Icon{ViewBox: 24, Stroke: 1.6, Cap: gfx.CapRound, Join: gfx.JoinRound, Commands: []gfx.PathCommand{
	gfx.MoveTo(3, 4), gfx.LineTo(21, 4), gfx.LineTo(21, 12), gfx.LineTo(3, 12), gfx.ClosePath(),
	gfx.MoveTo(12, 4), gfx.LineTo(12, 12), gfx.MoveTo(9, 18), gfx.LineTo(15, 18), gfx.MoveTo(12, 15), gfx.LineTo(12, 21),
}}

var markdownAddTableColumnIcon = gfx.Icon{ViewBox: 24, Stroke: 1.6, Cap: gfx.CapRound, Join: gfx.JoinRound, Commands: []gfx.PathCommand{
	gfx.MoveTo(4, 3), gfx.LineTo(12, 3), gfx.LineTo(12, 21), gfx.LineTo(4, 21), gfx.ClosePath(),
	gfx.MoveTo(4, 12), gfx.LineTo(12, 12), gfx.MoveTo(15, 12), gfx.LineTo(21, 12), gfx.MoveTo(18, 9), gfx.LineTo(18, 15),
}}

var codeIcon = gfx.Icon{ViewBox: 24, Stroke: 1.6, Cap: gfx.CapRound, Join: gfx.JoinRound,
	Commands: []gfx.PathCommand{gfx.MoveTo(8, 7), gfx.LineTo(3, 12), gfx.LineTo(8, 17), gfx.MoveTo(16, 7), gfx.LineTo(21, 12), gfx.LineTo(16, 17), gfx.MoveTo(14, 4), gfx.LineTo(10, 20)},
}
var plusIcon = gfx.Icon{ViewBox: 24, Stroke: 1.6, Cap: gfx.CapRound,
	Commands: []gfx.PathCommand{gfx.MoveTo(12, 5), gfx.LineTo(12, 19), gfx.MoveTo(5, 12), gfx.LineTo(19, 12)},
}
var refreshIcon = gfx.Icon{ViewBox: 24, Stroke: 1.6, Cap: gfx.CapRound, Join: gfx.JoinRound,
	Commands: []gfx.PathCommand{
		gfx.MoveTo(20, 10), gfx.CubicTo(18.8, 6.3, 16, 4, 12, 4),
		gfx.CubicTo(7.6, 4, 4, 7.6, 4, 12), gfx.CubicTo(4, 16.4, 7.6, 20, 12, 20),
		gfx.CubicTo(15.2, 20, 18.1, 18.1, 19.3, 15.2),
		gfx.MoveTo(20, 5), gfx.LineTo(20, 10), gfx.LineTo(15, 10),
	},
}
var syncScrollIcon = gfx.Icon{ViewBox: 24, Stroke: 1.55, Cap: gfx.CapRound, Join: gfx.JoinRound,
	Commands: []gfx.PathCommand{
		gfx.MoveTo(3, 7), gfx.LineTo(7, 7), gfx.MoveTo(3, 12), gfx.LineTo(7, 12), gfx.MoveTo(3, 17), gfx.LineTo(7, 17),
		gfx.MoveTo(17, 7), gfx.LineTo(21, 7), gfx.MoveTo(17, 12), gfx.LineTo(21, 12), gfx.MoveTo(17, 17), gfx.LineTo(21, 17),
		gfx.MoveTo(9.5, 7), gfx.LineTo(12, 4.5), gfx.LineTo(14.5, 7),
		gfx.MoveTo(12, 4.5), gfx.LineTo(12, 19.5),
		gfx.MoveTo(9.5, 17), gfx.LineTo(12, 19.5), gfx.LineTo(14.5, 17),
	},
}

var wrapIcon = gfx.Icon{ViewBox: 24, Stroke: 1.6, Cap: gfx.CapRound, Join: gfx.JoinRound,
	Commands: []gfx.PathCommand{gfx.MoveTo(4, 5), gfx.LineTo(20, 5), gfx.MoveTo(4, 10), gfx.LineTo(17, 10), gfx.LineTo(20, 12), gfx.LineTo(20, 15), gfx.LineTo(17, 17), gfx.LineTo(10, 17), gfx.MoveTo(13, 14), gfx.LineTo(10, 17), gfx.LineTo(13, 20), gfx.MoveTo(4, 17), gfx.LineTo(6, 17)},
}
var copyIcon = gfx.Icon{ViewBox: 24, Stroke: 1.6, Cap: gfx.CapRound, Join: gfx.JoinRound,
	Commands: []gfx.PathCommand{gfx.MoveTo(8, 8), gfx.LineTo(20, 8), gfx.LineTo(20, 21), gfx.LineTo(8, 21), gfx.LineTo(8, 8), gfx.MoveTo(15, 4), gfx.LineTo(4, 4), gfx.LineTo(4, 16)},
}
var exportIcon = gfx.Icon{ViewBox: 24, Stroke: 1.6, Cap: gfx.CapRound, Join: gfx.JoinRound,
	Commands: []gfx.PathCommand{gfx.MoveTo(5, 15), gfx.LineTo(5, 20), gfx.LineTo(19, 20), gfx.LineTo(19, 15), gfx.MoveTo(12, 16), gfx.LineTo(12, 3), gfx.MoveTo(7, 8), gfx.LineTo(12, 3), gfx.LineTo(17, 8)},
}
var expandIcon = gfx.Icon{ViewBox: 24, Stroke: 1.6, Cap: gfx.CapRound, Join: gfx.JoinRound,
	Commands: []gfx.PathCommand{gfx.MoveTo(7, 8), gfx.LineTo(12, 3), gfx.LineTo(17, 8), gfx.MoveTo(7, 16), gfx.LineTo(12, 21), gfx.LineTo(17, 16), gfx.MoveTo(4, 12), gfx.LineTo(20, 12)},
}
var collapseIcon = gfx.Icon{ViewBox: 24, Stroke: 1.6, Cap: gfx.CapRound, Join: gfx.JoinRound,
	Commands: []gfx.PathCommand{gfx.MoveTo(7, 3), gfx.LineTo(12, 8), gfx.LineTo(17, 3), gfx.MoveTo(7, 21), gfx.LineTo(12, 16), gfx.LineTo(17, 21), gfx.MoveTo(4, 12), gfx.LineTo(20, 12)},
}

var settingsIcon = gfx.Icon{ViewBox: 24, Stroke: 1.6, Cap: gfx.CapRound, Join: gfx.JoinRound,
	Commands: []gfx.PathCommand{
		gfx.MoveTo(10, 3), gfx.LineTo(14, 3), gfx.LineTo(14.7, 5.8), gfx.LineTo(16.6, 6.9),
		gfx.LineTo(19.4, 6.1), gfx.LineTo(21.4, 9.5), gfx.LineTo(19.4, 11.6), gfx.LineTo(19.4, 12.4),
		gfx.LineTo(21.4, 14.5), gfx.LineTo(19.4, 17.9), gfx.LineTo(16.6, 17.1), gfx.LineTo(14.7, 18.2),
		gfx.LineTo(14, 21), gfx.LineTo(10, 21), gfx.LineTo(9.3, 18.2), gfx.LineTo(7.4, 17.1),
		gfx.LineTo(4.6, 17.9), gfx.LineTo(2.6, 14.5), gfx.LineTo(4.6, 12.4), gfx.LineTo(4.6, 11.6),
		gfx.LineTo(2.6, 9.5), gfx.LineTo(4.6, 6.1), gfx.LineTo(7.4, 6.9), gfx.LineTo(9.3, 5.8), gfx.LineTo(10, 3),
		gfx.MoveTo(15, 12), gfx.CubicTo(15, 13.66, 13.66, 15, 12, 15), gfx.CubicTo(10.34, 15, 9, 13.66, 9, 12),
		gfx.CubicTo(9, 10.34, 10.34, 9, 12, 9), gfx.CubicTo(13.66, 9, 15, 10.34, 15, 12),
	},
}

var themeIcon = gfx.Icon{ViewBox: 24, Stroke: 1.6, Cap: gfx.CapRound, Join: gfx.JoinRound,
	Commands: []gfx.PathCommand{
		gfx.MoveTo(12, 4), gfx.LineTo(17.7, 6.3), gfx.LineTo(20, 12), gfx.LineTo(17.7, 17.7),
		gfx.LineTo(12, 20), gfx.LineTo(6.3, 17.7), gfx.LineTo(4, 12), gfx.LineTo(6.3, 6.3), gfx.LineTo(12, 4),
		gfx.MoveTo(12, 4), gfx.LineTo(12, 20), gfx.MoveTo(15, 7), gfx.LineTo(15, 17), gfx.MoveTo(17, 9), gfx.LineTo(17, 15),
	},
}

var minusIcon = gfx.Icon{ViewBox: 24, Stroke: 1.6, Cap: gfx.CapRound, Commands: []gfx.PathCommand{gfx.MoveTo(5, 12), gfx.LineTo(19, 12)}}
var browserIcon = gfx.Icon{ViewBox: 24, Stroke: 1.6, Cap: gfx.CapRound, Join: gfx.JoinRound, Commands: []gfx.PathCommand{
	gfx.MoveTo(4, 4), gfx.LineTo(20, 4), gfx.LineTo(20, 20), gfx.LineTo(4, 20), gfx.LineTo(4, 4),
	gfx.MoveTo(4, 9), gfx.LineTo(20, 9), gfx.MoveTo(8, 6.5), gfx.LineTo(8.1, 6.5),
}}
var imageIcon = gfx.Icon{ViewBox: 24, Stroke: 1.6, Cap: gfx.CapRound, Join: gfx.JoinRound, Commands: []gfx.PathCommand{
	gfx.MoveTo(3, 4), gfx.LineTo(21, 4), gfx.LineTo(21, 20), gfx.LineTo(3, 20), gfx.LineTo(3, 4),
	gfx.MoveTo(3, 17), gfx.LineTo(9, 11), gfx.LineTo(14, 16), gfx.LineTo(17, 13), gfx.LineTo(21, 17),
	gfx.MoveTo(16, 8), gfx.LineTo(16.1, 8),
}}

var saveIcon = gfx.Icon{ViewBox: 24, Stroke: 1.6, Cap: gfx.CapRound, Join: gfx.JoinRound, Commands: []gfx.PathCommand{
	gfx.MoveTo(5, 3), gfx.LineTo(16, 3), gfx.LineTo(21, 8), gfx.LineTo(21, 21), gfx.LineTo(3, 21), gfx.LineTo(3, 3), gfx.LineTo(5, 3),
	gfx.MoveTo(7, 3), gfx.LineTo(7, 9), gfx.LineTo(16, 9), gfx.LineTo(16, 3),
	gfx.MoveTo(7, 21), gfx.LineTo(7, 14), gfx.LineTo(17, 14), gfx.LineTo(17, 21),
}}
var searchIcon = gfx.Icon{ViewBox: 24, Stroke: 1.7, Cap: gfx.CapRound, Join: gfx.JoinRound, Commands: []gfx.PathCommand{
	gfx.MoveTo(17, 10), gfx.CubicTo(17, 13.87, 13.87, 17, 10, 17), gfx.CubicTo(6.13, 17, 3, 13.87, 3, 10),
	gfx.CubicTo(3, 6.13, 6.13, 3, 10, 3), gfx.CubicTo(13.87, 3, 17, 6.13, 17, 10), gfx.MoveTo(15, 15), gfx.LineTo(21, 21),
}}
var spreadsheetIcon = gfx.Icon{ViewBox: 24, Stroke: 1.5, Cap: gfx.CapRound, Join: gfx.JoinRound, Commands: []gfx.PathCommand{
	gfx.MoveTo(4, 3), gfx.LineTo(20, 3), gfx.LineTo(20, 21), gfx.LineTo(4, 21), gfx.LineTo(4, 3),
	gfx.MoveTo(4, 8), gfx.LineTo(20, 8), gfx.MoveTo(4, 14), gfx.LineTo(20, 14), gfx.MoveTo(10, 8), gfx.LineTo(10, 21),
}}

var passwordRecognizeIcon = gfx.Icon{ViewBox: 24, Stroke: 1.6, Cap: gfx.CapRound, Join: gfx.JoinRound, Commands: []gfx.PathCommand{
	gfx.MoveTo(3, 8), gfx.LineTo(3, 3), gfx.LineTo(8, 3), gfx.MoveTo(16, 3), gfx.LineTo(21, 3), gfx.LineTo(21, 8),
	gfx.MoveTo(3, 16), gfx.LineTo(3, 21), gfx.LineTo(8, 21), gfx.MoveTo(16, 21), gfx.LineTo(21, 21), gfx.LineTo(21, 16),
	gfx.MoveTo(7, 8), gfx.LineTo(17, 8), gfx.MoveTo(7, 12), gfx.LineTo(17, 12), gfx.MoveTo(7, 16), gfx.LineTo(13, 16),
}}

var diskWarningIcon = gfx.Icon{ViewBox: 24, Stroke: 1.7, Cap: gfx.CapRound, Join: gfx.JoinRound, Commands: []gfx.PathCommand{
	gfx.MoveTo(12, 3), gfx.LineTo(22, 20), gfx.LineTo(2, 20), gfx.ClosePath(),
	gfx.MoveTo(12, 9), gfx.LineTo(12, 13), gfx.MoveTo(12, 16.5), gfx.LineTo(12, 16.8),
}}

package editor

import "github.com/vivaui/viva/gfx"

var editorSyntaxSchemes = []string{"", "vscode", "intellij-modern", "notepad-plus-plus", "github", "ocean", "intellij-classic", "darcula", "monokai"}

func editorSyntaxSchemeLabel(scheme string) string {
	switch scheme {
	case "vscode":
		return "VS Code"
	case "intellij-modern":
		return "IntelliJ IDEA"
	case "notepad-plus-plus":
		return "Notepad++"
	case "github":
		return "GitHub"
	case "ocean":
		return "Ocean"
	case "intellij-classic":
		return "IntelliJ Classic"
	case "darcula":
		return "Darcula"
	case "monokai":
		return "Monokai"
	default:
		return uiText("EditorX 默认")
	}
}

func editorSyntaxColors(scheme string, light bool) syntaxPalette {
	colors := syntaxColors(light)
	rgb := gfx.RGB
	// Keep the app's editor background. Each family has a readable variant for
	// both surfaces, including when the OS switches the app theme.
	switch scheme {
	case "vscode":
		if light {
			colors.keyword, colors.literal, colors.number = rgb(23, 67, 163), rgb(129, 46, 140), rgb(17, 107, 72)
			colors.value, colors.comment, colors.symbol, colors.key = rgb(165, 43, 37), rgb(61, 107, 61), rgb(26, 115, 99), rgb(0, 79, 147)
			colors.call, colors.annotation = rgb(121, 91, 18), rgb(121, 80, 153)
		} else {
			colors.keyword, colors.literal, colors.number = rgb(108, 177, 224), rgb(197, 134, 192), rgb(181, 206, 168)
			colors.value, colors.comment, colors.symbol, colors.key = rgb(206, 145, 120), rgb(130, 165, 117), rgb(78, 201, 176), rgb(156, 220, 254)
			colors.call, colors.annotation = rgb(220, 220, 170), rgb(215, 174, 235)
		}
	case "intellij-modern":
		if light {
			colors.keyword, colors.literal, colors.number = rgb(40, 63, 167), rgb(154, 60, 120), rgb(32, 103, 140)
			colors.value, colors.comment, colors.symbol, colors.key = rgb(52, 113, 70), rgb(88, 103, 120), rgb(58, 87, 111), rgb(114, 70, 152)
			colors.call, colors.annotation = rgb(37, 93, 161), rgb(129, 101, 23)
		} else {
			colors.keyword, colors.literal, colors.number = rgb(222, 156, 114), rgb(215, 156, 198), rgb(117, 184, 212)
			colors.value, colors.comment, colors.symbol, colors.key = rgb(145, 189, 123), rgb(135, 147, 164), rgb(167, 181, 223), rgb(200, 166, 218)
			colors.call, colors.annotation = rgb(119, 168, 239), rgb(207, 188, 120)
		}
	case "notepad-plus-plus":
		if light {
			colors.keyword, colors.literal, colors.number = rgb(37, 38, 139), rgb(116, 68, 155), rgb(162, 39, 55)
			colors.value, colors.comment, colors.symbol, colors.key = rgb(98, 108, 18), rgb(47, 117, 58), rgb(19, 106, 116), rgb(134, 51, 120)
			colors.call, colors.annotation = rgb(115, 90, 25), rgb(124, 66, 160)
		} else {
			colors.keyword, colors.literal, colors.number = rgb(137, 172, 246), rgb(186, 160, 222), rgb(231, 156, 172)
			colors.value, colors.comment, colors.symbol, colors.key = rgb(240, 195, 159), rgb(141, 181, 141), rgb(121, 197, 191), rgb(219, 173, 141)
			colors.call, colors.annotation = rgb(227, 202, 133), rgb(183, 160, 233)
		}
	case "github":
		if light {
			colors.keyword, colors.literal, colors.number = rgb(167, 40, 62), rgb(118, 84, 156), rgb(18, 88, 166)
			colors.value, colors.comment, colors.symbol, colors.key = rgb(23, 74, 121), rgb(86, 100, 119), rgb(30, 101, 64), rgb(18, 95, 114)
			colors.call, colors.annotation = rgb(105, 70, 162), rgb(128, 86, 20)
		} else {
			colors.keyword, colors.literal, colors.number = rgb(255, 142, 138), rgb(212, 164, 255), rgb(121, 192, 255)
			colors.value, colors.comment, colors.symbol, colors.key = rgb(165, 214, 255), rgb(157, 169, 183), rgb(148, 210, 165), rgb(138, 217, 231)
			colors.call, colors.annotation = rgb(214, 181, 249), rgb(242, 199, 124)
		}
	case "ocean":
		if light {
			colors.keyword, colors.literal, colors.number = rgb(27, 86, 151), rgb(133, 52, 125), rgb(153, 67, 35)
			colors.value, colors.symbol, colors.key = rgb(0, 107, 83), rgb(0, 104, 112), rgb(55, 83, 146)
			colors.call, colors.annotation = rgb(68, 69, 153), rgb(128, 83, 14)
		} else {
			colors.keyword, colors.literal, colors.number = rgb(125, 183, 249), rgb(224, 155, 216), rgb(244, 168, 134)
			colors.value, colors.symbol, colors.key = rgb(139, 216, 174), rgb(113, 204, 218), rgb(168, 182, 242)
			colors.call, colors.annotation = rgb(184, 176, 249), rgb(236, 202, 133)
		}
	case "intellij-classic":
		if light {
			colors.keyword, colors.literal, colors.number = rgb(0, 0, 128), rgb(0, 0, 128), rgb(25, 81, 172)
			colors.value, colors.comment, colors.symbol, colors.key = rgb(0, 112, 24), rgb(92, 103, 114), rgb(104, 50, 121), rgb(0, 88, 148)
			colors.call, colors.annotation = rgb(0, 84, 113), rgb(125, 87, 0)
		} else {
			colors.keyword, colors.literal, colors.number = rgb(147, 166, 255), rgb(147, 166, 255), rgb(115, 178, 255)
			colors.value, colors.comment, colors.symbol, colors.key = rgb(141, 214, 151), rgb(150, 164, 175), rgb(204, 168, 235), rgb(135, 196, 238)
			colors.call, colors.annotation = rgb(133, 216, 218), rgb(230, 195, 123)
		}
	case "darcula":
		if light {
			colors.keyword, colors.literal, colors.number = rgb(160, 77, 13), rgb(160, 77, 13), rgb(38, 94, 138)
			colors.value, colors.comment, colors.symbol, colors.key = rgb(62, 105, 48), rgb(96, 105, 111), rgb(114, 62, 134), rgb(43, 91, 125)
			colors.call, colors.annotation = rgb(20, 105, 115), rgb(133, 84, 13)
		} else {
			colors.keyword, colors.literal, colors.number = rgb(225, 147, 81), rgb(225, 147, 81), rgb(117, 181, 217)
			colors.value, colors.comment, colors.symbol, colors.key = rgb(150, 184, 107), rgb(145, 151, 157), rgb(183, 155, 201), rgb(141, 178, 206)
			colors.call, colors.annotation = rgb(124, 193, 211), rgb(231, 190, 118)
		}
	case "monokai":
		if light {
			colors.keyword, colors.literal, colors.number = rgb(163, 29, 92), rgb(109, 50, 161), rgb(109, 50, 161)
			colors.value, colors.comment, colors.symbol, colors.key = rgb(113, 83, 8), rgb(98, 103, 89), rgb(21, 102, 98), rgb(62, 110, 27)
			colors.call, colors.annotation = rgb(25, 90, 147), rgb(145, 69, 15)
		} else {
			colors.keyword, colors.literal, colors.number = rgb(255, 99, 157), rgb(192, 155, 248), rgb(192, 155, 248)
			colors.value, colors.comment, colors.symbol, colors.key = rgb(230, 219, 116), rgb(158, 153, 128), rgb(102, 217, 239), rgb(166, 226, 46)
			colors.call, colors.annotation = rgb(131, 191, 250), rgb(242, 166, 110)
		}
	}
	return colors
}

package editor

import "github.com/vivaui/viva/gfx"

var editorSyntaxSchemes = []string{"", "intellij-classic", "darcula", "monokai"}

func editorSyntaxSchemeLabel(scheme string) string {
	switch scheme {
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
	case "intellij-classic":
		if light {
			colors.keyword, colors.literal, colors.number = rgb(0, 0, 128), rgb(0, 0, 128), rgb(25, 81, 172)
			colors.value, colors.comment, colors.symbol, colors.key = rgb(0, 112, 24), rgb(92, 103, 114), rgb(104, 50, 121), rgb(0, 88, 148)
		} else {
			colors.keyword, colors.literal, colors.number = rgb(147, 166, 255), rgb(147, 166, 255), rgb(115, 178, 255)
			colors.value, colors.comment, colors.symbol, colors.key = rgb(141, 214, 151), rgb(150, 164, 175), rgb(204, 168, 235), rgb(135, 196, 238)
		}
	case "darcula":
		if light {
			colors.keyword, colors.literal, colors.number = rgb(160, 77, 13), rgb(160, 77, 13), rgb(38, 94, 138)
			colors.value, colors.comment, colors.symbol, colors.key = rgb(62, 105, 48), rgb(96, 105, 111), rgb(114, 62, 134), rgb(43, 91, 125)
		} else {
			colors.keyword, colors.literal, colors.number = rgb(225, 147, 81), rgb(225, 147, 81), rgb(117, 181, 217)
			colors.value, colors.comment, colors.symbol, colors.key = rgb(150, 184, 107), rgb(145, 151, 157), rgb(183, 155, 201), rgb(141, 178, 206)
		}
	case "monokai":
		if light {
			colors.keyword, colors.literal, colors.number = rgb(163, 29, 92), rgb(109, 50, 161), rgb(109, 50, 161)
			colors.value, colors.comment, colors.symbol, colors.key = rgb(113, 83, 8), rgb(98, 103, 89), rgb(21, 102, 98), rgb(62, 110, 27)
		} else {
			colors.keyword, colors.literal, colors.number = rgb(255, 99, 157), rgb(192, 155, 248), rgb(192, 155, 248)
			colors.value, colors.comment, colors.symbol, colors.key = rgb(230, 219, 116), rgb(158, 153, 128), rgb(102, 217, 239), rgb(166, 226, 46)
		}
	}
	return colors
}

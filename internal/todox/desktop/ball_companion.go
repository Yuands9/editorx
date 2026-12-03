package desktop

import (
	"math"
	"sync"
)

type companionArtwork struct {
	outline faceShape
	ink     uint32
	texture func() []uint32
}

var companions = newCompanionArtwork()

func newCompanionArtwork() [5]companionArtwork {
	artwork := [5]companionArtwork{
		{ink: 0xfff2da, outline: companionOutline(facePoint{0, -.71}, [][3]facePoint{
			{{.09, -.71}, {.18, -.70}, {.26, -.68}},
			{{.34, -.73}, {.50, -.98}, {.60, -.95}},
			{{.72, -.93}, {.76, -.66}, {.79, -.43}},
			{{.81, -.31}, {.95, -.21}, {.98, .07}},
			{{1.025, .49}, {.57, .92}, {0, .92}},
			{{-.57, .92}, {-1.025, .49}, {-.98, .07}},
			{{-.95, -.21}, {-.81, -.31}, {-.79, -.43}},
			{{-.76, -.66}, {-.72, -.93}, {-.60, -.95}},
			{{-.50, -.98}, {-.34, -.73}, {-.26, -.68}},
			{{-.18, -.70}, {-.09, -.71}, {0, -.71}},
		})},
		{ink: 0x48244c, outline: companionOutline(facePoint{0, -.94}, [][3]facePoint{
			{{.60, -.94}, {.96, -.49}, {.97, .13}},
			{{.98, .44}, {1.09, .61}, {.93, .72}},
			{{.76, .86}, {.61, .64}, {.43, .71}},
			{{.26, .77}, {.17, .88}, {0, .88}},
			{{-.20, .88}, {-.28, .75}, {-.44, .73}},
			{{-.61, .68}, {-.77, .88}, {-.94, .73}},
			{{-1.09, .61}, {-.97, .44}, {-.97, .13}},
			{{-.96, -.49}, {-.60, -.94}, {0, -.94}},
		})},
		{ink: 0x43283c, outline: companionOutline(facePoint{-.14, -.92}, [][3]facePoint{
			{{.21, -1.05}, {.51, -.73}, {.78, -.30}},
			{{.99, .02}, {1.12, .31}, {.98, .53}},
			{{.81, .80}, {.41, .88}, {.01, .88}},
			{{-.38, .88}, {-.78, .81}, {-.96, .55}},
			{{-1.12, .33}, {-.98, .03}, {-.78, -.29}},
			{{-.57, -.62}, {-.37, -.87}, {-.14, -.92}},
		})},
		{ink: 0x292c3a, outline: companionOutline(facePoint{-.10, -.96}, [][3]facePoint{
			{{.35, -.97}, {.66, -.71}, {.78, -.31}},
			{{.88, -.02}, {1.12, .35}, {.99, .57}},
			{{.85, .82}, {.63, .73}, {.49, .67}},
			{{.33, .65}, {.29, .93}, {.03, .92}},
			{{-.23, .93}, {-.32, .70}, {-.49, .71}},
			{{-.65, .73}, {-.71, .86}, {-.91, .73}},
			{{-1.14, .59}, {-1.05, .43}, {-.95, .25}},
			{{-.87, .09}, {-.92, -.18}, {-.87, -.35}},
			{{-.76, -.72}, {-.48, -.96}, {-.10, -.96}},
		})},
		{ink: 0x202f51, outline: companionOutline(facePoint{0, -.91}, [][3]facePoint{
			{{.70, -.94}, {1.00, -.74}, {1.01, -.16}},
			{{1.05, .37}, {1.01, .66}, {.70, .80}},
			{{.40, .94}, {-.40, .94}, {-.70, .80}},
			{{-1.01, .66}, {-1.05, .37}, {-1.01, -.16}},
			{{-1.00, -.74}, {-.70, -.94}, {0, -.91}},
		})},
	}
	for i := range artwork {
		material := BallCat + BallMaterial(i)
		outline := artwork[i].outline
		artwork[i].texture = sync.OnceValue(func() []uint32 { return renderCompanion(material, outline) })
	}
	return artwork
}

func companionOutline(start facePoint, curves [][3]facePoint) faceShape {
	return faceShape{points: cubicOutline(start, 12, curves...)}
}

func companionFor(material BallMaterial) *companionArtwork {
	index := int(material) - int(BallCat)
	if index < 0 || index >= len(companions) {
		return nil
	}
	return &companions[index]
}

const companionTextureSize = 176
const companionTextureExtent = 1.14

// The body texture is generated once per style. Hover and gaze only redraw the
// animated eyes and resample the body at its current scale.
func renderCompanion(material BallMaterial, outline faceShape) []uint32 {
	const size = companionTextureSize
	const scale = size / (2 * companionTextureExtent)
	texture := make([]uint32, size*size)
	for row := range size {
		y := (float64(row)+.5)/scale - companionTextureExtent
		for column := range size {
			x := (float64(column)+.5)/scale - companionTextureExtent
			edge := outline.distance(x, y)
			alpha := coverage(edge * scale)
			if alpha == 0 {
				continue
			}
			color, opacity := companionColor(material, x, y, edge, outline)
			alpha = alpha * opacity / 255
			texture[row*size+column] = alpha<<24 | blendRGB(0, color, alpha)
		}
	}
	return texture
}

func (art *ballArtwork) companionPixel(x, y, scale float64, shadow uint32) uint32 {
	body := sampleCompanion(art.companion, x, y)
	alpha := body >> 24
	base := shadow<<24 | blendRGB(0, ballShadowColor, shadow)
	switch art.material {
	case BallWhiteSatin:
		if x > .74 && x < 1.13 && y > -1.02 && y < -.65 {
			sparkle := coverage(satinSparkle.distance(x, y) * scale)
			base = companionOver(base, sparkle<<24|blendRGB(0, 0xf2f1ff, sparkle))
		}
	case BallIceMist:
		if y > .37 && y < .79 {
			fog := smoothstep(1 - math.Hypot((math.Abs(x)-.96)/.22, (y-.57)/.22))
			opacity := uint32(48 * fog)
			base = companionOver(base, opacity<<24|blendRGB(0, 0xc4dbff, opacity))
		}
	}
	if alpha == 0 {
		return base
	}
	if art.focused {
		edgeAlpha := sampleCompanion(art.companion, x*1.04, y*1.04) >> 24
		rim := (alpha - min(alpha, edgeAlpha)) * 3 / 4
		body = alpha<<24 | blendRGB(body, blendRGB(0, art.rim, alpha), rim)
	}
	if ink := art.inkOpacity(x, y, scale) * alpha / 255; ink != 0 {
		body = companionOver(body, ink<<24|blendRGB(0, art.ink, ink))
	}
	return companionOver(base, body)
}

func sampleCompanion(texture []uint32, x, y float64) uint32 {
	const size = companionTextureSize
	const scale = size / (2 * companionTextureExtent)
	x = (x+companionTextureExtent)*scale - .5
	y = (y+companionTextureExtent)*scale - .5
	if x < 0 || y < 0 || x >= size-1 || y >= size-1 {
		return 0
	}
	column, row := int(x), int(y)
	dx, dy := uint32(255*(x-float64(column))), uint32(255*(y-float64(row)))
	offset := row*size + column
	top := blendCompanionPixel(texture[offset], texture[offset+1], dx)
	bottom := blendCompanionPixel(texture[offset+size], texture[offset+size+1], dx)
	return blendCompanionPixel(top, bottom, dy)
}

func blendCompanionPixel(from, to, weight uint32) uint32 {
	alpha := ((from>>24)*(255-weight) + (to>>24)*weight + 127) / 255
	return alpha<<24 | blendRGB(from, to, weight)
}

func companionOver(background, foreground uint32) uint32 {
	alpha := foreground >> 24
	if background == 0 || alpha == 255 {
		return foreground
	}
	remain := 255 - alpha
	outAlpha := alpha + ((background>>24)*remain+127)/255
	return outAlpha<<24 | ((foreground & 0xffffff) + blendRGB(0, background, remain))
}

var satinSparkle = companionOutline(facePoint{.92, -1.00}, [][3]facePoint{
	{{.96, -.94}, {.94, -.88}, {1.08, -.83}},
	{{.96, -.79}, {.97, -.76}, {.92, -.67}},
	{{.87, -.77}, {.87, -.79}, {.76, -.83}},
	{{.88, -.88}, {.88, -.92}, {.92, -1.00}},
})

func companionColor(material BallMaterial, x, y, edge float64, outline faceShape) (uint32, uint32) {
	light := clampUnit(.64 - .21*x - .24*y + .20*smoothstep(edge/.53) - .11*smoothstep((.17-edge)/.17))
	satin := func(shade, highlight uint32) uint32 { return tintMaterial(shade, highlight, light) }
	switch material {
	case BallCat:
		charcoal := satin(0x101116, 0x3b3e47)
		edgeLight := smoothstep((.144-edge)/.144) * smoothstep((.36-.40*x-.58*y)/.84)
		return tintMaterial(charcoal, 0x818792, .29*edgeLight), 255
	case BallJellyGhost:
		shell := satin(0xb195d0, 0xf6e2ff)
		coreEdge := .70 * outline.distance(x/.76, (y-.07)/.70)
		core := smoothstep((coreEdge + .035) / .10)
		color := tintMaterial(shell, satin(0xe66c51, 0xffad95), core)
		reflectionX, reflectionY := x+.48, y+.58
		glint := 1 - math.Hypot((.82*reflectionX-.57*reflectionY)/.30, (.57*reflectionX+.82*reflectionY)/.065)
		color = tintMaterial(color, 0xfff8fb, .77*smoothstep(glint*2.25))
		rim := smoothstep((.11-edge)/.11) * smoothstep((.60-.29*x-.18*y)/.90)
		return tintMaterial(color, 0xfff8ff, .44*rim), 212 + uint32(43*max(core, rim))
	case BallWhiteSatin:
		satinWhite := satin(0xc4cbdf, 0xfffcfa)
		blueEdge := smoothstep((.56+x+.21*y)/1.55) * smoothstep((.22-edge)/.22)
		color := tintMaterial(satinWhite, 0xb9cefb, .44*blueEdge)
		hem := smoothstep((y-.51)/.33) * smoothstep((.15-edge)/.15)
		flutes := math.Exp(-math.Pow((x+.47)/.17, 2)) + math.Exp(-math.Pow((x-.57)/.15, 2))
		color = tintMaterial(color, 0xadb9db, .63*hem*min(1, flutes))
		lightEdge := smoothstep((.23-edge)/.23) * smoothstep((.04-.7*x-.5*y)/.78)
		return tintMaterial(color, 0xfffdfa, .41*lightEdge), 255
	case BallIceMist:
		ice := satin(0x728fbe, 0xd9e9ff)
		rim := smoothstep((.30 - edge) / .30)
		ice = tintMaterial(ice, 0x93b7ee, .51*rim*smoothstep((.18+x+y)/1.24))
		reflection := smoothstep((.13-edge)/.13) * smoothstep((.45-.40*x-.59*y)/.87)
		ice = tintMaterial(ice, 0xf5fcff, .62*reflection)
		frost := smoothstep(1 - math.Hypot((math.Abs(x)-.66)/.35, (y-.58)/.24))
		return tintMaterial(ice, 0xe7f4ff, .47*frost), 242 + uint32(13*max(frost, 1-rim))
	default: // BallLayeredMochi.
		violet := satin(0x8976ac, 0xc6b3ec)
		mint := satin(0x63aa98, 0xb8ecd1)
		bottom := .59 + .092*math.Cos(2.76*(x+.16))
		base := tintMaterial(violet, mint, smoothstep((bottom-y)*40+.5))
		cream := satin(0xe9cdb9, 0xfff8ef)
		top := .26 + .14*math.Cos(2.92*(x+.23))
		return tintMaterial(base, cream, smoothstep((top-y)*36+.5)), 255
	}
}

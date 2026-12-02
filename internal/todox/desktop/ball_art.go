package desktop

import (
	"math"
	"time"
)

type BallEyes uint8

const (
	BallEyesBean BallEyes = iota
	BallEyesArc
	BallEyesStar
	BallEyesPixel
)

type BallMaterial uint8

const (
	BallClassic BallMaterial = iota
	BallPearl
	BallCeramicKey
	BallCat
	BallJellyGhost
	BallLayeredMochi
	BallWhiteSatin
	BallIceMist
)

type BallAppearance struct {
	Material BallMaterial
	Eyes     BallEyes
}

func ParseBallAppearance(material, eyes string) BallAppearance {
	var result BallAppearance
	switch material {
	case "pearl":
		result.Material = BallPearl
	case "ceramic-key":
		result.Material = BallCeramicKey
	case "folded-ear":
		result.Material = BallCat
	case "jelly-ghost":
		result.Material = BallJellyGhost
	case "layered-mochi":
		result.Material = BallLayeredMochi
	case "white-satin":
		result.Material = BallWhiteSatin
	case "ice-mist":
		result.Material = BallIceMist
	}
	switch eyes {
	case "b":
		result.Eyes = BallEyesArc
	case "c":
		result.Eyes = BallEyesStar
	case "d":
		result.Eyes = BallEyesPixel
	}
	return result
}

type facePoint struct{ x, y float64 }

type faceShape struct {
	points                   []facePoint
	left, top, right, bottom float64
}

type ballArtwork struct {
	highlight, shade, rim, ink uint32
	material                   BallMaterial
	growth, lift               float64
	marks                      []faceShape
	companion                  []uint32
	focused                    bool
}

var beanMark = func() []facePoint {
	points := make([]facePoint, 20)
	for i := range points {
		angle := float64(i) * 2 * math.Pi / float64(len(points))
		points[i] = facePoint{math.Cos(angle), math.Sin(angle)}
	}
	return points
}()

var (
	diamondMark = []facePoint{{-.12, -.94}, {.12, -.94}, {.94, -.12}, {.94, .12}, {.12, .94}, {-.12, .94}, {-.94, .12}, {-.94, -.12}}
	starMark    = []facePoint{{0, -1}, {.22, -.22}, {1, 0}, {.22, .22}, {0, 1}, {-.22, .22}, {-1, 0}, {-.22, -.22}}
	pixelMark   = []facePoint{{-1, -1}, {1, -1}, {1, 1}, {-1, 1}}
	flagMark    = []facePoint{{-1, 1}, {-1, -1}, {-.66, -1}, {.98, -.54}, {-.66, .02}, {-.66, 1}}
	checkMark   = []facePoint{{-1, -.05}, {-.70, -.36}, {-.26, .07}, {.73, -.94}, {1, -.63}, {-.26, .76}}
	// B has a shorter, softer stroke on the left and a longer sweep on the right.
	brushHook = brushOutline(facePoint{-.91, -.24},
		[3]facePoint{{-.77, -.43}, {-.35, -.14}, {-.02, -.10}},
		[3]facePoint{{.34, -.06}, {.71, -.37}, {.92, -.24}},
		[3]facePoint{{1.17, -.05}, {.62, .46}, {.04, .47}},
		[3]facePoint{{-.49, .48}, {-1.11, -.04}, {-.91, -.24}},
	)
	brushSweep = brushOutline(facePoint{-.95, -.14},
		[3]facePoint{{-.70, -.32}, {-.44, .00}, {-.08, .03}},
		[3]facePoint{{.35, .06}, {.67, -.27}, {.91, -.24}},
		[3]facePoint{{1.18, -.18}, {.57, .46}, {-.04, .49}},
		[3]facePoint{{-.65, .50}, {-1.14, .03}, {-.95, -.14}},
	)
	smileMark = brushOutline(facePoint{-.95, .36},
		[3]facePoint{{-.70, -.20}, {-.31, -.49}, {0, -.49}},
		[3]facePoint{{.33, -.49}, {.72, -.20}, {.95, .36}},
		[3]facePoint{{.99, .62}, {.71, .56}, {.58, .36}},
		[3]facePoint{{.27, -.08}, {-.27, -.08}, {-.58, .36}},
		[3]facePoint{{-.72, .57}, {-.99, .61}, {-.95, .36}},
	)
)

func brushOutline(start facePoint, curves ...[3]facePoint) []facePoint {
	return cubicOutline(start, 5, curves...)
}

func cubicOutline(start facePoint, steps int, curves ...[3]facePoint) []facePoint {
	points := make([]facePoint, 1, 1+steps*len(curves))
	points[0] = start
	for _, curve := range curves {
		for step := 1; step <= steps; step++ {
			t := float64(step) / float64(steps)
			s := 1 - t
			points = append(points, facePoint{
				s*s*s*start.x + 3*s*s*t*curve[0].x + 3*s*t*t*curve[1].x + t*t*t*curve[2].x,
				s*s*s*start.y + 3*s*s*t*curve[0].y + 3*s*t*t*curve[1].y + t*t*t*curve[2].y,
			})
		}
		start = curve[2]
	}
	return points
}

func newBallArtwork(light, focused bool, appearance BallAppearance, face ballFace) ballArtwork {
	art := ballArtwork{highlight: 0x414c60, shade: 0x141b28, rim: 0x62718a, ink: 0xfffaf3}
	if light {
		art = ballArtwork{highlight: 0xfffdf8, shade: 0xc2ccde, rim: 0xaebdd1, ink: 0x1c293d}
	}
	switch appearance.Material {
	case BallPearl:
		art = ballArtwork{highlight: 0xfffcf5, shade: 0xa4adce, rim: 0xf5cde0, ink: 0x33354b}
	case BallCeramicKey:
		art = ballArtwork{highlight: 0xe6fff2, shade: 0x34766c, rim: 0x9bd5c5, ink: 0x28554d}
		if light {
			art.rim = 0x4e887a
		}
	}
	art.material, art.growth, art.lift = appearance.Material, face.growth, ballLiftFactor*face.up
	if appearance.Material == BallCeramicKey {
		art.pixelGlyph([]string{"###.###.###", "#...#...#..", "##..###.#..", "#.....#.#..", "###.###.###"}, -.37, -.59, .054)
	}
	if companion := companionFor(appearance.Material); companion != nil {
		art.companion, art.ink, art.focused = companion.texture(), companion.ink, focused
	}
	if focused {
		art.rim = 0x88a9e1
		if light {
			art.rim = 0x668ac4
		}
	}
	x := face.lookX * .82
	y := face.lookY*.84 - .04 - face.up
	if face.pose == eyesHappy {
		art.addCelebration(appearance.Eyes, x, y, face.sparkle)
		return art
	}
	// Each task gesture has its own silhouette, including for pixel eyes.
	// Keep the mark inside the face so all materials retain their hit area.
	switch face.pose {
	case eyesLaunching:
		art.mark(flagMark, .45, -.48, .195*face.gesture, .245*face.gesture, -.10)
	case eyesNodding:
		art.mark(checkMark, .47, -.44, .225*face.gesture, .215*face.gesture, 0)
	case eyesResting:
		for _, cx := range [...]float64{.36, .54} {
			art.mark(pixelMark, cx, -.45, .047*face.gesture, .17*face.gesture, 0)
		}
	}

	tilt := face.lookX*.31 + face.lookY*.13
	if face.pose == eyesDragging {
		tilt += .18
	}
	blink := face.blink
	if face.pose == eyesPressed {
		blink = max(blink, .79)
	}
	open := (1 + face.openness) * (1 - .82*blink)
	switch appearance.Eyes {
	case BallEyesArc:
		art.mark(brushHook, x-.28, y-.052, .213, .247*open, tilt)
		art.mark(brushSweep, x+.255, y-.042, .258, .245*open, tilt)
	case BallEyesStar:
		art.mark(diamondMark, x-.236, y-.045, .195, .226*open, tilt)
		art.mark(diamondMark, x+.236, y-.035, .176, .208*open, tilt)
	case BallEyesPixel:
		if blink > .64 {
			art.mark(pixelMark, x-.235, y, .12, .035, 0)
			art.mark(pixelMark, x+.235, y, .12, .035, 0)
			break
		}
		eye := []string{".#.", "###", "###", ".#."}
		art.pixelGlyph(eye, x-.235, y-.04, .101)
		art.pixelGlyph(eye, x+.235, y-.04, .101)
	default:
		spacing, width, height := .232, 1.0, 1.0
		if art.companion != nil {
			spacing, width, height = .207, .73, .88
		}
		art.mark(beanMark, x-spacing, y-.039, .151*width, (.185-face.lookX*.044)*open*height, tilt+.03)
		art.mark(beanMark, x+spacing, y-.042, .156*width, (.193+face.lookX*.044)*open*height, tilt)
	}
	if face.pose == eyesSurprised && appearance.Eyes != BallEyesPixel {
		art.mark(diamondMark, x*.25+.51, y-.34, .033, .099, .40)
	}
	return art
}

func (art *ballArtwork) addCelebration(eyes BallEyes, x, y, sparkle float64) {
	switch eyes {
	case BallEyesPixel:
		roof := []string{"..##..", ".####.", "##..##"}
		art.pixelGlyph(roof, x*.55-.29, y, .065)
		art.pixelGlyph(roof, x*.55+.29, y, .065)
		if sparkle > .24 {
			art.pixelGlyph([]string{".#.", "###", ".#."}, .54, -.47, .054)
		}
	case BallEyesStar:
		bloom := .19 + .095*sparkle
		art.mark(starMark, x*.55-.19, y-.06, bloom, bloom*1.2, 0)
		art.mark([]facePoint{{-1, -.30}, {-.71, -.65}, {0, .10}, {.71, -.65}, {1, -.30}, {0, .76}},
			x*.55+.35, y+.057, .17, .128, 0)
		if sparkle > 0 {
			art.mark(starMark, x*.3-.50, y-.39, .095*sparkle, .095*sparkle, 0)
		}
	default:
		eyeWidth := .20
		if eyes == BallEyesArc {
			eyeWidth = .24
		}
		art.mark(smileMark, x*.56-.245, y, eyeWidth, .20, -.04)
		art.mark(smileMark, x*.56+.245, y, eyeWidth, .20, .04)
		if sparkle > 0 {
			r := (.10 + .13*sparkle) * math.Min(1, sparkle*2)
			art.mark(starMark, .55, -.49, r, r*1.10, 0)
			if eyes == BallEyesArc && sparkle > .5 {
				art.mark(starMark, .35, -.61, .078*sparkle, .078*sparkle, 0)
			}
		}
	}
}

func (art *ballArtwork) pixelGlyph(rows []string, x, y, unit float64) {
	top := y - float64(len(rows)-1)*unit/2
	for row, pixels := range rows {
		left := x - float64(len(pixels)-1)*unit/2
		for col, pixel := range pixels {
			if pixel == '#' {
				cx, cy := left+float64(col)*unit, top+float64(row)*unit
				half := unit * .51
				art.marks = append(art.marks, faceShape{left: cx - half, top: cy - half, right: cx + half, bottom: cy + half})
			}
		}
	}
}

func (art *ballArtwork) mark(outline []facePoint, x, y, width, height, angle float64) {
	if width <= 0 || height <= 0 {
		return
	}
	sin, cos := math.Sincos(angle)
	shape := faceShape{points: make([]facePoint, len(outline)), left: 2, top: 2, right: -2, bottom: -2}
	for i, point := range outline {
		u, v := point.x*width, point.y*height
		point = facePoint{x + cos*u - sin*v, y + sin*u + cos*v}
		shape.points[i] = point
		shape.left, shape.right = min(shape.left, point.x), max(shape.right, point.x)
		shape.top, shape.bottom = min(shape.top, point.y), max(shape.bottom, point.y)
	}
	art.marks = append(art.marks, shape)
}

func (shape faceShape) opacity(x, y, scale float64) uint32 {
	if len(shape.points) == 0 {
		if x >= shape.left && x < shape.right && y >= shape.top && y < shape.bottom {
			return 255
		}
		return 0
	}
	pad := .5 / scale
	if x < shape.left-pad || x > shape.right+pad || y < shape.top-pad || y > shape.bottom+pad {
		return 0
	}
	return coverage(shape.distance(x, y) * scale)
}

func (shape faceShape) distance(x, y float64) float64 {
	inside := false
	closest := 4.0
	from := shape.points[len(shape.points)-1]
	for _, to := range shape.points {
		dx, dy := to.x-from.x, to.y-from.y
		if (from.y > y) != (to.y > y) && x < from.x+(y-from.y)*dx/dy {
			inside = !inside
		}
		if length := dx*dx + dy*dy; length > 0 {
			t := max(0, min(1, ((x-from.x)*dx+(y-from.y)*dy)/length))
			px, py := x-from.x-dx*t, y-from.y-dy*t
			closest = min(closest, px*px+py*py)
		}
		from = to
	}
	distance := math.Sqrt(closest)
	if !inside {
		distance = -distance
	}
	return distance
}

const ballRadius = .82
const ballCenterOffset = .073
const ballLiftFactor = .19
const ballShadowColor = 0x2d3446

func (art *ballArtwork) pixel(x, y, size int) uint32 {
	center := float64(size) / 2
	nx, ny := (float64(x)+.5-center)/center, (float64(y)+.5-center)/center
	radius := ballRadius + art.growth
	xf, yf := nx/radius, (ny+ballCenterOffset+art.lift)/radius
	var shadow uint32
	shadowWidth, shadowY, shadowOpacity := .43, .855, 44.0
	if art.material == BallCeramicKey {
		shadowWidth, shadowY, shadowOpacity = .61, .80, 34
	}
	if art.companion != nil {
		shadowWidth, shadowY, shadowOpacity = .63, .79, 31
	}
	if ny > shadowY-.078 {
		depth := max(0, 1-math.Hypot(nx/(shadowWidth+art.growth/2), (ny-shadowY)/.078))
		shadow = uint32(shadowOpacity * depth * depth)
	}
	if art.companion != nil {
		return art.companionPixel(xf, yf, radius*center, shadow)
	}
	edge := ballBodyDistance(art.material, xf, yf)
	distance := edge * radius * center
	coverageAlpha := coverage(distance)
	if coverageAlpha == 0 {
		return shadow<<24 | blendRGB(0, ballShadowColor, shadow)
	}
	body, opacity := art.bodySurface(xf, yf, edge)
	alpha := coverageAlpha * opacity / 255
	color := blendRGB(body, art.rim, uint32(54)*(255-coverage(distance-.65))/255)
	if shadow != 0 && alpha != 255 {
		shadow = shadow * (255 - alpha) / 255
		if shadow != 0 {
			color = blendRGB(color, ballShadowColor, shadow*255/(alpha+shadow))
			alpha += shadow
		}
	}
	ink := art.inkOpacity(xf, yf, radius*center) * coverageAlpha / 255
	if ink != 0 {
		alpha = ink + alpha*(255-ink)/255
		color = blendRGB(color, art.ink, ink*255/alpha)
	}
	return alpha<<24 | blendRGB(0, color, alpha)
}

func (art *ballArtwork) inkOpacity(x, y, scale float64) uint32 {
	var ink uint32
	for _, mark := range art.marks {
		ink = max(ink, mark.opacity(x, y, scale))
	}
	return ink
}

// BallPreview renders the idle pose as premultiplied BGRA for the appearance picker.
func BallPreview(size int, light bool, appearance BallAppearance) []byte {
	return renderBall(size, light, appearance, ballFace{})
}

const BallPreviewFollowTime = 900 * time.Millisecond
const BallPreviewDuration = BallPreviewFollowTime + ballCompletionTime

// BallMotionPreview follows the pointer, then plays one completion reaction.
// Engaged is the eased 0–1 fraction of the hover effect.
func BallMotionPreview(size int, light bool, appearance BallAppearance, x, y float64, elapsed time.Duration, engaged float64) []byte {
	face := ballFace{pose: eyesAlert, lookX: .31 * max(-1, min(1, x)) * engaged,
		lookY: .26 * max(-1, min(1, y)) * engaged, openness: .10 * engaged,
		growth: ballHoverGrowth * engaged}
	if engaged > 0 && elapsed >= BallPreviewFollowTime && elapsed < BallPreviewDuration {
		face.celebrate(float64(elapsed-BallPreviewFollowTime) / float64(ballCompletionTime))
		face.up *= engaged
		face.sparkle *= engaged
	}
	return renderBall(size, light, appearance, face)
}

func renderBall(size int, light bool, appearance BallAppearance, face ballFace) []byte {
	pixels := make([]byte, size*size*4)
	drawBall(pixels, size, light, false, appearance, face)
	return pixels
}

func drawBall(pixels []byte, size int, light, focused bool, appearance BallAppearance, face ballFace) {
	art := newBallArtwork(light, focused, appearance, face)
	for y := range size {
		for x := range size {
			pixel := art.pixel(x, y, size)
			offset := (y*size + x) * 4
			pixels[offset] = byte(pixel)
			pixels[offset+1] = byte(pixel >> 8)
			pixels[offset+2] = byte(pixel >> 16)
			pixels[offset+3] = byte(pixel >> 24)
		}
	}
}

package desktop

import "math"

func ballBodyDistance(material BallMaterial, x, y float64) float64 {
	if companion := companionFor(material); companion != nil {
		return companion.outline.distance(x, y)
	}
	if material == BallCeramicKey {
		return roundedKeyDistance(x, y, 1.04, .91, .35)
	}
	return 1 - math.Hypot(x, y)
}

// roundedKeyDistance is positive inside the outline, including the curved corners.
func roundedKeyDistance(x, y, halfWidth, halfHeight, corner float64) float64 {
	dx, dy := math.Abs(x)-halfWidth+corner, math.Abs(y)-halfHeight+corner
	return corner - (math.Hypot(max(dx, 0), max(dy, 0)) + min(max(dx, dy), 0))
}

func (art *ballArtwork) bodySurface(x, y, edge float64) (color, opacity uint32) {
	if art.material == BallCeramicKey {
		return art.ceramicKeySurface(x, y), 255
	}
	radius := 1 - edge
	depth := math.Sqrt(max(0, 1-radius*radius))
	light := clampUnit(.52 - .37*y - .22*x + .15*depth)
	color = blendRGB(art.shade, art.highlight, uint32(255*light))
	if art.material == BallClassic {
		return color, 255
	}
	color = tintMaterial(color, 0xfce0ed, .64*smoothstep((.48-y+.55*x)/.94))
	color = tintMaterial(color, 0xb2eceb, .75*smoothstep((.40+y-.40*x)/.96))

	rim := smoothstep((.49 - depth) / .45)
	edgeLight := .24 + .54*smoothstep((.46-.55*x-.43*y)/.95)
	color = tintMaterial(color, art.rim, rim*edgeLight)

	// Two thin, tapered reflections follow the curvature, away from the face.
	topArc := -.83 + .40*x*x - .19*x
	topWindow := smoothstep((x+.77)/.21) * smoothstep((.21-x)/.33)
	glint := topWindow * smoothstep(1-math.Abs(y-topArc)/.058)
	bottomArc := .78 - .49*x*x - .12*x
	bottomWindow := smoothstep((x+.40)/.41) * smoothstep((.85-x)/.28)
	caustic := bottomWindow * smoothstep(1-math.Abs(y-bottomArc)/.16)
	return tintMaterial(color, 0xfffcfa, .49*glint+.26*caustic), 250 + uint32(5*rim)
}

func (art *ballArtwork) ceramicKeySurface(x, y float64) uint32 {
	side := tintMaterial(art.shade, 0x8bd5bd, .18+.40*smoothstep((.45-.48*x-.32*y)/.98))
	faceEdge := roundedKeyDistance(x*(1-.06*y)+.018, y+.16, .92, .73, .27)
	if faceEdge < -.035 {
		return side
	}
	face := tintMaterial(0x8ac8b2, art.highlight, .39+.51*smoothstep((.65-y-.30*x)/1.36))
	glaze := smoothstep(1-math.Abs(faceEdge-.035)/.083) * smoothstep((.26-y-.29*x)/.74)
	face = tintMaterial(face, 0xffffff, .46*glaze)
	return tintMaterial(side, face, smoothstep((faceEdge+.035)/.066))
}

func clampUnit(value float64) float64 {
	return max(0, min(1, value))
}

func smoothstep(value float64) float64 {
	value = clampUnit(value)
	return value * value * (3 - 2*value)
}

func tintMaterial(color, tint uint32, weight float64) uint32 {
	return blendRGB(color, tint, uint32(255*weight))
}

package desktop

import "math"

func (art *ballArtwork) bodySurface(x, y, radius float64) (color, opacity uint32) {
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

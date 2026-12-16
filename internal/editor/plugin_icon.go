package editor

import (
	"encoding/xml"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"

	"github.com/vivaui/viva/gfx"
)

// Only solid SVG paths are imported. The native painter never receives SVG
// markup, embedded images, external references, styles or executable content.
func parsePluginIcon(data []byte) gfx.Icon {
	var svg struct {
		XMLName xml.Name `xml:"svg"`
		ViewBox string   `xml:"viewBox,attr"`
		Width   float32  `xml:"width,attr"`
		Height  float32  `xml:"height,attr"`
		Fill    string   `xml:"fill,attr"`
		Shapes  []struct {
			Data      string `xml:"d,attr"`
			Fill      string `xml:"fill,attr"`
			Rule      string `xml:"fill-rule,attr"`
			Transform string `xml:"transform,attr"`
		} `xml:"path"`
	}
	if len(data) > 24<<10 || xml.Unmarshal(data, &svg) != nil || len(svg.Shapes) > 64 {
		return gfx.Icon{}
	}
	var originX, originY float32
	if svg.ViewBox != "" {
		if n, _ := fmt.Sscan(strings.ReplaceAll(svg.ViewBox, ",", " "), &originX, &originY, &svg.Width, &svg.Height); n != 4 {
			return gfx.Icon{}
		}
	}
	if !(svg.Width > 0 && svg.Width <= 4096 && svg.Height > 0 && svg.Height <= 4096) ||
		!(math.Abs(float64(originX)) <= 4096 && math.Abs(float64(originY)) <= 4096) {
		return gfx.Icon{}
	}
	icon := gfx.Icon{ViewBox: svg.Width, ViewHeight: svg.Height}
	for _, shape := range svg.Shapes {
		fill := shape.Fill
		if fill == "" {
			fill = svg.Fill
		}
		if fill == "" {
			fill = "#000"
		}
		color, ok := extensionHexColor(fill)
		if !ok || color.Alpha == 0 || shape.Transform != "" {
			continue
		}
		commands := pluginIconPath(shape.Data, originX, originY)
		if len(commands) == 0 {
			continue
		}
		layer := gfx.IconLayer{Fill: color, Commands: commands}
		if shape.Rule == "evenodd" {
			layer.FillRule = gfx.PathFillEvenOdd
		}
		icon.Layers = append(icon.Layers, layer)
	}
	return icon
}

var pluginSVGNumber = regexp.MustCompile(`^[+-]?(?:[0-9]+\.?[0-9]*|\.[0-9]+)(?:[eE][+-]?[0-9]+)?`)

func pluginIconPath(data string, originX, originY float32) []gfx.PathCommand {
	var commands []gfx.PathCommand
	var current, start, control complex128
	var instruction, previous byte
	trim := func() { data = strings.TrimLeft(data, " \t\n\r,") }
	coord := func(point complex128) (float32, float32) {
		return float32(real(point)) - originX, float32(imag(point)) - originY
	}
	cubic := func(first, second, end complex128) {
		x1, y1 := coord(first)
		x2, y2 := coord(second)
		x, y := coord(end)
		commands = append(commands, gfx.CubicTo(x1, y1, x2, y2, x, y))
	}
	for trim(); data != ""; trim() {
		if len(commands) >= 1024 {
			return nil
		}
		if ('a' <= data[0] && data[0] <= 'z') || ('A' <= data[0] && data[0] <= 'Z') {
			instruction, data = data[0], data[1:]
		}
		if instruction == 0 || len(commands) == 0 && instruction|32 != 'm' {
			return nil
		}
		kind := instruction | 32
		if kind == 'z' {
			commands = append(commands, gfx.ClosePath())
			current, instruction, previous = start, 0, kind
			continue
		}
		var count int
		switch kind {
		case 'h', 'v':
			count = 1
		case 'm', 'l', 't':
			count = 2
		case 'q', 's':
			count = 4
		case 'c':
			count = 6
		case 'a':
			count = 7
		default:
			return nil
		}
		var args [7]float64
		for index := range count {
			trim()
			if kind == 'a' && (index == 3 || index == 4) {
				if data == "" || data[0] != '0' && data[0] != '1' {
					return nil
				}
				args[index], data = float64(data[0]-'0'), data[1:]
				continue
			}
			number := pluginSVGNumber.FindString(data)
			value, err := strconv.ParseFloat(number, 64)
			if err != nil || math.Abs(value) > 4096 {
				return nil
			}
			args[index], data = value, data[len(number):]
		}
		base := complex(0, 0)
		if instruction == kind {
			base = current
		}
		var end complex128
		if count > 1 {
			end = base + complex(args[count-2], args[count-1])
		}
		switch kind {
		case 'm':
			commands = append(commands, gfx.MoveTo(coord(end)))
			start = end
			instruction = 'L' | (instruction & 32)
		case 'h', 'v', 'l':
			if kind == 'h' {
				end = complex(real(base)+args[0], imag(current))
			}
			if kind == 'v' {
				end = complex(real(current), imag(base)+args[0])
			}
			commands = append(commands, gfx.LineTo(coord(end)))
		case 'c', 's':
			first := base + complex(args[0], args[1])
			second := base + complex(args[2], args[3])
			if kind == 's' {
				first, second = current, first
				if previous == 's' || previous == 'c' {
					first = 2*current - control
				}
			}
			cubic(first, second, end)
			control = second
		case 'q', 't':
			nextControl := base + complex(args[0], args[1])
			if kind == 't' {
				nextControl = current
				if previous == 'q' || previous == 't' {
					nextControl = 2*current - control
				}
			}
			control = nextControl
			x, y := coord(control)
			x2, y2 := coord(end)
			commands = append(commands, gfx.QuadTo(x, y, x2, y2))
		case 'a':
			if args[0] == 0 || args[1] == 0 {
				commands = append(commands, gfx.LineTo(coord(end)))
			} else if current != end {
				if !pluginIconArc(current, end, args, cubic) {
					commands = append(commands, gfx.LineTo(coord(end)))
				}
			}
		}
		if math.Abs(real(end)) > 8192 || math.Abs(imag(end)) > 8192 {
			return nil
		}
		current, previous = end, kind
	}
	return commands
}

// SVG endpoint-to-center conversion followed by cubic segments of at most 90°.
func pluginIconArc(start, end complex128, args [7]float64, cubic func(complex128, complex128, complex128)) bool {
	rx, ry := math.Max(math.Abs(args[0]), 0.0001), math.Max(math.Abs(args[1]), 0.0001)
	sine, cosine := math.Sincos(args[2] * math.Pi / 180)
	rotation := complex(cosine, sine)
	delta := (start - end) / (2 * rotation)
	x, y := real(delta)/rx, imag(delta)/ry
	length := math.Hypot(x, y)
	if length < 1e-9 {
		return false
	}
	if length > 1 {
		rx, ry, x, y = rx*length, ry*length, x/length, y/length
		length = 1
	}
	scale := math.Sqrt(max(0, 1-length*length)) / length
	if args[3] == args[4] {
		scale = -scale
	}
	cx, cy := scale*y, -scale*x
	center := (start+end)/2 + rotation*complex(cx*rx, cy*ry)
	from := math.Atan2(y-cy, x-cx)
	to := math.Atan2(-y-cy, -x-cx)
	sweep := to - from
	if args[4] == 0 && sweep > 0 {
		sweep -= 2 * math.Pi
	}
	if args[4] == 1 && sweep < 0 {
		sweep += 2 * math.Pi
	}
	count := max(1, int(math.Ceil(math.Abs(sweep)/(math.Pi/2))))
	step := sweep / float64(count)
	factor := complex(4.0/3*math.Tan(step/4), 0)
	for index := range count {
		s0, c0 := math.Sincos(from + float64(index)*step)
		s1, c1 := math.Sincos(from + float64(index+1)*step)
		first := center + rotation*(complex(rx*c0, ry*s0)+factor*complex(-rx*s0, ry*c0))
		second := center + rotation*(complex(rx*c1, ry*s1)-factor*complex(-rx*s1, ry*c1))
		target := center + rotation*complex(rx*c1, ry*s1)
		if index+1 == count {
			target = end
		}
		cubic(first, second, target)
	}
	return true
}

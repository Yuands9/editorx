package editor

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

type gitUpstreamSummary struct {
	available bool
	outgoing  map[string]bool
	incoming  int
}

func readGitUpstreamSummary(ctx context.Context, git, root string) gitUpstreamSummary {
	var summary gitUpstreamSummary
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	output, err := runGitCommand(ctx, git, root, "rev-list", "--left-right", "@{upstream}...HEAD", "--")
	if err != nil {
		return summary
	}
	summary.available, summary.outgoing = true, map[string]bool{}
	for line := range strings.SplitSeq(output, "\n") {
		if commit, ok := strings.CutPrefix(line, ">"); ok {
			summary.outgoing[strings.TrimSpace(commit)] = true
		} else if strings.HasPrefix(line, "<") {
			summary.incoming++
		}
	}
	return summary
}

const gitGraphLanes = 6

type gitGraphRow struct {
	lane          int
	incoming      bool
	merge         bool
	pass, parents []int
}

// Lanes wait for a specific parent hash. A filtered gap ends a lane instead
// of connecting an unrelated visible row to the preceding commit.
func gitCommitGraph(commits []gitCommitRecord, followUnloaded bool) ([]gitGraphRow, float32) {
	positions := make(map[string]int, len(commits))
	for i, commit := range commits {
		positions[commit.hash] = i
	}
	var lanes [gitGraphLanes]string
	rows := make([]gitGraphRow, len(commits))
	lastLane := 0
	for i, commit := range commits {
		row := &rows[i]
		row.lane = slices.Index(lanes[:], commit.hash)
		row.incoming = row.lane >= 0
		if !row.incoming {
			row.lane = slices.Index(lanes[:], "")
		}
		for lane, waiting := range lanes {
			if waiting != "" && lane != row.lane {
				row.pass = append(row.pass, lane)
			}
		}
		parents := strings.Fields(commit.parents)
		row.merge = len(parents) > 1
		if row.lane < 0 {
			// A highly branched row still has a node, without a misleading link.
			row.lane = len(lanes)
			lastLane = max(lastLane, row.lane)
			continue
		}
		lanes[row.lane] = ""
		lastLane = max(lastLane, row.lane)
		for _, parent := range parents {
			if position, loaded := positions[parent]; loaded && position <= i || !loaded && !followUnloaded {
				continue
			}
			lane := slices.Index(lanes[:], parent)
			if lane < 0 {
				lane = row.lane
				if lanes[lane] != "" {
					lane = slices.Index(lanes[:], "")
				}
				if lane < 0 {
					continue
				}
				lanes[lane] = parent
			}
			row.parents = append(row.parents, lane)
			lastLane = max(lastLane, lane)
		}
	}
	return rows, float32(21 + 9*lastLane)
}

func (m *editorApp) gitLogGraphCell(c ui.C, width float32, row gitGraphRow, outgoing bool) {
	ui.Slot(c).Width(width).FillHeight().Shrink(0).Draw(func(d *ui.DrawContext) {
		height := d.Rect.Height
		middle := height / 2
		x := func(lane int) float32 { return float32(10 + lane*9) }
		colors := [...]gfx.Color{m.theme.Ring, m.theme.Success, m.theme.Danger, m.theme.MutedForeground}
		stroke := func(lane int, startX, startY, endX, endY float32) {
			path := d.Canvas.PathBuilder()
			path.MoveTo(startX, startY)
			path.LineTo(endX, endY)
			d.Canvas.DrawPath(path.Path(width, height), d.Rect, gfx.PathStyle{
				Stroke: d.Fade(colors[lane%len(colors)]), StrokeWidth: 1.35,
			})
		}
		center := x(row.lane)
		for _, lane := range row.pass {
			stroke(lane, x(lane), 0, x(lane), height)
		}
		if row.incoming {
			stroke(row.lane, center, 0, center, middle)
		}
		for _, lane := range row.parents {
			stroke(lane, center, middle, x(lane), height)
		}
		radius := float32(3)
		if row.merge || outgoing {
			radius = 4
		}
		color := colors[row.lane%len(colors)]
		if outgoing {
			color = m.theme.Success
		}
		node := gfx.Rect{X: d.Rect.X + center - radius, Y: d.Rect.Y + middle - radius, Width: radius * 2, Height: radius * 2}
		d.Canvas.Rounded(node, radius, d.Fade(color))
	})
}

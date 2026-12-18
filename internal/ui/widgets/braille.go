package widgets

import (
	"math"
	"strings"

	"github.com/charmbracelet/lipgloss"

	"github.com/RiadZX/lolstat/internal/ui/theme"
)

// Canvas is a braille drawing surface: each terminal cell holds a 2×4 grid of
// dots, so a w×h-cell canvas has 2w×4h addressable pixels. Pixel (0,0) is the
// top-left. Every cell has one colour; the last dot drawn into it wins unless
// the cell is "locked" by a higher-priority draw.
type Canvas struct {
	W, H  int // size in cells
	dots  []uint8
	color []lipgloss.Color
	prio  []int8
}

// NewCanvas makes an empty w×h-cell canvas.
func NewCanvas(w, h int) *Canvas {
	w, h = max(0, w), max(0, h)
	return &Canvas{W: w, H: h, dots: make([]uint8, w*h), color: make([]lipgloss.Color, w*h), prio: make([]int8, w*h)}
}

// PixelW and PixelH are the canvas size in dots.
func (c *Canvas) PixelW() int { return c.W * 2 }
func (c *Canvas) PixelH() int { return c.H * 4 }

var brailleBits = [4][2]uint8{{0x01, 0x08}, {0x02, 0x10}, {0x04, 0x20}, {0x40, 0x80}}

// Set lights pixel (x, y) in colour col. Out-of-range pixels are ignored.
func (c *Canvas) Set(x, y int, col lipgloss.Color) { c.SetP(x, y, col, 1) }

// SetP is Set with a priority: a cell's colour only changes when prio is at
// least the priority already used there (lines over area fills, say).
func (c *Canvas) SetP(x, y int, col lipgloss.Color, prio int8) {
	if x < 0 || y < 0 || x >= c.W*2 || y >= c.H*4 {
		return
	}
	i := (y/4)*c.W + x/2
	c.dots[i] |= brailleBits[y%4][x%2]
	if prio >= c.prio[i] {
		c.color[i], c.prio[i] = col, prio
	}
}

// Line draws a straight line between two pixels (Bresenham).
func (c *Canvas) Line(x0, y0, x1, y1 int, col lipgloss.Color) { c.LineP(x0, y0, x1, y1, col, 1) }

// LineP is Line with a priority (see SetP).
func (c *Canvas) LineP(x0, y0, x1, y1 int, col lipgloss.Color, prio int8) {
	dx, dy := absInt(x1-x0), -absInt(y1-y0)
	sx, sy := 1, 1
	if x0 > x1 {
		sx = -1
	}
	if y0 > y1 {
		sy = -1
	}
	e := dx + dy
	for {
		c.SetP(x0, y0, col, prio)
		if x0 == x1 && y0 == y1 {
			return
		}
		e2 := 2 * e
		if e2 >= dy {
			e += dy
			x0 += sx
		}
		if e2 <= dx {
			e += dx
			y0 += sy
		}
	}
}

// Empty reports whether cell (cx, cy) has no dots lit.
func (c *Canvas) Empty(cx, cy int) bool { return c.dots[cy*c.W+cx] == 0 }

// Rows renders the canvas: H lines of exactly W cells. Empty cells are spaces,
// or the result of bg(cx, cy) when bg is non-nil (for gridlines).
func (c *Canvas) Rows(bg func(cx, cy int) string) []string {
	out := make([]string, c.H)
	for y := 0; y < c.H; y++ {
		var sb strings.Builder
		for x := 0; x < c.W; x++ {
			i := y*c.W + x
			if c.dots[i] == 0 {
				if bg != nil {
					sb.WriteString(Fit(bg(x, y), 1))
				} else {
					sb.WriteByte(' ')
				}
				continue
			}
			sb.WriteString(theme.Fg(c.color[i]).Render(string(rune(0x2800 + int(c.dots[i])))))
		}
		out[y] = sb.String()
	}
	return out
}

// String renders the canvas as H lines of W cells.
func (c *Canvas) String() string { return strings.Join(c.Rows(nil), "\n") }

// ---- multi-series line chart ----

// Series is one line of a ChartMulti.
type Series struct {
	Name  string
	Vals  []float64
	Color lipgloss.Color
}

// ChartMulti draws several series as braille lines on one shared, labelled y
// axis: exactly h rows of w cells. Uses o.Min/Max/Ref/Format/AxisColor; with
// o.Area the region under the first series is shaded.
func ChartMulti(series []Series, w, h int, o ChartOpts) string {
	if h < 1 || w < 8 {
		return ""
	}
	if o.AxisColor == "" {
		o.AxisColor = "#3B4759"
	}
	lo, hi := math.Inf(1), math.Inf(-1)
	n := 0
	for _, s := range series {
		a, b := minMax(s.Vals)
		lo, hi = math.Min(lo, a), math.Max(hi, b)
		n += len(s.Vals)
	}
	if n == 0 {
		return Block(Center(theme.Fg(o.AxisColor).Render("── no data yet ──"), w), w, h)
	}
	lo, hi, aw, cw := chartAxis(lo, hi, &o, w)
	if cw < 2 {
		return ""
	}
	cv := NewCanvas(cw, h)
	ph := cv.PixelH()
	py := func(v float64) int {
		return int(math.Round(float64(ph-1) - (v-lo)/(hi-lo)*float64(ph-1)))
	}
	for si, s := range series {
		col := s.Color
		if col == "" {
			col = "#38C6FF"
		}
		v := Resample(s.Vals, cv.PixelW())
		if len(v) == 0 {
			continue
		}
		px := func(i int) int {
			if len(v) == 1 {
				return 0
			}
			return int(math.Round(float64(i) * float64(cv.PixelW()-1) / float64(len(v)-1)))
		}
		// area first, at low priority, so lines keep their colour
		if o.Area && si == 0 {
			fade := theme.Lerp(col, bgDark, 0.6)
			for i := 0; i < len(v); i++ {
				x0, x1 := px(i), px(i)
				if i+1 < len(v) {
					x1 = px(i + 1)
				}
				for x := x0; x <= x1; x++ {
					y := py(v[i])
					if x1 > x0 && i+1 < len(v) {
						f := float64(x-x0) / float64(x1-x0)
						y = py(v[i] + (v[i+1]-v[i])*f)
					}
					for yy := y + 1; yy < ph; yy += 1 {
						if (x+yy)%2 == 0 { // stippled
							cv.SetP(x, yy, fade, 0)
						}
					}
				}
			}
		}
		for i := 0; i < len(v); i++ {
			if math.IsNaN(v[i]) {
				continue
			}
			if i+1 < len(v) && !math.IsNaN(v[i+1]) {
				cv.LineP(px(i), py(v[i]), px(i+1), py(v[i+1]), col, int8(2+si))
			} else {
				cv.SetP(px(i), py(v[i]), col, int8(2+si))
			}
		}
	}
	labels, ref := axisLabels(lo, hi, h, o)
	axis := theme.Fg(o.AxisColor)
	grid := theme.Fg(theme.Lerp(o.AxisColor, bgDark, 0.45))
	rows := cv.Rows(func(cx, cy int) string {
		switch {
		case cy == ref:
			return axis.Render("┄")
		case labels[cy] != "" && !o.NoGrid:
			return grid.Render("┈")
		}
		return " "
	})
	for r := range rows {
		rows[r] = gutter(labels[r], aw, o.AxisColor) + rows[r]
	}
	return strings.Join(rows, "\n")
}

// Legend renders "━ name  ━ name" for series, fitted to w cells.
func Legend(t *theme.Theme, series []Series, w int) string {
	var parts []string
	for _, s := range series {
		parts = append(parts, theme.Fg(s.Color).Render("━━")+" "+t.Label.Render(s.Name))
	}
	return Fit(strings.Join(parts, "   "), w)
}

package widgets

import (
	"math"
	"strings"

	"github.com/charmbracelet/lipgloss"
)

// RiftSize is the width and height of Summoner's Rift in game units. The
// origin is the bottom-left corner (blue fountain).
const RiftSize = 14870.0

// Minimap is a braille canvas for map coordinates: every cell holds 2×4 dots
// with one colour, and can be overwritten by a glyph marker. Things drawn with
// a higher priority win the cell, so data stays readable over the terrain.
type Minimap struct {
	W, H  int     // size in cells
	World float64 // world units per side; RiftSize by default

	bits [][]uint8
	bcol [][]lipgloss.Color
	bpri [][]int
	gly  [][]rune
	gcol [][]lipgloss.Color
	gpri [][]int
}

// NewMinimap makes an empty w×h cell map.
func NewMinimap(w, h int) *Minimap {
	m := &Minimap{W: max(1, w), H: max(1, h), World: RiftSize}
	m.bits = make([][]uint8, m.H)
	m.bcol = make([][]lipgloss.Color, m.H)
	m.bpri = make([][]int, m.H)
	m.gly = make([][]rune, m.H)
	m.gcol = make([][]lipgloss.Color, m.H)
	m.gpri = make([][]int, m.H)
	for r := 0; r < m.H; r++ {
		m.bits[r] = make([]uint8, m.W)
		m.bcol[r] = make([]lipgloss.Color, m.W)
		m.bpri[r] = make([]int, m.W)
		m.gly[r] = make([]rune, m.W)
		m.gcol[r] = make([]lipgloss.Color, m.W)
		m.gpri[r] = make([]int, m.W)
	}
	return m
}

var brailleBit = [4][2]uint8{{0x01, 0x08}, {0x02, 0x10}, {0x04, 0x20}, {0x40, 0x80}}

// dot converts normalized coordinates (0..1, y up) to dot coordinates.
func (m *Minimap) dot(nx, ny float64) (int, int) {
	dx := int(math.Round(nx * float64(m.W*2-1)))
	dy := int(math.Round((1 - ny) * float64(m.H*4-1)))
	return dx, dy
}

// Cell converts world coordinates to the cell they fall in.
func (m *Minimap) Cell(x, y float64) (col, row int) {
	dx, dy := m.dot(x/m.World, y/m.World)
	return dx / 2, dy / 4
}

func (m *Minimap) setDot(dx, dy int, c lipgloss.Color, pri int) {
	if dx < 0 || dy < 0 || dx >= m.W*2 || dy >= m.H*4 {
		return
	}
	col, row := dx/2, dy/4
	switch {
	case pri > m.bpri[row][col]:
		m.bits[row][col] = 0 // the more important layer takes the cell
		m.bpri[row][col], m.bcol[row][col] = pri, c
	case pri < m.bpri[row][col]:
		return
	}
	m.bits[row][col] |= brailleBit[dy%4][dx%2]
	if m.bcol[row][col] == "" {
		m.bcol[row][col] = c
	}
}

// PlotN sets one dot at normalized coordinates.
func (m *Minimap) PlotN(nx, ny float64, c lipgloss.Color, pri int) {
	dx, dy := m.dot(nx, ny)
	m.setDot(dx, dy, c, pri)
}

// Plot sets one dot at world coordinates.
func (m *Minimap) Plot(x, y float64, c lipgloss.Color, pri int) {
	m.PlotN(x/m.World, y/m.World, c, pri)
}

// LineN draws a line between normalized points; every step-th dot is set
// (1 = solid, 2 = dotted).
func (m *Minimap) LineN(x1, y1, x2, y2 float64, c lipgloss.Color, pri, step int) {
	ax, ay := m.dot(x1, y1)
	bx, by := m.dot(x2, y2)
	n := max(absI(bx-ax), absI(by-ay))
	if step < 1 {
		step = 1
	}
	for i := 0; i <= n; i += step {
		t := 0.0
		if n > 0 {
			t = float64(i) / float64(n)
		}
		m.setDot(ax+int(math.Round(float64(bx-ax)*t)), ay+int(math.Round(float64(by-ay)*t)), c, pri)
	}
}

// Line draws a solid line between world points.
func (m *Minimap) Line(x1, y1, x2, y2 float64, c lipgloss.Color, pri int) {
	m.LineN(x1/m.World, y1/m.World, x2/m.World, y2/m.World, c, pri, 1)
}

// ArcN draws part of a circle around a normalized centre, angles in degrees.
func (m *Minimap) ArcN(cx, cy, r, from, to float64, c lipgloss.Color, pri, step int) {
	steps := int(r * float64(m.W*2+m.H*4) * math.Pi * (to - from) / 360)
	steps = max(steps, 4)
	if step < 1 {
		step = 1
	}
	for i := 0; i <= steps; i += step {
		a := (from + (to-from)*float64(i)/float64(steps)) * math.Pi / 180
		m.PlotN(cx+r*math.Cos(a), cy+r*math.Sin(a), c, pri)
	}
}

// MarkN puts a glyph at normalized coordinates.
func (m *Minimap) MarkN(nx, ny float64, g rune, c lipgloss.Color, pri int) {
	dx, dy := m.dot(nx, ny)
	col, row := dx/2, dy/4
	if col < 0 || row < 0 || col >= m.W || row >= m.H || pri < m.gpri[row][col] {
		return
	}
	m.gly[row][col], m.gcol[row][col], m.gpri[row][col] = g, c, pri
}

// Mark puts a glyph at world coordinates.
func (m *Minimap) Mark(x, y float64, g rune, c lipgloss.Color, pri int) {
	m.MarkN(x/m.World, y/m.World, g, c, pri)
}

// TextN writes a short label starting at normalized coordinates.
func (m *Minimap) TextN(nx, ny float64, s string, c lipgloss.Color, pri int) {
	dx, dy := m.dot(nx, ny)
	col, row := dx/2, dy/4
	for _, r := range s {
		if col >= 0 && row >= 0 && col < m.W && row < m.H && pri >= m.gpri[row][col] {
			m.gly[row][col], m.gcol[row][col], m.gpri[row][col] = r, c, pri
		}
		col++
	}
}

// RiftStyle colours the terrain sketch.
type RiftStyle struct {
	Lane, River, Blue, Red, Pit lipgloss.Color
}

// DrawRift sketches Summoner's Rift faintly: three lanes, the river, both
// bases and the two pits, at priority 1 so anything else draws over it.
func (m *Minimap) DrawRift(s RiftStyle) {
	const p = 1
	// lanes
	m.LineN(0.07, 0.20, 0.07, 0.86, s.Lane, p, 1) // top, left edge
	m.ArcN(0.14, 0.86, 0.07, 90, 180, s.Lane, p, 1)
	m.LineN(0.14, 0.93, 0.80, 0.93, s.Lane, p, 1)    // top, top edge
	m.LineN(0.20, 0.07, 0.86, 0.07, s.Lane, p, 1)    // bot, bottom edge
	m.ArcN(0.86, 0.14, 0.07, 270, 360, s.Lane, p, 1) // bot corner
	m.LineN(0.93, 0.14, 0.93, 0.80, s.Lane, p, 1)    // bot, right edge
	m.LineN(0.19, 0.19, 0.81, 0.81, s.Lane, p, 1)    // mid
	m.LineN(0.17, 0.83, 0.42, 0.58, s.River, p, 2)   // river, top half
	m.LineN(0.58, 0.42, 0.83, 0.17, s.River, p, 2)   // river, bottom half
	m.LineN(0.20, 0.84, 0.44, 0.60, s.River, p, 3)   // river bank
	m.LineN(0.56, 0.40, 0.80, 0.16, s.River, p, 3)   // river bank
	m.ArcN(0.0, 0.0, 0.17, 0, 90, s.Blue, p, 1)      // blue base
	m.ArcN(0.0, 0.0, 0.06, 0, 90, s.Blue, p, 2)      // blue fountain
	m.ArcN(1.0, 1.0, 0.17, 180, 270, s.Red, p, 1)    // red base
	m.ArcN(1.0, 1.0, 0.06, 180, 270, s.Red, p, 2)    // red fountain
	m.ArcN(0.30, 0.70, 0.035, 0, 360, s.Pit, p, 1)   // baron pit
	m.ArcN(0.70, 0.30, 0.035, 0, 360, s.Pit, p, 1)   // dragon pit
	m.TextN(0.295, 0.70, "B", s.Pit, p)              // baron label
	m.TextN(0.695, 0.30, "D", s.Pit, p)              // dragon label
	m.LineN(0.27, 0.40, 0.40, 0.27, s.Lane, p, 4)    // blue jungle hint
	m.LineN(0.60, 0.73, 0.73, 0.60, s.Lane, p, 4)    // red jungle hint
}

// Render draws the canvas as H lines of exactly W cells.
func (m *Minimap) Render() string {
	var sb strings.Builder
	for r := 0; r < m.H; r++ {
		if r > 0 {
			sb.WriteByte('\n')
		}
		// group runs of the same colour to keep the output small
		var run strings.Builder
		var runCol lipgloss.Color
		flush := func() {
			if run.Len() == 0 {
				return
			}
			if runCol == "" {
				sb.WriteString(run.String())
			} else {
				sb.WriteString(lipgloss.NewStyle().Foreground(runCol).Render(run.String()))
			}
			run.Reset()
		}
		for c := 0; c < m.W; c++ {
			ch, col := ' ', lipgloss.Color("")
			switch {
			case m.gly[r][c] != 0:
				ch, col = m.gly[r][c], m.gcol[r][c]
			case m.bits[r][c] != 0:
				ch, col = rune(0x2800+int(m.bits[r][c])), m.bcol[r][c]
			}
			if col != runCol {
				flush()
				runCol = col
			}
			run.WriteRune(ch)
		}
		flush()
	}
	return sb.String()
}

func absI(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

package widgets

import (
	"math"
	"strings"

	"github.com/charmbracelet/lipgloss"

	"github.com/RiadZX/lolstat/internal/ui/theme"
)

// HeatmapOpts configure Heatmap. Vals is indexed [row][col]; NaN marks an
// empty cell (drawn as a dim dot).
type HeatmapOpts struct {
	Vals     [][]float64
	Rows     []string // row labels, e.g. Mon..Sun
	Cols     []string // column labels, e.g. 0..23; sparse labels are fine ("" skips)
	Min, Max *float64 // colour range; nil means auto
	// Ramp maps 0..1 to a colour; defaults to the theme's Ramp.
	Ramp func(float64) lipgloss.Color
	// Legend adds a "low ▪▪▪▪▪ high" scale row at the bottom when there is room.
	Legend bool
	// Format formats Min/Max in the legend.
	Format func(float64) string
}

// Heatmap draws a grid of coloured cells (e.g. hour × weekday win rate) into
// exactly w×h cells: an optional column-label row, one row per data row, and
// an optional legend. Cells are as wide as fits (1–4 cells each).
func Heatmap(t *theme.Theme, o HeatmapOpts, w, h int) string {
	if w <= 0 || h <= 0 {
		return Block("", w, h)
	}
	nr := len(o.Vals)
	nc := 0
	for _, r := range o.Vals {
		nc = max(nc, len(r))
	}
	if nr == 0 || nc == 0 {
		return Block(Center(t.Faint.Render("── no data yet ──"), w), w, h)
	}
	ramp := o.Ramp
	if ramp == nil {
		ramp = t.Ramp
	}
	if o.Format == nil {
		o.Format = trimFloat
	}
	lo, hi := math.Inf(1), math.Inf(-1)
	for _, r := range o.Vals {
		a, b := minMax(r)
		lo, hi = math.Min(lo, a), math.Max(hi, b)
	}
	if o.Min != nil {
		lo = *o.Min
	}
	if o.Max != nil {
		hi = *o.Max
	}
	if math.IsInf(lo, 0) || hi <= lo {
		hi = lo + 1
	}
	lw := 0
	for _, l := range o.Rows {
		lw = max(lw, Width(l))
	}
	if lw > 0 {
		lw++
	}
	lw = min(lw, w/3)
	cw := max(1, min(4, (w-lw)/nc))
	gap := cw >= 3 // leave a hairline gap between wide cells
	var lines []string
	if len(o.Cols) > 0 && h > nr {
		var sb strings.Builder
		sb.WriteString(strings.Repeat(" ", lw))
		pos := 0
		for i := 0; i < nc && i < len(o.Cols); i++ {
			x := i * cw
			if o.Cols[i] == "" || x < pos {
				continue
			}
			sb.WriteString(strings.Repeat(" ", x-pos))
			l := t.Caption.Render(o.Cols[i])
			sb.WriteString(l)
			pos = x + Width(l)
		}
		lines = append(lines, Fit(sb.String(), w))
	}
	for r := 0; r < nr; r++ {
		var sb strings.Builder
		lab := ""
		if r < len(o.Rows) {
			lab = o.Rows[r]
		}
		sb.WriteString(Fit(t.Label.Render(lab), lw))
		for c := 0; c < nc; c++ {
			v := math.NaN()
			if c < len(o.Vals[r]) {
				v = o.Vals[r][c]
			}
			if math.IsNaN(v) {
				sb.WriteString(t.Faint.Render(Center("·", cw)))
				continue
			}
			col := ramp((v - lo) / (hi - lo))
			cell := strings.Repeat("█", cw)
			if gap {
				cell = strings.Repeat("█", cw-1) + " "
			}
			sb.WriteString(theme.Fg(col).Render(cell))
		}
		lines = append(lines, Fit(sb.String(), w))
	}
	if o.Legend && len(lines) < h {
		var sb strings.Builder
		sb.WriteString(strings.Repeat(" ", lw))
		sb.WriteString(t.Caption.Render(o.Format(lo)) + " ")
		for i := 0; i < 10; i++ {
			sb.WriteString(theme.Fg(ramp(float64(i) / 9)).Render("■"))
		}
		sb.WriteString(" " + t.Caption.Render(o.Format(hi)))
		lines = append(lines, Fit(sb.String(), w))
	}
	return Block(strings.Join(lines, "\n"), w, h)
}

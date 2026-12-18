// Package widgets draws panels, bars, sparklines, charts and tables as plain
// strings with exact widths, so pages can lay them out precisely.
//
// The look is a dark intelligence console: square hairline frames with bright
// corner brackets, uppercase titles behind an accent tick, dim gridlines,
// gradient-shaded fills and braille-resolution line charts.
package widgets

import (
	"math"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/RiadZX/lolstat/internal/ui/theme"
)

// Fit truncates or pads a (possibly styled) string to exactly w cells.
func Fit(s string, w int) string {
	if w <= 0 {
		return ""
	}
	sw := ansi.StringWidth(s)
	if sw > w {
		s = ansi.Truncate(s, w, "…")
		sw = ansi.StringWidth(s)
	}
	if sw < w {
		s += strings.Repeat(" ", w-sw)
	}
	return s
}

// FitRight right-aligns s in w cells.
func FitRight(s string, w int) string {
	sw := ansi.StringWidth(s)
	if sw >= w {
		return Fit(s, w)
	}
	return strings.Repeat(" ", w-sw) + s
}

// Center centres s in w cells.
func Center(s string, w int) string {
	sw := ansi.StringWidth(s)
	if sw >= w {
		return Fit(s, w)
	}
	l := (w - sw) / 2
	return strings.Repeat(" ", l) + s + strings.Repeat(" ", w-sw-l)
}

// Width is the display width of a styled string.
func Width(s string) int { return ansi.StringWidth(s) }

// Block fits every line of s into a w×h box.
func Block(s string, w, h int) string {
	lines := strings.Split(s, "\n")
	out := make([]string, h)
	for i := 0; i < h; i++ {
		l := ""
		if i < len(lines) {
			l = lines[i]
		}
		out[i] = Fit(l, w)
	}
	return strings.Join(out, "\n")
}

// Inner returns the content size of a panel of size w×h.
func Inner(w, h int) (int, int) { return max(0, w-4), max(0, h-2) }

// ---- panel ----

// PanelOpts configure PanelX.
type PanelOpts struct {
	Title    string         // shown uppercase behind the accent tick
	Subtitle string         // right-aligned meta text in the top border
	Footer   string         // right-aligned text in the bottom border
	Focused  bool           // brighter frame and accent corners
	Accent   lipgloss.Color // tick / focus colour; defaults to the theme's Primary
}

// Panel draws a hairline frame with a title in the top border. A title of the
// form "Name · meta · meta" is split: NAME becomes the title and the rest a
// right-aligned subtitle. The result is exactly w×h (w ≥ 6, h ≥ 2).
func Panel(t *theme.Theme, title, body string, w, h int, focused bool) string {
	o := PanelOpts{Title: title, Focused: focused}
	if i := strings.Index(title, " · "); i >= 0 {
		o.Title, o.Subtitle = title[:i], title[i+len(" · "):]
	}
	return PanelX(t, body, w, h, o)
}

func upper(s string) string {
	if strings.ContainsRune(s, '\x1b') {
		return s
	}
	return strings.ToUpper(s)
}

// PanelX draws a panel with full options; exactly w×h like Panel.
func PanelX(t *theme.Theme, body string, w, h int, o PanelOpts) string {
	if w < 6 {
		w = 6
	}
	if h < 2 {
		h = 2
	}
	acc := o.Accent
	if acc == "" {
		acc = t.Primary
	}
	var edge, corner, tick, title lipgloss.Style
	if o.Focused {
		edge = theme.Fg(theme.Lerp(acc, t.Hairline, 0.62))
		corner = theme.Fg(acc)
		tick = theme.Fg(acc)
		title = t.Title
	} else {
		edge = theme.Fg(t.Hairline)
		corner = theme.Fg(theme.Lerp(t.Hairline, t.Muted, 0.45))
		tick = theme.Fg(theme.Lerp(acc, t.Hairline, 0.45))
		title = theme.Fg(t.Text).Bold(true)
	}
	inner := w - 2

	// top border: ┌─▍ TITLE ───────── subtitle ─┐
	ts := ""
	if o.Title != "" {
		ts = tick.Render("▍") + title.Render(" "+upper(o.Title)+" ")
	}
	ss := ""
	if o.Subtitle != "" {
		ss = t.Subtitle.Render(" " + o.Subtitle + " ")
	}
	room := inner - 2 // after "─" on the left and "─" on the right
	if Width(ts)+Width(ss)+1 > room {
		ss = "" // the title wins
	}
	if Width(ts) > room {
		ts = ansi.Truncate(ts, room, "…")
	}
	fill := max(0, room-Width(ts)-Width(ss))
	var sb strings.Builder
	sb.WriteString(corner.Render("┌") + edge.Render("─") + ts + edge.Render(strings.Repeat("─", fill)) + ss + edge.Render("─") + corner.Render("┐"))

	lines := strings.Split(body, "\n")
	side := edge.Render("│")
	for i := 0; i < h-2; i++ {
		l := ""
		if i < len(lines) {
			l = lines[i]
		}
		sb.WriteString("\n" + side + " " + Fit(l, inner-2) + " " + side)
	}

	fs := ""
	if o.Footer != "" {
		fs = t.Subtitle.Render(" " + o.Footer + " ")
		if Width(fs) > inner-2 {
			fs = ""
		}
	}
	sb.WriteString("\n" + corner.Render("└") + edge.Render(strings.Repeat("─", inner-1-Width(fs))) + fs + edge.Render("─") + corner.Render("┘"))
	return sb.String()
}

// Row joins blocks side by side.
func Row(blocks ...string) string { return lipgloss.JoinHorizontal(lipgloss.Top, blocks...) }

// Col stacks blocks.
func Col(blocks ...string) string { return lipgloss.JoinVertical(lipgloss.Left, blocks...) }

// Split divides total into parts by weights, giving any remainder to the last part.
func Split(total int, weights ...int) []int {
	sum := 0
	for _, w := range weights {
		sum += w
	}
	out := make([]int, len(weights))
	used := 0
	for i, w := range weights {
		if i == len(weights)-1 {
			out[i] = total - used
		} else {
			out[i] = total * w / sum
			used += out[i]
		}
	}
	return out
}

// ---- bars ----

var hEighths = []rune{' ', '▏', '▎', '▍', '▌', '▋', '▊', '▉', '█'}

// bgDark is the console background used when shading without a theme.
const bgDark lipgloss.Color = "#06090F"

// barCells returns the filled glyphs (full blocks plus one eighth-block tip)
// for frac of w cells, and how many cells they use.
func barCells(frac float64, w int) ([]rune, int) {
	frac = math.Max(0, math.Min(1, frac))
	cells := frac * float64(w)
	full := int(cells)
	rem := int(math.Round((cells - float64(full)) * 8))
	if rem == 8 {
		full, rem = full+1, 0
	}
	out := []rune(strings.Repeat("█", min(full, w)))
	if full < w && rem > 0 {
		out = append(out, hEighths[rem])
	}
	return out, len(out)
}

// Bar draws a horizontal bar filled to frac (0..1) with smooth eighth-block
// edges on a hairline track. Exactly w cells.
func Bar(frac float64, w int, fg, bg lipgloss.Color) string {
	if w <= 0 {
		return ""
	}
	fill, n := barCells(frac, w)
	return theme.Fg(fg).Render(string(fill)) + theme.Fg(bg).Render(strings.Repeat("─", w-n))
}

// BarGradient is Bar with the fill shaded from `from` (left) to `to` (right
// end of the track), so long bars glow brighter. Exactly w cells.
func BarGradient(frac float64, w int, from, to, bg lipgloss.Color) string {
	if w <= 0 {
		return ""
	}
	fill, n := barCells(frac, w)
	var sb strings.Builder
	for i, r := range fill {
		f := 1.0
		if w > 1 {
			f = float64(i) / float64(w-1)
		}
		sb.WriteString(theme.Fg(theme.Lerp(from, to, f)).Render(string(r)))
	}
	return sb.String() + theme.Fg(bg).Render(strings.Repeat("─", w-n))
}

// SplitBar shows left vs right as one bar, e.g. team gold. Exactly w cells.
func SplitBar(left, right float64, w int, lc, rc lipgloss.Color) string {
	if w <= 0 {
		return ""
	}
	left, right = math.Max(0, left), math.Max(0, right)
	tot := left + right
	l := w / 2
	if tot > 0 {
		l = int(math.Round(left / tot * float64(w)))
	}
	ls := strings.Repeat("█", l)
	rs := strings.Repeat("█", w-l)
	if l > 0 && l < w && w >= 8 {
		// a half-cell seam where the teams meet
		return theme.Fg(lc).Render(strings.Repeat("█", l-1)) +
			lipgloss.NewStyle().Foreground(lc).Background(rc).Render("▌") +
			theme.Fg(rc).Render(rs)
	}
	return theme.Fg(lc).Render(ls) + theme.Fg(rc).Render(rs)
}

// ---- sparkline and charts ----

var vEighths = []rune{' ', '▁', '▂', '▃', '▄', '▅', '▆', '▇', '█'}

// Resample shrinks or keeps a series to at most w points by averaging buckets.
func Resample(vals []float64, w int) []float64 {
	if len(vals) <= w || w <= 0 {
		return vals
	}
	out := make([]float64, w)
	for i := 0; i < w; i++ {
		a := i * len(vals) / w
		b := (i + 1) * len(vals) / w
		if b <= a {
			b = a + 1
		}
		s := 0.0
		for _, v := range vals[a:b] {
			s += v
		}
		out[i] = s / float64(b-a)
	}
	return out
}

// Stretch widens a series shorter than w to exactly w points by repeating
// each point (nearest neighbour), so sparse data still spans a chart.
func Stretch(vals []float64, w int) []float64 {
	if len(vals) == 0 || len(vals) >= w {
		return vals
	}
	out := make([]float64, w)
	for i := range out {
		out[i] = vals[i*len(vals)/w]
	}
	return out
}

func minMax(vals []float64) (float64, float64) {
	lo, hi := math.Inf(1), math.Inf(-1)
	for _, v := range vals {
		if math.IsNaN(v) {
			continue
		}
		lo = math.Min(lo, v)
		hi = math.Max(hi, v)
	}
	return lo, hi
}

// Sparkline draws a one-line chart; taller cells are drawn brighter. Its
// width is min(len(vals), w).
func Sparkline(vals []float64, w int, c lipgloss.Color) string {
	if len(vals) == 0 || w <= 0 {
		return ""
	}
	v := Resample(vals, w)
	lo, hi := minMax(v)
	var sb strings.Builder
	for _, x := range v {
		f := 0.5
		if hi > lo {
			f = (x - lo) / (hi - lo)
		}
		i := 1 + int(f*7)
		sb.WriteString(theme.Fg(theme.Lerp(theme.Lerp(c, bgDark, 0.5), c, f)).Render(string(vEighths[i])))
	}
	return sb.String()
}

// ChartOpts configure Chart.
type ChartOpts struct {
	Min, Max  *float64 // fixed axis range; nil means auto
	Ref       *float64 // draw a reference line (e.g. 50% win rate)
	Color     lipgloss.Color
	NegColor  lipgloss.Color // colour for bars below Ref, if set
	AxisColor lipgloss.Color
	Format    func(float64) string

	// Line draws a braille-resolution line (2×4 dots per cell) instead of
	// block columns. Area additionally shades the region under the line.
	Line, Area bool
	// NoGrid turns off the dotted gridlines.
	NoGrid bool
}

// chartAxis resolves the value range and label width shared by Chart and ChartMulti.
func chartAxis(lo, hi float64, o *ChartOpts, w int) (float64, float64, int, int) {
	if o.Format == nil {
		o.Format = trimFloat
	}
	if o.Min != nil {
		lo = *o.Min
	}
	if o.Max != nil {
		hi = *o.Max
	}
	if math.IsInf(lo, 0) || math.IsInf(hi, 0) {
		lo, hi = 0, 1
	}
	if hi <= lo {
		hi = lo + 1
	}
	aw := max(ansi.StringWidth(o.Format(hi)), ansi.StringWidth(o.Format(lo))) + 1
	if o.Ref != nil {
		aw = max(aw, ansi.StringWidth(o.Format(*o.Ref))+1)
	}
	return lo, hi, aw, w - aw - 1
}

// axisLabels returns per-row labels (top, bottom, a middle one, the ref line)
// and the row index of the ref line (-1 when none).
func axisLabels(lo, hi float64, h int, o ChartOpts) ([]string, int) {
	labels := make([]string, h)
	labels[0] = o.Format(hi)
	if h > 1 {
		labels[h-1] = o.Format(lo)
	}
	ref := -1
	if o.Ref != nil && *o.Ref > lo && *o.Ref < hi {
		ref = h - 1 - int((*o.Ref-lo)/(hi-lo)*float64(h))
		ref = max(0, min(h-1, ref))
		if ref != 0 && ref != h-1 {
			labels[ref] = o.Format(*o.Ref)
		}
	}
	if h >= 5 && (ref < 0 || absInt(ref-h/2) > 1) {
		mid := h / 2
		labels[mid] = o.Format(hi - (hi-lo)*float64(mid)/float64(h-1))
	}
	return labels, ref
}

func absInt(x int) int {
	if x < 0 {
		return -x
	}
	return x
}

// gutter renders the y-axis label and tick for one row.
func gutter(label string, aw int, axis lipgloss.Color) string {
	tk := " │"
	if label != "" {
		tk = " ┤"
	}
	return theme.Fg(axis).Render(FitRight(label, aw-1) + tk)
}

// Chart draws an h-row chart with a labelled y axis, w cells wide in total.
// By default it is an area chart of eighth-block columns shaded brighter
// towards the top; with o.Line it is a braille line chart.
func Chart(vals []float64, w, h int, o ChartOpts) string {
	if h < 1 || w < 8 {
		return ""
	}
	if o.AxisColor == "" {
		o.AxisColor = "#3B4759"
	}
	if len(vals) == 0 {
		return Block(Center(theme.Fg(o.AxisColor).Render("── no data yet ──"), w), w, h)
	}
	if o.Line {
		return ChartMulti([]Series{{Vals: vals, Color: o.Color}}, w, h, o)
	}
	lo, hi := minMax(vals)
	lo, hi, aw, cw := chartAxis(lo, hi, &o, w)
	if cw < 2 {
		return ""
	}
	v := Stretch(Resample(vals, cw), cw)
	axis := theme.Fg(o.AxisColor)
	grid := theme.Fg(theme.Lerp(o.AxisColor, bgDark, 0.45))
	labels, ref := axisLabels(lo, hi, h, o)
	rows := make([]string, h)
	for r := 0; r < h; r++ {
		var sb strings.Builder
		cellFromBottom := float64(h - 1 - r)
		for _, x := range v {
			level := (x - lo) / (hi - lo) * float64(h) // in rows from bottom
			fill := level - cellFromBottom
			col := o.Color
			if o.NegColor != "" && o.Ref != nil && x < *o.Ref {
				col = o.NegColor
			}
			switch {
			case fill > 0:
				ch := "█"
				if fill < 1 {
					ch = string(vEighths[max(1, int(fill*8))])
				}
				// brighter at the crest, deeper towards the floor
				shade := 0.0
				if level > 0 {
					shade = 0.62 * (1 - (cellFromBottom+1)/math.Max(1, math.Ceil(level)))
				}
				sb.WriteString(theme.Fg(theme.Lerp(col, bgDark, shade)).Render(ch))
			case r == ref:
				sb.WriteString(axis.Render("┄"))
			case labels[r] != "" && !o.NoGrid && r != h-1:
				sb.WriteString(grid.Render("┈"))
			default:
				sb.WriteByte(' ')
			}
		}
		rows[r] = gutter(labels[r], aw, o.AxisColor) + sb.String()
	}
	return strings.Join(rows, "\n")
}

func trimFloat(v float64) string {
	a := math.Abs(v)
	switch {
	case a < 10000 && v == math.Trunc(v):
		return fmtF(v, 0)
	case a >= 10000:
		return strings.TrimSuffix(strings.TrimSuffix(fmtF(v/1000, 1), "0"), ".") + "k"
	case a >= 100:
		return fmtF(v, 0)
	case a >= 10:
		return fmtF(v, 1)
	default:
		return fmtF(v, 2)
	}
}

// ---- bar list ----

// BarItem is one row of a horizontal bar list.
type BarItem struct {
	Label string
	Value float64 // 0..1 for the bar
	Text  string  // shown after the bar
	Color lipgloss.Color
}

// BarList draws labelled horizontal bars with gradient fills; each line is w wide.
func BarList(t *theme.Theme, items []BarItem, w int) string {
	lw := 0
	tw := 0
	for _, it := range items {
		lw = max(lw, ansi.StringWidth(it.Label))
		tw = max(tw, ansi.StringWidth(it.Text))
	}
	lw = min(lw, w/3)
	bw := w - lw - tw - 2
	var lines []string
	for _, it := range items {
		c := it.Color
		if c == "" {
			c = t.Primary
		}
		bar := BarGradient(it.Value, max(1, bw), t.Fade(c, 0.55), c, t.Grid)
		lines = append(lines, Fit(Fit(t.Label.Render(it.Label), lw)+" "+bar+" "+FitRight(it.Text, tw), w))
	}
	return strings.Join(lines, "\n")
}

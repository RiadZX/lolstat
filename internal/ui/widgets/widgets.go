// Package widgets draws panels, bars, sparklines, charts and tables as plain
// strings with exact widths, so pages can lay them out precisely.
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

// Panel draws a rounded box with a title in the top border.
func Panel(t *theme.Theme, title, body string, w, h int, focused bool) string {
	if w < 6 {
		w = 6
	}
	if h < 2 {
		h = 2
	}
	bc := t.Border
	if focused {
		bc = t.Gold
	}
	b := lipgloss.NewStyle().Foreground(bc)
	inner := w - 2
	ts := ""
	if title != "" {
		ts = t.PanelTitle.Render(" " + title + " ")
	}
	tw := ansi.StringWidth(ts)
	if tw > inner-2 {
		ts = ansi.Truncate(ts, inner-2, "…")
		tw = ansi.StringWidth(ts)
	}
	var sb strings.Builder
	sb.WriteString(b.Render("╭─") + ts + b.Render(strings.Repeat("─", max(0, inner-1-tw))+"╮"))
	lines := strings.Split(body, "\n")
	side := b.Render("│")
	for i := 0; i < h-2; i++ {
		l := ""
		if i < len(lines) {
			l = lines[i]
		}
		sb.WriteString("\n" + side + " " + Fit(l, inner-2) + " " + side)
	}
	sb.WriteString("\n" + b.Render("╰"+strings.Repeat("─", inner)+"╯"))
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

// Bar draws a horizontal bar filled to frac (0..1).
func Bar(frac float64, w int, fg, bg lipgloss.Color) string {
	if w <= 0 {
		return ""
	}
	frac = math.Max(0, math.Min(1, frac))
	cells := frac * float64(w)
	full := int(cells)
	rem := int((cells - float64(full)) * 8)
	s := strings.Repeat("█", full)
	if full < w && rem > 0 {
		s += string(hEighths[rem])
		full++
	}
	return lipgloss.NewStyle().Foreground(fg).Render(s) + lipgloss.NewStyle().Foreground(bg).Render(strings.Repeat("━", w-full))
}

// SplitBar shows left vs right as one bar, e.g. team gold.
func SplitBar(left, right float64, w int, lc, rc lipgloss.Color) string {
	if w <= 0 {
		return ""
	}
	tot := left + right
	l := w / 2
	if tot > 0 {
		l = int(math.Round(left / tot * float64(w)))
	}
	return lipgloss.NewStyle().Foreground(lc).Render(strings.Repeat("█", l)) +
		lipgloss.NewStyle().Foreground(rc).Render(strings.Repeat("█", w-l))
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

func minMax(vals []float64) (float64, float64) {
	lo, hi := math.Inf(1), math.Inf(-1)
	for _, v := range vals {
		lo = math.Min(lo, v)
		hi = math.Max(hi, v)
	}
	return lo, hi
}

// Sparkline draws a one-line chart.
func Sparkline(vals []float64, w int, c lipgloss.Color) string {
	if len(vals) == 0 || w <= 0 {
		return ""
	}
	v := Resample(vals, w)
	lo, hi := minMax(v)
	var sb strings.Builder
	for _, x := range v {
		i := 4
		if hi > lo {
			i = 1 + int((x-lo)/(hi-lo)*7)
		}
		sb.WriteRune(vEighths[i])
	}
	return lipgloss.NewStyle().Foreground(c).Render(sb.String())
}

// ChartOpts configure Chart.
type ChartOpts struct {
	Min, Max  *float64 // fixed axis range; nil means auto
	Ref       *float64 // draw a reference line (e.g. 50% win rate)
	Color     lipgloss.Color
	NegColor  lipgloss.Color // colour for bars below Ref, if set
	AxisColor lipgloss.Color
	Format    func(float64) string
}

// Chart draws an area chart of h rows with a labelled y axis, w cells wide in total.
func Chart(vals []float64, w, h int, o ChartOpts) string {
	if h < 1 || w < 8 {
		return ""
	}
	if o.Format == nil {
		o.Format = func(v float64) string { return trimFloat(v) }
	}
	if len(vals) == 0 {
		return Block(lipgloss.NewStyle().Foreground(o.AxisColor).Render("no data yet"), w, h)
	}
	lo, hi := minMax(vals)
	if o.Min != nil {
		lo = *o.Min
	}
	if o.Max != nil {
		hi = *o.Max
	}
	if hi <= lo {
		hi = lo + 1
	}
	top, bot := o.Format(hi), o.Format(lo)
	aw := max(ansi.StringWidth(top), ansi.StringWidth(bot)) + 1
	cw := w - aw - 1
	if cw < 2 {
		return ""
	}
	v := Resample(vals, cw)
	axis := lipgloss.NewStyle().Foreground(o.AxisColor)
	ref := -1
	if o.Ref != nil && *o.Ref > lo && *o.Ref < hi {
		ref = h - 1 - int((*o.Ref-lo)/(hi-lo)*float64(h))
	}
	rows := make([]string, h)
	for r := 0; r < h; r++ {
		var sb strings.Builder
		for _, x := range v {
			level := (x - lo) / (hi - lo) * float64(h) // in rows from bottom
			cellFromBottom := float64(h - 1 - r)
			fill := level - cellFromBottom
			ch := " "
			switch {
			case fill >= 1:
				ch = "█"
			case fill > 0:
				ch = string(vEighths[int(fill*8)])
			default:
				if r == ref {
					ch = "┄"
				}
			}
			col := o.Color
			if o.NegColor != "" && o.Ref != nil && x < *o.Ref {
				col = o.NegColor
			}
			if ch == "┄" {
				sb.WriteString(axis.Render(ch))
			} else {
				sb.WriteString(lipgloss.NewStyle().Foreground(col).Render(ch))
			}
		}
		label := ""
		switch r {
		case 0:
			label = top
		case h - 1:
			label = bot
		}
		if r == ref && r != 0 && r != h-1 {
			label = o.Format(*o.Ref)
		}
		rows[r] = axis.Render(FitRight(label, aw-1)+" ┤") + sb.String()
	}
	return strings.Join(rows, "\n")
}

func trimFloat(v float64) string {
	a := math.Abs(v)
	switch {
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

// BarList draws labelled horizontal bars.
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
			c = t.Teal
		}
		lines = append(lines, Fit(t.Label.Render(it.Label), lw)+" "+Bar(it.Value, max(1, bw), c, t.Dim)+" "+FitRight(it.Text, tw))
	}
	return strings.Join(lines, "\n")
}

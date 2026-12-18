package widgets

import (
	"strings"

	"github.com/charmbracelet/lipgloss"

	"github.com/RiadZX/lolstat/internal/ui/theme"
)

// KPIOpts describe a KPI tile.
type KPIOpts struct {
	Label string // e.g. "Win rate"; shown as an uppercase caption
	Value string // e.g. "56%"; drawn in the big numeral font when it fits
	Unit  string // optional small suffix after a plain value, e.g. "games"
	// Delta, when DeltaText is non-empty, renders a ▲/▼ change indicator.
	Delta       float64
	DeltaText   string
	LowerBetter bool // a fall is good (deaths, ping)
	Note        string
	Spark       []float64
	Color       lipgloss.Color // value / sparkline colour; defaults to Bright / Primary
	Bold        bool           // use the heavy numeral font
}

// KPI draws a headline tile into exactly w×h cells:
//
//	WIN RATE                ▲ 14
//	╭─╮ ╭─╴ o ╱
//	├─┤ ├─╮  ╱
//	╰─╯ ╰─╯ ╱ o
//	54W 43L        ▁▃▅▇▆▅▇█
//
// With fewer than 5 rows (or not enough width) the value is printed plainly.
func KPI(t *theme.Theme, o KPIOpts, w, h int) string {
	if w <= 0 || h <= 0 {
		return Block("", w, h)
	}
	vc := o.Color
	if vc == "" {
		vc = t.Bright
	}
	sc := o.Color
	if sc == "" {
		sc = t.Primary
	}
	head := t.Caption.Render(upper(o.Label))
	delta := ""
	if o.DeltaText != "" {
		delta = Delta(t, o.Delta, o.DeltaText, !o.LowerBetter)
	}
	lines := []string{headLine(head, delta, w)}

	bigW := BigNumWidth(o.Value)
	big := BigNum
	if o.Bold {
		bigW, big = BigNumBoldWidth(o.Value), BigNumBold
	}
	if h >= 5 && bigW <= w {
		lines = append(lines, strings.Split(big(o.Value, vc), "\n")...)
	} else {
		v := lipgloss.NewStyle().Foreground(vc).Bold(true).Render(o.Value)
		if o.Unit != "" {
			v += " " + t.Label.Render(o.Unit)
		}
		lines = append(lines, v)
	}
	if len(lines) < h {
		note := t.Label.Render(o.Note)
		sp := ""
		if len(o.Spark) > 0 {
			sw := w - Width(note) - 1
			if note == "" {
				sw = w
			}
			if sw >= 4 {
				sp = Sparkline(o.Spark, sw, sc)
			}
		}
		lines = append(lines, headLine(note, sp, w))
	}
	return Block(strings.Join(lines, "\n"), w, h)
}

// headLine puts l on the left and r right-aligned in w cells, dropping r if
// they collide.
func headLine(l, r string, w int) string {
	gap := w - Width(l) - Width(r)
	if r == "" || gap < 1 {
		return Fit(l, w)
	}
	return l + strings.Repeat(" ", gap) + r
}

package widgets

import (
	"math"
	"strconv"
	"strings"

	"github.com/charmbracelet/lipgloss"

	"github.com/RiadZX/lolstat/internal/ui/theme"
)

// Gauge draws a one-line segmented meter, exactly w cells:
// "WIN RATE ▮▮▮▮▮▮▮▮▮▮▮▮▯▯▯▯▯▯ 62%". Lit segments brighten towards the tip.
// value is the text on the right; when empty the percentage of frac is shown.
func Gauge(t *theme.Theme, label string, frac float64, value string, w int, c lipgloss.Color) string {
	if w <= 0 {
		return ""
	}
	frac = math.Max(0, math.Min(1, frac))
	if value == "" {
		value = strconv.Itoa(int(math.Round(frac*100))) + "%"
	}
	if c == "" {
		c = t.Primary
	}
	head := ""
	if label != "" {
		head = t.Caption.Render(upper(label)) + " "
	}
	tail := " " + t.Value.Render(value)
	sw := w - Width(head) - Width(tail)
	if sw < 4 {
		head = ""
		sw = w - Width(tail)
	}
	if sw < 1 {
		return Fit(t.Value.Render(value), w)
	}
	return Fit(head+Segments(frac, sw, c, t.Grid)+tail, w)
}

// Segments draws a w-cell segmented meter (▮ lit / ▮ dim) filled to frac,
// lit segments shaded from a deep tint of c up to c at the tip.
func Segments(frac float64, w int, c, off lipgloss.Color) string {
	if w <= 0 {
		return ""
	}
	lit := int(math.Round(math.Max(0, math.Min(1, frac)) * float64(w)))
	var sb strings.Builder
	for i := 0; i < w; i++ {
		if i < lit {
			f := 1.0
			if lit > 1 {
				f = float64(i) / float64(lit-1)
			}
			sb.WriteString(theme.Fg(theme.Lerp(theme.Lerp(c, bgDark, 0.5), c, f)).Render("▮"))
		} else {
			sb.WriteString(theme.Fg(off).Render("▮"))
		}
	}
	return sb.String()
}

// Dial draws a 3-row arc gauge, exactly w cells wide (w ≥ 9): a semicircle of
// segments filled clockwise to frac with the value centred inside and the
// label underneath.
//
//	╭▮▮▮▮▮▯▯╮
//	▮  62%  ▯
//	 WIN RATE
func Dial(t *theme.Theme, label string, frac float64, value string, w int, c lipgloss.Color) string {
	w = max(9, w)
	frac = math.Max(0, math.Min(1, frac))
	if value == "" {
		value = strconv.Itoa(int(math.Round(frac*100))) + "%"
	}
	if c == "" {
		c = t.Primary
	}
	// arc path: left side (segment 0), the top row (1..topN), right side (n-1).
	topN := w - 4
	n := topN + 2
	lit := int(math.Round(frac * float64(n)))
	seg := func(i int) string {
		if i < lit {
			f := float64(i) / math.Max(1, float64(n-1))
			return theme.Fg(theme.Lerp(theme.Lerp(c, bgDark, 0.45), c, f)).Render("▮")
		}
		return theme.Fg(t.Grid).Render("▮")
	}
	corner := theme.Fg(t.Hairline)
	var r0 strings.Builder
	r0.WriteString(" " + corner.Render("╭"))
	for i := 1; i <= topN; i++ {
		r0.WriteString(seg(i))
	}
	r0.WriteString(corner.Render("╮") + " ")
	row0 := r0.String()
	row1 := seg(0) + Center(t.Numeral.Render(value), w-2) + seg(n-1)
	row2 := Center(t.Caption.Render(upper(label)), w)
	return Fit(row0, w) + "\n" + Fit(row1, w) + "\n" + Fit(row2, w)
}

package widgets

import (
	"math"
	"strings"

	"github.com/charmbracelet/lipgloss"

	"github.com/RiadZX/lolstat/internal/ui/theme"
)

// Badge renders a solid pill label such as "VICTORY": uppercase dark text on
// a c background with half-cell rounded-feel edges ("▐VICTORY▌").
// Width is Width(text)+2.
func Badge(text string, c lipgloss.Color) string {
	edge := theme.Fg(c)
	body := lipgloss.NewStyle().Foreground(bgDark).Background(c).Bold(true)
	return edge.Render("▐") + body.Render(upper(text)) + edge.Render("▌")
}

// Tag renders a quiet tinted label such as "NEMESIS": c-coloured uppercase
// text on a deep tint of c. Width is Width(text)+2.
func Tag(text string, c lipgloss.Color) string {
	tint := theme.Lerp(c, bgDark, 0.78)
	return lipgloss.NewStyle().Foreground(c).Background(tint).Bold(true).Render(" " + upper(text) + " ")
}

// Delta renders a change indicator: "▲ 14" in positive colour when the change
// is good, "▼ 3" in negative when bad, "• 0" in neutral when d == 0. goodUp
// says whether a rise is good (false for deaths, ping...). text is the
// formatted magnitude; when empty, |d| is formatted automatically.
func Delta(t *theme.Theme, d float64, text string, goodUp bool) string {
	if text == "" {
		text = trimFloat(math.Abs(d))
	}
	switch {
	case d > 0:
		c := t.Positive
		if !goodUp {
			c = t.Negative
		}
		return theme.Fg(c).Render("▲ " + text)
	case d < 0:
		c := t.Negative
		if !goodUp {
			c = t.Positive
		}
		return theme.Fg(c).Render("▼ " + text)
	}
	return theme.Fg(t.Neutral).Render("• " + text)
}

// GradientText colours each rune of s along a gradient through stops
// (truecolor interpolation). Width is unchanged.
func GradientText(s string, stops ...lipgloss.Color) string {
	rs := []rune(s)
	if len(rs) == 0 || len(stops) == 0 {
		return s
	}
	var sb strings.Builder
	for i, r := range rs {
		f := 0.0
		if len(rs) > 1 {
			f = float64(i) / float64(len(rs)-1)
		}
		sb.WriteString(lipgloss.NewStyle().Foreground(theme.Gradient(f, stops...)).Bold(true).Render(string(r)))
	}
	return sb.String()
}

// Divider draws a section rule exactly w wide: "▍LABEL ─────────" (or a plain
// hairline rule when label is empty).
func Divider(t *theme.Theme, label string, w int) string {
	if w <= 0 {
		return ""
	}
	rule := theme.Fg(t.Hairline)
	if label == "" {
		return rule.Render(strings.Repeat("─", w))
	}
	head := t.Tick.Render("▍") + t.Caption.Bold(true).Render(upper(label)) + " "
	return Fit(head+rule.Render(strings.Repeat("─", max(0, w-Width(head)))), w)
}

// Stat renders a compact "LABEL value" pair: dim uppercase caption, bright value.
func Stat(t *theme.Theme, label, value string) string {
	return t.Caption.Render(upper(label)) + " " + t.Value.Render(value)
}

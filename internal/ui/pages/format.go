package pages

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/charmbracelet/lipgloss"

	"github.com/RiadZX/lolstat/internal/model"
	"github.com/RiadZX/lolstat/internal/ui/theme"
)

func f0(v float64) string  { return strconv.FormatFloat(v, 'f', 0, 64) }
func f1(v float64) string  { return strconv.FormatFloat(v, 'f', 1, 64) }
func f2(v float64) string  { return strconv.FormatFloat(v, 'f', 2, 64) }
func pct(v float64) string { return strconv.Itoa(int(v*100+0.5)) + "%" }
func itoa(n int) string    { return strconv.Itoa(n) }

// kNum formats 12345 as 12.3k.
func kNum(n int) string {
	if n >= 1000 {
		return f1(float64(n)/1000) + "k"
	}
	return itoa(n)
}

func mmss(sec float64) string {
	s := int(sec)
	return fmt.Sprintf("%d:%02d", s/60, s%60)
}

func dur(g model.Game) string { return mmss(g.Duration.Seconds()) }

func kdaStr(g model.Game) string { return fmt.Sprintf("%d/%d/%d", g.Kills, g.Deaths, g.Assists) }

// kdaColor colours a KDA ratio.
func kdaColor(t *theme.Theme, k float64) lipgloss.Color {
	switch {
	case k >= 5:
		return t.Orange
	case k >= 3:
		return t.Teal
	case k >= 2:
		return t.Text
	default:
		return t.Muted
	}
}

// wrColor colours a win rate.
func wrColor(t *theme.Theme, wr float64, games int) lipgloss.Color {
	if games == 0 {
		return t.Muted
	}
	switch {
	case wr >= 0.6:
		return t.Orange
	case wr >= 0.5:
		return t.Green
	case wr >= 0.45:
		return t.Text
	default:
		return t.Loss
	}
}

// delta renders "▲ 0.4" / "▼ 0.4" coloured, where higher is better unless invert.
func delta(t *theme.Theme, d float64, digits int, invert bool) string {
	good := d > 0
	if invert {
		good = !good
	}
	s := strconv.FormatFloat(abs(d), 'f', digits, 64)
	if strings.Trim(s, "0.") == "" {
		d = 0
	}
	switch {
	case d == 0:
		return t.Faint.Render("= " + s)
	case d > 0 && good, d < 0 && good:
		arrow := "▲ "
		if d < 0 {
			arrow = "▼ "
		}
		return t.Win.Render(arrow + s)
	default:
		arrow := "▲ "
		if d < 0 {
			arrow = "▼ "
		}
		return t.LossS.Render(arrow + s)
	}
}

func abs(v float64) float64 {
	if v < 0 {
		return -v
	}
	return v
}

// formDots draws a win/loss strip, newest on the left.
func formDots(t *theme.Theme, form []bool) string {
	var sb strings.Builder
	for _, w := range form {
		if w {
			sb.WriteString(t.Win.Render("■"))
		} else {
			sb.WriteString(t.LossS.Render("■"))
		}
	}
	return sb.String()
}

func resultCell(t *theme.Theme, win bool) (string, lipgloss.Style) {
	if win {
		return "WIN", t.Win
	}
	return "LOSS", t.LossS
}

// kv renders "Label  value" with a fixed label width.
func kv(t *theme.Theme, label string, value string, lw int) string {
	return t.Label.Render(padRight(label, lw)) + value
}

func padRight(s string, w int) string {
	if len(s) >= w {
		return s
	}
	return s + strings.Repeat(" ", w-len(s))
}

func ptr(v float64) *float64 { return &v }

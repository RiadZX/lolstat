// Package theme holds every colour and text style, so the look can be changed in one place.
package theme

import "github.com/charmbracelet/lipgloss"

type Theme struct {
	Gold, GoldBright, Teal, Blue, Red, Green, Loss, Purple, Orange lipgloss.Color
	Text, Muted, Dim, Border, Sel, Panel                           lipgloss.Color

	Logo, PanelTitle, TabActive, TabIdle, Label, Value, Big, Faint lipgloss.Style
	Win, LossS, Accent, Warn, Me, BlueTeam, RedTeam, Key, KeyDesc  lipgloss.Style
}

func Default() *Theme {
	t := &Theme{
		Gold: "#C8AA6E", GoldBright: "#F0E6D2", Teal: "#0AC8B9", Blue: "#4FA3FF", Red: "#FF4E50",
		Green: "#3DDC84", Loss: "#FF5C7A", Purple: "#B57BFF", Orange: "#FFA94D",
		Text: "#E6E6E6", Muted: "#7D8BA1", Dim: "#4A5568", Border: "#344154", Sel: "#1F2E44", Panel: "#0E1621",
	}
	s := lipgloss.NewStyle
	t.Logo = s().Foreground(t.Gold).Bold(true)
	t.PanelTitle = s().Foreground(t.Gold).Bold(true)
	t.TabActive = s().Foreground(lipgloss.Color("#0B0F16")).Background(t.Gold).Bold(true).Padding(0, 1)
	t.TabIdle = s().Foreground(t.Muted).Padding(0, 1)
	t.Label = s().Foreground(t.Muted)
	t.Value = s().Foreground(t.Text).Bold(true)
	t.Big = s().Foreground(t.GoldBright).Bold(true)
	t.Faint = s().Foreground(t.Dim)
	t.Win = s().Foreground(t.Green).Bold(true)
	t.LossS = s().Foreground(t.Loss).Bold(true)
	t.Accent = s().Foreground(t.Teal).Bold(true)
	t.Warn = s().Foreground(t.Orange).Bold(true)
	t.Me = s().Foreground(t.Gold).Bold(true)
	t.BlueTeam = s().Foreground(t.Blue).Bold(true)
	t.RedTeam = s().Foreground(t.Red).Bold(true)
	t.Key = s().Foreground(t.Gold).Bold(true)
	t.KeyDesc = s().Foreground(t.Muted)
	return t
}

// Fg is a shortcut for a foreground-only style.
func Fg(c lipgloss.Color) lipgloss.Style { return lipgloss.NewStyle().Foreground(c) }

// Tier returns the colour for a ranked tier.
func (t *Theme) Tier(tier string) lipgloss.Color {
	switch tier {
	case "IRON":
		return "#8C7B75"
	case "BRONZE":
		return "#C07F4F"
	case "SILVER":
		return "#B8C4CE"
	case "GOLD":
		return "#E4B95B"
	case "PLATINUM":
		return "#4FD1C5"
	case "EMERALD":
		return "#2ECC71"
	case "DIAMOND":
		return "#7AA7FF"
	case "MASTER":
		return "#C77DFF"
	case "GRANDMASTER":
		return "#FF6B6B"
	case "CHALLENGER":
		return "#FFE066"
	}
	return t.Muted
}

// Scale colours a value from bad (red) to good (green) given thresholds.
func (t *Theme) Scale(v, bad, good float64) lipgloss.Color {
	if good < bad { // lower is better
		v, bad, good = -v, -bad, -good
	}
	switch {
	case v >= good:
		return t.Green
	case v <= bad:
		return t.Loss
	default:
		return t.Orange
	}
}

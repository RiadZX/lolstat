// Package theme holds every colour and text style, so the look can be changed in one place.
//
// The look is a dark "intelligence console": near-black blue surfaces, hairline
// borders, one signature electric-cyan accent, and a restrained set of semantic
// colours (positive, negative, warning, neutral, team blue/red).
package theme

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/charmbracelet/lipgloss"
)

// Theme is the palette and the text styles built from it.
type Theme struct {
	// Legacy palette, kept for existing pages (now tuned to the console look).
	Gold, GoldBright, Teal, Blue, Red, Green, Loss, Purple, Orange lipgloss.Color
	Text, Muted, Dim, Border, Sel, Panel                           lipgloss.Color

	// Semantic palette.
	Bg        lipgloss.Color // app background (near-black blue)
	Surface   lipgloss.Color // raised surface: zebra rows, tiles
	Hairline  lipgloss.Color // panel borders
	Grid      lipgloss.Color // chart gridlines, rules
	Primary   lipgloss.Color // the signature accent (electric cyan)
	Secondary lipgloss.Color // second accent (violet)
	Positive  lipgloss.Color
	Negative  lipgloss.Color
	Warning   lipgloss.Color
	Neutral   lipgloss.Color
	TeamBlue  lipgloss.Color
	TeamRed   lipgloss.Color
	Bright    lipgloss.Color // brightest text, headline numerals

	Logo, PanelTitle, TabActive, TabIdle, Label, Value, Big, Faint lipgloss.Style
	Win, LossS, Accent, Warn, Me, BlueTeam, RedTeam, Key, KeyDesc  lipgloss.Style

	// Extra styles.
	Title    lipgloss.Style // panel title, uppercase, bright
	Subtitle lipgloss.Style // panel subtitle / meta text
	Caption  lipgloss.Style // small uppercase labels (table headers, KPI labels)
	Numeral  lipgloss.Style // crisp headline numbers
	Tick     lipgloss.Style // the accent tick in front of titles
}

// Default returns the console theme.
func Default() *Theme {
	t := &Theme{
		Gold: "#D4B26A", GoldBright: "#F3E7CC", Teal: "#2FD3C6", Blue: "#4C9BFF", Red: "#FF5A5F",
		Green: "#2FD08A", Loss: "#FF4D6A", Purple: "#9B87FF", Orange: "#FFB547",
		Text: "#D6DCE5", Muted: "#7C889B", Dim: "#3B4759", Border: "#1E2A3A", Sel: "#10263D", Panel: "#0A0F17",

		Bg: "#06090F", Surface: "#0B121C", Hairline: "#1E2A3A", Grid: "#152030",
		Primary: "#38C6FF", Secondary: "#9B87FF",
		Positive: "#2FD08A", Negative: "#FF4D6A", Warning: "#FFB547", Neutral: "#8794A8",
		TeamBlue: "#4C9BFF", TeamRed: "#FF5A5F", Bright: "#F2F6FB",
	}
	s := lipgloss.NewStyle
	t.Logo = s().Foreground(t.Primary).Bold(true)
	t.PanelTitle = s().Foreground(t.Bright).Bold(true)
	t.TabActive = s().Foreground(t.Bg).Background(t.Primary).Bold(true).Padding(0, 1)
	t.TabIdle = s().Foreground(t.Muted).Padding(0, 1)
	t.Label = s().Foreground(t.Muted)
	t.Value = s().Foreground(t.Text).Bold(true)
	t.Big = s().Foreground(t.Bright).Bold(true)
	t.Faint = s().Foreground(t.Dim)
	t.Win = s().Foreground(t.Positive).Bold(true)
	t.LossS = s().Foreground(t.Negative).Bold(true)
	t.Accent = s().Foreground(t.Primary).Bold(true)
	t.Warn = s().Foreground(t.Warning).Bold(true)
	t.Me = s().Foreground(t.Gold).Bold(true)
	t.BlueTeam = s().Foreground(t.TeamBlue).Bold(true)
	t.RedTeam = s().Foreground(t.TeamRed).Bold(true)
	t.Key = s().Foreground(t.Primary).Bold(true)
	t.KeyDesc = s().Foreground(t.Muted)

	t.Title = s().Foreground(t.Bright).Bold(true)
	t.Subtitle = s().Foreground(t.Muted)
	t.Caption = s().Foreground(t.Neutral)
	t.Numeral = s().Foreground(t.Bright).Bold(true)
	t.Tick = s().Foreground(t.Primary)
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

// ---- colour maths ----

// RGB parses a "#RRGGBB" (or "#RGB") colour. ok is false for non-hex colours
// such as ANSI indices.
func RGB(c lipgloss.Color) (r, g, b float64, ok bool) {
	s := strings.TrimPrefix(string(c), "#")
	if len(s) == 3 {
		s = string([]byte{s[0], s[0], s[1], s[1], s[2], s[2]})
	}
	if len(s) != 6 {
		return 0, 0, 0, false
	}
	v, err := strconv.ParseUint(s, 16, 32)
	if err != nil {
		return 0, 0, 0, false
	}
	return float64(v >> 16 & 0xff), float64(v >> 8 & 0xff), float64(v & 0xff), true
}

func hex(r, g, b float64) lipgloss.Color {
	cl := func(x float64) int { return int(math.Round(math.Max(0, math.Min(255, x)))) }
	return lipgloss.Color(fmt.Sprintf("#%02X%02X%02X", cl(r), cl(g), cl(b)))
}

// Lerp blends from a to b by f (0..1) in RGB. Non-hex colours snap to the nearer end.
func Lerp(a, b lipgloss.Color, f float64) lipgloss.Color {
	f = math.Max(0, math.Min(1, f))
	ar, ag, ab, ok1 := RGB(a)
	br, bg, bb, ok2 := RGB(b)
	if !ok1 || !ok2 {
		if f < 0.5 {
			return a
		}
		return b
	}
	return hex(ar+(br-ar)*f, ag+(bg-ag)*f, ab+(bb-ab)*f)
}

// Fade darkens c towards the theme background by f (0 = unchanged, 1 = background).
func (t *Theme) Fade(c lipgloss.Color, f float64) lipgloss.Color { return Lerp(c, t.Bg, f) }

// Gradient samples a multi-stop gradient at f (0..1).
func Gradient(f float64, stops ...lipgloss.Color) lipgloss.Color {
	switch len(stops) {
	case 0:
		return ""
	case 1:
		return stops[0]
	}
	f = math.Max(0, math.Min(1, f))
	seg := f * float64(len(stops)-1)
	i := int(seg)
	if i >= len(stops)-1 {
		return stops[len(stops)-1]
	}
	return Lerp(stops[i], stops[i+1], seg-float64(i))
}

// Ramp is the sequential colour ramp for heatmaps and intensity: deep navy at 0,
// through the signature cyan, to near-white at 1.
func (t *Theme) Ramp(f float64) lipgloss.Color {
	return Gradient(f, "#0D1826", "#0E3550", "#13679A", t.Primary, "#BDEFFF")
}

// Diverging is a red → neutral → green ramp for signed values at f (0..1, 0.5 = neutral).
func (t *Theme) Diverging(f float64) lipgloss.Color {
	return Gradient(f, t.Negative, "#7A3346", "#1A2533", "#1F6B52", t.Positive)
}

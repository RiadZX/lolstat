package widgets

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
)

// Thin 3-row box-drawing numerals: crisp, technical headline figures.
var thinGlyphs = map[rune][3]string{
	'0': {"╭─╮", "│ │", "╰─╯"},
	'1': {"╶┐ ", " │ ", "╶┴╴"},
	'2': {"╶─╮", "╭─╯", "╰─╴"},
	'3': {"╶─╮", " ─┤", "╶─╯"},
	'4': {"╷ ╷", "╰─┤", "  ╵"},
	'5': {"┌─╴", "╰─╮", "╶─╯"},
	'6': {"╭─╴", "├─╮", "╰─╯"},
	'7': {"╶─┐", "  │", "  ╵"},
	'8': {"╭─╮", "├─┤", "╰─╯"},
	'9': {"╭─╮", "╰─┤", "╶─╯"},
	'.': {" ", " ", "•"},
	',': {" ", " ", "╯"},
	':': {" ", "•", "•"},
	'%': {"o ╱", " ╱ ", "╱ o"},
	'/': {"  ╱", " ╱ ", "╱  "},
	'-': {"   ", "╶─╴", "   "},
	'+': {"   ", "╶┼╴", "   "},
	'k': {"╷  ", "├╮ ", "╵╰╴"},
	'K': {"╷  ", "├╮ ", "╵╰╴"},
	'm': {"   ", "┌┬╮", "╵╵╵"},
	's': {"   ", "╭─╴", "╶─╯"},
	' ': {" ", " ", " "},
}

// Chunky 3-row block numerals (half blocks) for maximum weight.
var boldGlyphs = map[rune][3]string{
	'0': {"█▀█", "█ █", "▀▀▀"},
	'1': {"▀█ ", " █ ", "▀▀▀"},
	'2': {"▀▀█", "█▀▀", "▀▀▀"},
	'3': {"▀▀█", " ▀█", "▀▀▀"},
	'4': {"█ █", "▀▀█", "  ▀"},
	'5': {"█▀▀", "▀▀█", "▀▀▀"},
	'6': {"█▀▀", "█▀█", "▀▀▀"},
	'7': {"▀▀█", "  █", "  ▀"},
	'8': {"█▀█", "█▀█", "▀▀▀"},
	'9': {"█▀█", "▀▀█", "▀▀▀"},
	'.': {" ", " ", "▀"},
	',': {" ", " ", "▀"},
	':': {" ", "▀", "▀"},
	'%': {"▀ █", " █ ", "█ ▄"},
	'/': {"  █", " █ ", "█  "},
	'-': {"   ", "▀▀▀", "   "},
	'+': {"▄█▄", " ▀ ", "   "},
	'k': {"█ ▄", "██ ", "▀ ▀"},
	'K': {"█ ▄", "██ ", "▀ ▀"},
	'm': {"   ", "█▀█▀█", "▀ ▀ ▀"},
	's': {"▄▄▄", "▀▄▄", "▀▀▀"},
	' ': {" ", " ", " "},
}

func renderBig(s string, glyphs map[rune][3]string, c lipgloss.Color) string {
	var rows [3]strings.Builder
	st := lipgloss.NewStyle().Foreground(c).Bold(true)
	first := true
	for _, r := range s {
		g, ok := glyphs[r]
		if !ok {
			// unknown runes are printed small, on the baseline
			g = [3]string{" ", " ", string(r)}
		}
		gw := glyphWidth(g)
		for i := range g {
			if !first {
				rows[i].WriteByte(' ')
			}
			rows[i].WriteString(st.Render(Fit(g[i], gw)))
		}
		first = false
	}
	return rows[0].String() + "\n" + rows[1].String() + "\n" + rows[2].String()
}

// BigNum renders s ("56%", "3.36", "28:59", "18.7k") in a thin 3-row numeral
// font for headline KPIs. Always 3 lines, each BigNumWidth(s) cells wide.
func BigNum(s string, c lipgloss.Color) string { return renderBig(s, thinGlyphs, c) }

// BigNumBold is BigNum in a heavy half-block font. Same width as BigNumBoldWidth(s).
func BigNumBold(s string, c lipgloss.Color) string { return renderBig(s, boldGlyphs, c) }

func glyphWidth(g [3]string) int { return max(Width(g[0]), Width(g[1]), Width(g[2])) }

func bigWidth(s string, glyphs map[rune][3]string) int {
	w, n := 0, 0
	for _, r := range s {
		if g, ok := glyphs[r]; ok {
			w += glyphWidth(g)
		} else {
			w += Width(string(r))
		}
		n++
	}
	if n > 1 {
		w += n - 1
	}
	return w
}

// BigNumWidth is the width in cells of BigNum(s).
func BigNumWidth(s string) int { return bigWidth(s, thinGlyphs) }

// BigNumBoldWidth is the width in cells of BigNumBold(s).
func BigNumBoldWidth(s string) int { return bigWidth(s, boldGlyphs) }

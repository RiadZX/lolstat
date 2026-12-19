package pages

import (
	"strings"

	"github.com/charmbracelet/lipgloss"

	"github.com/RiadZX/lolstat/internal/model"
	"github.com/RiadZX/lolstat/internal/ui/theme"
	w "github.com/RiadZX/lolstat/internal/ui/widgets"
)

// Helpers shared by the History, Champions, Overview, Live and Network pages.

// champName resolves a champion id, falling back to "#id".
// champIDs maps champion names to ids. The client also names mode-only
// copies of many champions (60017 Teemo for Swarm and the like); the
// lowest id is the real champion.
func champIDs(ctx *Context) map[string]int {
	out := make(map[string]int, len(ctx.ChampNames))
	for id, n := range ctx.ChampNames {
		if cur, ok := out[n]; !ok || id < cur {
			out[n] = id
		}
	}
	return out
}

func champName(ctx *Context, id int) string {
	if n := ctx.ChampNames[id]; n != "" {
		return n
	}
	if id == 0 {
		return "?"
	}
	return "#" + itoa(id)
}

// itemName resolves an item id, falling back to "#id".
func itemName(ctx *Context, id int) string {
	if n := ctx.ItemNames[id]; n != "" {
		return n
	}
	return "#" + itoa(id)
}

// itemAbbr shortens an item name to two letters: "Infinity Edge" → "IE",
// "Boots" → "Bo".
func itemAbbr(name string) string {
	name = strings.TrimPrefix(name, "#")
	words := strings.FieldsFunc(name, func(r rune) bool { return r == ' ' || r == '\'' || r == '-' || r == '.' })
	var out []rune
	for _, wd := range words {
		r := []rune(wd)
		if len(r) > 0 && (r[0] >= 'A' && r[0] <= 'Z' || r[0] >= '0' && r[0] <= '9') {
			out = append(out, r[0])
		}
		if len(out) == 2 {
			break
		}
	}
	if len(out) < 2 {
		r := []rune(name)
		if len(r) >= 2 {
			return string(r[:2])
		}
		return name
	}
	return string(out)
}

// shortName strips the #tag from a Riot ID.
func shortName(riotID string) string {
	if i := strings.LastIndex(riotID, "#"); i > 0 {
		return riotID[:i]
	}
	return riotID
}

// record renders "3-1" in green, red or neutral depending on who leads.
func record(t *theme.Theme, wins, losses int) string {
	s := itoa(wins) + "-" + itoa(losses)
	switch {
	case wins > losses:
		return t.Win.Render(s)
	case losses > wins:
		return t.LossS.Render(s)
	}
	return t.Value.Render(s)
}

// metBadge renders the "met before" marker: "◆3" in teal, or "" for nobody.
func metBadge(t *theme.Theme, n int) string {
	if n <= 0 {
		return ""
	}
	return t.Accent.Render("◆" + itoa(n))
}

// streakMark renders a running streak ("▲3", "▼2") once it reaches two.
func streakMark(t *theme.Theme, s int) (string, lipgloss.Style) {
	switch {
	case s >= 2:
		return "▲" + itoa(s), t.Win
	case s <= -2:
		return "▼" + itoa(-s), t.LossS
	}
	return "", t.Faint
}

// rule draws a faint horizontal rule with an optional label: "── Lobby ─────".
func rule(t *theme.Theme, label string, width int) string {
	if label == "" {
		return t.Faint.Render(strings.Repeat("─", max(0, width)))
	}
	head := t.Faint.Render("── ") + t.PanelTitle.Render(label) + " "
	return head + t.Faint.Render(strings.Repeat("─", max(0, width-w.Width(head))))
}

// scrollOffset keeps cursor visible in a window of h rows over n rows.
func scrollOffset(cursor, offset, n, h int) int {
	if h <= 0 {
		return 0
	}
	if cursor < offset {
		offset = cursor
	}
	if cursor >= offset+h {
		offset = cursor - h + 1
	}
	if offset > max(0, n-h) {
		offset = max(0, n-h)
	}
	return max(0, offset)
}

// seg is a piece of plain text with a style, so a selected row can get a
// background without fighting embedded colour codes.
type seg struct {
	s  string
	st lipgloss.Style
}

func sg(s string, st lipgloss.Style) seg { return seg{s, st} }

// segLine renders segments into exactly width cells, highlighted when sel.
func segLine(t *theme.Theme, segs []seg, width int, sel bool) string {
	var sb strings.Builder
	used := 0
	for _, x := range segs {
		if used >= width {
			break
		}
		txt := x.s
		if tw := w.Width(txt); used+tw > width {
			txt = w.Fit(txt, width-used)
		}
		st := x.st
		if sel {
			st = st.Background(t.Sel)
		}
		sb.WriteString(st.Render(txt))
		used += w.Width(txt)
	}
	if used < width {
		pad := strings.Repeat(" ", width-used)
		if sel {
			pad = lipgloss.NewStyle().Background(t.Sel).Render(pad)
		}
		sb.WriteString(pad)
	}
	return sb.String()
}

// cursorMark is the left gutter of a selectable list.
func cursorMark(t *theme.Theme, sel bool) string {
	if sel {
		return t.Me.Render("▶ ")
	}
	return "  "
}

// clampCursor keeps a cursor inside n rows.
func clampCursor(c, n int) int {
	if c >= n {
		c = n - 1
	}
	if c < 0 {
		c = 0
	}
	return c
}

// moveCursor applies a navigation key to a cursor over n rows.
func moveCursor(c, n int, delta int, home, end bool) int {
	switch {
	case home:
		c = 0
	case end:
		c = n - 1
	default:
		c += delta
	}
	return clampCursor(c, n)
}

// gameByID finds a game in a list.
func gameByID(games []model.Game, id int64) (model.Game, bool) {
	for _, g := range games {
		if g.GameID == id {
			return g, true
		}
	}
	return model.Game{}, false
}

// itemsShort renders a game's items as two-letter codes: "KS IE BG".
func itemsShort(ctx *Context, items []int, n int) string {
	var parts []string
	for i, id := range items {
		if id == 0 || i == 6 { // slot 6 is the trinket
			continue
		}
		parts = append(parts, itemAbbr(itemName(ctx, id)))
		if len(parts) == n {
			break
		}
	}
	return strings.Join(parts, " ")
}

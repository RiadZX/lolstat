package pages

import (
	"math"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"

	"github.com/RiadZX/lolstat/internal/store"
	"github.com/RiadZX/lolstat/internal/ui/theme"
	w "github.com/RiadZX/lolstat/internal/ui/widgets"
)

// Shared pieces of the Players tab and the player dossier: classification,
// threat level and the small "intel console" drawing helpers.

// intelTag classifies a player from the user's point of view.
type intelTag struct {
	Label string
	Color lipgloss.Color
	Note  string // one-line explanation, shown in detail views
}

// wr returns wins/games, or 0.
func wr(wins, games int) float64 {
	if games == 0 {
		return 0
	}
	return float64(wins) / float64(games)
}

// lean measures how one-sided a record is, weighted by how many games back
// it up: (2·wr−1)·√games. Positive means the user wins.
func lean(wins, games int) float64 {
	if games == 0 {
		return 0
	}
	return (2*wr(wins, games) - 1) * math.Sqrt(float64(games))
}

// classify picks the single most telling tag for a player.
func classify(t *theme.Theme, p store.PlayerRow) intelTag {
	const strong = 0.8
	vs, with := lean(p.WinsAgainst, p.GamesAgainst), lean(p.WinsWith, p.GamesWith)
	type cand struct {
		score float64
		tag   intelTag
	}
	cands := []cand{
		{-vs, intelTag{"NEMESIS", t.Red, "beat you " + itoa(p.LossesAgainst()) + " of " + itoa(p.GamesAgainst) + " times as an enemy"}},
		{vs, intelTag{"PREY", t.Green, "you beat them " + itoa(p.WinsAgainst) + " of " + itoa(p.GamesAgainst) + " times"}},
		{with, intelTag{"ALLY", t.Teal, "you won " + itoa(p.WinsWith) + " of " + itoa(p.GamesWith) + " games together"}},
		{-with, intelTag{"JINX", t.Orange, "you lost " + itoa(p.GamesWith-p.WinsWith) + " of " + itoa(p.GamesWith) + " games together"}},
	}
	if p.GamesAgainst < 2 {
		cands[0].score, cands[1].score = 0, 0
	}
	if p.GamesWith < 2 {
		cands[2].score, cands[3].score = 0, 0
	}
	best := cands[0]
	for _, c := range cands[1:] {
		if c.score > best.score {
			best = c
		}
	}
	switch {
	case p.GamesWith >= 3 && p.GamesAgainst == 0:
		return intelTag{"DUO-LIKE", t.Purple, "always on your team: " + itoa(p.GamesWith) + " games, " + recordWL(p.WinsWith, p.GamesWith)}
	case best.score >= strong:
		return best.tag
	case p.GamesAgainst >= 1 && p.GamesWith >= 1 && p.Games >= 3:
		return intelTag{"RIVAL", t.Gold, "met on both sides, no clear edge"}
	case p.Games >= 3:
		return intelTag{"REGULAR", t.GoldBright, "seen in " + itoa(p.Games) + " of your games"}
	case p.Games == 2:
		return intelTag{"REPEAT", t.Muted, "seen twice"}
	}
	return intelTag{"", t.Dim, "a single contact"}
}

// threat rates 0..5 how dangerous a player has been as an enemy: how
// one-sided your record against them is, plus a little for their KDA.
func threat(p store.PlayerRow) int {
	if p.GamesAgainst == 0 {
		return 0
	}
	s := 0.5 - 1.8*lean(p.WinsAgainst, p.GamesAgainst) + (p.KDA()-2.5)*0.4
	n := int(math.Floor(s + 0.5))
	if p.LossesAgainst() > 0 && n < 1 {
		n = 1
	}
	return max(0, min(5, n))
}

func threatColor(t *theme.Theme, n int) lipgloss.Color {
	switch {
	case n >= 4:
		return t.Red
	case n >= 2:
		return t.Orange
	case n == 1:
		return t.Muted
	}
	return t.Dim
}

// threatMeter draws "▰▰▰▱▱".
func threatMeter(n int) string { return strings.Repeat("▰", n) + strings.Repeat("▱", 5-n) }

// record formats a W-L pair; "—" when no games.
func recordWL(wins, games int) string {
	if games == 0 {
		return "—"
	}
	return itoa(wins) + "-" + itoa(games-wins)
}

func recordColor(t *theme.Theme, wins, games int) lipgloss.Color {
	if games == 0 {
		return t.Dim
	}
	r := wr(wins, games)
	switch {
	case r >= 0.6:
		return t.Green
	case r <= 0.4:
		return t.Loss
	}
	return t.Text
}

// riotParts splits "name#tag".
func riotParts(id string) (string, string) {
	if i := strings.LastIndex(id, "#"); i >= 0 {
		return id[:i], id[i+1:]
	}
	return id, ""
}

func displayName(name, puuid string) string {
	if name != "" {
		return name
	}
	return "unknown " + shortID(puuid)
}

// shortID shortens a PUUID for display.
func shortID(id string) string {
	if len(id) <= 12 {
		return id
	}
	return id[:8] + "…" + id[len(id)-4:]
}

// champList renders "Jinx×3 · Ahri".
func champList(cs []store.ChampCount, n int) string {
	var parts []string
	for i, c := range cs {
		if i >= n {
			break
		}
		name := c.Name
		if name == "" {
			name = "#" + itoa(c.ChampionID)
		}
		if c.Games > 1 {
			name += "×" + itoa(c.Games)
		}
		parts = append(parts, name)
	}
	return strings.Join(parts, " ")
}

// sectionHead draws "▍TITLE ┄┄┄┄┄┄ right".
func sectionHead(t *theme.Theme, title, right string, width int) string {
	head := lipgloss.NewStyle().Foreground(t.Gold).Render("▍") + t.PanelTitle.Render(title) + " "
	tail := ""
	if right != "" {
		tail = " " + t.Faint.Render(right)
	}
	fill := width - w.Width(head) - w.Width(tail)
	if fill < 0 {
		return w.Fit(head+tail, width)
	}
	return head + lipgloss.NewStyle().Foreground(t.Border).Render(strings.Repeat("┄", fill)) + tail
}

// label renders an uppercase field label.
func label(t *theme.Theme, s string) string { return t.Faint.Render(s) }

// field renders "LABEL value" with the label padded to lw.
func field(t *theme.Theme, l string, v string, lw int) string {
	return t.Faint.Render(padRight(l, lw)) + v
}

// gridRule is a dim horizontal rule.
func gridRule(t *theme.Theme, width int) string {
	return lipgloss.NewStyle().Foreground(t.Border).Render(strings.Repeat("┄", max(0, width)))
}

// dateShort formats a contact date: "Dec 16" this year, "Dec 16 '25" otherwise.
func dateShort(at time.Time) string {
	if at.IsZero() || at.Unix() <= 0 {
		return "—"
	}
	if at.Year() == time.Now().Year() {
		return at.Format("Jan 02")
	}
	return at.Format("Jan 02 '06")
}

// ago is a compact relative time.
func ago(at time.Time) string {
	if at.IsZero() || at.Unix() <= 0 {
		return "—"
	}
	d := time.Since(at)
	switch {
	case d < time.Hour:
		return itoa(max(0, int(d.Minutes()))) + "m"
	case d < 48*time.Hour:
		return itoa(int(d.Hours())) + "h"
	case d < 60*24*time.Hour:
		return itoa(int(d.Hours()/24)) + "d"
	case d < 730*24*time.Hour:
		return itoa(int(d.Hours()/24/30)) + "mo"
	}
	return itoa(int(d.Hours()/24/365)) + "y"
}

// stackedDays draws new (teal) over returning (gold) contacts per calendar
// day, merging days into columns so the whole history fits in width cells;
// h rows tall plus an axis line.
func stackedDays(t *theme.Theme, days []store.DayContacts, width, h int) []string {
	if width < 10 || h < 1 {
		return nil
	}
	if len(days) == 0 {
		return []string{t.Faint.Render("no contacts on record")}
	}
	// fill calendar gaps so the x axis is time, then merge days into columns
	// so the whole history fits
	byDay := map[string]store.DayContacts{}
	for _, d := range days {
		byDay[d.Day.Format("2006-01-02")] = d
	}
	var all []store.DayContacts
	for d := days[0].Day; !d.After(days[len(days)-1].Day); d = d.AddDate(0, 0, 1) {
		c := byDay[d.Format("2006-01-02")]
		c.Day = d
		all = append(all, c)
	}
	per := (len(all) + width - 1) / width
	var cal []store.DayContacts
	for i := len(all); i > 0; i -= per { // newest bucket is complete
		b := store.DayContacts{Day: all[max(0, i-per)].Day}
		for _, c := range all[max(0, i-per):i] {
			b.New += c.New
			b.Returning += c.Returning
		}
		cal = append([]store.DayContacts{b}, cal...)
	}
	peak := 1
	for _, c := range cal {
		peak = max(peak, c.New+c.Returning)
	}
	newS, retS := lipgloss.NewStyle().Foreground(t.Teal), lipgloss.NewStyle().Foreground(t.Gold)
	grid := lipgloss.NewStyle().Foreground(t.Sel)
	rows := make([]string, h)
	for r := 0; r < h; r++ {
		base := (h - 1 - r) * 8 // eighths below this row
		var sb strings.Builder
		for _, c := range cal {
			tot := (c.New + c.Returning) * h * 8 / peak
			ret := c.Returning * h * 8 / peak
			if c.New+c.Returning > 0 && tot == 0 {
				tot = 1
			}
			fill := min(8, tot-base)
			switch {
			case fill <= 0:
				if r == h-1 {
					sb.WriteString(grid.Render("▁"))
				} else {
					sb.WriteString(" ")
				}
			case ret >= base+fill || (ret > base && ret-base >= fill/2):
				sb.WriteString(retS.Render(string(vBlocks[fill])))
			default:
				sb.WriteString(newS.Render(string(vBlocks[fill])))
			}
		}
		rows[r] = sb.String()
	}
	from, to := cal[0].Day.Format("Jan 02"), days[len(days)-1].Day.Format("Jan 02")
	mid := " 1 day/col "
	if per > 1 {
		mid = " " + itoa(per) + " days/col "
	}
	gap := len(cal) - len(from) - len(to) - len(mid)
	rule := lipgloss.NewStyle().Foreground(t.Border)
	axis := t.Faint.Render(from) + rule.Render(strings.Repeat("─", max(0, gap/2))) + t.Faint.Render(mid) + rule.Render(strings.Repeat("─", max(0, gap-gap/2))) + t.Faint.Render(to)
	if gap < 0 {
		axis = t.Faint.Render(from) + rule.Render(strings.Repeat("─", max(1, len(cal)-len(from)-len(to)))) + t.Faint.Render(to)
	}
	return append(rows, w.Fit(axis, width))
}

var vBlocks = []rune{' ', '▁', '▂', '▃', '▄', '▅', '▆', '▇', '█'}

// encounterMark is one point on a contact timeline.
type encounterMark struct {
	At   time.Time
	Ally bool
	Win  bool // the user won
}

// contactTimeline draws two lanes (ally, enemy) of encounter dots on a date
// axis from start to end, plus a labelled axis line. Each line is width wide.
func contactTimeline(t *theme.Theme, marks []encounterMark, start, end time.Time, width int) []string {
	const lw = 7
	cw := width - lw
	if cw < 8 {
		return nil
	}
	if !end.After(start) {
		start = end.Add(-24 * time.Hour)
	}
	span := end.Sub(start)
	pos := func(at time.Time) int {
		x := int(float64(at.Sub(start)) / float64(span) * float64(cw-1))
		return max(0, min(cw-1, x))
	}
	type cell struct{ n, wins int }
	lanes := [2][]cell{make([]cell, cw), make([]cell, cw)}
	for _, m := range marks {
		l := 1
		if m.Ally {
			l = 0
		}
		c := &lanes[l][pos(m.At)]
		c.n++
		if m.Win {
			c.wins++
		}
	}
	grid := lipgloss.NewStyle().Foreground(t.Sel)
	draw := func(l int, glyph string) string {
		var sb strings.Builder
		for _, c := range lanes[l] {
			if c.n == 0 {
				sb.WriteString(grid.Render("·"))
				continue
			}
			col := t.Orange
			switch {
			case c.wins == c.n:
				col = t.Green
			case c.wins == 0:
				col = t.Loss
			}
			g := glyph
			if c.n > 1 {
				g = itoa(min(9, c.n))
			}
			sb.WriteString(lipgloss.NewStyle().Foreground(col).Bold(true).Render(g))
		}
		return sb.String()
	}
	// axis with month labels
	axis := []rune(strings.Repeat("─", cw))
	labels := map[int]string{}
	m := time.Date(start.Year(), start.Month(), 1, 0, 0, 0, 0, start.Location()).AddDate(0, 1, 0)
	step := 1
	if span > 300*24*time.Hour {
		step = 3
	}
	if span > 4*365*24*time.Hour {
		step = 12
	}
	lastEnd := -2
	for ; !m.After(end); m = m.AddDate(0, step, 0) {
		x := pos(m)
		txt := m.Format("Jan")
		if m.Month() == time.January || step >= 12 {
			txt = m.Format("Jan'06")
		}
		if x <= lastEnd+1 || x+1+len(txt) > cw {
			continue
		}
		axis[x] = '┴'
		labels[x+1] = txt
		lastEnd = x + len(txt)
	}
	var ab strings.Builder
	rule := lipgloss.NewStyle().Foreground(t.Border)
	for x := 0; x < cw; x++ {
		if txt, ok := labels[x]; ok {
			ab.WriteString(t.Label.Render(txt))
			x += len(txt) - 1
			continue
		}
		ab.WriteString(rule.Render(string(axis[x])))
	}
	return []string{
		t.Faint.Render(padRight("ALLY", lw-1)) + rule.Render("│") + draw(0, "●"),
		t.Faint.Render(padRight("ENEMY", lw-1)) + rule.Render("│") + draw(1, "◆"),
		t.Faint.Render(padRight(start.Format("Jan'06"), lw-1)) + rule.Render("└") + ab.String(),
	}
}

// meter draws a bar of n cells with frac filled.
func meter(t *theme.Theme, frac float64, n int, c lipgloss.Color) string {
	return w.Bar(frac, n, c, t.Sel)
}

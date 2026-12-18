package pages

import (
	"strings"

	"github.com/charmbracelet/lipgloss"

	"github.com/RiadZX/lolstat/internal/store"
	"github.com/RiadZX/lolstat/internal/ui/theme"
	w "github.com/RiadZX/lolstat/internal/ui/widgets"
)

// Layer priorities on the minimap, lowest first.
const (
	priPath = 3 + iota
	priKill
	priObjective
	priMyKill
	priDeath
	priPlayer
	priNow
)

func (m *Match) mapView(ctx *Context, width, height int) string {
	t := ctx.Theme
	if m.d.minutes == 0 {
		return box(t, "MAP", "", t.Warn.Render("▲ NO TIMELINE STORED FOR THIS MATCH")+"\n\n"+
			t.Label.Render("Positions come from the timeline, which this game does not have."), width, height)
	}
	// the map is square in game units; terminal cells are about twice as tall as wide
	mh := height - 2
	mw := mh * 2
	if maxW := width - 4 - 34; mw > maxW {
		mw = maxW
		mh = mw / 2
	}
	mapBox := m.minimap(ctx, mw, mh)
	rw := width - (mw + 4)
	return w.Row(w.Block(mapBox, mw+4, height), m.mapSide(ctx, rw, height))
}

// upTo reports whether an event time is inside the time cursor.
func (m *Match) upTo(ms int64) bool {
	return m.minute < 0 || ms <= int64(m.minute+1)*60000
}

func (m *Match) minimap(ctx *Context, mw, mh int) string {
	t := ctx.Theme
	mm := w.NewMinimap(mw, mh)
	mm.DrawRift(w.RiftStyle{Lane: t.Border, River: "#24476B", Blue: "#26466E", Red: "#6B2B33", Pit: t.Dim})
	v := m.v
	me := m.d.self

	if m.layers.path {
		last := m.d.minutes - 1
		if m.minute >= 0 {
			last = m.minute
		}
		var px, py float64
		for k := 0; k <= last; k++ {
			f := v.Frame(k, me)
			if f.X == 0 && f.Y == 0 {
				continue
			}
			x, y := float64(f.X), float64(f.Y)
			c := pathColor(t, k, m.d.minutes)
			if k > 0 && (px != 0 || py != 0) {
				mm.Line(px, py, x, y, c, priPath)
			}
			mm.Plot(x, y, c, priPath)
			px, py = x, y
		}
		if px != 0 || py != 0 {
			mm.Mark(px, py, '◎', t.GoldBright, priNow)
		}
	}
	for _, e := range v.Events {
		if !m.upTo(e.TsMs) || (e.X == 0 && e.Y == 0) {
			continue
		}
		x, y := float64(e.X), float64(e.Y)
		switch e.Type {
		case "CHAMPION_KILL":
			switch {
			case e.VictimID == me && m.layers.deaths:
				mm.Mark(x, y, '✖', t.GoldBright, priDeath)
			case e.KillerID == me && m.layers.kills:
				mm.Mark(x, y, '◆', t.Gold, priMyKill)
			case m.layers.kills:
				team := 0
				if p := v.Player(e.KillerID); p != nil {
					team = p.TeamID
				}
				mm.Mark(x, y, '●', m.teamColor(t, team), priKill)
			}
		case "ELITE_MONSTER_KILL", "BUILDING_KILL":
			if !m.layers.objectives {
				continue
			}
			r := '◉'
			if e.Type == "BUILDING_KILL" {
				r = '▴'
			}
			mm.Mark(x, y, r, m.teamColor(t, m.eventTeam(&e)), priObjective)
		}
	}
	if m.layers.players && m.minute >= 0 {
		for _, p := range v.Players {
			f := v.Frame(m.minute, p.ParticipantID)
			if f.X == 0 && f.Y == 0 {
				continue
			}
			c := m.teamColor(t, p.TeamID)
			if p.Self {
				c = t.GoldBright
			}
			name := []rune(m.champ(ctx, p.ChampionID))
			r := '?'
			if len(name) > 0 {
				r = name[0]
			}
			mm.Mark(float64(f.X), float64(f.Y), r, c, priPlayer)
		}
	}
	note := "FULL GAME"
	if m.minute >= 0 {
		note = "T+" + itoa(m.minute) + ":00"
	}
	return box(t, "SUMMONER'S RIFT", note, mm.Render(), mw+4, mh+2)
}

// pathColor fades your path from dim (early) to bright (late).
func pathColor(t *theme.Theme, minute, total int) lipgloss.Color {
	f := float64(minute) / float64(max(1, total-1))
	switch {
	case f < 0.34:
		return "#0B6E67"
	case f < 0.67:
		return "#0A9C90"
	}
	return t.Teal
}

func (m *Match) mapSide(ctx *Context, width, height int) string {
	t := ctx.Theme
	on := func(b bool) string {
		if b {
			return t.Accent.Render("■ ON ")
		}
		return t.Faint.Render("□ off")
	}
	row := func(key, glyph, label string, b bool) string {
		return t.Key.Render(w.Fit(key, 2)) + " " + on(b) + "  " + glyph + " " + t.Label.Render(label)
	}
	legend := []string{
		row("k", t.BlueTeam.Render("●")+theme.Fg(t.Red).Bold(true).Render("●"), "kills by blue / red", m.layers.kills),
		row("", t.Me.Render("◆ "), "kills by you", m.layers.kills),
		row("d", theme.Fg(t.GoldBright).Bold(true).Render("✖ "), "your deaths", m.layers.deaths),
		row("p", theme.Fg("#0B6E67").Render("⠒")+theme.Fg(t.Teal).Render("⠒"), "your path, early → late", m.layers.path),
		row("o", t.BlueTeam.Render("◉")+t.RedTeam.Render("▴"), "objectives / buildings", m.layers.objectives),
		row("s", t.BlueTeam.Render("A")+t.RedTeam.Render("Z"), "all players at T", m.layers.players),
		t.Key.Render("[ ]") + t.Label.Render(" scrub minute   ") + t.Key.Render("x") + t.Label.Render(" whole game"),
	}
	legendH := len(legend) + 2
	var out []string
	out = append(out, strings.Split(box(t, "LAYERS", "", strings.Join(legend, "\n"), width, legendH), "\n")...)

	rest := height - legendH
	zonesH := min(rest, 10)
	if zonesH >= 5 {
		out = append(out, strings.Split(m.zonePanel(ctx, width, zonesH), "\n")...)
		rest -= zonesH
	}
	if rest >= 3 {
		out = append(out, strings.Split(m.deathPanel(ctx, width, rest), "\n")...)
	}
	return w.Block(strings.Join(out, "\n"), width, height)
}

var zoneNames = []string{"TOP LANE", "MID LANE", "BOT LANE", "RIVER", "BLUE JUNGLE", "RED JUNGLE", "BASES"}

// zoneOf classifies a map position.
func zoneOf(x, y int) int {
	nx, ny := float64(x)/w.RiftSize, float64(y)/w.RiftSize
	s := nx + ny
	switch {
	case s < 0.36 || s > 1.64:
		return 6
	case nx < 0.14 || ny > 0.86:
		if nx > 0.86 || ny < 0.14 {
			return 2
		}
		return 0
	case ny < 0.14 || nx > 0.86:
		return 2
	case abs(nx-ny) < 0.09:
		return 1
	case abs(s-1) < 0.09:
		return 3
	case s < 1:
		return 4
	}
	return 5
}

func (m *Match) zonePanel(ctx *Context, width, height int) string {
	t := ctx.Theme
	var blue, red [7]int
	total := 0
	for _, e := range m.v.Events {
		if e.Type != "CHAMPION_KILL" || !m.upTo(e.TsMs) || (e.X == 0 && e.Y == 0) {
			continue
		}
		z := zoneOf(e.X, e.Y)
		if p := m.v.Player(e.KillerID); p != nil && p.TeamID == 200 {
			red[z]++
		} else {
			blue[z]++
		}
		total++
	}
	most := 1
	for z := range zoneNames {
		most = max(most, blue[z]+red[z])
	}
	iw, ih := boxInner(width, height)
	bw := max(4, iw-12-8)
	var lines []string
	for z, name := range zoneNames {
		if len(lines) >= ih {
			break
		}
		b, r := blue[z], red[z]
		bl := int(float64(b) / float64(most) * float64(bw))
		rl := int(float64(r) / float64(most) * float64(bw))
		if b > 0 && bl == 0 {
			bl = 1
		}
		if r > 0 && rl == 0 {
			rl = 1
		}
		bar := t.BlueTeam.Render(strings.Repeat("█", bl)) + t.RedTeam.Render(strings.Repeat("█", rl)) + t.Faint.Render(strings.Repeat("·", max(0, bw-bl-rl)))
		lines = append(lines, t.Faint.Render(w.Fit(name, 12))+bar+" "+t.BlueTeam.Render(w.FitRight(itoa(b), 3))+t.Faint.Render(":")+t.RedTeam.Render(w.Fit(itoa(r), 3)))
	}
	return box(t, "KILL ZONES", itoa(total)+" KILLS", strings.Join(lines, "\n"), width, height)
}

func (m *Match) deathPanel(ctx *Context, width, height int) string {
	t := ctx.Theme
	iw, ih := boxInner(width, height)
	var deaths []store.MVEvent
	for _, e := range m.v.Events {
		if e.Type == "CHAMPION_KILL" && e.VictimID == m.d.self && m.upTo(e.TsMs) {
			deaths = append(deaths, e)
		}
	}
	var lines []string
	for _, e := range deaths {
		if len(lines) >= ih {
			break
		}
		killer := t.Faint.Render("execute")
		if p := m.v.Player(e.KillerID); p != nil {
			killer = lipgloss.NewStyle().Foreground(m.teamColor(t, p.TeamID)).Render(m.champ(ctx, p.ChampionID))
		}
		zone := ""
		if e.X != 0 || e.Y != 0 {
			zone = t.Faint.Render("  " + zoneNames[zoneOf(e.X, e.Y)])
		}
		help := ""
		if len(e.Assists) > 0 {
			help = t.Faint.Render(" +" + itoa(len(e.Assists)))
		}
		lines = append(lines, w.Fit(t.Faint.Render(tsStr(e.TsMs))+" "+theme.Fg(t.GoldBright).Bold(true).Render("✖")+" "+killer+help+zone, iw))
	}
	if len(deaths) == 0 {
		lines = append(lines, t.Win.Render("deathless")+t.Faint.Render(" in this window"))
	}
	return box(t, "YOUR DEATHS", itoa(len(deaths)), strings.Join(lines, "\n"), width, height)
}

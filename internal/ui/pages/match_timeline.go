package pages

import (
	"math"
	"strings"

	"github.com/charmbracelet/lipgloss"

	"github.com/RiadZX/lolstat/internal/store"
	"github.com/RiadZX/lolstat/internal/ui/theme"
	w "github.com/RiadZX/lolstat/internal/ui/widgets"
)

var feedFilters = []string{"ALL", "KILLS", "OBJECTIVES", "YOU"}

func (m *Match) timelineView(ctx *Context, width, height int) string {
	t := ctx.Theme
	if m.d.minutes == 0 {
		return box(t, "TIMELINE", "", t.Warn.Render("▲ NO TIMELINE STORED FOR THIS MATCH")+"\n\n"+
			t.Label.Render("The client only keeps timelines for recent games. Press ")+t.Key.Render("r")+t.Label.Render(" to sync; if the game is old the timeline may be gone."), width, height)
	}
	cols := w.Split(width, 3, 2)
	if width < 120 {
		cols = w.Split(width, 11, 9)
	}
	lw, rw := cols[0], cols[1]

	topH := max(8, height*11/20)
	botH := height - topH
	opp := m.compared()
	top := m.goldPanel(ctx, lw, topH)

	var bottom string
	half := w.Split(lw, 1, 1)
	if botH >= 6 {
		me, op := m.v.Player(m.d.self), m.v.Player(opp)
		var diff, xp []float64
		for k := 0; k < m.d.minutes; k++ {
			a, b := m.v.Frame(k, m.d.self), m.v.Frame(k, opp)
			diff = append(diff, float64(a.TotalGold-b.TotalGold))
			xp = append(xp, float64(a.XP-b.XP))
		}
		oppName := "OPPONENT"
		if op != nil {
			oppName = strings.ToUpper(m.champ(ctx, op.ChampionID))
		}
		_ = me
		left := m.diffPanel(ctx, "GOLD VS "+oppName, diff, half[0], botH, t.Gold, t.Loss)
		right := m.diffPanel(ctx, "XP VS "+oppName, xp, half[1], botH, t.Teal, t.Loss)
		bottom = w.Row(left, right)
	}
	leftCol := top
	if bottom != "" {
		leftCol = top + "\n" + bottom
	}
	return w.Row(w.Block(leftCol, lw, height), m.feedPanel(ctx, rw, height))
}

// goldPanel is the big team gold difference chart with an objective strip.
func (m *Match) goldPanel(ctx *Context, width, height int) string {
	t := ctx.Theme
	iw, ih := boxInner(width, height)
	diff := m.d.goldDiff
	peak, peakAt, low, lowAt := 0.0, 0, 0.0, 0
	for i, v := range diff {
		if v > peak {
			peak, peakAt = v, i
		}
		if v < low {
			low, lowAt = v, i
		}
	}
	final := at(diff, len(diff)-1)
	stat := t.Faint.Render("PEAK ") + theme.Fg(t.Green).Render(signedK(peak)) + t.Faint.Render(" @"+itoa(peakAt)) +
		t.Faint.Render("   LOW ") + theme.Fg(t.Loss).Render(signedK(low)) + t.Faint.Render(" @"+itoa(lowAt)) +
		t.Faint.Render("   FINAL ") + diffStyle(t, final).Render(signedK(final))
	if m.minute >= 0 {
		stat += t.Faint.Render("   @"+itoa(m.minute)+" ") + diffStyle(t, at(diff, m.minute)).Render(signedK(at(diff, m.minute)))
	}
	lines := []string{stat}
	chartH := ih - 4
	if chartH < 3 {
		chartH = max(1, ih-2)
	}
	ch, cw, aw := divChart(t, diff, iw, chartH, t.Green, t.Loss, m.minute)
	lines = append(lines, ch...)
	if ih-len(lines) >= 2 {
		lines = append(lines, strings.Repeat(" ", aw)+m.objectiveStrip(ctx, cw))
	}
	if ih-len(lines) >= 1 {
		lines = append(lines, strings.Repeat(" ", aw)+minuteAxis(t, m.d.minutes, cw))
	}
	return box(t, "TEAM GOLD DIFF", "YOUR SIDE − ENEMY", strings.Join(lines, "\n"), width, height)
}

func (m *Match) diffPanel(ctx *Context, title string, vals []float64, width, height int, pos, neg lipgloss.Color) string {
	t := ctx.Theme
	iw, ih := boxInner(width, height)
	note := ""
	if len(vals) > 0 {
		note = "@10 " + signedK(at(vals, 10)) + "  END " + signedK(vals[len(vals)-1])
	}
	chH := ih - 1
	ch, cw, aw := divChart(t, vals, iw, max(1, chH), pos, neg, m.minute)
	if len(ch) < ih {
		ch = append(ch, strings.Repeat(" ", aw)+minuteAxis(t, len(vals), cw))
	}
	return box(t, title, note, strings.Join(ch, "\n"), width, height)
}

// objectiveStrip marks dragons, barons, heralds and towers under the chart.
func (m *Match) objectiveStrip(ctx *Context, cw int) string {
	t := ctx.Theme
	n := m.d.minutes
	if n == 0 || cw <= 0 {
		return ""
	}
	type mark struct {
		r rune
		c lipgloss.Color
		p int
	}
	row := make([]mark, cw)
	for _, e := range m.v.Events {
		var r rune
		p := 0
		switch e.Type {
		case "ELITE_MONSTER_KILL":
			switch e.Monster {
			case "BARON_NASHOR":
				r, p = '◉', 4
			case "RIFTHERALD", "HORDE":
				r, p = '▲', 2
			default:
				r, p = '◆', 3
			}
		case "BUILDING_KILL":
			r, p = '▴', 1
			if e.Building == "INHIBITOR_BUILDING" {
				r, p = '■', 2
			}
		default:
			continue
		}
		team := m.eventTeam(&e)
		col := m.teamColor(t, team)
		x := int(float64(e.TsMs) / 60000 / float64(n) * float64(cw))
		x = clampI(x, 0, cw-1)
		if p > row[x].p {
			row[x] = mark{r, col, p}
		}
	}
	var sb strings.Builder
	for _, mk := range row {
		if mk.p == 0 {
			sb.WriteString(t.Faint.Render("·"))
		} else {
			sb.WriteString(lipgloss.NewStyle().Foreground(mk.c).Bold(true).Render(string(mk.r)))
		}
	}
	return sb.String()
}

// eventTeam is the team that gained from an objective event.
func (m *Match) eventTeam(e *store.MVEvent) int {
	if e.Type == "BUILDING_KILL" {
		// teamId is the team that lost the building
		if e.TeamID == 100 {
			return 200
		}
		if e.TeamID == 200 {
			return 100
		}
	}
	if e.KillerTm == 100 || e.KillerTm == 200 {
		return e.KillerTm
	}
	if p := m.v.Player(e.KillerID); p != nil {
		return p.TeamID
	}
	return 0
}

// divChart draws a chart that grows up from a zero line for positive values
// and down for negative ones. It returns the lines, the plot width and the
// axis width (so callers can align strips under the plot).
func divChart(t *theme.Theme, vals []float64, width, height int, pos, neg lipgloss.Color, sel int) ([]string, int, int) {
	if height < 1 {
		return nil, 0, 0
	}
	lim := 0.0
	for _, v := range vals {
		lim = math.Max(lim, math.Abs(v))
	}
	if lim == 0 {
		lim = 1
	}
	lim = niceCeil(lim)
	topL, botL := signedK(lim), signedK(-lim)
	aw := max(w.Width(topL), w.Width(botL)) + 2 // label + space + axis char
	cw := width - aw
	if cw < 2 || len(vals) == 0 {
		return []string{w.Fit(t.Faint.Render("no data"), width)}, max(0, cw), aw
	}
	hp := (height - 1) / 2 // rows above zero
	hn := height - 1 - hp  // rows below zero
	col := make([]float64, cw)
	selCol := make([]bool, cw)
	n := len(vals)
	for x := 0; x < cw; x++ {
		i := min(n-1, x*n/cw)
		col[x] = vals[i]
		selCol[x] = sel >= 0 && i == min(sel, n-1)
	}
	axis := t.Faint
	lines := make([]string, height)
	for r := 0; r < height; r++ {
		label := ""
		ax := "│"
		switch {
		case r == 0:
			label, ax = topL, "┤"
		case r == hp:
			label, ax = "0", "┼"
		case r == height-1 && hn > 0:
			label, ax = botL, "┤"
		}
		var sb strings.Builder
		sb.WriteString(axis.Render(w.FitRight(label, aw-2) + " " + ax))
		for x := 0; x < cw; x++ {
			v := col[x]
			ch, c := " ", pos
			switch {
			case r == hp:
				ch = "─"
				c = t.Border
			case r < hp && v > 0:
				level := v / lim * float64(hp)
				fromZero := float64(hp - 1 - r) // cells between this one and zero
				f := level - fromZero
				if f >= 1 {
					ch = "█"
				} else if f > 0 {
					ch = string([]rune(" ▁▂▃▄▅▆▇█")[int(f*8)])
				}
			case r > hp && v < 0:
				c = neg
				level := -v / lim * float64(hn)
				fromZero := float64(r - hp - 1)
				f := level - fromZero
				switch {
				case f >= 1:
					ch = "█"
				case f >= 0.5:
					ch = "▀"
				case f > 0.12:
					ch = "▔"
				}
			}
			st := lipgloss.NewStyle().Foreground(c)
			if selCol[x] {
				st = st.Background(t.Sel)
				if ch == " " {
					ch = "┊"
					st = st.Foreground(t.Muted)
				}
			}
			sb.WriteString(st.Render(ch))
		}
		lines[r] = sb.String()
	}
	return lines, cw, aw
}

// niceCeil rounds a positive value up to 1, 2 or 5 × 10^n.
func niceCeil(v float64) float64 {
	e := math.Pow(10, math.Floor(math.Log10(v)))
	for _, m := range []float64{1, 2, 2.5, 5, 10} {
		if v <= m*e {
			return m * e
		}
	}
	return 10 * e
}

// minuteAxis labels minutes every 5 under a plot of width cw.
func minuteAxis(t *theme.Theme, n, cw int) string {
	if n <= 0 || cw <= 0 {
		return ""
	}
	buf := []rune(strings.Repeat(" ", cw))
	step := 5
	if float64(cw)/float64(n)*5 < 4 {
		step = 10
	}
	for mnt := 0; mnt < n; mnt += step {
		x := mnt * cw / n
		s := []rune(itoa(mnt))
		if x+len(s) > cw {
			break
		}
		buf[x] = '╵'
		if mnt > 0 || true {
			for i, r := range s {
				if x+1+i < cw {
					buf[x+1+i] = r
				}
			}
		}
	}
	return t.Faint.Render(string(buf))
}

func diffStyle(t *theme.Theme, v float64) lipgloss.Style {
	if v >= 0 {
		return theme.Fg(t.Green).Bold(true)
	}
	return theme.Fg(t.Loss).Bold(true)
}

// ---- event feed ----

func (m *Match) feedEvents() []store.MVEvent {
	if m.v == nil {
		return nil
	}
	var out []store.MVEvent
	for _, e := range m.v.Events {
		switch e.Type {
		case "CHAMPION_KILL":
			if m.feedF == 2 {
				continue
			}
			if m.feedF == 3 && e.KillerID != m.d.self && e.VictimID != m.d.self && indexOf(e.Assists, m.d.self) < 0 {
				continue
			}
		case "ELITE_MONSTER_KILL", "BUILDING_KILL", "TURRET_PLATE_DESTROYED":
			if m.feedF == 1 {
				continue
			}
			if e.Type == "TURRET_PLATE_DESTROYED" {
				continue
			}
			if m.feedF == 3 && e.KillerID != m.d.self && indexOf(e.Assists, m.d.self) < 0 {
				continue
			}
		default:
			continue
		}
		out = append(out, e)
	}
	return out
}

func (m *Match) feedPanel(ctx *Context, width, height int) string {
	t := ctx.Theme
	evs := m.feedEvents()
	iw, ih := boxInner(width, height)
	m.feedOff = clampI(m.feedOff, 0, max(0, len(evs)-ih))
	var lines []string
	for i := m.feedOff; i < len(evs) && len(lines) < ih; i++ {
		lines = append(lines, m.feedLine(ctx, &evs[i], iw))
	}
	if len(evs) == 0 {
		lines = append(lines, t.Faint.Render("nothing matches this filter"))
	}
	note := feedFilters[m.feedF] + " · " + itoa(len(evs))
	if len(evs) > ih {
		note += " · " + itoa(m.feedOff+1) + "-" + itoa(min(len(evs), m.feedOff+ih))
	}
	return box(t, "EVENT FEED", note, strings.Join(lines, "\n"), width, height)
}

func (m *Match) feedLine(ctx *Context, e *store.MVEvent, width int) string {
	t := ctx.Theme
	me := m.d.self
	mark := t.Faint.Render(" ")
	if e.KillerID == me || e.VictimID == me || indexOf(e.Assists, me) >= 0 {
		mark = t.Me.Render("▌")
	}
	if m.minute >= 0 && int(e.TsMs/60000) == m.minute {
		mark = t.Accent.Render("▶")
	}
	who := func(pid int) string {
		p := m.v.Player(pid)
		if p == nil {
			return t.Faint.Render("minions")
		}
		st := lipgloss.NewStyle().Foreground(m.teamColor(t, p.TeamID))
		if p.Self {
			st = t.Me
		}
		return st.Render(m.champ(ctx, p.ChampionID))
	}
	nameW := clampI((width-14)/2, 6, 14)
	ts := t.Faint.Render(tsStr(e.TsMs))
	var icon, body string
	switch e.Type {
	case "CHAMPION_KILL":
		team := 0
		if p := m.v.Player(e.KillerID); p != nil {
			team = p.TeamID
		}
		icon = lipgloss.NewStyle().Foreground(m.teamColor(t, team)).Bold(true).Render("✕")
		body = w.Fit(who(e.KillerID), nameW) + t.Faint.Render(" ▸ ") + w.Fit(who(e.VictimID), nameW)
		if len(e.Assists) > 0 {
			body += t.Faint.Render(" +" + itoa(len(e.Assists)))
		}
	case "ELITE_MONSTER_KILL":
		team := m.eventTeam(e)
		c := t.Orange
		icon = "◆"
		switch e.Monster {
		case "BARON_NASHOR":
			c, icon = t.Purple, "◉"
		case "RIFTHERALD", "HORDE":
			c, icon = t.Purple, "▲"
		}
		icon = lipgloss.NewStyle().Foreground(m.teamColor(t, team)).Bold(true).Render(icon)
		body = w.Fit(who(e.KillerID), nameW) + t.Faint.Render(" ▸ ") + theme.Fg(c).Bold(true).Render(monsterName(e))
	case "BUILDING_KILL":
		team := m.eventTeam(e)
		icon = lipgloss.NewStyle().Foreground(m.teamColor(t, team)).Bold(true).Render("▴")
		owner := t.RedTeam
		if e.TeamID == 100 {
			owner = t.BlueTeam
		}
		body = w.Fit(who(e.KillerID), nameW) + t.Faint.Render(" ▸ ") + owner.Render(buildingName(e))
	}
	return w.Fit(mark+ts+" "+icon+" "+body, width)
}

func monsterName(e *store.MVEvent) string {
	switch e.Monster {
	case "BARON_NASHOR":
		return "BARON"
	case "RIFTHERALD":
		return "HERALD"
	case "HORDE":
		return "VOIDGRUB"
	case "ATAKHAN":
		return "ATAKHAN"
	case "DRAGON":
		s := strings.TrimSuffix(e.MonsterSu, "_DRAGON")
		if s == "" {
			return "DRAGON"
		}
		if s == "ELDER" {
			return "ELDER DRAGON"
		}
		return s + " DRAKE"
	}
	if e.Monster == "" {
		return "MONSTER"
	}
	return e.Monster
}

func buildingName(e *store.MVEvent) string {
	lane := strings.TrimSuffix(e.Lane, "_LANE")
	if lane == "MID" {
		lane = "MID"
	}
	if e.Building == "INHIBITOR_BUILDING" {
		return strings.TrimSpace(lane + " INHIB")
	}
	tw := strings.TrimSuffix(e.Tower, "_TURRET")
	tw = strings.ReplaceAll(tw, "_", " ")
	return strings.TrimSpace(lane + " " + tw + " TOWER")
}

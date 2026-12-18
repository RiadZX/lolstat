package pages

import (
	"strings"

	"github.com/charmbracelet/lipgloss"

	"github.com/RiadZX/lolstat/internal/store"
	"github.com/RiadZX/lolstat/internal/ui/theme"
	w "github.com/RiadZX/lolstat/internal/ui/widgets"
)

// scoreCol is one scoreboard column.
type scoreCol struct {
	title string
	w     int
	right bool
	flex  int // share of leftover width; 0 = fixed
}

func (m *Match) scoreCols(width int) []scoreCol {
	wide := width >= 140
	cols := []scoreCol{
		{"", 1, false, 0},
		{"CHAMPION", 12, false, 0},
		{"PLAYER", 12, false, 2},
		{"POS", 3, false, 0},
		{"LV", 2, true, 0},
		{"K / D / A", 8, true, 0},
		{"KDA", 5, true, 0},
	}
	if wide {
		cols = append(cols, scoreCol{"KP", 4, true, 0})
	}
	cols = append(cols, scoreCol{"CS", 3, true, 0})
	if wide {
		cols = append(cols, scoreCol{"CS/M", 4, true, 0})
	}
	cols = append(cols, scoreCol{"GOLD", 5, true, 0}, scoreCol{"DAMAGE", 5, true, 0})
	if wide {
		cols = append(cols, scoreCol{"", 10, false, 0})
	} else {
		cols = append(cols, scoreCol{"", 5, false, 0})
	}
	cols = append(cols, scoreCol{"VIS", 3, true, 0}, scoreCol{"ITEMS", 14, false, 3}, scoreCol{"MET", 4, true, 0})
	fixed, flex := len(cols)-1, 0
	for _, c := range cols {
		fixed += c.w
		flex += c.flex
	}
	extra := max(0, width-fixed)
	for i := range cols {
		if cols[i].flex > 0 {
			add := extra * cols[i].flex / flex
			if cols[i].title == "PLAYER" {
				add = min(add, 22-cols[i].w)
			}
			cols[i].w += add
		}
	}
	// whatever is left goes to items
	used := len(cols) - 1
	for _, c := range cols {
		used += c.w
	}
	for i := range cols {
		if cols[i].title == "ITEMS" {
			cols[i].w += max(0, width-used)
		}
	}
	return cols
}

func (m *Match) scoreView(ctx *Context, width, height int) string {
	t := ctx.Theme
	v := m.v
	cols := m.scoreCols(width)
	var lines []string

	head := make([]cell, len(cols))
	for i, c := range cols {
		head[i] = cell{w: c.w, right: c.right, segs: []seg{{c.title, t.Faint}}}
	}
	headLine := renderCells(head, "", width)

	maxDmg := 1
	for _, p := range v.Players {
		maxDmg = max(maxDmg, p.DmgChampions)
	}
	row := 0
	for ti, team := range []int{100, 200} {
		lines = append(lines, m.teamHeader(ctx, team, width))
		if ti == 0 || height >= 26 {
			lines = append(lines, headLine)
		}
		for _, pid := range m.d.order {
			p := v.Player(pid)
			if p == nil || p.TeamID != team {
				continue
			}
			lines = append(lines, m.playerRow(ctx, p, cols, row == m.cursor, maxDmg, width))
			row++
		}
		if ti == 0 {
			lines = append(lines, m.teamCompare(ctx, width))
		}
	}
	rest := height - len(lines) - 1
	if rest >= 6 {
		lines = append(lines, "")
		lines = append(lines, strings.Split(m.inspector(ctx, width, rest), "\n")...)
	}
	return w.Block(strings.Join(lines, "\n"), width, height)
}

func (m *Match) teamHeader(ctx *Context, team, width int) string {
	t := ctx.Theme
	v := m.v
	tm := v.Team(team)
	ts := t.BlueTeam
	name := "BLUE SIDE"
	if team == 200 {
		ts, name = t.RedTeam, "RED SIDE"
	}
	i := teamIdx(team)
	mine := ""
	if team == m.d.myTeam {
		mine = t.Me.Render(" ◆ YOUR TEAM")
	}
	chip := func(k string, n int, first bool) string {
		s := t.Faint.Render(k+" ") + t.Value.Render(itoa(n))
		if first {
			s += t.Faint.Render("")
		}
		return s
	}
	left := ts.Render("▌"+name) + " " + resultWord(t, tm.Win) + mine + t.Faint.Render("   ") +
		chip("K", m.d.kills[i], true) + "  " + t.Faint.Render("GOLD ") + t.Value.Render(kNum(m.d.gold[i])) + "  " +
		chip("TWR", tm.Towers, false) + "  " + chip("INH", tm.Inhibitors, false) + "  " + chip("DRG", tm.Dragons, false) + "  " +
		chip("BAR", tm.Barons, false) + "  " + chip("HER", tm.Heralds, false)
	if tm.Hordes > 0 {
		left += "  " + chip("GRUB", tm.Hordes, false)
	}
	var firsts []string
	if tm.FirstBlood {
		firsts = append(firsts, "FB")
	}
	if tm.FirstTower {
		firsts = append(firsts, "FT")
	}
	if tm.FirstDragon {
		firsts = append(firsts, "FD")
	}
	if tm.FirstBaron {
		firsts = append(firsts, "FBN")
	}
	if len(firsts) > 0 {
		left += "  " + theme.Fg(t.Gold).Render(strings.Join(firsts, "·"))
	}
	var bans []string
	for _, b := range v.Bans {
		if b.TeamID == team && b.ChampionID > 0 {
			bans = append(bans, m.champ(ctx, b.ChampionID))
		}
	}
	right := ""
	if len(bans) > 0 {
		right = t.Faint.Render("BANS ") + t.Label.Render(strings.Join(bans, t.Faint.Render(" · ")+t.Label.Render(""))) + " "
	}
	space := width - w.Width(left)
	if w.Width(right) > space-2 {
		// shorten bans to fit
		avail := space - 2
		if avail < 12 {
			return w.Fit(left, width)
		}
		right = w.Fit(right, avail)
	}
	return w.Fit(left, width-w.Width(right)) + right
}

func (m *Match) playerRow(ctx *Context, p *store.MVPlayer, cols []scoreCol, sel bool, maxDmg, width int) string {
	t := ctx.Theme
	var bg lipgloss.Color
	if sel {
		bg = t.Sel
	}
	mins := max(1.0, m.v.Duration.Minutes())
	nameSt := t.Label
	champSt := theme.Fg(t.Text)
	marker := seg{" ", t.Faint}
	if p.Self {
		nameSt, champSt = t.Me, t.Me
		marker = seg{"▌", t.Me}
	}
	if sel {
		marker = seg{"▸", theme.Fg(t.GoldBright).Bold(true)}
	}
	kdaR := kdaRatio(p.Kills, p.Deaths, p.Assists)
	kp := 0.0
	if p.TeamKills > 0 {
		kp = float64(p.Kills+p.Assists) / float64(p.TeamKills)
	}
	var items []seg
	for i, id := range p.Items {
		if id == 0 || i == 6 {
			continue
		}
		items = append(items, seg{shortItem(m.item(ctx, id)), theme.Fg(t.Gold)}, seg{" ", t.Faint})
	}
	if len(p.Items) > 6 && p.Items[6] != 0 {
		items = append(items, seg{shortItem(m.item(ctx, p.Items[6])), t.Faint})
	}
	met := seg{"·", t.Faint}
	switch {
	case p.Self:
		met = seg{"YOU", t.Me}
	case p.OtherGames > 0:
		met = seg{"◆" + itoa(p.OtherGames), theme.Fg(t.Purple).Bold(true)}
	}
	pos := position(p.Lane, p.Role)
	if pos == "" {
		pos = "—"
	}
	cells := make([]cell, len(cols))
	for i, c := range cols {
		cl := cell{w: c.w, right: c.right}
		switch {
		case i == 0:
			cl.segs = []seg{marker}
		case c.title == "CHAMPION":
			cl.segs = []seg{{m.champ(ctx, p.ChampionID), champSt}}
		case c.title == "PLAYER":
			cl.segs = []seg{{m.playerName(ctx, p), nameSt}}
		case c.title == "POS":
			cl.segs = []seg{{pos, t.Faint}}
		case c.title == "LV":
			cl.segs = []seg{{itoa(p.Level), t.Label}}
		case c.title == "K / D / A":
			cl.segs = []seg{{itoa(p.Kills), t.Value}, {"/", t.Faint}, {itoa(p.Deaths), theme.Fg(t.Loss)}, {"/", t.Faint}, {itoa(p.Assists), t.Value}}
		case c.title == "KDA":
			cl.segs = []seg{{f2(kdaR), theme.Fg(kdaColor(t, kdaR))}}
		case c.title == "KP":
			cl.segs = []seg{{pct(kp), t.Label}}
		case c.title == "CS":
			cl.segs = []seg{{itoa(p.CS), t.Label}}
		case c.title == "CS/M":
			cl.segs = []seg{{f1(float64(p.CS) / mins), theme.Fg(t.Teal)}}
		case c.title == "GOLD":
			cl.segs = []seg{{kNum(p.GoldEarned), theme.Fg(t.Gold)}}
		case c.title == "DAMAGE":
			cl.segs = []seg{{kNum(p.DmgChampions), theme.Fg(t.Red)}}
		case c.title == "" && i > 0:
			cl.segs = barSegs(float64(p.DmgChampions)/float64(maxDmg), c.w, m.teamColor(t, p.TeamID), t.Border)
		case c.title == "VIS":
			cl.segs = []seg{{itoa(p.Vision), theme.Fg(t.Purple)}}
		case c.title == "ITEMS":
			cl.segs = items
		case c.title == "MET":
			cl.segs = []seg{met}
		}
		cells[i] = cl
	}
	return renderCells(cells, bg, width)
}

// teamCompare is the strip between the teams: kills, gold, damage, vision as split bars.
func (m *Match) teamCompare(ctx *Context, width int) string {
	t := ctx.Theme
	type metric struct {
		k    string
		a, b int
		f    func(int) string
	}
	ms := []metric{{"KILLS", m.d.kills[0], m.d.kills[1], itoa}, {"GOLD", m.d.gold[0], m.d.gold[1], kNum},
		{"DAMAGE", m.d.dmg[0], m.d.dmg[1], kNum}, {"VISION", m.d.vision[0], m.d.vision[1], itoa}}
	n := clampI(width/38, 1, len(ms))
	per := (width - 1) / n
	var sb strings.Builder
	sb.WriteString(" ")
	for i := 0; i < n; i++ {
		mt := ms[i]
		a, b := mt.f(mt.a), mt.f(mt.b)
		lab := t.Faint.Render(w.Fit(mt.k, 7))
		bw := per - 7 - 2*6 - 4
		s := lab + t.BlueTeam.Render(w.FitRight(a, 6)) + " " + w.SplitBar(float64(mt.a), float64(mt.b), max(4, bw), t.Blue, t.Red) + " " + t.RedTeam.Render(w.Fit(b, 6))
		sb.WriteString(w.Fit(s, per))
	}
	return w.Fit(sb.String(), width)
}

// inspector shows the selected player in depth.
func (m *Match) inspector(ctx *Context, width, height int) string {
	t := ctx.Theme
	if m.cursor < 0 || m.cursor >= len(m.d.order) {
		return ""
	}
	p := m.v.Player(m.d.order[m.cursor])
	if p == nil {
		return ""
	}
	mins := max(1.0, m.v.Duration.Minutes())
	cols := w.Split(width, 2, 2, 3)
	if width < 120 {
		cols = w.Split(width, 1, 1)
	}
	title := m.champ(ctx, p.ChampionID) + " · " + m.playerName(ctx, p)
	lw := 12
	kvl := func(k, v string) string { return t.Faint.Render(w.Fit(k, lw)) + v }

	// combat card
	gs, ds, kp := 0.0, 0.0, 0.0
	if p.TeamGold > 0 {
		gs = float64(p.GoldEarned) / float64(p.TeamGold)
	}
	if p.TeamDamage > 0 {
		ds = float64(p.DmgChampions) / float64(p.TeamDamage)
	}
	if p.TeamKills > 0 {
		kp = float64(p.Kills+p.Assists) / float64(p.TeamKills)
	}
	multi := "—"
	switch {
	case p.Pentas > 0:
		multi = t.Warn.Render("PENTAKILL")
	case p.Quadras > 0:
		multi = t.Warn.Render("QUADRA ×" + itoa(p.Quadras))
	case p.Triples > 0:
		multi = theme.Fg(t.Orange).Render("TRIPLE ×" + itoa(p.Triples))
	case p.Doubles > 0:
		multi = t.Value.Render("DOUBLE ×" + itoa(p.Doubles))
	}
	iw1, ih := boxInner(cols[0], height)
	bar := func(f float64, c lipgloss.Color) string {
		return w.Bar(f, max(4, iw1-lw-6), c, t.Border) + " " + t.Value.Render(w.FitRight(pct(f), 4))
	}
	c1 := []string{
		kvl("KILL PART.", bar(kp, t.Teal)),
		kvl("GOLD SHARE", bar(gs, t.Gold)),
		kvl("DMG SHARE", bar(ds, t.Red)),
		kvl("DMG / MIN", t.Value.Render(f0(float64(p.DmgChampions)/mins))+t.Faint.Render("   TAKEN ")+t.Value.Render(kNum(p.DmgTaken))),
		kvl("MITIGATED", t.Value.Render(kNum(p.DmgMitigated))+t.Faint.Render("   HEAL ")+t.Value.Render(kNum(p.Heal))),
		kvl("GOLD / MIN", t.Value.Render(f0(float64(p.GoldEarned)/mins))+t.Faint.Render("   SPENT ")+t.Value.Render(kNum(p.GoldSpent))),
		kvl("WARDS", t.Value.Render(itoa(p.WardsPlaced))+t.Faint.Render(" placed  ")+t.Value.Render(itoa(p.WardsKilled))+t.Faint.Render(" killed  ")+t.Value.Render(itoa(p.ControlWards))+t.Faint.Render(" pink")),
		kvl("BEST", multi+t.Faint.Render("   SPREE ")+t.Value.Render(itoa(p.LargestSpree))),
	}
	if p.FirstBlood {
		c1 = append(c1, kvl("", t.Warn.Render("★ FIRST BLOOD")))
	}
	card1 := box(t, title, position(p.Lane, p.Role), strings.Join(c1[:min(len(c1), ih)], "\n"), cols[0], height)

	// loadout card: spells, runes, items
	var c2 []string
	c2 = append(c2, kvl("SPELLS", t.Value.Render(m.spell(ctx, p.Spell1))+t.Faint.Render(" · ")+t.Value.Render(m.spell(ctx, p.Spell2))))
	if len(p.Perks) > 0 {
		c2 = append(c2, kvl("KEYSTONE", t.Warn.Render(m.perk(p.Perks[0]))+t.Faint.Render("  "+strings.ToUpper(m.style(p.PerkPrimary)))))
		var minor []string
		for _, id := range p.Perks[1:min(4, len(p.Perks))] {
			minor = append(minor, m.perk(id))
		}
		c2 = append(c2, kvl("", t.Label.Render(strings.Join(minor, " · "))))
		if len(p.Perks) > 4 {
			var sec []string
			for _, id := range p.Perks[4:min(6, len(p.Perks))] {
				sec = append(sec, m.perk(id))
			}
			c2 = append(c2, kvl(strings.ToUpper(m.style(p.PerkSub)), t.Label.Render(strings.Join(sec, " · "))))
		}
	}
	for i, id := range p.Items {
		if id == 0 {
			continue
		}
		slot := "SLOT " + itoa(i+1)
		if i == 6 {
			slot = "TRINKET"
		}
		c2 = append(c2, kvl(slot, theme.Fg(t.Gold).Render(m.item(ctx, id))))
	}
	card2 := box(t, "LOADOUT", "", strings.Join(c2, "\n"), cols[1], height)
	if len(cols) == 2 {
		return w.Row(card1, card2)
	}

	// intel card: shared history + gold curve
	iw3, ih3 := boxInner(cols[2], height)
	var c3 []string
	switch {
	case p.Self:
		c3 = append(c3, t.Me.Render("◆ THIS IS YOU"), "")
	case p.OtherGames == 0:
		c3 = append(c3, t.Label.Render("FIRST ENCOUNTER")+t.Faint.Render(" — never seen in your other games"), "")
	default:
		c3 = append(c3,
			theme.Fg(t.Purple).Bold(true).Render("◆ KNOWN CONTACT")+t.Faint.Render(" · ")+t.Value.Render(itoa(p.OtherGames))+t.Label.Render(" other games together"),
			kvl("AS ALLY", t.Value.Render(itoa(p.GamesWith))+t.Faint.Render(" games  ")+wrStr(t, p.WinsWith, p.GamesWith)),
			kvl("AS ENEMY", t.Value.Render(itoa(p.GamesVs))+t.Faint.Render(" games  ")+wrStr(t, p.WinsVs, p.GamesVs)),
			kvl("BEFORE THIS", t.Value.Render(itoa(p.MetBefore))+t.Faint.Render("   LAST SEEN ")+t.Value.Render(p.LastMet.Format("2006-01-02"))),
			"")
	}
	if m.d.minutes > 1 {
		var gold []float64
		for k := 0; k < m.d.minutes; k++ {
			gold = append(gold, float64(m.v.Frame(k, p.ParticipantID).TotalGold))
		}
		c3 = append(c3, t.Faint.Render("GOLD CURVE")+t.Label.Render("  @10 ")+t.Value.Render(kNum(int(at(gold, 10))))+
			t.Label.Render("  @15 ")+t.Value.Render(kNum(int(at(gold, 15))))+t.Label.Render("  END ")+t.Value.Render(kNum(int(gold[len(gold)-1]))))
		chH := ih3 - len(c3) - 1
		if chH >= 2 {
			c3 = append(c3, strings.Split(w.Chart(gold, iw3, chH, w.ChartOpts{Min: ptr(0), Color: m.teamColor(t, p.TeamID), AxisColor: t.Dim, Format: func(v float64) string { return kNum(int(v)) }}), "\n")...)
		}
	}
	if p.PUUID != "" && !p.Self {
		for len(c3) < ih3-1 {
			c3 = append(c3, "")
		}
		c3 = append(c3[:ih3-1], t.Key.Render("enter")+t.Faint.Render(" open full player dossier"))
	}
	card3 := box(t, "INTEL", "", strings.Join(c3, "\n"), cols[2], height)
	return w.Row(card1, card2, card3)
}

func wrStr(t *theme.Theme, wins, games int) string {
	if games == 0 {
		return t.Faint.Render("—")
	}
	wr := float64(wins) / float64(games)
	return theme.Fg(wrColor(t, wr, games)).Render(itoa(wins)+"W "+itoa(games-wins)+"L  "+pct(wr)) + t.Faint.Render(" (your result)")
}

// at returns vals[i] or the last value.
func at(vals []float64, i int) float64 {
	if len(vals) == 0 {
		return 0
	}
	if i >= len(vals) {
		return vals[len(vals)-1]
	}
	return vals[i]
}

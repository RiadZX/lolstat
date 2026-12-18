package pages

import (
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/RiadZX/lolstat/internal/analytics"
	"github.com/RiadZX/lolstat/internal/store"
	w "github.com/RiadZX/lolstat/internal/ui/widgets"
)

// Dossier is the detail screen for one player: identity and name history,
// the relationship with the user, head-to-head numbers, their champions and
// roles, a contact timeline, the shared matches and the players they keep
// turning up with.
type Dossier struct {
	puuid   string
	d       store.PlayerDossier
	loaded  bool
	loading bool
	err     error

	matches w.Table
	links   w.Table
	focus   int // 0 matches, 1 links
	page    int
}

// NewPlayer returns the dossier screen for one player.
func NewPlayer(ctx *Context, puuid string) Page { return &Dossier{puuid: puuid} }

func (p *Dossier) Title() string { return "Dossier" }

func (p *Dossier) Help() []Binding {
	if p.focus == 1 {
		return []Binding{{"↑↓", "move"}, {"enter", "pivot to player"}, {"←", "matches"}}
	}
	return []Binding{{"↑↓", "move"}, {"enter", "open match"}, {"→", "link analysis"}}
}

type dossierLoaded struct {
	puuid string
	d     store.PlayerDossier
	err   error
}

func (p *Dossier) Update(msg tea.Msg, ctx *Context) tea.Cmd {
	switch m := msg.(type) {
	case dossierLoaded:
		if m.puuid == p.puuid {
			p.d, p.err, p.loaded, p.loading = m.d, m.err, true, false
		}
		return nil
	case tea.KeyMsg:
		switch m.String() {
		case "right", "l":
			if len(p.d.CoPlayers) > 0 {
				p.focus = 1
			}
			return nil
		case "left", "h":
			p.focus = 0
			return nil
		case "enter":
			if p.focus == 1 {
				if i := p.links.SelectedIn(len(p.d.CoPlayers)); i >= 0 {
					return Send(OpenPlayer{PUUID: p.d.CoPlayers[i].PUUID})
				}
				return nil
			}
			if i := p.matches.SelectedIn(len(p.d.Matches)); i >= 0 {
				sm := p.d.Matches[i]
				return Send(OpenMatch{MatchID: sm.MatchID, GameID: sm.GameID})
			}
			return nil
		}
		tbl, n := &p.matches, len(p.d.Matches)
		if p.focus == 1 {
			tbl, n = &p.links, len(p.d.CoPlayers)
		}
		if d, home, end, ok := listKeys(m, max(1, p.page)); ok {
			switch {
			case home:
				tbl.Cursor = 0
			case end:
				tbl.Cursor = n - 1
			default:
				tbl.Cursor += d
			}
			tbl.SelectedIn(n)
		}
	case WheelMsg:
		if p.focus == 1 {
			p.links.Cursor += m.Delta
			p.links.SelectedIn(len(p.d.CoPlayers))
		} else {
			p.matches.Cursor += m.Delta
			p.matches.SelectedIn(len(p.d.Matches))
		}
	}
	if !p.loaded && !p.loading && ctx != nil && ctx.Store != nil {
		p.loading = true
		st, id := ctx.Store, p.puuid
		return func() tea.Msg {
			d, err := st.PlayerDossier(id)
			return dossierLoaded{puuid: id, d: d, err: err}
		}
	}
	return nil
}

// row returns the dossier as a PlayerRow, so the shared classifiers apply.
func (p *Dossier) row() store.PlayerRow {
	d := p.d
	r := store.PlayerRow{PUUID: d.PUUID, Name: d.Name, Games: len(d.Matches), Champs: d.Champs}
	r.GamesWith, r.WinsWith, r.GamesAgainst, r.WinsAgainst = d.Split()
	for i, m := range d.Matches {
		r.Kills += m.Their.Kills
		r.Deaths += m.Their.Deaths
		r.Assists += m.Their.Assists
		if i == 0 {
			r.LastMet = m.At
		}
		r.FirstMet = m.At
	}
	return r
}

func (p *Dossier) View(ctx *Context, width, height int) string {
	t := ctx.Theme
	if !p.loaded {
		dots := "◌"
		if ctx.Blink {
			dots = "●"
		}
		body := []string{"", t.Accent.Render("  " + dots + " COMPILING DOSSIER"), t.Faint.Render("  subject " + shortID(p.puuid))}
		return w.Panel(t, "DOSSIER", strings.Join(body, "\n"), width, height, true)
	}
	if p.err != nil {
		return w.Panel(t, "DOSSIER", t.LossS.Render("  query failed: ")+t.Faint.Render(p.err.Error()), width, height, true)
	}
	if !p.d.Found && len(p.d.Matches) == 0 {
		body := []string{"", t.Warn.Render("  ◇ SUBJECT NOT ON FILE"), "",
			t.Faint.Render("  No stored match includes the player ") + t.Value.Render(shortID(p.puuid)) + t.Faint.Render("."),
			t.Faint.Render("  press esc to go back")}
		return w.Panel(t, "DOSSIER", strings.Join(body, "\n"), width, height, true)
	}

	headH, tlH := 5, 5
	rest := height - headH - tlH
	midH := max(8, min(14, rest/2))
	if height < 28 {
		headH = 4
		rest = height - headH - tlH
		midH = max(7, rest-6)
	}
	listH := height - headH - tlH - midH

	header := p.header(ctx, width, headH)
	mid := p.middle(ctx, width, midH)
	tl := p.timeline(ctx, width, tlH)
	list := p.matchList(ctx, width, listH)
	return strings.Join([]string{header, mid, tl, list}, "\n")
}

func (p *Dossier) header(ctx *Context, width, h int) string {
	t := ctx.Theme
	d := p.d
	r := p.row()
	iw, _ := w.Inner(width, h)
	name, tag := riotParts(displayName(d.Name, d.PUUID))
	cls := classify(t, r)
	n := threat(r)

	left := t.Faint.Render("SUBJECT ") + t.Big.Render(strings.ToUpper(name))
	if tag != "" {
		left += t.Faint.Render(" #") + t.Label.Render(tag)
	}
	if cls.Label != "" {
		left += "   " + lipgloss.NewStyle().Foreground(cls.Color).Bold(true).Render("▌"+cls.Label) + t.Faint.Render("  "+cls.Note)
	}
	rec := func(l string, wins, games int) string {
		return t.Faint.Render(l+" ") + lipgloss.NewStyle().Foreground(recordColor(t, wins, games)).Bold(true).Render(recordWL(wins, games)) + "   "
	}
	right := t.Faint.Render("THREAT ") + lipgloss.NewStyle().Foreground(threatColor(t, n)).Render(threatMeter(n))
	if full := rec("WITH", r.WinsWith, r.GamesWith) + rec("VS", r.WinsAgainst, r.GamesAgainst) + right; w.Width(left)+w.Width(full)+2 <= iw {
		right = full
	}
	line1 := spread(left, right, iw)

	plat := d.Platform
	if plat == "" {
		plat = "—"
	}
	first, last := r.FirstMet, r.LastMet
	line2 := ""
	for _, f := range [][2]string{
		{"CONTACTS", itoa(r.Games)},
		{"FIRST CONTACT", dateShort(first)},
		{"LAST SEEN", dateShort(last) + " · " + ago(last) + " ago"},
		{"PUUID", shortID(d.PUUID)},
		{"REGION", plat},
	} {
		part := label(t, f[0]+" ") + t.Value.Render(f[1])
		if line2 != "" {
			part = t.Faint.Render("   ") + part
		}
		if w.Width(line2+part) > iw {
			break
		}
		line2 += part
	}

	var aliases []string
	for _, a := range d.Aliases {
		span := dateShort(a.FirstSeen)
		if dateShort(a.LastSeen) != span {
			span += "→" + dateShort(a.LastSeen)
		}
		aliases = append(aliases, t.Label.Render(a.RiotID())+t.Faint.Render(" "+span))
	}
	aka := label(t, "NAME HISTORY ")
	switch {
	case len(aliases) == 0:
		aka += t.Faint.Render("no Riot ID recorded")
	case len(aliases) == 1:
		aka += aliases[0] + t.Faint.Render("  · no name changes on record")
	default:
		aka += strings.Join(aliases, t.Faint.Render("  ◂  "))
	}
	body := []string{line1, w.Fit(line2, iw)}
	if h >= 5 {
		body = append(body, w.Fit(aka, iw))
	}
	return w.Panel(t, "DOSSIER · "+itoa(len(d.Matches))+" SHARED MATCHES", strings.Join(body, "\n"), width, h, true)
}

// spread puts left and right on one line of width w.
func spread(left, right string, width int) string {
	gap := width - w.Width(left) - w.Width(right)
	if gap < 2 {
		return w.Fit(w.Fit(left, max(0, width-w.Width(right)-2))+"  "+right, width)
	}
	return left + strings.Repeat(" ", gap) + right
}

func (p *Dossier) middle(ctx *Context, width, h int) string {
	ws := w.Split(width, 36, 30, 34)
	return w.Row(
		p.relationPanel(ctx, ws[0], h),
		p.arsenalPanel(ctx, ws[1], h),
		p.linksPanel(ctx, ws[2], h),
	)
}

func (p *Dossier) relationPanel(ctx *Context, width, h int) string {
	t := ctx.Theme
	iw, ih := w.Inner(width, h)
	with, ww, against, wa := p.d.Split()
	barW := max(4, min(12, iw-24))
	rel := func(l string, wins, games int, c lipgloss.Color) string {
		if games == 0 {
			return field(t, l, t.Faint.Render("0   never"), 9)
		}
		return field(t, l, t.Value.Render(w.FitRight(itoa(games), 3))+" "+meter(t, wr(wins, games), barW, c)+" "+
			lipgloss.NewStyle().Foreground(recordColor(t, wins, games)).Bold(true).Render(w.Fit(recordWL(wins, games), 5))+
			t.Faint.Render(pct(wr(wins, games))), 9)
	}
	lines := []string{
		label(t, "YOUR RECORD"),
		rel("WITH", ww, with, t.Teal),
		rel("AGAINST", wa, against, t.Red),
	}
	// head-to-head: opposed if possible, otherwise as allies
	them, me, mode := p.d.TheirOpposed, p.d.MineOpposed, "OPPOSED"
	if them.Games == 0 {
		them, me, mode = p.d.TheirAllied, p.d.MineAllied, "ALLIED"
	}
	lines = append(lines, sectionHead(t, "HEAD-TO-HEAD", mode+" · "+itoa(them.Games)+"g avg", iw))
	cw := max(6, (iw-9)/3)
	lines = append(lines, t.Faint.Render(padRight("", 9))+t.Faint.Render(w.FitRight("THEM", cw)+w.FitRight("YOU", cw))+t.Faint.Render(w.FitRight("Δ", cw)))
	h2h := func(l string, a, b float64, digits int, fmt func(float64) string) string {
		ta, tb := t.Value, t.Value
		switch {
		case a > b:
			ta = lipgloss.NewStyle().Foreground(t.Red).Bold(true)
		case b > a:
			tb = lipgloss.NewStyle().Foreground(t.Green).Bold(true)
		}
		dl := delta(t, b-a, digits, false)
		if abs(b-a) >= 1000 {
			st, arrow := t.Win, "▲ "
			if b < a {
				st, arrow = t.LossS, "▼ "
			}
			dl = st.Render(arrow + fmt(abs(b-a)))
		}
		return t.Faint.Render(padRight(l, 9)) + ta.Render(w.FitRight(fmt(a), cw)) + tb.Render(w.FitRight(fmt(b), cw)) + w.FitRight(dl, cw)
	}
	kfmt := func(v float64) string { return kNum(int(v)) }
	lines = append(lines,
		h2h("KDA", them.KDA, me.KDA, 1, f1),
		h2h("KILLS", them.Kills, me.Kills, 1, f1),
		h2h("DEATHS", -them.Deaths, -me.Deaths, 1, func(v float64) string { return f1(-v) }),
		h2h("DAMAGE", them.Damage, me.Damage, 0, kfmt),
		h2h("GOLD", them.Gold, me.Gold, 0, kfmt),
		h2h("CS", them.CS, me.CS, 0, f0),
		h2h("VISION", them.Vision, me.Vision, 0, f0),
	)
	if them.Games == 0 {
		lines = lines[:4]
		lines = append(lines, t.Faint.Render("no shared matches to compare"))
	}
	return w.Panel(t, "RELATIONSHIP", strings.Join(lines[:min(len(lines), ih)], "\n"), width, h, false)
}

func (p *Dossier) arsenalPanel(ctx *Context, width, h int) string {
	t := ctx.Theme
	iw, ih := w.Inner(width, h)
	d := p.d
	var lines []string
	// roles on one line
	var roles []string
	for _, r := range d.Roles {
		roles = append(roles, t.Value.Render(r.Position)+t.Faint.Render(" "+itoa(r.Games)))
	}
	if len(roles) == 0 {
		roles = []string{t.Faint.Render("unknown")}
	}
	lines = append(lines, w.Fit(label(t, "ROLES  ")+strings.Join(roles, t.Faint.Render(" · ")), iw))
	bar := iw >= 34
	nameW := iw - 13
	if bar {
		nameW = iw - 20
	}
	lines = append(lines, t.Faint.Render(padRight("CHAMPION", nameW)+w.FitRight("G", 3)+w.FitRight("WR", 5)+w.FitRight("KDA", 5)))
	top := 1
	for _, c := range d.Champs {
		top = max(top, c.Games)
	}
	for _, c := range d.Champs {
		if len(lines) >= ih {
			break
		}
		n := c.Name
		if n == "" {
			n = "#" + itoa(c.ChampionID)
		}
		lines = append(lines, t.Label.Render(w.Fit(n, nameW))+t.Value.Render(w.FitRight(itoa(c.Games), 3))+
			lipgloss.NewStyle().Foreground(wrColor(t, wr(c.Wins, c.Games), c.Games)).Render(w.FitRight(pct(wr(c.Wins, c.Games)), 5))+
			lipgloss.NewStyle().Foreground(kdaColor(t, c.KDA())).Render(w.FitRight(f1(c.KDA()), 5))+
			map[bool]string{true: "  " + meter(t, float64(c.Games)/float64(top), 5, t.Gold)}[bar])
	}
	if len(d.Champs) == 0 {
		lines = append(lines, t.Faint.Render("no champions recorded"))
	}
	title := "ARSENAL · IN YOUR GAMES"
	if width < 34 {
		title = "ARSENAL"
	}
	return w.Panel(t, title, strings.Join(lines, "\n"), width, h, false)
}

func (p *Dossier) linksPanel(ctx *Context, width, h int) string {
	t := ctx.Theme
	iw, ih := w.Inner(width, h)
	focused := p.focus == 1
	cs := p.d.CoPlayers
	title := "LINK ANALYSIS"
	if len(cs) == 0 {
		body := []string{
			label(t, "CO-OCCURRENCE"),
			t.Faint.Render("No one appears with this player in"),
			t.Faint.Render("more than one of your games."),
			"",
			t.Faint.Render("Repeat co-players on the same team"),
			t.Faint.Render("usually mean a duo or a premade."),
		}
		return w.Panel(t, title, strings.Join(body, "\n"), width, h, false)
	}
	p.links.Cols = []w.Column{{Title: "SEEN WITH"}, {Title: "GMS", Width: 3, Right: true}, {Title: "SAME", Width: 4, Right: true}, {Title: "", Width: 5}}
	p.links.Rows = p.links.Rows[:0]
	duoS := lipgloss.NewStyle().Foreground(t.Purple).Bold(true)
	for _, c := range cs {
		flag := w.C("", t.Faint)
		switch {
		case (c.SameTeam >= 3 && c.SameTeam*4 >= c.Games*3) || (c.SameTeam >= 2 && c.SameTeam == c.Games):
			flag = w.C("DUO?", duoS)
		case c.SameTeam == 0:
			flag = w.C("opp", t.Faint)
		}
		p.links.Rows = append(p.links.Rows, []w.Cell{
			w.C(displayName(c.Name, c.PUUID), t.Label),
			w.C(itoa(c.Games), t.Value),
			w.C(itoa(c.SameTeam), lipgloss.NewStyle().Foreground(t.Teal)),
			flag,
		})
	}
	hint := "→ focus"
	if focused {
		hint = "enter ▸ pivot"
	}
	title += " · " + itoa(len(cs))
	body := sectionHead(t, "CO-OCCURRENCE", hint, iw) + "\n" + p.links.View(t, iw, ih-1, focused)
	return w.Panel(t, title, body, width, h, focused)
}

func (p *Dossier) timeline(ctx *Context, width, h int) string {
	t := ctx.Theme
	iw, _ := w.Inner(width, h)
	var marks []encounterMark
	for _, m := range p.d.Matches {
		marks = append(marks, encounterMark{At: m.At, Ally: m.Ally, Win: m.IWon})
	}
	start := p.d.HistoryStart
	if start.IsZero() && len(p.d.Matches) > 0 {
		start = p.d.Matches[len(p.d.Matches)-1].At
	}
	end := time.Now()
	legend := lipgloss.NewStyle().Foreground(t.Green).Render("●") + t.Faint.Render(" you won  ") +
		lipgloss.NewStyle().Foreground(t.Loss).Render("●") + t.Faint.Render(" you lost  ") +
		lipgloss.NewStyle().Foreground(t.Orange).Render("2") + t.Faint.Render(" mixed/count")
	lines := contactTimeline(t, marks, start, end, iw)
	title := "CONTACT TIMELINE · YOUR HISTORY " + start.Format("Jan 02 '06") + " → NOW"
	panel := w.Panel(t, title, strings.Join(lines, "\n"), width, h, false)
	// legend in the top border, right-aligned
	pl := strings.SplitN(panel, "\n", 2)
	if len(pl) == 2 && w.Width(legend)+w.Width(title)+10 < width {
		border := lipgloss.NewStyle().Foreground(t.Border)
		titleS := t.PanelTitle.Render(" " + title + " ")
		fill := width - 3 - w.Width(titleS) - w.Width(legend) - 2
		pl[0] = border.Render("╭─") + titleS + border.Render(strings.Repeat("─", max(0, fill))) + " " + legend + " " + border.Render("╮")
	}
	return strings.Join(pl, "\n")
}

func (p *Dossier) matchList(ctx *Context, width, h int) string {
	t := ctx.Theme
	iw, ih := w.Inner(width, h)
	p.page = max(1, ih-2)
	focused := p.focus == 0
	allyS := lipgloss.NewStyle().Foreground(t.Teal).Bold(true)
	enemyS := lipgloss.NewStyle().Foreground(t.Red).Bold(true)
	wide, notes, short := iw >= 130, iw >= 140, iw < 100

	type col struct {
		c    w.Column
		cell func(m store.SharedMatch) w.Cell
	}
	kdaS := func(x store.Perf) string { return itoa(x.Kills) + "/" + itoa(x.Deaths) + "/" + itoa(x.Assists) }
	champ := func(x store.Perf) string {
		if x.Champion != "" {
			return x.Champion
		}
		return "#" + itoa(x.ChampionID)
	}
	dateCol := col{w.Column{Title: "DATE", Width: 12}, func(m store.SharedMatch) w.Cell { return w.C(m.At.Format("Jan 02 15:04"), t.Faint) }}
	if short {
		dateCol = col{w.Column{Title: "DATE", Width: 6}, func(m store.SharedMatch) w.Cell { return w.C(m.At.Format("Jan 02"), t.Faint) }}
	}
	theirW := 0
	if notes {
		theirW = 13
	}
	cols := []col{
		dateCol,
		{w.Column{Title: "QUEUE", Width: 9}, func(m store.SharedMatch) w.Cell { return w.C(analytics.QueueName(m.QueueID, m.Mode), t.Label) }},
		{w.Column{Title: "SIDE", Width: 5}, func(m store.SharedMatch) w.Cell {
			if m.Ally {
				return w.C("ALLY", allyS)
			}
			return w.C("ENEMY", enemyS)
		}},
		{w.Column{Title: "RESULT", Width: 6}, func(m store.SharedMatch) w.Cell { r, rs := resultCell(t, m.IWon); return w.C(r, rs) }},
		{w.Column{Title: "THEIR CHAMP", Width: theirW}, func(m store.SharedMatch) w.Cell { return w.C(champ(m.Their), t.Value) }},
		{w.Column{Title: "POS", Width: 3}, func(m store.SharedMatch) w.Cell { return w.C(m.Their.Position, t.Faint) }},
		{w.Column{Title: "K/D/A", Width: 8, Right: true}, func(m store.SharedMatch) w.Cell { return w.C(kdaS(m.Their), t.Value) }},
		{w.Column{Title: "KDA", Width: 4, Right: true}, func(m store.SharedMatch) w.Cell {
			return w.C(f1(m.Their.KDA()), lipgloss.NewStyle().Foreground(kdaColor(t, m.Their.KDA())))
		}},
	}
	if wide {
		cols = append(cols,
			col{w.Column{Title: "DMG", Width: 6, Right: true}, func(m store.SharedMatch) w.Cell {
				return w.C(kNum(m.Their.Damage), lipgloss.NewStyle().Foreground(t.Red))
			}},
			col{w.Column{Title: "GOLD", Width: 6, Right: true}, func(m store.SharedMatch) w.Cell {
				return w.C(kNum(m.Their.Gold), lipgloss.NewStyle().Foreground(t.Gold))
			}})
	}
	cols = append(cols,
		col{w.Column{Title: "│ YOUR CHAMP", Width: 14}, func(m store.SharedMatch) w.Cell { return w.C("│ "+champ(m.Mine), t.Me) }},
		col{w.Column{Title: "K/D/A", Width: 8, Right: true}, func(m store.SharedMatch) w.Cell { return w.C(kdaS(m.Mine), t.Label) }})
	if wide {
		cols = append(cols,
			col{w.Column{Title: "DMG", Width: 6, Right: true}, func(m store.SharedMatch) w.Cell {
				return w.C(kNum(m.Mine.Damage), lipgloss.NewStyle().Foreground(t.Red))
			}},
			col{w.Column{Title: "TIME", Width: 5, Right: true}, func(m store.SharedMatch) w.Cell { return w.C(mmss(m.Duration.Seconds()), t.Faint) }})
	}
	if notes {
		cols = append(cols, col{w.Column{Title: "  ASSESSMENT"}, func(m store.SharedMatch) w.Cell {
			txt, c := assess(m)
			return w.C("  "+txt, lipgloss.NewStyle().Foreground(map[int]lipgloss.Color{1: t.Green, -1: t.Loss, 0: t.Muted}[c]))
		}})
	}
	p.matches.Cols = p.matches.Cols[:0]
	for _, c := range cols {
		p.matches.Cols = append(p.matches.Cols, c.c)
	}
	p.matches.Rows = p.matches.Rows[:0]
	for _, m := range p.d.Matches {
		row := make([]w.Cell, len(cols))
		for i, c := range cols {
			row[i] = c.cell(m)
		}
		p.matches.Rows = append(p.matches.Rows, row)
	}
	title := "SHARED MATCHES"
	if pos := p.matches.Position(); pos != "" {
		title += " · " + pos
	}
	if focused {
		title += " · enter ▸ open match"
	}
	return w.Panel(t, title, p.matches.View(t, iw, ih, focused), width, h, focused)
}

// assess writes a one-line read of a shared match from the user's side:
// +1 good for the user, -1 bad, 0 neutral.
func assess(m store.SharedMatch) (string, int) {
	tk, mk := m.Their.KDA(), m.Mine.KDA()
	switch {
	case !m.Ally && tk >= mk*1.6 && tk >= 3:
		return "they outplayed you", -1
	case !m.Ally && mk >= tk*1.6 && mk >= 3:
		return "you outplayed them", 1
	case m.Ally && m.IWon && tk >= 4:
		return "they carried", 1
	case m.Ally && !m.IWon && m.Their.Deaths >= 8:
		return "they fed (" + itoa(m.Their.Deaths) + " deaths)", -1
	case m.Ally && m.IWon && mk >= 4:
		return "you carried them", 1
	case m.Their.Damage > 0 && m.Mine.Damage > 0 && !m.Ally && float64(m.Their.Damage) >= float64(m.Mine.Damage)*1.4:
		return "out-damaged you", -1
	case m.Ally && m.IWon:
		return "won together", 1
	case m.Ally:
		return "lost together", -1
	case m.IWon:
		return "you came out ahead", 1
	}
	return "they came out ahead", -1
}

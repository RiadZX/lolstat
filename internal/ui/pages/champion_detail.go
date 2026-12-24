package pages

import (
	"sort"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/RiadZX/lolstat/internal/analytics"
	"github.com/RiadZX/lolstat/internal/model"
	"github.com/RiadZX/lolstat/internal/store"
	w "github.com/RiadZX/lolstat/internal/ui/widgets"
)

// ChampionDetail is the deep dive on one champion, opened from the Champions
// tab: your numbers on it over time, lane matchups, the build you actually
// buy, win rate by game length and every recent game (Enter opens it).
type ChampionDetail struct {
	champ   string
	champID int

	rows    []store.ChampMatchRow
	loaded  bool
	pending bool

	allEnemies bool // matchups against every enemy, not just the lane opponent
	cursor     int
	offset     int
	page       int
}

// NewChampionDetail opens the deep dive for a champion by name and id.
func NewChampionDetail(champion string, championID int) *ChampionDetail {
	return &ChampionDetail{champ: champion, champID: championID}
}

func (p *ChampionDetail) Title() string { return "Champion · " + p.champ }

func (p *ChampionDetail) Help() []Binding {
	mode := "all enemies"
	if p.allEnemies {
		mode = "lane opponent"
	}
	return []Binding{{"↑↓", "recent games"}, {"⏎", "open match"}, {"m", "matchups: " + mode}, {"c", "OP.GG counters"}}
}

type champDetailLoaded struct {
	champID int
	rows    []store.ChampMatchRow
}

func (p *ChampionDetail) games(ctx *Context) []model.Game {
	var out []model.Game
	for _, g := range ctx.Games {
		if g.Champion == p.champ {
			out = append(out, g)
		}
	}
	return out
}

func (p *ChampionDetail) Update(msg tea.Msg, ctx *Context) tea.Cmd {
	games := p.games(ctx)
	switch m := msg.(type) {
	case champDetailLoaded:
		if m.champID == p.champID {
			p.rows, p.loaded, p.pending = m.rows, true, false
		}
	case tea.KeyMsg:
		switch m.String() {
		case "m":
			p.allEnemies = !p.allEnemies
		case "c":
			return Send(Push{Page: NewCounters(p.champ, p.champID, mainPosOn(ctx, p.champID), "")})
		case "enter":
			if p.cursor >= 0 && p.cursor < len(games) {
				return Send(OpenMatch{GameID: games[p.cursor].GameID})
			}
		default:
			if d, home, end, ok := listKeys(m, max(1, p.page)); ok {
				p.cursor = moveCursor(p.cursor, len(games), d, home, end)
			}
		}
	case WheelMsg:
		p.cursor = clampCursor(p.cursor+m.Delta, len(games))
	}
	if !p.loaded && !p.pending && ctx.Store != nil && p.champID != 0 {
		p.pending = true
		st, id := ctx.Store, p.champID
		return func() tea.Msg {
			rows, _ := st.ChampMatches(id)
			return champDetailLoaded{champID: id, rows: rows}
		}
	}
	return nil
}

func (p *ChampionDetail) View(ctx *Context, width, height int) string {
	t := ctx.Theme
	games := p.games(ctx)
	if len(games) == 0 {
		return w.Panel(t, "Champion · "+p.champ, t.Faint.Render("No games on "+p.champ+" with the "+ctx.Filter.String()+" filter."), width, height, true)
	}
	keep := map[int64]bool{}
	for _, g := range games {
		keep[g.GameID] = true
	}
	keepFn := func(id int64) bool { return keep[id] }

	headH := 6
	rest := height - headH
	midH := max(8, rest*9/20)
	botH := rest - midH

	head := p.header(ctx, games, width, headH)

	mid := w.Split(width, 5, 4, 5)
	over := p.overTime(ctx, games, mid[0], midH)
	length := p.byLength(ctx, games, mid[1], midH)
	build := p.build(ctx, keepFn, mid[2], midH)

	bot := w.Split(width, 1, 1)
	match := p.matchups(ctx, keepFn, bot[0], botH)
	recent := p.recent(ctx, games, bot[1], botH)
	return w.Col(head, w.Row(over, length, build), w.Row(match, recent))
}

func (p *ChampionDetail) header(ctx *Context, games []model.Game, width, height int) string {
	t := ctx.Theme
	s := analytics.Summarize(games, 20)
	all := analytics.Summarize(ctx.Games, 0)
	iw, _ := w.Inner(width, height)
	role := analytics.RoleOf(games[0])
	share := float64(len(games)) / float64(max(1, len(ctx.Games)))
	line1 := t.Big.Render(strings.ToUpper(p.champ)) + t.Faint.Render("  ·  ") + t.Label.Render(strings.ToLower(role)) +
		t.Faint.Render("  ·  ") + t.Value.Render(itoa(s.Games)) + t.Label.Render(" games ("+pct(share)+" of yours)  ") +
		t.Win.Render(itoa(s.Wins)+"W") + " " + t.LossS.Render(itoa(s.Losses)+"L") + t.Faint.Render("  ·  last played "+analytics.Ago(games[0].CreatedAt))
	form := t.Label.Render("form ") + formDots(t, s.Form)
	if w.Width(line1)+w.Width(form)+2 <= iw {
		line1 = w.Fit(line1, iw-w.Width(form)) + form
	}

	// lane gold lead at 10 from the ontology
	gdSum, gdN := 0, 0
	for _, r := range p.rows {
		if r.HasGD10 {
			for _, g := range games {
				if g.GameID == r.GameID {
					gdSum += r.GD10
					gdN++
					break
				}
			}
		}
	}
	gd := "—"
	gdc := t.Muted
	if gdN > 0 {
		v := float64(gdSum) / float64(gdN)
		gd = kSigned(v)
		gdc = t.Green
		if v < 0 {
			gdc = t.Loss
		}
	}

	// vision from the full match records: wards placed / killed / control
	// wards per game, against the lane opponent in the same games
	var vn, on int
	var wp, wk, cw, vsc, owp, owk, ocw float64
	for _, r := range p.rows {
		for _, g := range games {
			if g.GameID == r.GameID {
				vn++
				wp, wk, cw, vsc = wp+float64(r.Wards), wk+float64(r.WardsKilled), cw+float64(r.Control), vsc+float64(r.Vision)
				if r.HasOpp {
					on++
					owp, owk, ocw = owp+float64(r.OppWards), owk+float64(r.OppWardsKilled), ocw+float64(r.OppControl)
				}
				break
			}
		}
	}
	wards, wardsSub := "—", t.Faint.Render("placed/killed/ctrl")
	if vn > 0 {
		n := float64(vn)
		wards = f1(wp/n) + "/" + f1(wk/n) + "/" + f1(cw/n)
		if on > 0 {
			o := float64(on)
			wardsSub = t.Faint.Render("opp " + f1(owp/o) + "/" + f1(owk/o) + "/" + f1(ocw/o))
		}
	}

	type tile struct {
		label, value string
		color        lipgloss.Color
		sub          string
	}
	tiles := []tile{
		{"WIN RATE", pct(s.WinRate), wrColor(t, s.WinRate, s.Games), delta(t, (s.WinRate-all.WinRate)*100, 0, false) + t.Faint.Render(" vs you")},
		{"KDA", f2(s.KDA), kdaColor(t, s.KDA), delta(t, s.KDA-all.KDA, 2, false)},
		{"K / D / A", f1(s.Kills) + "/" + f1(s.Deaths) + "/" + f1(s.Assists), t.Text, t.Faint.Render("per game")},
		{"CS/MIN", f1(s.CSPerMin), t.Teal, delta(t, s.CSPerMin-all.CSPerMin, 1, false)},
		{"WARDS", wards, t.Purple, wardsSub},
		{"DMG/MIN", f0(s.DmgPerMin), t.Red, delta(t, s.DmgPerMin-all.DmgPerMin, 0, false)},
		{"GOLD/MIN", f0(s.GoldPerMin), t.Gold, delta(t, s.GoldPerMin-all.GoldPerMin, 0, false)},
		{"LANE GD@10", gd, gdc, t.Faint.Render(itoa(gdN) + " games")},
		{"AVG GAME", mmss(s.AvgDuration.Seconds()), t.Text, t.Faint.Render(itoa(s.Pentas) + "P " + itoa(s.Quadras) + "Q")},
	}
	n := len(tiles)
	tw := iw / n
	for tw < 12 && n > 4 {
		n--
		tw = iw / n
	}
	var l2, l3, l4 strings.Builder
	for _, tl := range tiles[:n] {
		l2.WriteString(w.Fit(t.Label.Render(tl.label), tw))
		l3.WriteString(w.Fit(lipgloss.NewStyle().Foreground(tl.color).Bold(true).Render(tl.value), tw))
		l4.WriteString(w.Fit(tl.sub, tw))
	}
	body := strings.Join([]string{line1, l2.String(), l3.String(), l4.String()}, "\n")
	return w.Panel(t, "Champion dossier · "+ctx.Filter.String(), body, width, height, true)
}

func (p *ChampionDetail) overTime(ctx *Context, games []model.Game, width, height int) string {
	t := ctx.Theme
	iw, ih := w.Inner(width, height)
	if len(games) < 2 {
		return w.Panel(t, "Over time", t.Faint.Render("Play a few more games on "+p.champ), width, height, false)
	}
	win := min(5, len(games))
	roll := analytics.Rolling(games, win, analytics.WinValue)
	kda := analytics.Rolling(games, win, func(g model.Game) float64 { return g.KDA() })
	cs := analytics.Rolling(games, win, func(g model.Game) float64 { return g.CSPerMin() })
	chartH := max(2, ih-3)
	lines := []string{t.Label.Render("win rate · rolling " + itoa(win) + " · oldest → newest")}
	lines = append(lines, strings.Split(w.Chart(roll, iw, chartH, w.ChartOpts{Min: ptr(0), Max: ptr(100), Ref: ptr(50), Color: t.Green, NegColor: t.Loss,
		AxisColor: t.Dim, Format: func(v float64) string { return f0(v) + "%" }}), "\n")...)
	spark := func(label string, vals []float64, c lipgloss.Color, digits, width int) string {
		last := vals[len(vals)-1]
		txt := f1(last)
		if digits == 2 {
			txt = f2(last)
		}
		head := t.Label.Render(padRight(label, 5))
		tail := " " + lipgloss.NewStyle().Foreground(c).Bold(true).Render(txt)
		return head + w.Sparkline(vals, max(4, width-w.Width(head)-w.Width(tail)), c) + tail
	}
	if half := (iw - 2) / 2; half >= 16 {
		lines = append(lines, w.Fit(spark("KDA", kda, t.Orange, 2, half), half)+"  "+spark("CS/m", cs, t.Teal, 1, iw-half-2))
	} else {
		lines = append(lines, spark("KDA", kda, t.Orange, 2, iw))
	}
	return w.Panel(t, "Over time", strings.Join(lines, "\n"), width, height, false)
}

func (p *ChampionDetail) byLength(ctx *Context, games []model.Game, width, height int) string {
	t := ctx.Theme
	iw, ih := w.Inner(width, height)
	var items []w.BarItem
	for _, b := range analytics.ByDuration(games) {
		if b.Games == 0 {
			items = append(items, w.BarItem{Label: b.Label, Value: 0, Text: t.Faint.Render(w.FitRight("—", 4) + w.FitRight("", 8))})
			continue
		}
		c := wrColor(t, b.WinRate(), b.Games)
		items = append(items, w.BarItem{Label: b.Label, Value: b.WinRate(), Color: c,
			Text: lipgloss.NewStyle().Foreground(c).Bold(true).Render(w.FitRight(pct(b.WinRate()), 4)) +
				t.Faint.Render(w.FitRight(itoa(b.Wins)+"-"+itoa(b.Games-b.Wins), 8))})
	}
	lines := []string{t.Label.Render("win rate · record")}
	lines = append(lines, strings.Split(w.BarList(t, items, iw), "\n")...)
	// early vs late verdict
	if ih-len(lines) >= 2 {
		var short, long []model.Game
		for _, g := range games {
			if g.Duration < 28*time.Minute {
				short = append(short, g)
			} else {
				long = append(long, g)
			}
		}
		if len(short) > 0 && len(long) > 0 {
			ss, ls := analytics.Summarize(short, 0), analytics.Summarize(long, 0)
			verdict := "even early and late"
			switch {
			case ss.WinRate-ls.WinRate > 0.08:
				verdict = "wins early: close games out"
			case ls.WinRate-ss.WinRate > 0.08:
				verdict = "scales: you win the long games"
			}
			lines = append(lines, "", t.Accent.Render("› ")+t.Label.Render(verdict))
		}
	}
	return w.Panel(t, "By game length", strings.Join(lines, "\n"), width, height, false)
}

func (p *ChampionDetail) build(ctx *Context, keep func(int64) bool, width, height int) string {
	t := ctx.Theme
	iw, ih := w.Inner(width, height)
	if !p.loaded {
		return w.Panel(t, "Build", t.Faint.Render("loading…"), width, height, false)
	}
	stats, n := store.BuildStats(p.rows, keep)
	if n == 0 {
		return w.Panel(t, "Build", t.Faint.Render("No match details yet: builds come from\nthe full match records."), width, height, false)
	}
	order := store.BuildOrder(stats, 0.3, 6)
	var path []string
	for _, s := range order {
		path = append(path, itemAbbr(itemName(ctx, s.ItemID)))
	}
	lines := []string{t.Label.Render("path ") + lipgloss.NewStyle().Foreground(t.Gold).Bold(true).Render(strings.Join(path, " › ")),
		t.Faint.Render(w.Fit("item", iw-17) + w.FitRight("bought", 7) + w.FitRight("at", 5) + w.FitRight("WR", 5))}
	for _, s := range stats {
		if len(lines) >= ih {
			break
		}
		wr := float64(s.Wins) / float64(s.Games)
		at := "—"
		if s.AvgMin >= 0 {
			at = f0(s.AvgMin) + "m"
		}
		lines = append(lines, lipgloss.NewStyle().Foreground(t.Gold).Render(w.Fit(itemName(ctx, s.ItemID), iw-17))+
			t.Value.Render(w.FitRight(pct(s.Share), 7))+t.Label.Render(w.FitRight(at, 5))+
			lipgloss.NewStyle().Foreground(wrColor(t, wr, s.Games)).Render(w.FitRight(pct(wr), 5)))
	}
	return w.Panel(t, "Build · "+itoa(n)+" games", strings.Join(lines, "\n"), width, height, false)
}

func (p *ChampionDetail) matchups(ctx *Context, keep func(int64) bool, width, height int) string {
	t := ctx.Theme
	iw, ih := w.Inner(width, height)
	mode := "lane opponent"
	if p.allEnemies {
		mode = "every enemy"
	}
	title := "Matchups · vs " + mode
	if !p.loaded {
		return w.Panel(t, title, t.Faint.Render("loading…"), width, height, false)
	}
	ms := store.Matchups(p.rows, keep, !p.allEnemies)
	if len(ms) == 0 {
		return w.Panel(t, title, t.Faint.Render("No match details yet: matchups need the full match records."), width, height, false)
	}
	// best and worst with at least two games when possible
	minG := 2
	cand := 0
	for _, m := range ms {
		if m.Games >= minG {
			cand++
		}
	}
	if cand < 2 {
		minG = 1
	}
	var ranked []store.Matchup
	for _, m := range ms {
		if m.Games >= minG {
			ranked = append(ranked, m)
		}
	}
	sort.SliceStable(ranked, func(i, j int) bool {
		if ranked[i].WinRate() != ranked[j].WinRate() {
			return ranked[i].WinRate() > ranked[j].WinRate()
		}
		return ranked[i].Games > ranked[j].Games
	})
	pick := func(m store.Matchup) string {
		return t.Value.Render(champName(ctx, m.ChampionID)) + " " + lipgloss.NewStyle().Foreground(wrColor(t, m.WinRate(), m.Games)).Bold(true).Render(pct(m.WinRate())) +
			t.Faint.Render(" ("+itoa(m.Games)+")")
	}
	half := iw / 2
	lines := []string{}
	if len(ranked) > 0 {
		lines = append(lines, w.Fit(t.Win.Render("▲ best ")+pick(ranked[0]), half)+w.Fit(t.LossS.Render("▼ worst ")+pick(ranked[len(ranked)-1]), iw-half))
	}
	gdW := 0
	if !p.allEnemies {
		gdW = 7
	}
	barW := max(4, iw-12-4-10-gdW-3)
	hdr := t.Faint.Render(w.Fit("vs", 12) + w.FitRight("g", 4) + " " + w.Fit("win rate", barW) + w.FitRight("rec", 10))
	if gdW > 0 {
		hdr += t.Faint.Render(w.FitRight("gd@10", gdW))
	}
	lines = append(lines, hdr)
	for _, m := range ms {
		if len(lines) >= ih {
			break
		}
		wr := m.WinRate()
		c := wrColor(t, wr, m.Games)
		line := t.Value.Render(w.Fit(champName(ctx, m.ChampionID), 12)) + t.Label.Render(w.FitRight(itoa(m.Games), 4)) + " " +
			w.Bar(wr, barW-5, c, t.Dim) + lipgloss.NewStyle().Foreground(c).Render(w.FitRight(pct(wr), 5)) +
			w.FitRight(record(t, m.Wins, m.Games-m.Wins), 10)
		if gdW > 0 {
			if v, ok := m.AvgGD10(); ok {
				st := t.Win
				if v < 0 {
					st = t.LossS
				}
				line += st.Render(w.FitRight(kSigned(v), gdW))
			} else {
				line += t.Faint.Render(w.FitRight("—", gdW))
			}
		}
		lines = append(lines, w.Fit(line, iw))
	}
	return w.Panel(t, title, strings.Join(lines, "\n"), width, height, false)
}

func (p *ChampionDetail) recent(ctx *Context, games []model.Game, width, height int) string {
	t := ctx.Theme
	iw, ih := w.Inner(width, height)
	opp := map[int64]store.ChampMatchRow{}
	for _, r := range p.rows {
		opp[r.GameID] = r
	}
	p.cursor = clampCursor(p.cursor, len(games))
	body := ih - 1
	p.page = max(1, body-1)
	p.offset = scrollOffset(p.cursor, p.offset, len(games), body)
	lines := []string{t.Faint.Render(w.Fit("  res  when          k/d/a     cs/m    dmg  vs", iw))}
	for i := p.offset; i < len(games) && i < p.offset+body; i++ {
		g := games[i]
		sel := i == p.cursor
		res, rs := resultCell(t, g.Win)
		vs := ""
		if r, ok := opp[g.GameID]; ok && r.LaneOpp != 0 {
			vs = champName(ctx, r.LaneOpp)
		}
		mark := "  "
		if sel {
			mark = "▶ "
		}
		segs := []seg{sg(mark, t.Me), sg(w.Fit(res, 5), rs), sg(w.Fit(g.CreatedAt.Format("Jan 02 15:04"), 14), t.Faint),
			sg(w.Fit(kdaStr(g), 9), t.Value), sg(w.FitRight(f1(g.CSPerMin()), 5), lipgloss.NewStyle().Foreground(t.Teal)),
			sg(w.FitRight(kNum(g.Damage), 7), lipgloss.NewStyle().Foreground(t.Red)), sg("  ", t.Faint), sg(vs, t.Label)}
		lines = append(lines, segLine(t, segs, iw, sel))
	}
	title := "Recent games · " + itoa(p.cursor+1) + "/" + itoa(len(games)) + " · ⏎ open"
	return w.Panel(t, title, strings.Join(lines, "\n"), width, height, true)
}

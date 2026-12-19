package pages

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/RiadZX/lolstat/internal/analytics"
	"github.com/RiadZX/lolstat/internal/model"
	"github.com/RiadZX/lolstat/internal/store"
	w "github.com/RiadZX/lolstat/internal/ui/widgets"
)

// Overview is the home screen: profile, headline stats, form, today's
// session, LP, top champions, recent games, players you keep meeting and
// insights. Recent games and encounters are lists: ←/→ picks one, Enter opens.
type Overview struct {
	focus     int // 0 recent games, 1 encounters
	gameCur   int
	encCur    int
	encs      []store.RecentEncounter
	met       map[int64]int
	loadedFor int
	pending   bool
}

func NewOverview() *Overview { return &Overview{loadedFor: -1} }

func (p *Overview) Title() string { return "Overview" }
func (p *Overview) Help() []Binding {
	what := "open match"
	if p.focus == 1 {
		what = "open player"
	}
	return []Binding{{"↑↓", "move"}, {"←→", "games / players"}, {"⏎", what}}
}

type overviewIntelLoaded struct {
	n    int
	encs []store.RecentEncounter
	met  map[int64]int
}

func (p *Overview) Update(msg tea.Msg, ctx *Context) tea.Cmd {
	switch m := msg.(type) {
	case overviewIntelLoaded:
		p.encs, p.met, p.loadedFor, p.pending = m.encs, m.met, m.n, false
	case tea.KeyMsg:
		switch m.String() {
		case "left", "h":
			p.focus = 0
		case "right", "l":
			p.focus = 1
		case "enter":
			if p.focus == 0 && p.gameCur < len(ctx.Games) {
				return Send(OpenMatch{GameID: ctx.Games[p.gameCur].GameID})
			}
			if p.focus == 1 && p.encCur < len(p.encs) {
				return Send(OpenPlayer{PUUID: p.encs[p.encCur].PUUID})
			}
		default:
			if d, home, end, ok := listKeys(m, 5); ok {
				if p.focus == 0 {
					p.gameCur = moveCursor(p.gameCur, len(ctx.Games), d, home, end)
				} else {
					p.encCur = moveCursor(p.encCur, len(p.encs), d, home, end)
				}
			}
		}
	case WheelMsg:
		if p.focus == 0 {
			p.gameCur = clampCursor(p.gameCur+m.Delta, len(ctx.Games))
		} else {
			p.encCur = clampCursor(p.encCur+m.Delta, len(p.encs))
		}
	}
	if p.loadedFor != len(ctx.AllGames) && !p.pending && ctx.Store != nil {
		p.pending = true
		st, n := ctx.Store, len(ctx.AllGames)
		return func() tea.Msg {
			encs, _ := st.RecentEncounters(8, 30)
			met, _ := st.MetBeforeCounts()
			return overviewIntelLoaded{n: n, encs: encs, met: met}
		}
	}
	return nil
}

func (p *Overview) View(ctx *Context, width, height int) string {
	t := ctx.Theme
	all := analytics.Summarize(ctx.Games, 20)
	recent := analytics.Summarize(ctx.Games[:min(10, len(ctx.Games))], 0)

	topH := 8
	midH := 9
	botH := max(6, height-topH-midH)
	cols := w.Split(width, 1, 2)

	// ---- profile ----
	var prof []string
	sum := ctx.Client.Summoner
	name := sum.RiotID()
	if name == "" {
		name = "Not connected"
	}
	prof = append(prof, t.Big.Render(name))
	if sum.Level > 0 {
		iw, _ := w.Inner(cols[0], topH)
		bw := max(4, iw-14)
		prof = append(prof, t.Label.Render("Level ")+t.Value.Render(itoa(sum.Level))+" "+w.Bar(float64(sum.LevelPct)/100, bw, t.Teal, t.Dim))
	} else {
		prof = append(prof, t.Faint.Render("open the League client to sync"))
	}
	if r, ok := soloRank(ctx); ok {
		tc := lipgloss.NewStyle().Foreground(t.Tier(r.Tier)).Bold(true)
		prof = append(prof, "", t.Label.Render("Solo  ")+tc.Render(r.Label()))
		if r.Wins+r.Losses > 0 {
			wr := float64(r.Wins) / float64(r.Wins+r.Losses)
			prof = append(prof, t.Label.Render("      ")+t.Value.Render(itoa(r.Wins)+"W "+itoa(r.Losses)+"L ")+
				lipgloss.NewStyle().Foreground(wrColor(t, wr, 1)).Render(pct(wr)))
		}
	}
	for _, r := range ctx.Client.Ranks {
		if r.Queue == "RANKED_FLEX_SR" && r.Tier != "" && r.Tier != "NONE" {
			prof = append(prof, t.Label.Render("Flex  ")+lipgloss.NewStyle().Foreground(t.Tier(r.Tier)).Render(r.Label()))
		}
	}
	profile := w.Panel(t, "Summoner", strings.Join(prof, "\n"), cols[0], topH, false)

	// ---- headline tiles ----
	type tile struct {
		label, value, sub string
		color             lipgloss.Color
	}
	tiles := []tile{
		{"GAMES", itoa(all.Games), t.Win.Render(itoa(all.Wins)+"W") + " " + t.LossS.Render(itoa(all.Losses)+"L"), t.GoldBright},
		{"WIN RATE", pct(all.WinRate), delta(t, (recent.WinRate-all.WinRate)*100, 0, false) + t.Faint.Render(" last 10"), wrColor(t, all.WinRate, all.Games)},
		{"KDA", f2(all.KDA), t.Faint.Render(f1(all.Kills) + "/" + f1(all.Deaths) + "/" + f1(all.Assists)), kdaColor(t, all.KDA)},
		{"CS/MIN", f1(all.CSPerMin), delta(t, recent.CSPerMin-all.CSPerMin, 1, false) + t.Faint.Render(" last 10"), t.Teal},
		{"GOLD/MIN", f0(all.GoldPerMin), delta(t, recent.GoldPerMin-all.GoldPerMin, 0, false), t.Gold},
		{"DMG/MIN", f0(all.DmgPerMin), delta(t, recent.DmgPerMin-all.DmgPerMin, 0, false), t.Red},
		{"VISION", f1(all.Vision), t.Faint.Render("per game"), t.Purple},
		{"AVG GAME", mmss(all.AvgDuration.Seconds()), t.Faint.Render(itoa(all.Pentas) + " pentas · " + itoa(all.Quadras) + " quadras"), t.Text},
	}
	iw, _ := w.Inner(cols[1], topH)
	perRow := 4
	tw := iw / perRow
	var rows []string
	for r := 0; r < 2; r++ {
		var l1, l2, l3 strings.Builder
		for c := 0; c < perRow; c++ {
			tl := tiles[r*perRow+c]
			l1.WriteString(w.Fit(t.Label.Render(tl.label), tw))
			l2.WriteString(w.Fit(lipgloss.NewStyle().Foreground(tl.color).Bold(true).Render(tl.value), tw))
			l3.WriteString(w.Fit(tl.sub, tw))
		}
		rows = append(rows, l1.String(), l2.String(), l3.String())
	}
	statsTitle := "Stats · " + ctx.Filter.String()
	stats := w.Panel(t, statsTitle, strings.Join(rows, "\n"), cols[1], topH, false)

	// ---- form + LP ----
	mid := w.Split(width, 1, 1)
	var form []string
	if all.Games == 0 {
		form = append(form, t.Faint.Render("No games yet. Open the League client: lolstat syncs your match history."))
	} else {
		form = append(form, t.Label.Render("Last 20  ")+formDots(t, all.Form))
		streak := ""
		switch {
		case all.Streak >= 3:
			streak = t.Win.Render("🔥 " + itoa(all.Streak) + " win streak")
		case all.Streak > 0:
			streak = t.Win.Render(itoa(all.Streak) + " win streak")
		case all.Streak <= -3:
			streak = t.LossS.Render(itoa(-all.Streak) + " loss streak — maybe take a break")
		default:
			streak = t.LossS.Render(itoa(-all.Streak) + " loss streak")
		}
		form = append(form, t.Label.Render("Streak   ")+streak, "")
		fw, fh := w.Inner(mid[0], midH)
		roll := analytics.Rolling(ctx.Games, 10, analytics.WinValue)
		form = append(form, t.Label.Render("Win rate, rolling 10 games"))
		form = append(form, w.Chart(roll, fw, max(1, fh-4), w.ChartOpts{Min: ptr(0), Max: ptr(100), Ref: ptr(50),
			Color: t.Green, NegColor: t.Loss, AxisColor: t.Dim, Format: func(v float64) string { return f0(v) + "%" }}))
	}
	formP := w.Panel(t, "Form", strings.Join(form, "\n"), mid[0], midH, false)

	lw, lh := w.Inner(mid[1], midH)
	var lpBody string
	hist := ctx.RankHistFor()
	if len(hist) < 2 {
		lpBody = t.Faint.Render("LP history builds up as you play ranked.\nlolstat records your rank every time it changes.")
	} else {
		var vals []float64
		for _, r := range hist {
			vals = append(vals, float64(r.Score()))
		}
		first, last := hist[0], hist[len(hist)-1]
		change := last.Score() - first.Score()
		head := t.Label.Render("Since "+first.At.Format("Jan 2")+"  ") + delta(t, float64(change), 0, false) + t.Faint.Render(" LP")
		lpBody = head + "\n" + w.Chart(vals, lw, lh-1, w.ChartOpts{Color: t.Tier(last.Tier), AxisColor: t.Dim,
			Format: func(v float64) string { return rankShort(int(v)) }})
	}
	lp := w.Panel(t, map[string]string{"FLEX": "Flex LP", "SOLO": "Solo LP"}[QueueShort(ctx.RankQueue())], lpBody, mid[1], midH, false)

	// ---- bottom: top champs, recent games, encounters, insights ----
	bot := w.Split(width, 4, 5, 4, 4)
	cw, ch := w.Inner(bot[0], botH)
	champs := analytics.ByChampion(ctx.Games, analytics.SortGames)
	var items []w.BarItem
	maxG := 1
	for _, c := range champs {
		maxG = max(maxG, c.Games)
	}
	for i, c := range champs {
		if i >= ch {
			break
		}
		items = append(items, w.BarItem{Label: c.Champion, Value: float64(c.Games) / float64(maxG),
			Text:  itoa(c.Games) + " " + lipgloss.NewStyle().Foreground(wrColor(t, c.WinRate, c.Games)).Render(w.FitRight(pct(c.WinRate), 4)),
			Color: t.Gold})
	}
	topChamps := w.Panel(t, "Top champions", w.BarList(t, items, cw), bot[0], botH, false)

	// recent games: a list; ◆n marks players met in other games too
	rw, rh := w.Inner(bot[1], botH)
	p.gameCur = clampCursor(p.gameCur, len(ctx.Games))
	gOff := scrollOffset(p.gameCur, 0, len(ctx.Games), rh)
	var rec []string
	for i := gOff; i < len(ctx.Games) && i < gOff+rh; i++ {
		g := ctx.Games[i]
		sel := p.focus == 0 && i == p.gameCur
		res, rs := resultCell(t, g.Win)
		line := cursorMark(t, sel) + rs.Render(w.Fit(res, 5)) + w.Fit(t.Value.Render(g.Champion), 11) + " " +
			w.Fit(kdaStr(g), 9) + " " + w.Fit(metBadge(t, p.met[g.GameID]), 4) + t.Faint.Render(analytics.Ago(g.CreatedAt))
		rec = append(rec, w.Fit(line, rw))
	}
	recentP := w.Panel(t, "Recent games", strings.Join(rec, "\n"), bot[1], botH, p.focus == 0)

	// recent encounters: players from the last few games seen before
	ew, eh := w.Inner(bot[2], botH)
	var enc []string
	switch {
	case len(p.encs) == 0 && p.pending:
		enc = append(enc, t.Faint.Render("looking…"))
	case len(p.encs) == 0:
		enc = append(enc, wrap(t.Faint.Render("Nobody from your recent games has shown up twice yet."), ew)...)
	default:
		p.encCur = clampCursor(p.encCur, len(p.encs))
		eOff := scrollOffset(p.encCur, 0, len(p.encs), eh)
		for i := eOff; i < len(p.encs) && i < eOff+eh; i++ {
			e := p.encs[i]
			sel := p.focus == 1 && i == p.encCur
			rel := t.BlueTeam.Render("ally ")
			if e.Relation == "enemy" {
				rel = t.RedTeam.Render("enemy")
			}
			name := shortName(e.RiotID)
			if name == "" {
				name = champName(ctx, e.ChampionID)
			}
			line := cursorMark(t, sel) + rel + " " + w.Fit(t.Value.Render(name), max(4, ew-20)) + " " +
				t.Faint.Render(w.FitRight(itoa(e.Games)+"×", 4)) + " " + record(t, e.Wins(), e.Games-e.Wins())
			enc = append(enc, w.Fit(line, ew))
		}
	}
	encP := w.Panel(t, "Recent encounters", strings.Join(enc, "\n"), bot[2], botH, p.focus == 1)

	inw, _ := w.Inner(bot[3], botH)
	var ins []string
	for _, s := range analytics.Insights(ctx.Games) {
		ins = append(ins, wrap(t.Accent.Render("› ")+s, inw)...)
	}
	c := ctx.Counts
	ins = append(ins, "")
	ins = append(ins, wrap(t.Faint.Render("Collected: "+itoa(c.Games)+" games · "+itoa(c.Snapshots)+" live snapshots · "+itoa(c.NetGames)+" network logs"), inw)...)
	insights := w.Panel(t, "Insights", strings.Join(ins, "\n"), bot[3], botH, false)

	return w.Col(
		w.Row(profile, stats),
		w.Row(formP, lp),
		w.Row(topChamps, recentP, encP, insights),
	)
}

// rankShort renders a rank score like "G2 45".
func rankShort(score int) string {
	if score >= 2800 {
		return "M+" + itoa(score-2800)
	}
	tiers := []string{"I", "B", "S", "G", "P", "E", "D"}
	t := score / 400
	if t < 0 {
		t = 0
	}
	if t >= len(tiers) {
		t = len(tiers) - 1
	}
	div := 4 - (score%400)/100
	return tiers[t] + itoa(div)
}

// wrap breaks a styled line on spaces to fit w cells.
func wrap(s string, width int) []string {
	if w.Width(s) <= width {
		return []string{s}
	}
	words := strings.Split(s, " ")
	var out []string
	cur := ""
	for _, wd := range words {
		cand := wd
		if cur != "" {
			cand = cur + " " + wd
		}
		if w.Width(cand) > width && cur != "" {
			out = append(out, cur)
			cur = "  " + wd
		} else {
			cur = cand
		}
	}
	if cur != "" {
		out = append(out, cur)
	}
	return out
}

// soloRank is the current solo queue rank, from the client or the history.
func soloRank(ctx *Context) (model.RankEntry, bool) {
	for _, r := range ctx.Client.Ranks {
		if r.Queue == "RANKED_SOLO_5x5" && r.Tier != "" && r.Tier != "NONE" {
			return r, true
		}
	}
	if h := ctx.RankHists["RANKED_SOLO_5x5"]; len(h) > 0 {
		return h[len(h)-1], true
	}
	return model.RankEntry{}, false
}

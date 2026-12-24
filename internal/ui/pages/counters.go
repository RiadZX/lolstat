package pages

import (
	"context"
	"sort"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/RiadZX/lolstat/internal/analytics"
	"github.com/RiadZX/lolstat/internal/source/opgg"
	"github.com/RiadZX/lolstat/internal/store"
	w "github.com/RiadZX/lolstat/internal/ui/widgets"
)

// Counters is one champion's matchups in a lane: who counters it (OP.GG's
// record against every lane opponent, with yours), how to play into the
// selected one, and who to pick into it instead.
type Counters struct {
	champ    string
	champID  int
	position string // TOP, JUNGLE, MIDDLE, BOTTOM, UTILITY
	focus    string // opponent to put the cursor on once the list is in

	best           bool // showing the best matchups instead of the counters
	cursor, offset int
	onPicks        bool // the cursor is in the pick suggestions
	pickCursor     int

	list    opggMatchup // the champion's matchups (mirror guide)
	guide   opggMatchup // champion vs the selected opponent
	reverse opggMatchup // the selected opponent's own matchups

	vsLane, pool map[int]store.Record
	recFor       string
}

// opggMatchup is a page's hold on one OP.GG matchup guide.
type opggMatchup struct {
	key    string
	m      opgg.Matchup
	at     time.Time
	err    error
	loaded bool
}

type matchupLoaded struct {
	key string
	m   opgg.Matchup
	at  time.Time
	err error
}

type countersRecords struct {
	key          string
	vsLane, pool map[int]store.Record
}

func (s *opggMatchup) want(ctx *Context, champion, opponent, position string) tea.Cmd {
	if ctx.OPGG == nil || champion == "" || opponent == "" {
		return nil
	}
	key := champion + "|" + opponent + "|" + position
	if key == s.key {
		return nil
	}
	s.key, s.loaded, s.err = key, false, nil
	svc := ctx.OPGG
	return func() tea.Msg {
		c, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		defer cancel()
		m, at, err := svc.Matchup(c, champion, opponent, position)
		return matchupLoaded{key: key, m: m, at: at, err: err}
	}
}

func (s *opggMatchup) take(m matchupLoaded) {
	if m.key == s.key {
		s.m, s.at, s.err, s.loaded = m.m, m.at, m.err, true
	}
}

func (s *opggMatchup) ready() bool { return s.loaded && s.err == nil }

// NewCounters opens the matchups of a champion in a position (TOP, JUNGLE,
// MIDDLE, BOTTOM, UTILITY). focus, if set, is the opponent to select first.
func NewCounters(champion string, championID int, position, focus string) *Counters {
	return &Counters{champ: champion, champID: championID, position: position, focus: focus}
}

func (p *Counters) Title() string { return "Counters · " + p.champ }

func (p *Counters) Help() []Binding {
	what := "best matchups"
	if p.best {
		what = "counters"
	}
	if p.onPicks {
		return []Binding{{"↑↓", "pick suggestion"}, {"⏎", "its counters"}, {"←", "back to the list"}}
	}
	return []Binding{{"↑↓", "opponent"}, {"→", "pick suggestions"}, {"t", "show " + what}}
}

func (p *Counters) Guide() []string {
	return []string{
		"Who counters " + p.champ + " in " + strings.ToLower(posName(p.position)) + ", and what to do about it. Opens on the lane opponents " + p.champ + " loses to most on OP.GG; t shows the matchups it wins instead.",
		"Left: every lane opponent with " + p.champ + "'s win rate against it on OP.GG (its default ranks), the games behind it, and your own record in that matchup. Matchups with few games are left out.",
		"Right, for the selected opponent: who has the lane advantage and OP.GG's advice on how to play it, the runes and boots players take into it with their win rates, and the champions that beat it, to pick into it instead. Champions you play in this lane come first there, with your record.",
		"→ moves into the pick suggestions and ⏎ opens the counters of the one selected, ← goes back.",
	}
}

// minGames hides matchups too rare to mean much: under 0.5% of the
// champion's lane games, and never under 50.
func (p *Counters) minGames() int {
	total := 0
	for _, r := range p.list.m.Lane {
		total += r.Games
	}
	return max(50, total/200)
}

// rows is the matchup list as shown: worst first, or best first.
func (p *Counters) rows() []opgg.LaneRecord {
	floor := p.minGames()
	var out []opgg.LaneRecord
	for _, r := range p.list.m.Lane {
		if r.Games >= floor && opgg.ChampionKey(r.Name) != opgg.ChampionKey(p.champ) && (r.WinRate() < 0.5) != p.best {
			out = append(out, r)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if p.best {
			return out[i].WinRate() > out[j].WinRate()
		}
		return out[i].WinRate() < out[j].WinRate()
	})
	return out
}

// picks are the champions that beat the selected opponent in the lane,
// from its own matchups: its worst matchups, as win rates for the pick.
func (p *Counters) picks() []opgg.LaneRecord {
	if !p.reverse.ready() {
		return nil
	}
	total := 0
	for _, r := range p.reverse.m.Lane {
		total += r.Games
	}
	floor := max(50, total/200) // as for the matchup list
	var out []opgg.LaneRecord
	for _, r := range p.reverse.m.Lane {
		if r.Games < floor {
			continue
		}
		// flip to the pick's side
		out = append(out, opgg.LaneRecord{ChampionID: r.ChampionID, Name: r.Name, Games: r.Games, Wins: r.Games - r.Wins})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].WinRate() > out[j].WinRate() })
	return out
}

func (p *Counters) Update(msg tea.Msg, ctx *Context) tea.Cmd {
	switch m := msg.(type) {
	case matchupLoaded:
		p.list.take(m)
		p.guide.take(m)
		p.reverse.take(m)
		if p.focus != "" && p.list.ready() {
			// the opponent may be a counter or a good matchup: look in both
			for _, best := range []bool{false, true} {
				p.best = best
				for i, r := range p.rows() {
					if opgg.ChampionKey(r.Name) == opgg.ChampionKey(p.focus) {
						p.cursor, p.focus = i, ""
					}
				}
				if p.focus == "" {
					break
				}
			}
			if p.focus != "" {
				p.best, p.focus = false, ""
			}
		}
	case countersRecords:
		if m.key == p.recFor {
			p.vsLane, p.pool = m.vsLane, m.pool
		}
	case tea.KeyMsg:
		n := len(p.rows())
		if p.onPicks {
			picks := p.sortedPicks(ctx)
			switch m.String() {
			case "up", "k":
				p.pickCursor = max(0, p.pickCursor-1)
			case "down", "j":
				p.pickCursor = min(max(0, len(picks)-1), p.pickCursor+1)
			case "left", "h":
				p.onPicks = false
			case "enter":
				if p.pickCursor < len(picks) {
					c := picks[p.pickCursor]
					return Send(Push{Page: NewCounters(c.Name, champIDByName(ctx, c.Name), p.position, "")})
				}
			}
			return nil
		}
		switch m.String() {
		case "right", "l":
			if len(p.sortedPicks(ctx)) > 0 {
				p.onPicks, p.pickCursor = true, 0
			}
			return nil
		case "up", "k":
			p.cursor = max(0, p.cursor-1)
		case "down", "j":
			p.cursor = min(max(0, n-1), p.cursor+1)
		case "pgdown":
			p.cursor = min(max(0, n-1), p.cursor+10)
		case "pgup":
			p.cursor = max(0, p.cursor-10)
		case "t":
			p.best = !p.best
			p.cursor, p.offset = 0, 0
		}
	}
	var cmds []tea.Cmd
	cmds = append(cmds, p.list.want(ctx, p.champ, p.champ, p.position))
	if rows := p.rows(); p.cursor < len(rows) {
		opp := rows[p.cursor].Name
		cmds = append(cmds, p.guide.want(ctx, p.champ, opp, p.position), p.reverse.want(ctx, opp, opp, p.position))
	}
	if ctx.Store != nil && p.recFor == "" {
		key := p.position + "|" + itoa(p.champID)
		p.recFor = key
		st, pos, id := ctx.Store, p.position, p.champID
		cmds = append(cmds, func() tea.Msg {
			vs, pool, _ := st.LaneRecords(pos, id)
			return countersRecords{key: key, vsLane: vs, pool: pool}
		})
	}
	return tea.Batch(cmds...)
}

// sortedPicks puts the user's own champions in this lane first, then the
// rest by win rate against the opponent.
func (p *Counters) sortedPicks(ctx *Context) []opgg.LaneRecord {
	picks := p.picks()
	var mine, rest []opgg.LaneRecord
	for _, c := range picks {
		if c.WinRate() < 0.5 {
			continue
		}
		if p.pool[champIDByName(ctx, c.Name)].Games > 0 {
			mine = append(mine, c)
		} else {
			rest = append(rest, c)
		}
	}
	return append(mine, rest...)
}

// muColor colors a matchup win rate: matchups sit close to 50%, so the
// steps are finer than for a player's win rate.
func muColor(ctx *Context, wr float64) lipgloss.Color {
	t := ctx.Theme
	switch {
	case wr >= 0.54:
		return t.Orange
	case wr >= 0.51:
		return t.Green
	case wr >= 0.49:
		return t.Text
	case wr >= 0.46:
		return t.Warning
	default:
		return t.Loss
	}
}

func recCell(ctx *Context, r store.Record, width int) string {
	t := ctx.Theme
	if r.Games == 0 {
		return t.Faint.Render(w.FitRight("—", width))
	}
	return lipgloss.NewStyle().Foreground(wrColor(t, r.WinRate(), r.Games)).Render(w.FitRight(itoa(r.Wins)+"-"+itoa(r.Games-r.Wins), width))
}

func (p *Counters) View(ctx *Context, width, height int) string {
	t := ctx.Theme
	title := "Counters · " + p.champ + " " + strings.ToLower(posName(p.position))
	switch {
	case ctx.OPGG == nil:
		return w.Panel(t, title, t.Faint.Render("Counters come from OP.GG, which is off: lolstat was started with --offline."), width, height, true)
	case !p.list.loaded:
		return w.Panel(t, title, t.Faint.Render("asking OP.GG for "+p.champ+"'s matchups…"), width, height, true)
	case p.list.err != nil:
		return w.Panel(t, title, t.Faint.Render("OP.GG has no "+strings.ToLower(posName(p.position))+" matchups for "+p.champ+" right now."), width, height, true)
	}
	cols := w.Split(width, 1, 1)
	if width >= 140 {
		cols = w.Split(width, 4, 6)
	}
	topH := height / 2
	if height >= 40 {
		topH = height * 9 / 20
	}
	return w.Row(p.listView(ctx, cols[0], height),
		lipgloss.JoinVertical(lipgloss.Left, p.howView(ctx, cols[1], topH), p.picksView(ctx, cols[1], height-topH)))
}

func (p *Counters) listView(ctx *Context, width, height int) string {
	t := ctx.Theme
	iw, ih := w.Inner(width, height)
	rows := p.rows()
	tab := func(s string, on bool) string {
		if on {
			return t.Me.Render(" " + s + " ")
		}
		return t.Faint.Render(" " + s + " ")
	}
	head := []string{
		tab("Counters", !p.best) + t.Faint.Render("│") + tab("Best matchups", p.best) + t.Faint.Render("   t switch"),
		t.Label.Render(p.champ+"'s win rate vs each lane opponent") + t.Faint.Render(" · "+itoa(p.minGames())+"+ games"),
	}
	youW, gW := 7, 7
	nameW := max(8, iw-6-gW-youW-2)
	head = append(head, t.Faint.Render("  "+w.Fit("VS", nameW)+w.FitRight("WIN", 6)+w.FitRight("GAMES", gW)+w.FitRight("YOU", youW)))
	body := ih - len(head)
	p.cursor = min(p.cursor, max(0, len(rows)-1))
	if p.cursor < p.offset {
		p.offset = p.cursor
	}
	if p.cursor >= p.offset+body {
		p.offset = p.cursor - body + 1
	}
	lines := head
	if len(rows) == 0 {
		msg := p.champ + " wins every common lane matchup on OP.GG."
		if p.best {
			msg = p.champ + " loses every common lane matchup on OP.GG."
		}
		lines = append(lines, t.Faint.Render("  "+msg))
	}
	for i := p.offset; i < len(rows) && i < p.offset+body; i++ {
		r := rows[i]
		mark, name := "  ", t.Value.Render(w.Fit(r.Name, nameW))
		if i == p.cursor && p.onPicks {
			mark, name = t.Faint.Render("▌ "), t.Value.Bold(true).Render(w.Fit(r.Name, nameW))
		} else if i == p.cursor {
			mark, name = t.Accent.Render("▌ "), t.Me.Render(w.Fit(r.Name, nameW))
		}
		lines = append(lines, mark+name+lipgloss.NewStyle().Foreground(muColor(ctx, r.WinRate())).Bold(true).Render(w.FitRight(pct(r.WinRate()), 6))+
			t.Label.Render(w.FitRight(kNum(r.Games), gW))+recCell(ctx, p.vsLane[champIDByName(ctx, r.Name)], youW))
	}
	note := "OP.GG"
	if !p.list.at.IsZero() {
		note = "OP.GG · " + agoShort(p.list.at)
	}
	return w.Panel(t, p.champ+" "+strings.ToLower(posName(p.position))+" · "+note, strings.Join(lines, "\n"), width, height, true)
}

// howView is how to play into the selected opponent.
func (p *Counters) howView(ctx *Context, width, height int) string {
	t := ctx.Theme
	iw, ih := w.Inner(width, height)
	rows := p.rows()
	if p.cursor >= len(rows) {
		return w.Panel(t, "Matchup", "", width, height, false)
	}
	opp := rows[p.cursor]
	title := p.champ + " vs " + opp.Name
	lbl := func(s string) string { return t.Faint.Render(w.Fit(s, 9)) }
	lines := []string{
		lbl("OP.GG") + lipgloss.NewStyle().Foreground(muColor(ctx, opp.WinRate())).Bold(true).Render(p.champ+" wins "+pct(opp.WinRate())) +
			t.Label.Render(" of "+kNum(opp.Games)+" games"),
		lbl("YOU") + func() string {
			r := p.vsLane[champIDByName(ctx, opp.Name)]
			if r.Games == 0 {
				return t.Faint.Render("no recorded games of yours in this matchup")
			}
			return lipgloss.NewStyle().Foreground(wrColor(t, r.WinRate(), r.Games)).Bold(true).Render(itoa(r.Wins)+"-"+itoa(r.Games-r.Wins)) +
				t.Label.Render(" on "+p.champ+" against "+opp.Name)
		}(),
	}
	switch {
	case !p.guide.loaded:
		lines = append(lines, "", t.Faint.Render("asking OP.GG how this matchup is played…"))
	case p.guide.err != nil:
		lines = append(lines, "", t.Faint.Render("OP.GG has no guide for this matchup."))
	default:
		g := p.guide.m
		var lane []string
		if g.LaneAdvantage != "" {
			lane = append(lane, g.LaneAdvantage+" has the lane advantage")
		}
		if g.SoloKills != "" {
			lane = append(lane, g.SoloKills+" gets more solo kills")
		}
		if len(lane) > 0 {
			style := t.Win
			if opgg.ChampionKey(g.LaneAdvantage) != opgg.ChampionKey(p.champ) {
				style = t.LossS
			}
			lines = append(lines, lbl("LANE")+style.Render(w.Fit(strings.Join(lane, " · "), iw-9)))
		}
		if g.PlayStyle != "" {
			lines = append(lines, lbl("PLAY")+t.Accent.Bold(true).Render(strings.ToUpper(g.PlayStyle[:1])+g.PlayStyle[1:])+t.Faint.Render("  OP.GG's advice for this lane"))
		}
		if g.Tip != "" {
			for i, l := range wrapPlain(g.Tip, iw-9) {
				pre := lbl("TIP")
				if i > 0 {
					pre = lbl("")
				}
				lines = append(lines, pre+t.Value.Render(l))
			}
		}
		stat := func(games, wins int, pick float64) string {
			wr := float64(wins) / float64(max(1, games))
			return t.Faint.Render("  "+pct(pick)+" · ") + lipgloss.NewStyle().Foreground(muColor(ctx, wr)).Render(pct(wr)) + t.Faint.Render(" of "+kNum(games))
		}
		if len(g.Runes) > 0 {
			lines = append(lines, "")
			for i, r := range g.Runes {
				if i == 3 || r.Games < 20 {
					break
				}
				pre := lbl("RUNES")
				if i > 0 {
					pre = lbl("")
				}
				lines = append(lines, pre+t.Value.Bold(true).Render(r.Keystone)+t.Faint.Render("  "+r.Primary+" / "+r.Secondary)+stat(r.Games, r.Wins, r.PickRate))
			}
		}
		n := 0
		for _, b := range g.Boots {
			if n == 3 || b.Games < 20 || len(b.Names) == 0 {
				break
			}
			pre := lbl("BOOTS")
			if n > 0 {
				pre = lbl("")
			}
			lines = append(lines, pre+lipgloss.NewStyle().Foreground(t.Gold).Render(b.Names[0])+stat(b.Games, b.Wins, b.PickRate))
			n++
		}
	}
	if len(lines) > ih {
		lines = lines[:ih]
	}
	return w.Panel(t, title, strings.Join(lines, "\n"), width, height, false)
}

// picksView lists the champions that beat the selected opponent.
func (p *Counters) picksView(ctx *Context, width, height int) string {
	t := ctx.Theme
	iw, ih := w.Inner(width, height)
	rows := p.rows()
	if p.cursor >= len(rows) {
		return w.Panel(t, "Pick into it", "", width, height, false)
	}
	opp := rows[p.cursor].Name
	title := "Pick into " + opp + " instead"
	switch {
	case !p.reverse.loaded:
		return w.Panel(t, title, t.Faint.Render("asking OP.GG who beats "+opp+"…"), width, height, false)
	case p.reverse.err != nil:
		return w.Panel(t, title, t.Faint.Render("OP.GG has no matchups for "+opp+" here."), width, height, false)
	}
	picks := p.sortedPicks(ctx)
	youW, gW := 9, 7
	nameW := max(8, iw-2-6-gW-youW)
	lines := []string{
		t.Label.Render("who wins this lane against "+opp+" on OP.GG") + t.Faint.Render(" · ★ yours first · → choose, ⏎ their counters"),
		t.Faint.Render("  " + w.Fit("PICK", nameW) + w.FitRight("WIN", 6) + w.FitRight("GAMES", gW) + w.FitRight("YOU HERE", youW)),
	}
	if len(picks) == 0 {
		lines = append(lines, t.Faint.Render("  nobody wins this lane against "+opp+" in OP.GG's data"))
	}
	start := 0 // keep the selected pick in view
	if vis := ih - len(lines); p.onPicks && p.pickCursor >= vis {
		start = p.pickCursor - vis + 1
	}
	for i := start; i < len(picks); i++ {
		c := picks[i]
		if len(lines) >= ih {
			break
		}
		id := champIDByName(ctx, c.Name)
		mark, name := "  ", t.Value.Render(w.Fit(c.Name, nameW))
		if p.pool[id].Games > 0 {
			mark, name = t.Accent.Render("★ "), t.Me.Render(w.Fit(c.Name, nameW))
		}
		if p.onPicks && i == p.pickCursor {
			mark, name = t.Accent.Render("▌ "), t.Me.Render(w.Fit(c.Name, nameW))
		}
		lines = append(lines, mark+name+lipgloss.NewStyle().Foreground(muColor(ctx, c.WinRate())).Bold(true).Render(w.FitRight(pct(c.WinRate()), 6))+
			t.Label.Render(w.FitRight(kNum(c.Games), gW))+recCell(ctx, p.pool[id], youW))
	}
	return w.Panel(t, title, strings.Join(lines, "\n"), width, height, false)
}

// posName names a position for people.
func posName(pos string) string {
	return map[string]string{"TOP": "Top", "JUNGLE": "Jungle", "MIDDLE": "Mid", "BOTTOM": "Bottom", "UTILITY": "Support"}[pos]
}

func agoShort(at time.Time) string {
	d := time.Since(at)
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return itoa(int(d.Minutes())) + "m ago"
	default:
		return itoa(int(d.Hours())) + "h ago"
	}
}

// mainPosOn is the position the user played a champion in most (TOP,
// JUNGLE, MIDDLE, BOTTOM, UTILITY), else the position they play most.
func mainPosOn(ctx *Context, id int) string {
	n := map[string]int{}
	for _, g := range ctx.Games {
		if g.ChampionID == id {
			n[laneOf[analytics.RoleOf(g)]]++
		}
	}
	best, lane := 0, opgg.LaneNames[mainLane(ctx)]
	for _, l := range opgg.LaneNames {
		if n[l] > best {
			best, lane = n[l], l
		}
	}
	return laneToPos[lane]
}

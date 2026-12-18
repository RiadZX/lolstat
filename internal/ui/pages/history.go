package pages

import (
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/RiadZX/lolstat/internal/analytics"
	"github.com/RiadZX/lolstat/internal/model"
	"github.com/RiadZX/lolstat/internal/store"
	w "github.com/RiadZX/lolstat/internal/ui/widgets"
)

// History lists every recorded game, grouped by day, searchable and sortable.
// The side panel shows the selected game's lobby from the match ontology (all
// ten players, who you had met before) and its gold lead; Enter opens the
// full match screen.
type History struct {
	cursor    int
	offset    int
	page      int
	query     string
	searching bool
	sort      analytics.GameSort
	asc       bool

	view   []model.Game // ctx.Games searched and sorted
	streak map[int64]int

	loaded  map[int64][]model.Snapshot
	pending int64

	briefs       map[int64]*store.MatchBrief // nil entry: no match details stored
	briefPending int64

	met        map[int64]int
	metFor     int // len(ctx.AllGames) the met counts were loaded for
	metPending bool
}

func NewHistory() *History {
	return &History{loaded: map[int64][]model.Snapshot{}, briefs: map[int64]*store.MatchBrief{}, metFor: -1}
}

func (p *History) Title() string { return "History" }

// Capturing is true while the search box takes keys.
func (p *History) Capturing() bool { return p.searching }

func (p *History) Help() []Binding {
	if p.searching {
		return []Binding{{"type", "search"}, {"↑↓", "move"}, {"enter", "keep"}, {"esc", "clear"}}
	}
	dir := "▼"
	if p.asc {
		dir = "▲"
	}
	b := []Binding{{"⏎", "open match"}, {"/", "search"}, {"s", "sort: " + p.sort.String() + " " + dir}, {"S", "reverse"}}
	if p.query != "" {
		b = append(b, Binding{"esc", "clear search"})
	}
	return append(b, navHelp...)
}

type historyBriefLoaded struct {
	gameID int64
	brief  store.MatchBrief
	ok     bool
}

type historyMetLoaded struct {
	n   int
	met map[int64]int
}

func (p *History) rebuild(ctx *Context) {
	p.view = p.view[:0]
	for _, g := range ctx.Games {
		if analytics.MatchSearch(g, p.query) {
			p.view = append(p.view, g)
		}
	}
	if p.sort != analytics.GameByDate || p.asc {
		p.view = analytics.OrderGames(p.view, p.sort, p.asc)
	}
	p.streak = map[int64]int{}
	for i, s := range analytics.Streaks(ctx.Games) {
		p.streak[ctx.Games[i].GameID] = s
	}
	p.cursor = clampCursor(p.cursor, len(p.view))
}

func (p *History) selected() (model.Game, bool) {
	if p.cursor < 0 || p.cursor >= len(p.view) {
		return model.Game{}, false
	}
	return p.view[p.cursor], true
}

func (p *History) Update(msg tea.Msg, ctx *Context) tea.Cmd {
	p.rebuild(ctx)
	switch m := msg.(type) {
	case tea.KeyMsg:
		if p.searching {
			p.searchKey(m)
		} else if cmd, done := p.key(m); done {
			return cmd
		}
		p.rebuild(ctx)
	case WheelMsg:
		p.cursor = clampCursor(p.cursor+m.Delta, len(p.view))
	case SnapshotsLoaded:
		p.loaded[m.GameID] = m.Snapshots
		if p.pending == m.GameID {
			p.pending = 0
		}
	case historyBriefLoaded:
		if m.ok {
			b := m.brief
			p.briefs[m.gameID] = &b
		} else {
			p.briefs[m.gameID] = nil
		}
		if p.briefPending == m.gameID {
			p.briefPending = 0
		}
	case historyMetLoaded:
		p.met, p.metFor, p.metPending = m.met, m.n, false
		p.briefs = map[int64]*store.MatchBrief{} // new data: lobbies may have changed
	}
	return p.ensureLoaded(ctx)
}

// key handles a key outside the search box. done means the key was consumed
// and cmd should be returned as is.
func (p *History) key(m tea.KeyMsg) (tea.Cmd, bool) {
	switch m.String() {
	case "/":
		p.searching = true
	case "esc":
		p.query = ""
	case "s":
		p.sort = p.sort.Next()
		p.cursor = 0
	case "S":
		p.asc = !p.asc
		p.cursor = 0
	case "enter":
		if g, ok := p.selected(); ok {
			return Send(OpenMatch{GameID: g.GameID}), true
		}
	default:
		if d, home, end, ok := listKeys(m, max(1, p.page)); ok {
			p.cursor = moveCursor(p.cursor, len(p.view), d, home, end)
		}
	}
	return nil, false
}

func (p *History) searchKey(m tea.KeyMsg) {
	switch m.Type {
	case tea.KeyEnter:
		p.searching = false
	case tea.KeyEsc:
		p.searching, p.query = false, ""
	case tea.KeyBackspace:
		if r := []rune(p.query); len(r) > 0 {
			p.query = string(r[:len(r)-1])
		}
	case tea.KeyCtrlU:
		p.query = ""
	case tea.KeyUp, tea.KeyDown, tea.KeyPgUp, tea.KeyPgDown:
		if d, home, end, ok := listKeys(m, max(1, p.page)); ok {
			p.cursor = moveCursor(p.cursor, len(p.view), d, home, end)
		}
		return
	case tea.KeySpace:
		p.query += " "
	case tea.KeyRunes:
		p.query += string(m.Runes)
	default:
		return
	}
	p.cursor = 0
}

func (p *History) ensureLoaded(ctx *Context) tea.Cmd {
	var cmds []tea.Cmd
	if p.metFor != len(ctx.AllGames) && !p.metPending && ctx.Store != nil {
		p.metPending = true
		st, n := ctx.Store, len(ctx.AllGames)
		cmds = append(cmds, func() tea.Msg {
			m, _ := st.MetBeforeCounts()
			return historyMetLoaded{n: n, met: m}
		})
	}
	g, ok := p.selected()
	if !ok || ctx.Store == nil {
		return tea.Batch(cmds...)
	}
	id := g.GameID
	if _, ok := p.briefs[id]; !ok && p.briefPending != id {
		p.briefPending = id
		st := ctx.Store
		cmds = append(cmds, func() tea.Msg {
			b, ok, _ := st.MatchBriefByGame(id)
			return historyBriefLoaded{gameID: id, brief: b, ok: ok}
		})
	}
	if _, ok := p.loaded[id]; !ok && p.pending != id {
		p.pending = id
		cmds = append(cmds, LoadSnapshots(ctx.Store, id))
	}
	return tea.Batch(cmds...)
}

// ---- list ----

type hcol struct {
	title string
	width int
	right bool
	pri   int // lower survives longer when space runs out
	cell  func(g model.Game) (string, lipgloss.Style)
	key   analytics.GameSort
	sorts bool
}

func (p *History) columns(ctx *Context, byDay bool) []hcol {
	t := ctx.Theme
	fg := func(c lipgloss.Color) lipgloss.Style { return lipgloss.NewStyle().Foreground(c) }
	when := hcol{title: "When", width: 12, pri: 0, key: analytics.GameByDate, sorts: true,
		cell: func(g model.Game) (string, lipgloss.Style) { return g.CreatedAt.Format("Jan 02 15:04"), t.Faint }}
	if byDay {
		when.width = 5
		when.cell = func(g model.Game) (string, lipgloss.Style) { return g.CreatedAt.Format("15:04"), t.Label }
	}
	return []hcol{
		when,
		{title: "Res", width: 4, pri: 0, cell: func(g model.Game) (string, lipgloss.Style) { return resultCell(t, g.Win) }},
		{title: "Str", width: 3, pri: 4, cell: func(g model.Game) (string, lipgloss.Style) { return streakMark(t, p.streak[g.GameID]) }},
		{title: "Champion", width: 0, pri: 0, cell: func(g model.Game) (string, lipgloss.Style) { return g.Champion, t.Value }},
		{title: "Queue", width: 8, pri: 3, cell: func(g model.Game) (string, lipgloss.Style) {
			return analytics.QueueName(g.QueueID, g.Mode), t.Label
		}},
		{title: "K/D/A", width: 8, right: true, pri: 0, cell: func(g model.Game) (string, lipgloss.Style) { return kdaStr(g), t.Value }},
		{title: "KDA", width: 5, right: true, pri: 1, key: analytics.GameByKDA, sorts: true, cell: func(g model.Game) (string, lipgloss.Style) {
			return f1(g.KDA()), fg(kdaColor(t, g.KDA()))
		}},
		{title: "CS/m", width: 4, right: true, pri: 1, key: analytics.GameByCS, sorts: true, cell: func(g model.Game) (string, lipgloss.Style) {
			return f1(g.CSPerMin()), fg(t.Teal)
		}},
		{title: "Dmg", width: 5, right: true, pri: 2, key: analytics.GameByDamage, sorts: true, cell: func(g model.Game) (string, lipgloss.Style) {
			return kNum(g.Damage), fg(t.Red)
		}},
		{title: "G/m", width: 4, right: true, pri: 5, key: analytics.GameByGold, sorts: true, cell: func(g model.Game) (string, lipgloss.Style) {
			return f0(g.GoldPerMin()), fg(t.Gold)
		}},
		{title: "Vis", width: 3, right: true, pri: 6, cell: func(g model.Game) (string, lipgloss.Style) { return itoa(g.Vision), fg(t.Purple) }},
		{title: "Time", width: 5, right: true, pri: 2, key: analytics.GameByDuration, sorts: true, cell: func(g model.Game) (string, lipgloss.Style) {
			return dur(g), t.Label
		}},
		{title: "Met", width: 3, right: true, pri: 3, cell: func(g model.Game) (string, lipgloss.Style) {
			if n := p.met[g.GameID]; n > 0 {
				return "◆" + itoa(n), t.Accent
			}
			return "·", t.Faint
		}},
		{title: "Items", width: 14, pri: 7, cell: func(g model.Game) (string, lipgloss.Style) {
			return itemsShort(ctx, g.Items, 5), fg(t.Gold)
		}},
	}
}

// fitColumns drops the least important columns until the row fits, then
// gives the spare width to the flexible column.
func fitColumns(cols []hcol, width, flexMin int) []hcol {
	for {
		total := 0
		for _, c := range cols {
			total += c.width + 1
		}
		total += flexMin
		if total <= width {
			break
		}
		worst := -1
		for i, c := range cols {
			if c.width > 0 && (worst < 0 || c.pri > cols[worst].pri || c.pri == cols[worst].pri && i > worst) && c.pri > 0 {
				worst = i
			}
		}
		if worst < 0 {
			break
		}
		cols = append(cols[:worst:worst], cols[worst+1:]...)
	}
	used := 0
	for _, c := range cols {
		used += c.width + 1
	}
	for i := range cols {
		if cols[i].width == 0 {
			cols[i].width = max(3, width-used)
		}
	}
	return cols
}

type hline struct {
	game int    // index into view, -1 for a day separator
	day  string // separator text
	at   time.Time
}

func (p *History) View(ctx *Context, width, height int) string {
	p.rebuild(ctx)
	cols := w.Split(width, 3, 2)
	if width < 120 {
		cols = []int{width}
	}
	list := p.list(ctx, cols[0], height)
	if len(cols) == 1 {
		return list
	}
	return w.Row(list, p.detail(ctx, cols[1], height))
}

func (p *History) list(ctx *Context, width, height int) string {
	t := ctx.Theme
	iw, ih := w.Inner(width, height)
	byDay := p.sort == analytics.GameByDate && !p.asc
	cs := fitColumns(p.columns(ctx, byDay), iw-2, 9)

	var lines []string
	// search bar
	if p.searching || p.query != "" {
		cur := ""
		if p.searching && ctx.Blink {
			cur = "▏"
		} else if p.searching {
			cur = " "
		}
		hint := t.Faint.Render("  " + itoa(len(p.view)) + " match")
		if len(p.view) != 1 {
			hint += t.Faint.Render("es")
		}
		if p.searching {
			hint += t.Faint.Render(" · enter keep · esc clear")
		} else {
			hint += t.Faint.Render(" · / edit · esc clear")
		}
		q := p.query
		box := t.Key.Render("/ ") + t.Value.Render(q) + t.Accent.Render(cur)
		if q == "" && p.searching {
			box += t.Faint.Render("champion, queue, win/loss, date, role…")
		}
		lines = append(lines, w.Fit(box+hint, iw))
	}
	// header
	head := lipgloss.NewStyle().Foreground(t.Gold).Bold(true)
	hsegs := []seg{sg("  ", head)}
	for i, c := range cs {
		title := c.title
		if c.sorts && c.key == p.sort {
			if p.asc {
				title += "▲"
			} else {
				title += "▼"
			}
		}
		if i > 0 {
			hsegs = append(hsegs, sg(" ", head))
		}
		if c.right {
			hsegs = append(hsegs, sg(w.FitRight(title, c.width), head))
		} else {
			hsegs = append(hsegs, sg(w.Fit(title, c.width), head))
		}
	}
	lines = append(lines, segLine(t, hsegs, iw, false), t.Faint.Render(strings.Repeat("─", iw)))
	bodyH := ih - len(lines)
	p.page = max(1, bodyH-1)

	// rows with day separators
	var hl []hline
	cursorLine := 0
	lastDay := ""
	for i, g := range p.view {
		if byDay {
			day := g.CreatedAt.Format("2006-01-02")
			if day != lastDay {
				hl = append(hl, hline{game: -1, day: day, at: g.CreatedAt})
				lastDay = day
			}
		}
		if i == p.cursor {
			cursorLine = len(hl)
		}
		hl = append(hl, hline{game: i})
	}
	// keep the separator above the cursor visible when possible
	want := cursorLine
	if cursorLine > 0 && hl[cursorLine-1].game < 0 && cursorLine-1 < p.offset {
		want = cursorLine - 1
	}
	p.offset = scrollOffset(want, p.offset, len(hl), bodyH)
	if cursorLine >= p.offset+bodyH {
		p.offset = cursorLine - bodyH + 1
	}
	if len(p.view) == 0 {
		if p.query != "" {
			lines = append(lines, t.Faint.Render("  no game matches “"+p.query+"”"))
		} else {
			lines = append(lines, t.Faint.Render("  nothing here yet: open the League client to sync your match history"))
		}
	}
	for r := p.offset; r < len(hl) && r < p.offset+bodyH; r++ {
		x := hl[r]
		if x.game < 0 {
			lines = append(lines, p.daySep(ctx, x.at, iw))
			continue
		}
		g := p.view[x.game]
		sel := x.game == p.cursor
		bar := t.Win
		if !g.Win {
			bar = t.LossS
		}
		segs := []seg{sg("▍", bar), sg(" ", t.Faint)}
		if sel {
			segs[0] = sg("▶", t.Me)
		}
		for i, c := range cs {
			txt, st := c.cell(g)
			if i > 0 {
				segs = append(segs, sg(" ", t.Faint))
			}
			if c.right {
				txt = w.FitRight(txt, c.width)
			} else {
				txt = w.Fit(txt, c.width)
			}
			segs = append(segs, sg(txt, st))
		}
		lines = append(lines, segLine(t, segs, iw, sel))
	}

	dir := "▼"
	if p.asc {
		dir = "▲"
	}
	title := "Match history"
	if pos := p.position(); pos != "" {
		title += " · " + pos
	}
	title += " · " + p.sort.String() + " " + dir + " · " + ctx.Filter.String()
	return w.Panel(t, title, strings.Join(lines, "\n"), width, height, true)
}

func (p *History) position() string {
	if len(p.view) == 0 {
		return ""
	}
	return itoa(p.cursor+1) + "/" + itoa(len(p.view))
}

// daySep renders "── Thu Dec 18 ── 4 games · 3W 1L · 2h04m ────".
func (p *History) daySep(ctx *Context, day time.Time, width int) string {
	t := ctx.Theme
	key := day.Format("2006-01-02")
	var wins, n int
	var played time.Duration
	for _, g := range p.view {
		if g.CreatedAt.Format("2006-01-02") == key {
			n++
			played += g.Duration
			if g.Win {
				wins++
			}
		}
	}
	label := day.Format("Mon Jan 2")
	y, m, d := time.Now().Date()
	switch {
	case day.Year() == y && day.Month() == m && day.Day() == d:
		label = "Today · " + label
	case time.Now().AddDate(0, 0, -1).Format("2006-01-02") == key:
		label = "Yesterday · " + label
	}
	games := " games"
	if n == 1 {
		games = " game"
	}
	s := t.Faint.Render("── ") + t.Big.Render(label) + t.Faint.Render(" ── ") +
		t.Label.Render(itoa(n)+games+" · ") + t.Win.Render(itoa(wins)+"W") + " " + t.LossS.Render(itoa(n-wins)+"L") +
		t.Faint.Render(" · "+hm(played)+" ")
	return s + t.Faint.Render(strings.Repeat("─", max(0, width-w.Width(s))))
}

// hm formats a duration as "1h32m" or "45m".
func hm(d time.Duration) string {
	m := int(d.Minutes())
	if m < 60 {
		return itoa(m) + "m"
	}
	mm := itoa(m % 60)
	if len(mm) == 1 {
		mm = "0" + mm
	}
	return itoa(m/60) + "h" + mm + "m"
}

// ---- detail ----

func (p *History) detail(ctx *Context, width, height int) string {
	t := ctx.Theme
	g, ok := p.selected()
	if !ok {
		return w.Panel(t, "Game", t.Faint.Render("No game selected"), width, height, false)
	}
	avg := analytics.Summarize(ctx.Games, 0)
	iw, ih := w.Inner(width, height)
	res, rs := resultCell(t, g.Win)
	hint := t.Key.Render("⏎") + t.Faint.Render(" full match")
	top := rs.Render(res) + "  " + t.Big.Render(g.Champion) + t.Label.Render("  lvl "+itoa(g.Level))
	if s, st := streakMark(t, p.streak[g.GameID]); s != "" {
		top += "  " + st.Render(s)
	}
	lines := []string{
		w.Fit(top, iw-w.Width(hint)) + hint,
		t.Faint.Render(g.CreatedAt.Format("Mon Jan 2 · 15:04") + " · " + analytics.QueueName(g.QueueID, g.Mode) + " · " + dur(g) + " · " + analytics.Ago(g.CreatedAt)),
		"",
	}
	half := iw / 2
	stat := func(label, val string, d float64, digits int) string {
		s := t.Label.Render(padRight(label, 8)) + t.Value.Render(w.Fit(val, 6))
		if digits >= 0 {
			s += delta(t, d, digits, false)
		}
		return w.Fit(s, half)
	}
	lines = append(lines,
		stat("K/D/A", kdaStr(g), 0, -1)+stat("KDA", f2(g.KDA()), g.KDA()-avg.KDA, 1),
		stat("CS/min", f1(g.CSPerMin()), g.CSPerMin()-avg.CSPerMin, 1)+stat("Gold/m", f0(g.GoldPerMin()), g.GoldPerMin()-avg.GoldPerMin, 0),
		stat("Dmg/min", f0(g.DmgPerMin()), g.DmgPerMin()-avg.DmgPerMin, 0)+stat("Vision", itoa(g.Vision), float64(g.Vision)-avg.Vision, 0),
	)
	if g.MultiKill >= 3 {
		lines = append(lines, t.Label.Render(padRight("Best", 8))+t.Warn.Render([]string{"", "", "", "TRIPLE KILL", "QUADRA KILL", "PENTAKILL"}[min(5, g.MultiKill)]))
	}
	var items []string
	for i, id := range g.Items {
		if id != 0 && i != 6 {
			items = append(items, itemName(ctx, id))
		}
	}
	if len(items) > 0 {
		lines = append(lines, wrap(t.Label.Render(padRight("Items", 8))+lipgloss.NewStyle().Foreground(t.Gold).Render(strings.Join(items, " · ")), iw)...)
	}

	b, has := p.briefs[g.GameID]
	switch {
	case !has:
		lines = append(lines, "", t.Faint.Render("loading lobby…"))
	case b == nil:
		lines = append(lines, "", rule(t, "Lobby", iw), t.Faint.Render("Match details not fetched yet: lolstat downloads them"), t.Faint.Render("from the League client in the background."))
	default:
		lines = append(lines, "")
		lines = append(lines, p.lobby(ctx, *b, iw)...)
		if len(b.GoldDiff) > 1 && ih-len(lines) >= 5 {
			last := b.GoldDiff[len(b.GoldDiff)-1]
			lo, hi := 0.0, 0.0
			for _, v := range b.GoldDiff {
				lo, hi = min(lo, v), max(hi, v)
			}
			m := max(abs(lo), abs(hi), 1000)
			lines = append(lines, "", rule(t, "Team gold lead", iw-12)+" "+delta(t, last/1000, 1, false)+t.Faint.Render("k"))
			ch := min(6, max(3, ih-len(lines)-1))
			lines = append(lines, strings.Split(w.Chart(b.GoldDiff, iw, ch, w.ChartOpts{Min: ptr(-m), Max: ptr(m), Ref: ptr(0),
				Color: t.Green, NegColor: t.Loss, AxisColor: t.Dim, Format: func(v float64) string { return kSigned(v) }}), "\n")...)
		}
	}
	if snaps := p.loaded[g.GameID]; len(snaps) > 1 && ih-len(lines) >= 5 {
		var cs []float64
		for _, s := range snaps {
			cs = append(cs, float64(s.CS))
		}
		lines = append(lines, "", rule(t, "CS, recorded live", iw))
		ch := min(5, ih-len(lines))
		lines = append(lines, strings.Split(w.Chart(cs, iw, ch, w.ChartOpts{Min: ptr(0), Color: t.Teal, AxisColor: t.Dim}), "\n")...)
	}
	return w.Panel(t, "Game "+g.CreatedAt.Format("Jan 2 15:04"), strings.Join(lines, "\n"), width, height, false)
}

// lobby renders the ten players as two small team tables.
func (p *History) lobby(ctx *Context, b store.MatchBrief, iw int) []string {
	t := ctx.Theme
	known := b.Known()
	title := "Lobby"
	if known > 0 {
		title += " · " + itoa(known) + " met before"
	}
	out := []string{rule(t, title, iw)}
	showDmg := iw >= 52
	showCS := iw >= 44
	nameW := iw - 11 - 1 - 6 - 1 - 8
	if showCS {
		nameW -= 4
	}
	if showDmg {
		nameW -= 6
	}
	for _, team := range []int{b.MyTeam, 300 - b.MyTeam} {
		label, ts := "BLUE", t.BlueTeam
		if team == 200 {
			label, ts = "RED", t.RedTeam
		}
		won := false
		for _, pl := range b.Players {
			if pl.TeamID == team {
				won = pl.Win
				break
			}
		}
		res := t.LossS.Render("DEFEAT")
		if won {
			res = t.Win.Render("VICTORY")
		}
		if team == b.MyTeam {
			label += " · you"
		}
		hdr := ts.Render(label) + " " + res
		cols := t.Faint.Render(w.FitRight("K/D/A", 8))
		if showCS {
			cols += t.Faint.Render(w.FitRight("CS", 4))
		}
		if showDmg {
			cols += t.Faint.Render(w.FitRight("Dmg", 6))
		}
		out = append(out, w.Fit(hdr, iw-w.Width(cols))+cols)
		for _, pl := range b.Players {
			if pl.TeamID != team {
				continue
			}
			champ := pl.Champion
			if champ == "" {
				champ = champName(ctx, pl.ChampionID)
			}
			cst, nst := t.Value, t.Label
			if pl.Me {
				cst, nst = t.Me, t.Me
			}
			met := "      "
			if pl.MetBefore > 0 {
				met = w.Fit(t.Accent.Render("◆"+itoa(pl.MetBefore))+" "+record(t, pl.MetWins, pl.MetBefore-pl.MetWins), 6)
			}
			name := shortName(pl.RiotID)
			if pl.Me {
				name = "▸ " + name
			}
			line := cst.Render(w.Fit(champ, 11)) + " " + nst.Render(w.Fit(name, nameW)) + met + " " +
				t.Value.Render(w.FitRight(itoa(pl.Kills)+"/"+itoa(pl.Deaths)+"/"+itoa(pl.Assists), 8))
			if showCS {
				line += t.Label.Render(w.FitRight(itoa(pl.CS), 4))
			}
			if showDmg {
				line += lipgloss.NewStyle().Foreground(t.Red).Render(w.FitRight(kNum(pl.Damage), 6))
			}
			out = append(out, w.Fit(line, iw))
		}
	}
	return out
}

// kSigned formats gold like "+2.1k" / "-800".
func kSigned(v float64) string {
	s := ""
	if v > 0 {
		s = "+"
	}
	if v < 0 {
		s = "-"
		v = -v
	}
	if v >= 1000 {
		return s + f1(v/1000) + "k"
	}
	return s + f0(v)
}

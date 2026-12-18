package pages

import (
	"sort"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/RiadZX/lolstat/internal/model"
	"github.com/RiadZX/lolstat/internal/store"
	w "github.com/RiadZX/lolstat/internal/ui/widgets"
)

// Players is the contact registry: everyone the user has shared a match with,
// searchable and sortable, with aggregate intel on the side. Enter opens a
// player's dossier.
type Players struct {
	idx     store.PlayerIndex
	loaded  bool
	err     error
	key     string // what idx was loaded for; reload when it changes
	pending string

	rows      []store.PlayerRow // filtered and sorted view of idx.Players
	table     w.Table
	sort      playerSort
	query     string
	searching bool
	page      int
}

// NewPlayers returns the Players tab.
func NewPlayers() Page { return &Players{} }

func (p *Players) Title() string { return "Players" }

// Capturing is true while the search box has focus.
func (p *Players) Capturing() bool { return p.searching }

func (p *Players) Help() []Binding {
	if p.searching {
		return []Binding{{"type", "filter"}, {"enter", "keep"}, {"esc", "clear"}, {"↑↓", "move"}}
	}
	b := []Binding{{"↑↓", "move"}, {"enter", "dossier"}, {"/", "search"}, {"s", "sort: " + p.sort.next().String()}}
	if p.query != "" {
		b = append(b, Binding{"esc", "clear search"})
	}
	return b
}

type playerSort int

const (
	sortMet playerSort = iota
	sortRecent
	sortThreat
	sortWith
	sortKDA
	sortFirst
	sortName
	sortCount
)

func (s playerSort) String() string {
	return [...]string{"met", "last seen", "threat", "allied", "their KDA", "first contact", "name"}[s]
}
func (s playerSort) next() playerSort { return (s + 1) % sortCount }

// playerIndexLoaded carries the result of a PlayerIndex query.
type playerIndexLoaded struct {
	key string
	idx store.PlayerIndex
	err error
}

func (p *Players) dataKey(ctx *Context) string {
	k := itoa(int(ctx.Filter)) + ":" + itoa(len(ctx.AllGames))
	if len(ctx.AllGames) > 0 {
		k += ":" + itoa(int(ctx.AllGames[0].GameID))
	}
	return k
}

func (p *Players) ensureLoaded(ctx *Context) tea.Cmd {
	if ctx == nil || ctx.Store == nil {
		return nil
	}
	key := p.dataKey(ctx)
	if key == p.key || key == p.pending {
		return nil
	}
	p.pending = key
	st, f := ctx.Store, ctx.Filter
	return func() tea.Msg {
		idx, err := st.PlayerIndex(func(q int) bool { return f.Match(model.Game{QueueID: q}) })
		return playerIndexLoaded{key: key, idx: idx, err: err}
	}
}

func (p *Players) Update(msg tea.Msg, ctx *Context) tea.Cmd {
	switch m := msg.(type) {
	case playerIndexLoaded:
		if m.key != p.pending {
			return nil
		}
		p.pending = ""
		p.key, p.idx, p.err, p.loaded = m.key, m.idx, m.err, true
		p.rebuild()
		return nil
	case tea.KeyMsg:
		if p.searching {
			p.searchKey(m)
			return nil
		}
		switch m.String() {
		case "/":
			p.searching = true
			return nil
		case "s":
			p.sort = p.sort.next()
			p.rebuild()
			p.table.Home()
			return nil
		case "esc":
			if p.query != "" {
				p.query = ""
				p.rebuild()
			}
			return nil
		case "enter":
			if i := p.table.SelectedIn(len(p.rows)); i >= 0 {
				return Send(OpenPlayer{PUUID: p.rows[i].PUUID})
			}
			return nil
		}
		p.move(m)
	case WheelMsg:
		p.table.Move(m.Delta)
	}
	return p.ensureLoaded(ctx)
}

func (p *Players) move(m tea.KeyMsg) {
	if d, home, end, ok := listKeys(m, max(1, p.page)); ok {
		switch {
		case home:
			p.table.Home()
		case end:
			p.table.Cursor = len(p.rows) - 1
		default:
			p.table.Move(d)
		}
		p.table.SelectedIn(len(p.rows))
	}
}

func (p *Players) searchKey(m tea.KeyMsg) {
	switch m.Type {
	case tea.KeyEsc:
		p.searching, p.query = false, ""
	case tea.KeyEnter:
		p.searching = false
	case tea.KeyBackspace:
		if r := []rune(p.query); len(r) > 0 {
			p.query = string(r[:len(r)-1])
		}
	case tea.KeyCtrlU:
		p.query = ""
	case tea.KeyUp, tea.KeyDown, tea.KeyPgUp, tea.KeyPgDown:
		p.move(m)
		return
	case tea.KeySpace:
		p.query += " "
	case tea.KeyRunes:
		p.query += string(m.Runes)
	default:
		return
	}
	p.rebuild()
	p.table.Home()
}

// rebuild filters and sorts the index into rows.
func (p *Players) rebuild() {
	q := strings.ToLower(strings.TrimSpace(p.query))
	p.rows = p.rows[:0]
	for _, r := range p.idx.Players {
		if q != "" && !matchesQuery(r, q) {
			continue
		}
		p.rows = append(p.rows, r)
	}
	less := map[playerSort]func(a, b store.PlayerRow) bool{
		sortMet:    func(a, b store.PlayerRow) bool { return a.Games > b.Games },
		sortRecent: func(a, b store.PlayerRow) bool { return a.LastMet.After(b.LastMet) },
		sortThreat: func(a, b store.PlayerRow) bool {
			if threat(a) != threat(b) {
				return threat(a) > threat(b)
			}
			return a.LossesAgainst() > b.LossesAgainst()
		},
		sortWith: func(a, b store.PlayerRow) bool {
			if a.WinsWith != b.WinsWith {
				return a.WinsWith > b.WinsWith
			}
			return a.GamesWith > b.GamesWith
		},
		sortKDA:   func(a, b store.PlayerRow) bool { return a.KDA() > b.KDA() },
		sortFirst: func(a, b store.PlayerRow) bool { return a.FirstMet.Before(b.FirstMet) },
		sortName: func(a, b store.PlayerRow) bool {
			return strings.ToLower(a.Name) < strings.ToLower(b.Name)
		},
	}[p.sort]
	sort.SliceStable(p.rows, func(i, j int) bool {
		a, b := p.rows[i], p.rows[j]
		if less(a, b) {
			return true
		}
		if less(b, a) {
			return false
		}
		if a.Games != b.Games {
			return a.Games > b.Games
		}
		return a.LastMet.After(b.LastMet)
	})
	p.table.SelectedIn(len(p.rows))
}

func matchesQuery(r store.PlayerRow, q string) bool {
	if strings.Contains(strings.ToLower(r.Name), q) {
		return true
	}
	for _, c := range r.Champs {
		if strings.Contains(strings.ToLower(c.Name), q) {
			return true
		}
	}
	return false
}

// ---- view ----

func (p *Players) View(ctx *Context, width, height int) string {
	t := ctx.Theme
	side := 0
	if width >= 130 {
		side = max(46, min(62, width*34/100))
	}
	lw := width - side
	list := p.listView(ctx, lw, height, side == 0)
	if side == 0 {
		return list
	}
	return w.Row(list, w.Panel(t, "INTEL · NETWORK", p.intelView(ctx, side-4, height-2), side, height, false))
}

func (p *Players) listView(ctx *Context, width, height int, compact bool) string {
	t := ctx.Theme
	iw, ih := w.Inner(width, height)
	p.buildTable(ctx, iw)
	title := "PLAYERS · CONTACT REGISTRY"
	if pos := p.table.Position(); pos != "" {
		title += " · " + pos
	}
	if !p.loaded {
		body := []string{"", t.Accent.Render("  ◌ ACQUIRING CONTACTS"), t.Faint.Render("  cross-referencing match participants…")}
		return w.Panel(t, title, strings.Join(body, "\n"), width, height, true)
	}
	if p.err != nil {
		return w.Panel(t, title, t.LossS.Render("  query failed: ")+t.Faint.Render(p.err.Error()), width, height, true)
	}
	if len(p.idx.Players) == 0 {
		return w.Panel(t, title, p.emptyView(ctx, iw), width, height, true)
	}

	lines := []string{p.searchBar(ctx, iw)}
	if compact {
		lines = append(lines, p.summaryStrip(ctx, iw))
	}
	tableH := ih - len(lines)
	p.page = max(1, tableH-2)
	tv := p.table.View(t, iw, tableH, true)
	if len(p.rows) == 0 {
		tv = w.Block(strings.Join(strings.Split(tv, "\n")[:2], "\n")+"\n\n"+
			t.Faint.Render("  no contact matches ")+t.Value.Render("“"+p.query+"”")+t.Faint.Render(" — esc clears the search"), iw, tableH)
	}
	lines = append(lines, tv)
	return w.Panel(t, title, strings.Join(lines, "\n"), width, height, true)
}

func (p *Players) emptyView(ctx *Context, iw int) string {
	t := ctx.Theme
	msg := []string{
		"",
		t.Accent.Render("  ◇ NO CONTACTS ON FILE"),
		"",
		t.Label.Render("  Every player you share a match with is recorded here: how often"),
		t.Label.Render("  you met, on which side, how it went and what they played."),
		"",
		t.Faint.Render("  Match details come from the League client after each game."),
		t.Faint.Render("  Keep lolstat running while you play, or press ") + t.Key.Render("r") + t.Faint.Render(" to sync."),
	}
	if ctx.Filter != 0 {
		msg = append(msg, "", t.Warn.Render("  Queue filter: "+ctx.Filter.String())+t.Faint.Render(" — press f to widen it."))
	}
	for i := range msg {
		msg[i] = w.Fit(msg[i], iw)
	}
	return strings.Join(msg, "\n")
}

func (p *Players) searchBar(ctx *Context, iw int) string {
	t := ctx.Theme
	var left string
	switch {
	case p.searching:
		cur := "▌"
		if !ctx.Blink {
			cur = " "
		}
		left = t.Accent.Render("⌕ ") + t.Value.Render(p.query) + lipgloss.NewStyle().Foreground(t.Teal).Render(cur)
	case p.query != "":
		left = t.Accent.Render("⌕ ") + t.Value.Render(p.query) + t.Faint.Render("  ("+itoa(len(p.rows))+" match · esc clears)")
	default:
		left = t.Faint.Render("⌕ / search name or champion")
	}
	right := t.Faint.Render("SORT ") + t.Accent.Render(strings.ToUpper(p.sort.String())) +
		t.Faint.Render("  ·  ") + lipgloss.NewStyle().Foreground(t.Teal).Render("◆") + t.Faint.Render(" last game")
	gap := iw - w.Width(left) - w.Width(right)
	if gap < 2 {
		return w.Fit(left, iw)
	}
	return left + strings.Repeat(" ", gap) + right
}

func (p *Players) summaryStrip(ctx *Context, iw int) string {
	t := ctx.Theme
	n := len(p.idx.Players)
	rep := 0
	for _, r := range p.idx.Players {
		if r.Games >= 2 {
			rep++
		}
	}
	s := label(t, "CONTACTS ") + t.Value.Render(itoa(n)) + label(t, "  REPEAT ") + t.Value.Render(pct(wr(rep, n))) +
		label(t, "  MATCHES ") + t.Value.Render(itoa(p.idx.Matches)) + label(t, "  ENCOUNTERS ") + t.Value.Render(itoa(p.idx.Encounters))
	return w.Fit(s, iw)
}

func (p *Players) buildTable(ctx *Context, iw int) {
	t := ctx.Theme
	type col struct {
		c    w.Column
		cell func(r store.PlayerRow) w.Cell
		min  int // narrowest table width that shows this column
	}
	accent := lipgloss.NewStyle().Foreground(t.Teal).Bold(true)
	cols := []col{
		{w.Column{Title: "", Width: 1}, func(r store.PlayerRow) w.Cell {
			if r.InLastGame {
				return w.C("◆", accent)
			}
			return w.C(" ", t.Faint)
		}, 0},
		{w.Column{Title: "RIOT ID"}, func(r store.PlayerRow) w.Cell {
			name, _ := riotParts(displayName(r.Name, r.PUUID))
			return w.C(name, t.Value)
		}, 0},
		{w.Column{Title: "TAG", Width: 6}, func(r store.PlayerRow) w.Cell {
			if _, tag := riotParts(r.Name); tag != "" {
				return w.C("#"+tag, t.Faint)
			}
			return w.C("", t.Faint)
		}, 86},
		{w.Column{Title: "POS", Width: 3}, func(r store.PlayerRow) w.Cell {
			return w.C(r.Position, t.Faint)
		}, 96},
		{w.Column{Title: "CLASS", Width: 8}, func(r store.PlayerRow) w.Cell {
			tag := classify(t, r)
			if tag.Label == "" {
				return w.C("·", t.Faint)
			}
			return w.C(tag.Label, lipgloss.NewStyle().Foreground(tag.Color).Bold(true))
		}, 0},
		{w.Column{Title: "MET", Width: 3, Right: true}, func(r store.PlayerRow) w.Cell {
			st := t.Label
			if r.Games >= 3 {
				st = t.Value
			}
			return w.C(itoa(r.Games), st)
		}, 0},
		{w.Column{Title: "WITH", Width: 5, Right: true}, func(r store.PlayerRow) w.Cell {
			return w.C(recordWL(r.WinsWith, r.GamesWith), lipgloss.NewStyle().Foreground(recordColor(t, r.WinsWith, r.GamesWith)))
		}, 0},
		{w.Column{Title: "VS", Width: 5, Right: true}, func(r store.PlayerRow) w.Cell {
			return w.C(recordWL(r.WinsAgainst, r.GamesAgainst), lipgloss.NewStyle().Foreground(recordColor(t, r.WinsAgainst, r.GamesAgainst)))
		}, 0},
		{w.Column{Title: "THREAT", Width: 6}, func(r store.PlayerRow) w.Cell {
			n := threat(r)
			if r.GamesAgainst == 0 {
				return w.C("  —", t.Faint)
			}
			return w.C(threatMeter(n), lipgloss.NewStyle().Foreground(threatColor(t, n)))
		}, 0},
		{w.Column{Title: "PLAYS (VS YOU)", Width: 18}, func(r store.PlayerRow) w.Cell {
			return w.C(champList(r.Champs, 2), t.Label)
		}, 78},
		{w.Column{Title: "KDA", Width: 4, Right: true}, func(r store.PlayerRow) w.Cell {
			return w.C(f1(r.KDA()), lipgloss.NewStyle().Foreground(kdaColor(t, r.KDA())))
		}, 0},
		{w.Column{Title: "FIRST", Width: 6, Right: true}, func(r store.PlayerRow) w.Cell {
			return w.C(dateShort(r.FirstMet), t.Faint)
		}, 92},
		{w.Column{Title: "LAST", Width: 4, Right: true}, func(r store.PlayerRow) w.Cell {
			st := t.Faint
			if r.InLastGame {
				st = accent
			}
			return w.C(ago(r.LastMet), st)
		}, 0},
	}
	var use []col
	for _, c := range cols {
		if iw >= c.min {
			use = append(use, c)
		}
	}
	p.table.Cols = p.table.Cols[:0]
	for _, c := range use {
		p.table.Cols = append(p.table.Cols, c.c)
	}
	p.table.Rows = p.table.Rows[:0]
	for _, r := range p.rows {
		cells := make([]w.Cell, len(use))
		for i, c := range use {
			cells[i] = c.cell(r)
		}
		p.table.Rows = append(p.table.Rows, cells)
	}
}

// intelView is the side panel: the selected contact, network stats, the last
// game's lobby, top nemeses and allies, and new vs returning contacts per day.
func (p *Players) intelView(ctx *Context, iw, ih int) string {
	t := ctx.Theme
	if !p.loaded {
		return t.Faint.Render("…")
	}
	ps := p.idx.Players
	if len(ps) == 0 {
		return strings.Join([]string{
			sectionHead(t, "NETWORK", "", iw), "",
			t.Faint.Render("Nothing to analyse yet."), "",
			t.Faint.Render("After a few games this panel shows"),
			t.Faint.Render("who you keep meeting, your nemeses,"),
			t.Faint.Render("your best allies and how many"),
			t.Faint.Render("players each day are new to you."),
		}, "\n")
	}
	var out []string
	add := func(block []string) bool {
		if len(out)+len(block) > ih {
			return false
		}
		out = append(out, block...)
		return true
	}

	// selected contact
	if i := p.table.SelectedIn(len(p.rows)); i >= 0 {
		add(p.subjectCard(ctx, p.rows[i], iw))
	}

	// network numbers
	rep, regulars := 0, 0
	for _, r := range ps {
		if r.Games >= 2 {
			rep++
		}
		if r.Games >= 3 {
			regulars++
		}
	}
	half := iw / 2
	stat := func(l, v string) string { return w.Fit(label(t, padRight(l, 12))+t.Value.Render(v), half) }
	add([]string{
		sectionHead(t, "NETWORK", ctx.Filter.String(), iw),
		stat("CONTACTS", itoa(len(ps))) + stat("MATCHES", itoa(p.idx.Matches)),
		stat("REPEAT RATE", pct(wr(rep, len(ps)))) + stat("REGULARS", itoa(regulars)),
		stat("ENCOUNTERS", itoa(p.idx.Encounters)) + stat("PER CONTACT", f1(float64(p.idx.Encounters)/float64(len(ps)))),
		"",
	})

	// last game's lobby
	var lobby []store.PlayerRow
	for _, r := range ps {
		if r.InLastGame {
			lobby = append(lobby, r)
		}
	}
	if len(lobby) > 0 {
		sort.SliceStable(lobby, func(i, j int) bool {
			if (lobby[i].LastRelation == "ally") != (lobby[j].LastRelation == "ally") {
				return lobby[i].LastRelation == "ally"
			}
			return lobby[i].Games > lobby[j].Games
		})
		block := []string{sectionHead(t, "LAST LOBBY", ago(p.idx.LastMatchAt)+" ago", iw)}
		for _, r := range lobby {
			side := lipgloss.NewStyle().Foreground(t.Teal).Render("ALY ")
			if r.LastRelation != "ally" {
				side = lipgloss.NewStyle().Foreground(t.Red).Render("ENM ")
			}
			met := t.Faint.Render("first contact")
			if r.Games > 1 {
				met = t.Value.Render("×"+itoa(r.Games)) + t.Faint.Render(" seen")
			}
			name := w.Fit(t.Label.Render(displayName(r.Name, r.PUUID)), iw-4-11)
			block = append(block, side+name+w.FitRight(met, 11))
		}
		if !add(append(block, "")) {
			out = append(out, block[:min(len(block), max(0, ih-len(out)))]...)
		}
	}

	// nemeses and allies
	rank := func(title string, keep func(store.PlayerRow) bool, less func(a, b store.PlayerRow) bool, val func(store.PlayerRow) string) {
		var xs []store.PlayerRow
		for _, r := range ps {
			if keep(r) {
				xs = append(xs, r)
			}
		}
		sort.SliceStable(xs, func(i, j int) bool { return less(xs[i], xs[j]) })
		block := []string{sectionHead(t, title, "", iw)}
		if len(xs) == 0 {
			block = append(block, t.Faint.Render("  none yet"))
		}
		for i, r := range xs {
			if i >= 3 {
				break
			}
			v := val(r)
			block = append(block, t.Faint.Render(itoa(i+1)+" ")+w.Fit(t.Label.Render(displayName(r.Name, r.PUUID)), iw-2-w.Width(v)-1)+" "+v)
		}
		add(append(block, ""))
	}
	rank("TOP NEMESES", func(r store.PlayerRow) bool { return r.LossesAgainst() >= 1 && r.GamesAgainst >= 2 },
		func(a, b store.PlayerRow) bool {
			if a.LossesAgainst() != b.LossesAgainst() {
				return a.LossesAgainst() > b.LossesAgainst()
			}
			return a.WinsAgainst < b.WinsAgainst
		},
		func(r store.PlayerRow) string {
			return t.LossS.Render("beat you "+itoa(r.LossesAgainst())) + t.Faint.Render("/"+itoa(r.GamesAgainst))
		})
	rank("BEST ALLIES", func(r store.PlayerRow) bool { return r.WinsWith >= 1 && r.GamesWith >= 2 },
		func(a, b store.PlayerRow) bool {
			if a.WinsWith != b.WinsWith {
				return a.WinsWith > b.WinsWith
			}
			return a.GamesWith < b.GamesWith
		},
		func(r store.PlayerRow) string {
			return t.Win.Render("won "+itoa(r.WinsWith)) + t.Faint.Render("/"+itoa(r.GamesWith))
		})

	// new vs returning chart in whatever is left
	if left := ih - len(out); left >= 5 {
		chartH := min(8, left-3)
		legend := lipgloss.NewStyle().Foreground(t.Teal).Render("■") + t.Faint.Render(" new ") +
			lipgloss.NewStyle().Foreground(t.Gold).Render("■") + t.Faint.Render(" returning")
		block := []string{sectionHead(t, "NEW vs RETURNING", "", iw), w.FitRight(legend, iw)}
		block = append(block, stackedDays(t, p.idx.Days, iw, chartH)...)
		add(block)
	}
	return strings.Join(out, "\n")
}

func (p *Players) subjectCard(ctx *Context, r store.PlayerRow, iw int) []string {
	t := ctx.Theme
	name, tag := riotParts(displayName(r.Name, r.PUUID))
	cls := classify(t, r)
	head := t.Big.Render(name) + t.Faint.Render(" #"+tag)
	if tag == "" {
		head = t.Big.Render(name)
	}
	right := ""
	if cls.Label != "" {
		right = lipgloss.NewStyle().Foreground(cls.Color).Bold(true).Render("▌" + cls.Label)
	}
	gap := iw - w.Width(head) - w.Width(right)
	if gap < 1 {
		head = w.Fit(head, iw-w.Width(right)-1)
		gap = 1
	}
	n := threat(r)
	return []string{
		sectionHead(t, "SUBJECT", "enter ▸ dossier", iw),
		head + strings.Repeat(" ", gap) + right,
		w.Fit(t.Faint.Render(cls.Note), iw),
		w.Fit(label(t, "FIRST CONTACT ")+t.Value.Render(dateShort(r.FirstMet))+label(t, "   LAST SEEN ")+t.Value.Render(ago(r.LastMet)+" ago"), iw),
		w.Fit(label(t, "WITH ")+lipgloss.NewStyle().Foreground(recordColor(t, r.WinsWith, r.GamesWith)).Bold(true).Render(recordWL(r.WinsWith, r.GamesWith))+
			label(t, "   VS ")+lipgloss.NewStyle().Foreground(recordColor(t, r.WinsAgainst, r.GamesAgainst)).Bold(true).Render(recordWL(r.WinsAgainst, r.GamesAgainst))+
			label(t, "   THREAT ")+lipgloss.NewStyle().Foreground(threatColor(t, n)).Render(threatMeter(n)), iw),
		w.Fit(label(t, "PLAYS ")+t.Label.Render(champList(r.Champs, 4)), iw),
		"",
	}
}

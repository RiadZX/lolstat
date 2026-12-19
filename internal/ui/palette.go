package ui

// The command palette (ctrl+k or ":"): one fuzzy search box over pages,
// players, matches, champions and actions. While it is open it takes every key.

import (
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/RiadZX/lolstat/internal/analytics"
	"github.com/RiadZX/lolstat/internal/store"
	"github.com/RiadZX/lolstat/internal/ui/pages"
	w "github.com/RiadZX/lolstat/internal/ui/widgets"
)

type category int

const (
	catMatch category = iota
	catPlayer
	catChamp
	catPage
	catAction
)

func (c category) tag() string {
	return [...]string{"MATCH", "PLAYER", "CHAMP", "PAGE", "ACTION"}[c]
}

func (c category) heading() string {
	return [...]string{"MATCHES", "PLAYERS", "CHAMPIONS", "PAGES", "ACTIONS"}[c]
}

func (c category) color() rgb {
	return [...]rgb{cGold, cPurple, cTeal, cBlue, cOrange}[c]
}

// paletteItem is one thing the palette can do.
type paletteItem struct {
	cat      category
	title    string
	titleCol rgb    // zero means default
	sub      string // shown dimmed on the right
	keys     string // extra searchable text (dates, ids, queue names)
	key      string // keyboard shortcut hint, if any
	run      func(a *App) tea.Cmd
}

// paletteHit is an item that matched the query.
type paletteHit struct {
	item  *paletteItem
	score int
	pos   []int // matched rune positions in item.title
}

type palette struct {
	open    bool
	query   []rune
	sel     int
	scroll  int
	players []store.PlayerHit
	matches []store.MatchHit
	items   []paletteItem
	hits    []paletteHit
	openAt  time.Time
	lookup  paletteItem // "look up Name#TAG", made from the query
}

type paletteIndexMsg struct {
	players []store.PlayerHit
	matches []store.MatchHit
}

func loadPaletteIndex(st *store.Store) tea.Cmd {
	return func() tea.Msg {
		var m paletteIndexMsg
		m.players, _ = st.SearchPlayers(2000)
		m.matches, _ = st.RecentMatches(300)
		return m
	}
}

// openPalette shows the palette and refreshes its index.
func (a *App) openPalette() tea.Cmd {
	a.pal.open = true
	a.pal.query = nil
	a.pal.sel = 0
	a.pal.scroll = 0
	a.pal.openAt = a.now()
	a.rebuildPalette()
	return tea.Batch(loadPaletteIndex(a.ctx.Store), a.animate())
}

// rebuildPalette regenerates the item list from the current state.
func (a *App) rebuildPalette() {
	p := &a.pal
	p.items = p.items[:0]
	add := func(it paletteItem) { p.items = append(p.items, it) }

	// matches: from the ontology when there is one, otherwise from the games table
	if len(p.matches) > 0 {
		for _, m := range p.matches {
			m := m
			res, rc := "LOSS", cRed
			if m.Win {
				res, rc = "WIN", cGreen
			}
			champ := m.Champion
			if champ == "" {
				champ = "?"
			}
			q := analytics.QueueName(m.QueueID, m.Mode)
			add(paletteItem{cat: catMatch, title: champ + " " + res + " " + kda(m.Kills, m.Deaths, m.Assists), titleCol: rc,
				sub:  q + " · " + m.CreatedAt.Format("Jan 02 15:04"),
				keys: m.MatchID + " " + q + " " + m.CreatedAt.Format("Monday January 02 2006"),
				run:  func(*App) tea.Cmd { return pages.Send(pages.OpenMatch{MatchID: m.MatchID, GameID: m.GameID}) }})
		}
	} else {
		for i, g := range a.ctx.AllGames {
			if i == 300 {
				break
			}
			g := g
			res, rc := "LOSS", cRed
			if g.Win {
				res, rc = "WIN", cGreen
			}
			q := analytics.QueueName(g.QueueID, g.Mode)
			add(paletteItem{cat: catMatch, title: g.Champion + " " + res + " " + kda(g.Kills, g.Deaths, g.Assists), titleCol: rc,
				sub:  q + " · " + g.CreatedAt.Format("Jan 02 15:04"),
				keys: strconv.FormatInt(g.GameID, 10) + " " + q + " " + g.CreatedAt.Format("Monday January 02 2006"),
				run:  func(*App) tea.Cmd { return pages.Send(pages.OpenMatch{GameID: g.GameID}) }})
		}
	}

	for _, pl := range p.players {
		pl := pl
		sub := ""
		switch {
		case pl.Self:
			sub = "you"
		case pl.Games > 0:
			sub = "met " + strconv.Itoa(pl.Games) + "× · " + strconv.Itoa(pl.With) + " with · " + strconv.Itoa(pl.Against) + " vs"
		}
		if !pl.LastSeen.IsZero() && !pl.Self {
			sub += " · " + pl.LastSeen.Format("Jan 02")
		}
		add(paletteItem{cat: catPlayer, title: pl.RiotID, sub: sub,
			run: func(*App) tea.Cmd { return pages.Send(pages.OpenPlayer{PUUID: pl.PUUID}) }})
	}

	champsTab := a.pageIndex("Champions")
	for _, ch := range analytics.ByChampion(analytics.Filter(a.ctx.AllGames, analytics.FilterAll), analytics.SortGames) {
		add(paletteItem{cat: catChamp, title: ch.Champion,
			sub: strconv.Itoa(ch.Games) + " games · " + analytics.Pct(ch.WinRate) + " WR · " + strconv.FormatFloat(ch.KDA, 'f', 2, 64) + " KDA",
			run: func(a *App) tea.Cmd { return a.switchTab(champsTab) }})
	}

	for i, pg := range a.pages {
		i := i
		add(paletteItem{cat: catPage, title: "Go to " + pg.Title(), key: strconv.Itoa(i + 1),
			run: func(a *App) tea.Cmd { return a.switchTab(i) }})
	}

	add(paletteItem{cat: catAction, title: "Sync match history", sub: "pull new games from the client", key: "r",
		run: func(a *App) tea.Cmd { return a.doSync() }})
	add(paletteItem{cat: catAction, title: "Cycle queue filter", sub: "now: " + a.ctx.Filter.String(), key: "f",
		run: func(a *App) tea.Cmd { return a.cycleFilter() }})
	add(paletteItem{cat: catAction, title: "Toggle auto-switch to Live", sub: "now: " + onOff(a.autoLive), key: "a",
		run: func(a *App) tea.Cmd { a.autoLive = !a.autoLive; return a.toast("Auto-live "+onOff(a.autoLive), false) }})
	if len(a.stack) > 0 {
		add(paletteItem{cat: catAction, title: "Close detail screens", sub: "back to " + a.pages[a.active].Title(), key: "esc",
			run: func(a *App) tea.Cmd { a.stack = nil; return nil }})
	}
	add(paletteItem{cat: catAction, title: "Keyboard help", key: "?",
		run: func(a *App) tea.Cmd { a.showHelp = true; return nil }})
	add(paletteItem{cat: catAction, title: "Quit lolstat", key: "q",
		run: func(*App) tea.Cmd { return tea.Quit }})

	a.filterPalette()
}

func kda(k, d, as int) string {
	return strconv.Itoa(k) + "/" + strconv.Itoa(d) + "/" + strconv.Itoa(as)
}

// filterPalette ranks items against the query.
func (a *App) filterPalette() {
	p := &a.pal
	p.hits = p.hits[:0]
	q := strings.TrimSpace(string(p.query))
	if q == "" {
		// a curated start screen: recent matches, pages, actions
		n := 0
		for i := range p.items {
			it := &p.items[i]
			if it.cat == catMatch && n < 5 {
				n++
				p.hits = append(p.hits, paletteHit{item: it})
			}
		}
		for i := range p.items {
			if c := p.items[i].cat; c == catPage || c == catAction {
				p.hits = append(p.hits, paletteHit{item: &p.items[i]})
			}
		}
	} else {
		// a Riot ID: offer to look the player up through the client
		if name, tag, ok := strings.Cut(q, "#"); ok && strings.TrimSpace(name) != "" && strings.TrimSpace(tag) != "" && a.ctx.LCU != nil {
			id := strings.TrimSpace(name) + "#" + strings.TrimSpace(tag)
			p.lookup = paletteItem{cat: catAction, title: "Look up " + id, sub: "rank and last 20 games, from the League client",
				run: func(*App) tea.Cmd { return pages.Send(pages.Push{Page: pages.NewLookup(id)}) }}
			p.hits = append(p.hits, paletteHit{item: &p.lookup, score: 1 << 20})
		}
		for i := range p.items {
			it := &p.items[i]
			s, pos, ok := fuzzy(q, it.title)
			if !ok {
				// every word somewhere in the title, details or category
				if !allWords(q, it.title+" "+it.sub+" "+it.keys+" "+it.cat.tag()+" "+it.cat.heading()) {
					continue
				}
				s, pos = 40, nil
			}
			s -= len([]rune(it.title)) / 3 // shorter, more exact titles first
			p.hits = append(p.hits, paletteHit{item: it, score: s, pos: pos})
		}
		sort.SliceStable(p.hits, func(i, j int) bool { return p.hits[i].score > p.hits[j].score })
		if len(p.hits) > 40 {
			p.hits = p.hits[:40]
		}
		// group by category, groups ordered by their best hit
		order := map[category]int{}
		for i, h := range p.hits {
			if _, ok := order[h.item.cat]; !ok {
				order[h.item.cat] = i
			}
		}
		sort.SliceStable(p.hits, func(i, j int) bool { return order[p.hits[i].item.cat] < order[p.hits[j].item.cat] })
	}
	if p.sel >= len(p.hits) {
		p.sel = max(0, len(p.hits)-1)
	}
}

// fuzzy matches query against target as a case-insensitive subsequence and
// scores it: consecutive runs, word starts and an early first match score
// higher. pos holds the matched rune indexes.
func fuzzy(query, target string) (score int, pos []int, ok bool) {
	q := []rune(strings.ToLower(query))
	t := []rune(target)
	tl := []rune(strings.ToLower(target))
	if len(q) == 0 {
		return 0, nil, true
	}
	// prefer a contiguous substring match when there is one
	if i := strings.Index(string(tl), string(q)); i >= 0 {
		ri := len([]rune(string(tl)[:i]))
		pos = make([]int, len(q))
		for k := range q {
			pos[k] = ri + k
		}
		score = 100 + len(q)*12 - ri
		if ri == 0 {
			score += 60
		} else if isBoundary(t, ri) {
			score += 35
		}
		if len(q) == len(t) {
			score += 50
		}
		return score, pos, true
	}
	qi, last := 0, -2
	for i := 0; i < len(tl) && qi < len(q); i++ {
		if tl[i] != q[qi] {
			continue
		}
		s := 10
		if i == last+1 {
			s += 15
		}
		if isBoundary(t, i) {
			s += 20
		}
		if i == 0 {
			s += 10
		}
		score += s
		pos = append(pos, i)
		last = i
		qi++
	}
	if qi < len(q) {
		return 0, nil, false
	}
	score -= (pos[len(pos)-1] - pos[0]) - len(q) // spread penalty
	return score, pos, true
}

// allWords reports whether every space-separated word of q occurs in s.
func allWords(q, s string) bool {
	s = strings.ToLower(s)
	for _, f := range strings.Fields(strings.ToLower(q)) {
		if !strings.Contains(s, f) {
			return false
		}
	}
	return true
}

func isBoundary(t []rune, i int) bool {
	if i == 0 {
		return true
	}
	p, c := t[i-1], t[i]
	return !unicode.IsLetter(p) && !unicode.IsDigit(p) || unicode.IsLower(p) && unicode.IsUpper(c)
}

// paletteKey handles a key while the palette is open.
func (a *App) paletteKey(k tea.KeyMsg) tea.Cmd {
	p := &a.pal
	switch k.Type {
	case tea.KeyEsc:
		if len(p.query) > 0 {
			p.query = nil
			p.sel, p.scroll = 0, 0
			a.filterPalette()
			return nil
		}
		p.open = false
		return nil
	case tea.KeyCtrlK, tea.KeyCtrlC:
		p.open = false
		return nil
	case tea.KeyEnter:
		if p.sel < len(p.hits) {
			it := p.hits[p.sel].item
			p.open = false
			return it.run(a)
		}
		return nil
	case tea.KeyUp, tea.KeyCtrlP, tea.KeyShiftTab:
		p.sel = (p.sel - 1 + max(1, len(p.hits))) % max(1, len(p.hits))
		return nil
	case tea.KeyDown, tea.KeyCtrlN, tea.KeyTab:
		p.sel = (p.sel + 1) % max(1, len(p.hits))
		return nil
	case tea.KeyPgUp:
		p.sel = max(0, p.sel-8)
		return nil
	case tea.KeyPgDown:
		p.sel = min(max(0, len(p.hits)-1), p.sel+8)
		return nil
	case tea.KeyBackspace:
		if len(p.query) > 0 {
			p.query = p.query[:len(p.query)-1]
		}
	case tea.KeyCtrlU, tea.KeyCtrlW:
		p.query = nil
	case tea.KeySpace:
		p.query = append(p.query, ' ')
	case tea.KeyRunes:
		p.query = append(p.query, k.Runes...)
	default:
		return nil
	}
	p.sel, p.scroll = 0, 0
	a.filterPalette()
	return nil
}

// paletteBox renders the palette, at most maxH lines tall.
func (a *App) paletteBox(maxW, maxH int) []string {
	p := &a.pal
	bw := min(maxW, max(64, maxW*3/5))
	inner := bw - 2
	border := cGold.lerp(cGoldDk, 0.25)
	bc := func(s string) string { return paint(s, border) }
	var out []string

	// title bar
	title := " ⌘ COMMAND "
	count := " " + strconv.Itoa(len(p.hits)) + " results "
	if strings.TrimSpace(string(p.query)) == "" {
		count = " " + strconv.Itoa(len(p.items)) + " indexed "
	}
	fill := inner - 1 - w.Width(title) - w.Width(count) - 1
	out = append(out, bc("╭─")+paintB(title, cGoldHi)+bc(strings.Repeat("─", max(0, fill)))+paint(count, cMuted)+bc("─╮"))

	// input line
	cursor := "▏"
	if a.ctx.Blink {
		cursor = " "
	}
	var in string
	if len(p.query) == 0 {
		in = paint(cursor, cGoldHi) + paint("search matches, players, champions, pages, actions…", cDim)
	} else {
		in = paintB(string(p.query), cGoldHi) + paint(cursor, cGoldHi)
	}
	out = append(out, bc("│")+w.Fit(" "+paintB("❯ ", cTeal)+in, inner)+bc("│"))
	out = append(out, bc("├"+strings.Repeat("─", inner)+"┤"))

	// result rows: headings plus items
	type row struct {
		hit  int // -1 for a heading
		head category
	}
	var rows []row
	selRow := 0
	for i, h := range p.hits {
		if i == 0 || h.item.cat != p.hits[i-1].item.cat {
			rows = append(rows, row{hit: -1, head: h.item.cat})
		}
		if i == p.sel {
			selRow = len(rows)
		}
		rows = append(rows, row{hit: i})
	}
	listH := max(3, min(len(rows), maxH-6))
	if len(rows) == 0 {
		listH = 3
	}
	if selRow < p.scroll+1 {
		p.scroll = max(0, selRow-1) // keep the heading above visible
	}
	if selRow >= p.scroll+listH {
		p.scroll = selRow - listH + 1
	}
	p.scroll = max(0, min(p.scroll, max(0, len(rows)-listH)))

	for r := 0; r < listH; r++ {
		i := p.scroll + r
		var line string
		switch {
		case len(rows) == 0 && r == 1:
			line = w.Center(paint("no matches for “"+string(p.query)+"”", cMuted), inner)
		case i >= len(rows):
			line = strings.Repeat(" ", inner)
		case rows[i].hit < 0:
			h := rows[i].head
			lab := " " + h.heading() + " "
			line = paint("  ◆", h.color()) + paintB(lab, h.color().lerp(cMuted, 0.3)) +
				paint(strings.Repeat("─", max(0, inner-4-w.Width(lab)-1)), cFaint) + " "
		default:
			line = a.paletteRow(p.hits[rows[i].hit], rows[i].hit == p.sel, inner)
		}
		sb := bc("│")
		if len(rows) > listH && i < len(rows) {
			// scrollbar in the right border
			pos := p.scroll * listH / len(rows)
			size := max(1, listH*listH/len(rows))
			if r >= pos && r < pos+size {
				sb = paint("┃", cGold)
			}
		}
		out = append(out, bc("│")+w.Fit(line, inner)+sb)
	}

	// footer hints
	out = append(out, bc("├"+strings.Repeat("─", inner)+"┤"))
	hint := func(k, d string) string { return paintB(k, cGold) + paint(" "+d, cMuted) }
	hints := " " + hint("↑↓", "navigate") + paint("  ·  ", cFaint) + hint("⏎", "open") + paint("  ·  ", cFaint) +
		hint("esc", "close") + paint("  ·  ", cFaint) + hint("tab", "next")
	out = append(out, bc("│")+w.Fit(hints, inner)+bc("│"))
	out = append(out, bc("╰"+strings.Repeat("─", inner)+"╯"))
	return out
}

// paletteRow draws one result: tag pill, highlighted title, dim detail, key.
func (a *App) paletteRow(h paletteHit, sel bool, wd int) string {
	it := h.item
	bg := cPanel
	if sel {
		bg = hex("#1F2E44")
	}
	on := bg.bgSeq()
	cellStyle := func(s string, c rgb, bold bool) string {
		pre := on + c.seq()
		if bold {
			pre = "\x1b[1m" + pre
		}
		return pre + s + reset
	}
	marker := cellStyle("  ", cWhite, false)
	if sel {
		marker = cellStyle("▌", cGold, false) + cellStyle(" ", cWhite, false)
	}
	tc := it.cat.color()
	pill := "\x1b[1m" + tc.bgSeq() + hex("#0B0F16").seq() + " " + padRight(it.cat.tag(), 6) + " " + reset

	// title with matched runes highlighted
	base := cGoldHi.lerp(cMuted, 0.15)
	if !sel {
		base = hex("#C9D1DC")
	}
	hl := map[int]bool{}
	for _, p := range h.pos {
		hl[p] = true
	}
	var tb strings.Builder
	for i, r := range []rune(it.title) {
		c, bold := base, sel
		if it.titleCol != (rgb{}) && isResultWord(it.title, i) {
			c, bold = it.titleCol, true
		}
		if hl[i] {
			c, bold = cTeal.lerp(cWhite, 0.25), true
			tb.WriteString("\x1b[4m")
		}
		tb.WriteString(cellStyle(string(r), c, bold))
	}
	title := tb.String()

	right := ""
	if it.key != "" {
		right = cellStyle(" "+it.key+" ", cGold, true)
	}
	sub := ""
	if it.sub != "" {
		sub = cellStyle(it.sub, cMuted, false)
	}
	left := marker + pill + cellStyle(" ", cWhite, false) + title
	space := wd - w.Width(left) - w.Width(right) - 1
	if sub != "" && space > 6 {
		sw := min(w.Width(sub), space-2)
		subFit := cellStyle(w.Fit(it.sub, sw), cMuted, false)
		left += cellStyle(strings.Repeat(" ", space-sw), cWhite, false) + subFit
	} else if space > 0 {
		left += cellStyle(strings.Repeat(" ", space), cWhite, false)
	}
	return w.Fit(left+right+cellStyle(" ", cWhite, false), wd)
}

// isResultWord reports whether rune i of a match title is in "WIN"/"LOSS".
func isResultWord(title string, i int) bool {
	for _, word := range []string{" WIN ", " LOSS "} {
		if j := strings.Index(title, word); j >= 0 {
			rj := len([]rune(title[:j]))
			if i > rj && i < rj+len(word)-1 {
				return true
			}
		}
	}
	return false
}

func padRight(s string, n int) string {
	if len(s) >= n {
		return s
	}
	return s + strings.Repeat(" ", n-len(s))
}

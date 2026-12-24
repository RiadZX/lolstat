package pages

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/RiadZX/lolstat/internal/analytics"
	"github.com/RiadZX/lolstat/internal/control"
	"github.com/RiadZX/lolstat/internal/model"
	"github.com/RiadZX/lolstat/internal/source/opgg"
	"github.com/RiadZX/lolstat/internal/store"
	w "github.com/RiadZX/lolstat/internal/ui/widgets"
)

// The Draft page doubles as a remote for champion select: browse champions
// with their OP.GG page and your own record, hover one with ⏎, lock it in
// (or ban it) with L pressed twice, and send OP.GG's runes and summoner
// spells to the client with R and F.

func (p *Draft) Help() []Binding {
	return []Binding{{"↑↓", "choose a champion"}, {"/", "search every champion"}, {"⏎", "hover it in the client"},
		{"L L", "lock in / ban (press twice)"}, {"R", "import OP.GG runes for your champion"}, {"F", "set OP.GG summoner spells"},
		{"c", "its counters and how to beat them"}, {"D", "your deep dive on it"}, {"b", "OP.GG / your recent games"}, {"p", "lane for OP.GG (blind pick)"}}
}

// Capturing is true while the search box takes the keys.
func (p *Draft) Capturing() bool { return p.searching }

type draftActionDone struct {
	msg string
	err error
}

type draftPickable struct {
	key string
	ids map[int]bool
}

type draftSpells struct{ names map[int]string }

// choice is one row of the champion picker.
type choice struct {
	id    int
	you   store.Record // the user's games on it (in this position when known)
	vs    store.Record // the user on it against the enemy's picks
	fit   bool
	taken bool   // picked or banned already
	note  string // why it is suggested
}

// draftPos is the position OP.GG data is fetched for: the assigned one, or
// the override chosen with p in blind queues.
func (p *Draft) draftPos(cs *model.ChampSelect) string {
	if me, ok := cs.Me(); ok && me.Position != "" {
		return map[string]string{"top": "TOP", "jungle": "JUNGLE", "middle": "MIDDLE", "bottom": "BOTTOM", "utility": "UTILITY"}[strings.ToLower(me.Position)]
	}
	return metaPositions[p.posPick]
}

// banMode reports whether the user's current turn is a ban.
func banMode(cs *model.ChampSelect) bool {
	a, now, ok := control.MyAction(cs)
	return ok && now && a.Type == "ban"
}

func takenSet(cs *model.ChampSelect) map[int]bool {
	taken := map[int]bool{}
	for _, m := range cs.Members {
		if m.ChampionID != 0 && !(m.Team == 1 && m.CellID == cs.MyCell) {
			taken[m.ChampionID] = true
		}
	}
	mine, theirs := cs.Bans()
	for _, id := range append(mine, theirs...) {
		taken[id] = true
	}
	return taken
}

// choices is what the picker lists: search results, ban suggestions during
// the user's ban, otherwise the user's pool for the position.
func (p *Draft) choices(ctx *Context, cs *model.ChampSelect) []choice {
	taken := takenSet(cs)
	pool := map[int]store.PoolChamp{}
	for _, c := range p.intel.Pool {
		pool[c.ChampionID] = c
	}
	mk := func(id int, note string) choice {
		c := choice{id: id, taken: taken[id], note: note}
		if pc, ok := pool[id]; ok {
			c.you, c.vs = pc.Record, pc.VsPicks
		}
		return c
	}
	var out []choice
	if q := strings.ToLower(strings.TrimSpace(string(p.search))); q != "" {
		real := champIDs(ctx)
		for id, name := range ctx.ChampNames {
			if real[name] != id || (p.pickable != nil && !p.pickable[id]) {
				continue
			}
			n := strings.ToLower(name)
			if strings.Contains(n, q) || strings.Contains(strings.ReplaceAll(strings.ReplaceAll(n, "'", ""), " ", ""), q) {
				out = append(out, mk(id, ""))
			}
		}
		sort.Slice(out, func(i, j int) bool {
			a, b := strings.ToLower(champName(ctx, out[i].id)), strings.ToLower(champName(ctx, out[j].id))
			if pa, pb := strings.HasPrefix(a, q), strings.HasPrefix(b, q); pa != pb {
				return pa
			}
			if out[i].you.Games != out[j].you.Games {
				return out[i].you.Games > out[j].you.Games
			}
			return a < b
		})
		return out
	}
	if banMode(cs) {
		seen := map[int]bool{}
		add := func(id int, note string) {
			if id != 0 && !seen[id] && !taken[id] {
				seen[id] = true
				out = append(out, mk(id, note))
			}
		}
		for _, n := range p.intel.Nemeses {
			add(n.ChampionID, fmt.Sprintf("you're %d-%d vs it in lane", n.Wins, n.Games-n.Wins))
		}
		if p.ogMine.ready() {
			for _, c := range p.ogMine.a.BeatenBy {
				add(champID(ctx, c.Name), "counters "+champName(ctx, p.myChamp(cs))+" ("+pct(c.MyWinRate)+" for you)")
			}
		}
		for _, c := range p.intel.Pool { // not banning your own champions: listed last, marked
			_ = c
		}
		return out
	}
	for i, c := range p.intel.Pool {
		ch := mk(c.ChampionID, "")
		ch.fit = i == 0 && !taken[c.ChampionID]
		out = append(out, ch)
	}
	// best fit first: the pool comes sorted by record against their picks
	return out
}

// myChamp is the champion the user hovers or locked, 0 if none.
func (p *Draft) myChamp(cs *model.ChampSelect) int {
	if me, ok := cs.Me(); ok {
		id, _ := me.Champion()
		return id
	}
	return 0
}

func champID(ctx *Context, name string) int { return champIDs(ctx)[name] }

func (p *Draft) setStatus(msg string, bad bool) {
	p.status, p.statusBad, p.statusAt = msg, bad, time.Now()
}

func (p *Draft) Update(msg tea.Msg, ctx *Context) tea.Cmd {
	var cmds []tea.Cmd
	switch m := msg.(type) {
	case draftIntelLoaded:
		if m.key == p.pending {
			p.intel, p.key, p.loaded, p.pending = m.intel, m.key, true, ""
		}
	case opggLoaded:
		p.og.take(m)
		p.ogMine.take(m)
	case draftPickable:
		if m.key == p.pickFor {
			p.pickable = m.ids
		}
	case draftSpells:
		p.spells = m.names
	case draftActionDone:
		p.busy = false
		if m.err != nil {
			p.setStatus("✗ "+m.err.Error(), true)
		} else {
			p.setStatus("✓ "+m.msg, false)
		}
	case tea.KeyMsg:
		if cmd := p.onKey(m, ctx); cmd != nil {
			cmds = append(cmds, cmd)
		}
	}
	if ctx.Draft == nil {
		p.search, p.searching, p.armed = nil, false, 0
		return tea.Batch(cmds...)
	}
	cs := ctx.Draft
	st := ctx.Store
	if p.spells == nil && st != nil {
		p.spells = map[int]string{}
		cmds = append(cmds, func() tea.Msg { n, _ := st.Names("spell"); return draftSpells{names: n} })
	}
	// intel for the current picks
	if st != nil {
		pos, mine, allies, enemies, puuids, key := draftQuery(cs)
		if key != p.key && key != p.pending {
			p.pending = key
			cmds = append(cmds, func() tea.Msg {
				in, _ := st.DraftIntel(pos, mine, allies, enemies, puuids)
				return draftIntelLoaded{key: key, intel: in}
			})
		}
	}
	// which champions the client allows, per game and action type
	if ctx.Control != nil {
		ban := banMode(cs)
		key := fmt.Sprint(cs.GameID, ban)
		if key != p.pickFor {
			p.pickFor, p.pickable = key, nil
			c := ctx.Control
			cmds = append(cmds, func() tea.Msg {
				cx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()
				ids, err := control.Pickable(cx, c, ban)
				if err != nil {
					return nil
				}
				return draftPickable{key: key, ids: ids}
			})
		}
	}
	// OP.GG pages: the champion under the cursor and the user's own
	pos := p.draftPos(cs)
	rows := p.choices(ctx, cs)
	p.cursor = min(p.cursor, max(0, len(rows)-1))
	if p.cursor < len(rows) {
		cmds = append(cmds, p.og.want(ctx, champName(ctx, rows[p.cursor].id), pos))
	}
	if id := p.myChamp(cs); id != 0 {
		cmds = append(cmds, p.ogMine.want(ctx, champName(ctx, id), pos))
	}
	return tea.Batch(cmds...)
}

// key handles the page's keys; actions run in the background.
func (p *Draft) onKey(m tea.KeyMsg, ctx *Context) tea.Cmd {
	cs := ctx.Draft
	if cs == nil {
		return nil
	}
	rows := p.choices(ctx, cs)
	if p.searching {
		switch m.Type {
		case tea.KeyEsc:
			p.searching, p.search, p.cursor = false, nil, 0
		case tea.KeyEnter:
			p.searching = false
			return p.hover(ctx, rows)
		case tea.KeyBackspace:
			if len(p.search) > 0 {
				p.search = p.search[:len(p.search)-1]
				p.cursor = 0
			}
		case tea.KeyUp:
			p.cursor = max(0, p.cursor-1)
		case tea.KeyDown:
			p.cursor = min(max(0, len(rows)-1), p.cursor+1)
		case tea.KeyRunes, tea.KeySpace:
			p.search = append(p.search, m.Runes...)
			if m.Type == tea.KeySpace {
				p.search = append(p.search, ' ')
			}
			p.cursor = 0
		}
		return nil
	}
	switch m.String() {
	case "up", "k":
		p.cursor = max(0, p.cursor-1)
	case "down", "j":
		p.cursor = min(max(0, len(rows)-1), p.cursor+1)
	case "/":
		p.searching, p.search, p.cursor = true, nil, 0
	case "esc":
		if len(p.search) > 0 {
			p.search, p.cursor = nil, 0
		}
	case "enter":
		return p.hover(ctx, rows)
	case "L":
		return p.lock(ctx, rows)
	case "R":
		return p.runes(ctx)
	case "F":
		return p.summoners(ctx)
	case "c", "C":
		if p.cursor < len(rows) {
			if pos := p.draftPos(cs); pos != "" {
				id := rows[p.cursor].id
				return Send(Push{Page: NewCounters(champName(ctx, id), id, pos, "")})
			}
			p.setStatus("no lane yet: press p to pick the lane for counters", true)
		}
	case "D", "d":
		if p.cursor < len(rows) {
			id := rows[p.cursor].id
			return Send(Push{Page: NewChampionDetail(champName(ctx, id), id)})
		}
	case "b":
		p.panel = 1 - p.panel
	case "p":
		if me, ok := cs.Me(); !ok || me.Position == "" {
			p.posPick = p.posPick%(len(metaPositions)-1) + 1
		}
	}
	return nil
}

// act runs a client change in the background and reports how it went.
func (p *Draft) act(ctx *Context, label string, f func(context.Context, control.Client) (string, error)) tea.Cmd {
	if ctx.Control == nil {
		p.setStatus("✗ the League client can't be controlled from here", true)
		return nil
	}
	if p.busy {
		return nil
	}
	p.busy = true
	p.setStatus("… "+label, false)
	c := ctx.Control
	return func() tea.Msg {
		cx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		msg, err := f(cx, c)
		return draftActionDone{msg: msg, err: err}
	}
}

func (p *Draft) hover(ctx *Context, rows []choice) tea.Cmd {
	cs := ctx.Draft
	if p.cursor >= len(rows) {
		return nil
	}
	ch := rows[p.cursor]
	if ch.taken {
		p.setStatus("✗ "+champName(ctx, ch.id)+" is already picked or banned", true)
		return nil
	}
	a, _, ok := control.MyAction(cs)
	if !ok {
		p.setStatus("✗ nothing left for you to pick or ban", true)
		return nil
	}
	name, verb := champName(ctx, ch.id), "Hovering"
	if a.Type == "ban" {
		verb = "Marked for ban:"
	}
	return p.act(ctx, "hovering "+name, func(cx context.Context, c control.Client) (string, error) {
		return verb + " " + name + "   (L L to " + map[bool]string{true: "ban", false: "lock in"}[a.Type == "ban"] + ")", control.Hover(cx, c, a.ActionID, ch.id)
	})
}

// lock locks in (or bans) the champion under the cursor, or the hovered one
// when the cursor is on nothing. It needs L twice within three seconds.
func (p *Draft) lock(ctx *Context, rows []choice) tea.Cmd {
	cs := ctx.Draft
	a, now, ok := control.MyAction(cs)
	if !ok {
		p.setStatus("✗ nothing left for you to lock in", true)
		return nil
	}
	if !now {
		p.setStatus("✗ not your turn yet: ⏎ hovers it for now", true)
		return nil
	}
	id := 0
	if p.cursor < len(rows) {
		id = rows[p.cursor].id
	}
	if id == 0 || rows[p.cursor].taken {
		id = a.ChampionID // what the client has hovered
	}
	if id == 0 {
		p.setStatus("✗ choose a champion first", true)
		return nil
	}
	verb := map[bool]string{true: "BAN", false: "LOCK IN"}[a.Type == "ban"]
	if p.armed != id || time.Since(p.armedAt) > 3*time.Second {
		p.armed, p.armedAt = id, time.Now()
		p.setStatus("⚠ press L again to "+verb+" "+champName(ctx, id), true)
		return nil
	}
	p.armed = 0
	name := champName(ctx, id)
	return p.act(ctx, strings.ToLower(verb)+" "+name, func(cx context.Context, c control.Client) (string, error) {
		done := map[bool]string{true: "Banned ", false: "Locked in "}[a.Type == "ban"] + name
		return done, control.Lock(cx, c, a.ActionID, id)
	})
}

// runes sends OP.GG's most played rune page for the user's champion.
func (p *Draft) runes(ctx *Context) tea.Cmd {
	cs := ctx.Draft
	id := p.myChamp(cs)
	if id == 0 {
		p.setStatus("✗ hover or lock a champion first: runes are for your champion", true)
		return nil
	}
	if !p.ogMine.ready() {
		p.setStatus("✗ OP.GG runes for "+champName(ctx, id)+" aren't loaded yet", true)
		return nil
	}
	r := p.ogMine.a.Runes
	page := control.RunePage{Name: control.PagePrefix + " " + champName(ctx, id) + " " + p.draftPos(cs), PrimaryID: r.PrimaryID, SecondaryID: r.SecondaryID, PerkIDs: r.PerkIDs}
	keystone := ""
	if len(r.PrimaryRunes) > 0 {
		keystone = r.PrimaryRunes[0]
	}
	return p.act(ctx, "saving runes", func(cx context.Context, c control.Client) (string, error) {
		err := control.SaveRunes(cx, c, page)
		if errors.Is(err, control.ErrNoFreePage) {
			return "", err
		}
		return "Rune page \"" + page.Name + "\" saved and selected: " + keystone + " · " + r.Primary + " / " + r.Secondary, err
	})
}

// summoners sets OP.GG's summoner spells, Flash on the key it is on now.
func (p *Draft) summoners(ctx *Context) tea.Cmd {
	cs := ctx.Draft
	id := p.myChamp(cs)
	if id == 0 || !p.ogMine.ready() || len(p.ogMine.a.Spells.IDs) != 2 {
		p.setStatus("✗ hover a champion first, then wait for its OP.GG page", true)
		return nil
	}
	s := p.ogMine.a.Spells.IDs
	return p.act(ctx, "setting spells", func(cx context.Context, c control.Client) (string, error) {
		s1, s2, err := control.SetSpells(cx, c, cs, s[0], s[1])
		return "Summoner spells: " + p.spellName(s1) + " (D) + " + p.spellName(s2) + " (F)", err
	})
}

func (p *Draft) spellName(id int) string { return spellName(p.spells, id) }

// spellName names a summoner spell from the client's names, else from the
// common ones.
func spellName(names map[int]string, id int) string {
	if n := names[id]; n != "" {
		return n
	}
	return map[int]string{4: "Flash", 14: "Ignite", 12: "Teleport", 11: "Smite", 7: "Heal", 3: "Exhaust", 21: "Barrier", 6: "Ghost", 1: "Cleanse"}[id]
}

func (p *Draft) View(ctx *Context, width, height int) string {
	t := ctx.Theme
	if ctx.Draft == nil {
		msg := []string{"", t.Big.Render("Waiting for champion select"), "",
			t.Label.Render("This page opens by itself when champion select starts. From here you can browse champions"),
			t.Label.Render("with your record and their OP.GG page, hover and lock in or ban, and send runes and summoner"),
			t.Label.Render("spells to the client:   ⏎ hover   L L lock in / ban   R runes   F spells   / search"),
			"", t.Faint.Render("Names the client hides in champion select are never looked up. Nothing is locked in, banned or"),
			t.Faint.Render("changed in the client without your key press, and lolstat only replaces rune pages it made itself.")}
		return box(t, "Draft", "", strings.Join(msg, "\n"), width, height)
	}
	cs := ctx.Draft
	head := p.header(ctx, cs, width)
	bar := p.statusBar(ctx, cs, width)
	topH := 10
	cols := w.Split(width, 5, 7, 5)
	top := w.Row(p.team(ctx, cs, 1, cols[0], topH), p.mine(ctx, cs, cols[1], topH), p.team(ctx, cs, 2, cols[2], topH))
	restH := height - 2 - topH
	if restH < 6 {
		return w.Block(head+"\n"+bar+"\n"+top, width, height)
	}
	var bottom string
	if width >= 140 {
		bc := w.Split(width, 9, 9, 6)
		mid := p.opggPanel(ctx, cs, bc[1], restH)
		if p.panel == 1 {
			mid = p.recent(ctx, cs, bc[1], restH)
		}
		bottom = w.Row(p.picker(ctx, cs, bc[0], restH), mid, p.intelPanel(ctx, cs, bc[2], restH))
	} else {
		bc := w.Split(width, 1, 1)
		mid := p.opggPanel(ctx, cs, bc[1], restH)
		if p.panel == 1 {
			mid = p.intelPanel(ctx, cs, bc[1], restH)
		}
		bottom = w.Row(p.picker(ctx, cs, bc[0], restH), mid)
	}
	return w.Block(head+"\n"+bar+"\n"+top+"\n"+bottom, width, height)
}

// statusBar says whose turn it is and what the last action did.
func (p *Draft) statusBar(ctx *Context, cs *model.ChampSelect, width int) string {
	t := ctx.Theme
	a, now, ok := control.MyAction(cs)
	var left string
	switch {
	case ok && now && a.Type == "ban":
		left = lipgloss.NewStyle().Background(t.Red).Foreground(lipgloss.Color("#0B0F16")).Bold(true).Render(" ▶ YOUR BAN ") +
			t.Label.Render("  ⏎ mark   L L ban")
	case ok && now:
		left = lipgloss.NewStyle().Background(t.Gold).Foreground(lipgloss.Color("#0B0F16")).Bold(true).Render(" ▶ YOUR PICK ") +
			t.Label.Render("  ⏎ hover   L L lock in   R runes   F spells")
	case ok:
		left = t.Faint.Render(" waiting for your turn · ⏎ hovers to show your team · R runes · F spells")
	default:
		left = t.Win.Render(" ✓ locked in") + t.Faint.Render(" · R runes · F spells")
	}
	if ctx.Control == nil {
		left = t.Faint.Render(" read-only: the League client can't be controlled from here")
	}
	right := ""
	if p.status != "" && time.Since(p.statusAt) < 12*time.Second {
		st := t.Value
		if p.statusBad {
			st = t.Warn
		}
		right = st.Render(p.status) + " "
	}
	gap := width - w.Width(left) - w.Width(right)
	if gap < 1 {
		if right != "" {
			return w.Fit(" "+right, width)
		}
		return w.Fit(left, width)
	}
	return left + strings.Repeat(" ", gap) + right
}

// picker is the champion list: pool, ban suggestions or search results.
func (p *Draft) picker(ctx *Context, cs *model.ChampSelect, width, height int) string {
	t := ctx.Theme
	iw, ih := boxInner(width, height)
	pos := p.draftPos(cs)
	title, note := "Your pool", "★ best fit · / search all"
	if pos != "" {
		title += " · " + pos
	}
	if banMode(cs) {
		title, note = "Ban suggestions", "/ search all"
	}
	q := string(p.search)
	if p.searching || q != "" {
		title, note = "Search", "⏎ hover · esc clear"
	}
	rows := p.choices(ctx, cs)
	var lines []string
	if p.searching || q != "" {
		cursor := ""
		if p.searching && ctx.Blink {
			cursor = "▏"
		}
		lines = append(lines, t.Accent.Render("⌕ ")+t.Value.Render(q)+t.Accent.Render(cursor)+t.Faint.Render(fmt.Sprintf("   %d champions", len(rows))))
	}
	cw := max(8, iw-2-7-10-12)
	lines = append(lines, t.Faint.Render("  "+w.Fit("CHAMPION", cw)+w.FitRight("YOUR", 7)+w.FitRight("RECORD", 10)+w.FitRight("VS PICKS", 12)))
	if !p.loaded {
		lines = append(lines, t.Faint.Render("  loading…"))
	}
	if len(rows) == 0 && p.loaded {
		switch {
		case q != "":
			lines = append(lines, t.Faint.Render("  no champion matches"))
		case banMode(cs):
			lines = append(lines, t.Faint.Render("  no suggestions yet: / to search"))
		default:
			lines = append(lines, t.Faint.Render("  no games in this position yet: / to search every champion"))
		}
	}
	body := ih - len(lines)
	if banMode(cs) && len(rows) > 0 {
		body -= 2 // room for the reason line
	}
	if p.cursor < p.offset {
		p.offset = p.cursor
	}
	if body > 0 && p.cursor >= p.offset+body {
		p.offset = p.cursor - body + 1
	}
	hovered := p.myChamp(cs)
	for i := p.offset; i < len(rows) && i < p.offset+body; i++ {
		c := rows[i]
		name := champName(ctx, c.id)
		if c.fit {
			name += " ★"
		}
		if c.id == hovered {
			name += " ◂"
		}
		ns := t.Value
		switch {
		case c.taken:
			ns = t.Faint.Strikethrough(true)
		case i == p.cursor:
			ns = t.Me
		}
		mark := "  "
		if i == p.cursor {
			mark = t.Accent.Render("▌ ")
		}
		games := t.Faint.Render(w.FitRight("—", 7))
		if c.you.Games > 0 {
			games = t.Label.Render(w.FitRight(itoa(c.you.Games), 7))
		}
		lines = append(lines, mark+ns.Render(w.Fit(name, cw))+games+w.FitRight(draftRec(t, c.you), 10)+w.FitRight(draftRec(t, c.vs), 12))
	}
	if banMode(cs) && p.cursor < len(rows) && rows[p.cursor].note != "" {
		lines = append(lines, "", t.Warn.Render("  why: ")+t.Label.Render(rows[p.cursor].note))
	}
	// under the list: your last games on the champion under the cursor
	if p.cursor < len(rows) {
		if free := ih - len(lines) - 3; free >= 2 {
			id := rows[p.cursor].id
			if recent := recentOn(ctx, id, iw, free); len(recent) > 0 {
				lines = append(lines, "", t.Accent.Render("  YOUR LAST GAMES ON "+strings.ToUpper(champName(ctx, id))))
				lines = append(lines, recent...)
			} else {
				lines = append(lines, "", t.Faint.Render("  no recorded games on "+champName(ctx, id)+" yet"))
			}
		}
	}
	return box(t, title, note, strings.Join(lines, "\n"), width, height)
}

// opggPanel is OP.GG's page for the champion under the cursor.
func (p *Draft) opggPanel(ctx *Context, cs *model.ChampSelect, width, height int) string {
	t := ctx.Theme
	iw, ih := boxInner(width, height)
	rows := p.choices(ctx, cs)
	title := "OP.GG"
	if ctx.OPGG == nil {
		return box(t, title, "", t.Faint.Render("Offline: started with --offline."), width, height)
	}
	if p.cursor >= len(rows) {
		return box(t, title, "", t.Faint.Render("Choose a champion on the left."), width, height)
	}
	id := rows[p.cursor].id
	name := champName(ctx, id)
	pos := p.draftPos(cs)
	if pos == "" {
		return box(t, title, "", t.Faint.Render("No lane assigned: press p to pick the lane\nOP.GG should show "+name+" for."), width, height)
	}
	tier := strings.ToUpper(opggTier(ctx)[:1]) + strings.ReplaceAll(opggTier(ctx)[1:], "_plus", "+")
	title = "OP.GG · " + name + " " + strings.ToLower(pos)
	note := tier
	if !p.og.loaded {
		return box(t, title, note, t.Faint.Render("asking OP.GG…"), width, height)
	}
	if p.og.err != nil {
		msg := "OP.GG can't be reached right now."
		if errors.Is(p.og.err, opgg.ErrNotFound) {
			msg = "OP.GG has no " + strings.ToLower(pos) + " data for " + name + "."
		}
		return box(t, title, note, t.Faint.Render(msg), width, height)
	}
	a := p.og.a
	// matchups, with the enemy's picks first
	enemy := map[string]bool{}
	for _, m := range cs.Members {
		if m.Team == 2 && m.ChampionID != 0 {
			enemy[champName(ctx, m.ChampionID)] = true
		}
	}
	lines := opggLines(ctx, a, iw, ih, p.spells, enemy, true)
	if !p.og.at.IsZero() && time.Since(p.og.at) > time.Hour {
		lines = append(lines, "", t.Faint.Render("fetched "+analytics_ago(p.og.at)))
	}
	if len(lines) > ih {
		lines = lines[:ih]
	}
	return box(t, title, note, strings.Join(lines, "\n"), width, height)
}

func analytics_ago(at time.Time) string {
	d := time.Since(at)
	switch {
	case d < time.Hour:
		return itoa(int(d.Minutes())) + "m ago"
	case d < 48*time.Hour:
		return itoa(int(d.Hours())) + "h ago"
	}
	return itoa(int(d.Hours()/24)) + "d ago"
}

// wrapPlain breaks text into lines of at most width cells, at spaces.
func wrapPlain(s string, width int) []string {
	if width <= 0 {
		return []string{s}
	}
	var out []string
	line := ""
	for _, word := range strings.Fields(s) {
		switch {
		case line == "":
			line = word
		case w.Width(line)+1+w.Width(word) <= width:
			line += " " + word
		default:
			out = append(out, line)
			line = word
		}
	}
	if line != "" {
		out = append(out, line)
	}
	return out
}

// skillGrid draws the skill order like op.gg: a row per skill, a column per
// level, the level number where the skill is taken.
func skillGrid(ctx *Context, order []string, width int) []string {
	t := ctx.Theme
	n := min(len(order), 18)
	cell := 3
	if 8+n*cell > width {
		return nil
	}
	colors := map[string]lipgloss.Color{"Q": t.Teal, "W": t.Blue, "E": t.Purple, "R": t.Gold}
	var out []string
	for _, sk := range []string{"Q", "W", "E", "R"} {
		row := strings.Repeat(" ", 6) + lipgloss.NewStyle().Foreground(colors[sk]).Bold(true).Render(sk+" ")
		for i := 0; i < n; i++ {
			if order[i] == sk {
				row += lipgloss.NewStyle().Background(colors[sk]).Foreground(lipgloss.Color("#0B0F16")).Bold(true).Render(w.FitRight(itoa(i+1), 2)) + " "
			} else {
				row += t.Faint.Render(" ·") + " "
			}
		}
		out = append(out, row)
	}
	return out
}

// recentOn lists the user's latest games on a champion, for the picker.
func recentOn(ctx *Context, id, width, limit int) []string {
	t := ctx.Theme
	var out []string
	for _, g := range ctx.Games {
		if g.ChampionID != id {
			continue
		}
		if len(out) == limit {
			break
		}
		res, rs := resultCell(t, g.Win)
		out = append(out, "  "+rs.Render(w.Fit(res, 6))+t.Value.Render(w.Fit(kdaStr(g), 10))+t.Label.Render(w.Fit(analytics.Ago(g.CreatedAt), 9))+
			t.Faint.Render(w.Fit(analytics.QueueName(g.QueueID, g.Mode), max(0, width-27))))
	}
	return out
}

// opggLines draws an OP.GG champion page: rates, items, runes, spells,
// skills and matchups. enemy marks champions to point out in the matchups;
// actions shows the R and F hints of the Draft page.
func opggLines(ctx *Context, a opgg.Analysis, iw, ih int, spells map[int]string, enemy map[string]bool, actions bool) []string {
	t := ctx.Theme
	hint := func(s string) string {
		if !actions {
			return ""
		}
		return t.Accent.Render(s)
	}
	gold := lipgloss.NewStyle().Foreground(t.Gold)
	lbl := func(s string) string { return t.Faint.Render(w.Fit(s, 8)) }
	wrS := func(wr float64, n int) string {
		return lipgloss.NewStyle().Foreground(wrColor(t, wr, n)).Bold(true).Render(pct(wr))
	}
	tierName := map[int]string{1: "OP", 2: "strong", 3: "good", 4: "average", 5: "weak"}[a.OPTier]
	var lines []string
	lines = append(lines, t.Label.Render("win ")+wrS(a.WinRate, 1000)+t.Label.Render("   pick ")+t.Value.Render(pct(a.PickRate))+
		t.Label.Render("   ban ")+t.Value.Render(pct(a.BanRate))+t.Label.Render("   ")+t.Value.Render(kNum(a.Games))+t.Label.Render(" games")+
		t.Faint.Render("   tier "+itoa(a.OPTier)+" "+tierName))
	lines = append(lines, "")
	items := func(b opgg.Build, sep string) string { return strings.Join(b.Names, sep) }
	stat := func(b opgg.Build) string {
		return t.Faint.Render("  "+pct(b.PickRate)+" · ") + wrS(b.WinRate(), b.Games)
	}
	if len(a.Core.Names) > 0 {
		for i, l := range wrapPlain(items(a.Core, " › "), iw-8-12) {
			pre := lbl("CORE")
			if i > 0 {
				pre = lbl("")
			}
			if i == 0 {
				l = gold.Bold(true).Render(l) + stat(a.Core)
			} else {
				l = gold.Bold(true).Render(l)
			}
			lines = append(lines, pre+l)
		}
	}
	if len(a.Boots.Names) > 0 {
		lines = append(lines, lbl("BOOTS")+gold.Render(items(a.Boots, ", "))+stat(a.Boots))
	}
	if len(a.Starter.Names) > 0 {
		lines = append(lines, lbl("START")+gold.Render(w.Fit(items(a.Starter, " + "), iw-8)))
	}
	// later items: each slot's options with their win rates, core items left out
	inCore := map[string]bool{}
	for _, n := range a.Core.Names {
		inCore[n] = true
	}
	for i, opts := range [][]opgg.Build{a.Fourth, a.Fifth, a.Sixth} {
		var cells []string
		for _, o := range opts {
			if len(o.Names) == 0 || inCore[o.Names[0]] {
				continue
			}
			cells = append(cells, gold.Render(o.Names[0])+" "+lipgloss.NewStyle().Foreground(wrColor(t, o.WinRate(), o.Games)).Render(pct(o.WinRate())))
		}
		if len(cells) > 0 {
			lines = append(lines, lbl([]string{"4TH", "5TH", "6TH"}[i])+w.Fit(strings.Join(cells, t.Faint.Render(" · ")), iw-8))
		}
	}
	r := a.Runes
	if len(r.PrimaryRunes) > 0 {
		lines = append(lines, "", lbl("RUNES")+t.Value.Bold(true).Render(r.PrimaryRunes[0])+t.Faint.Render("  "+r.Primary+" / "+r.Secondary)+
			stat(opgg.Build{Games: r.Games, Wins: r.Wins, PickRate: r.PickRate})+hint("   R import"))
		rest := append(append([]string{}, r.PrimaryRunes[1:]...), r.SecondaryRunes...)
		for _, l := range wrapPlain(strings.Join(rest, " · "), iw-8) {
			lines = append(lines, lbl("")+t.Label.Render(l))
		}
	}
	if len(a.Spells.IDs) == 2 {
		lines = append(lines, lbl("SPELLS")+t.Value.Render(spellName(spells, a.Spells.IDs[0])+" + "+spellName(spells, a.Spells.IDs[1]))+hint("   F set"))
	}
	if len(a.Skills.Order) > 0 {
		lines = append(lines, "", lbl("SKILLS")+t.Accent.Bold(true).Render(opgg.SkillMaxOrder(a.Skills.Order))+stat(opgg.Build{Games: a.Skills.Games, Wins: a.Skills.Wins, PickRate: a.Skills.PickRate}))
		if ih-len(lines) >= 9 {
			lines = append(lines, skillGrid(ctx, a.Skills.Order, iw)...)
		}
	}
	mu := func(cs []opgg.Counter) string {
		var out []string
		for _, c := range cs {
			s := c.Name + " " + pct(c.MyWinRate)
			if enemy[c.Name] {
				s = "▸" + s
			}
			out = append(out, s)
		}
		return strings.Join(out, " · ")
	}
	if len(a.Beats) > 0 || len(a.BeatenBy) > 0 {
		lines = append(lines, "")
		if len(a.Beats) > 0 {
			lines = append(lines, lbl("GOOD VS")+t.Win.Render(w.Fit(mu(a.Beats), iw-8)))
		}
		if len(a.BeatenBy) > 0 {
			lines = append(lines, lbl("BAD VS")+t.LossS.Render(w.Fit(mu(a.BeatenBy), iw-8)))
		}
	}
	return lines
}

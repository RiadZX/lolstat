package pages

import (
	"fmt"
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

// Meta is the lobby meta: champion pick, ban and win rates, builds, runes,
// spells and lane matchups from every player in the user's recorded games.
// Stats sites compute the same from millions of games; this is computed
// from the lobbies the user really plays in, and grows with every game.
type Meta struct {
	key     string
	pending string
	champs  []store.MetaChamp
	matches int
	names   map[string]map[int]string // perk, perkstyle, spell

	detailKey string
	detail    store.MetaDetail

	cursor, offset int
	sortBy         int // 0 picks, 1 win rate, 2 bans
	pos            int // 0 all, then metaPositions
	excludeMe      bool

	// the OP.GG view (the default when OP.GG is on)
	lobbies  bool // showing the meta of your own lobbies instead
	srcSet   bool
	laneSet  bool
	lane     int // index into opgg.LaneNames
	ogSort   int
	lm       opgg.LaneMeta
	lmAt     time.Time
	lmErr    error
	lmAsked  bool
	lmLoaded bool
	og       opggSlot
}

var metaPositions = []string{"", "TOP", "JUNGLE", "MIDDLE", "BOTTOM", "UTILITY"}
var metaSorts = []string{"picks", "win rate", "bans"}

type metaLoaded struct {
	key     string
	champs  []store.MetaChamp
	matches int
	names   map[string]map[int]string
}

type metaDetailLoaded struct {
	key    string
	detail store.MetaDetail
}

func NewMeta() Page { return &Meta{} }

func (p *Meta) Title() string { return "Meta" }
func (p *Meta) Help() []Binding {
	if !p.lobbies {
		return []Binding{{"↑↓", "champion"}, {"p", "lane"}, {"o", "sort: tier, win, pick, ban rate"}, {"c", "counters and how to beat them"}, {"⏎", "your deep dive"}, {"s", "switch to your lobbies' meta"}}
	}
	return []Binding{{"↑↓", "champion"}, {"o", "sort"}, {"p", "position"}, {"m", "include / leave out your games"}, {"⏎", "your deep dive"}, {"s", "switch to OP.GG"}}
}

func (p *Meta) filter(ctx *Context) store.MetaFilter {
	f := store.MetaFilter{ExcludeMe: p.excludeMe}
	switch ctx.Filter {
	case analytics.FilterSolo:
		f.Queues = []int{420}
	case analytics.FilterFlex:
		f.Queues = []int{440}
	case analytics.FilterNormal:
		f.Queues = []int{400, 430, 490}
	case analytics.FilterARAM:
		f.Queues = []int{450}
	case analytics.FilterOther:
		f.ExcludeQueues = []int{420, 440, 400, 430, 490, 450}
	}
	return f
}

// rows is the champion table as shown: position filter and sort applied.
func (p *Meta) rows() []store.MetaChamp {
	var out []store.MetaChamp
	for _, c := range p.champs {
		if pos := metaPositions[p.pos]; pos == "" || c.Positions[pos] > 0 {
			if pos != "" { // count only the picks in that position
				c.Wins = c.Wins * c.Positions[pos] / max(1, c.Picks)
				c.Picks = c.Positions[pos]
			}
			out = append(out, c)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		switch p.sortBy {
		case 1: // win rate, with a floor of 3 games so one lucky game doesn't lead
			if (a.Picks >= 3) != (b.Picks >= 3) {
				return a.Picks >= 3
			}
			if a.WinRate() != b.WinRate() {
				return a.WinRate() > b.WinRate()
			}
		case 2:
			if a.Bans != b.Bans {
				return a.Bans > b.Bans
			}
		}
		return a.Picks > b.Picks
	})
	return out
}

func (p *Meta) Update(msg tea.Msg, ctx *Context) tea.Cmd {
	switch m := msg.(type) {
	case metaLoaded:
		if m.key == p.pending {
			p.champs, p.matches, p.names, p.key, p.pending = m.champs, m.matches, m.names, m.key, ""
		}
	case metaDetailLoaded:
		if m.key == p.detailKey {
			p.detail = m.detail
		}
	case metaOPGGLoaded:
		p.lm, p.lmAt, p.lmErr, p.lmLoaded = m.m, m.at, m.err, true
	case opggLoaded:
		p.og.take(m)
	case tea.KeyMsg:
		if m.String() == "s" {
			p.lobbies = !p.lobbies
			p.cursor, p.offset = 0, 0
			break
		}
		if !p.lobbies {
			n := len(p.ogRows())
			switch m.String() {
			case "up", "k":
				p.cursor = max(0, p.cursor-1)
			case "down", "j":
				p.cursor = min(max(0, n-1), p.cursor+1)
			case "pgdown":
				p.cursor = min(max(0, n-1), p.cursor+10)
			case "pgup":
				p.cursor = max(0, p.cursor-10)
			case "o":
				p.ogSort = (p.ogSort + 1) % len(opggSorts)
				p.cursor = 0
			case "p", "right", "l":
				p.lane = (p.lane + 1) % len(opgg.LaneNames)
				p.cursor, p.offset = 0, 0
			case "left", "h":
				p.lane = (p.lane - 1 + len(opgg.LaneNames)) % len(opgg.LaneNames)
				p.cursor, p.offset = 0, 0
			case "enter":
				if rows := p.ogRows(); p.cursor < len(rows) {
					if id := champIDByName(ctx, rows[p.cursor].Name); id != 0 {
						return Send(Push{Page: NewChampionDetail(champName(ctx, id), id)})
					}
				}
			case "c":
				if rows := p.ogRows(); p.cursor < len(rows) {
					name := rows[p.cursor].Name
					return Send(Push{Page: NewCounters(name, champIDByName(ctx, name), laneToPos[opgg.LaneNames[p.lane]], "")})
				}
			}
			return p.ogUpdate(ctx)
		}
		n := len(p.rows())
		switch m.String() {
		case "up", "k":
			p.cursor = max(0, p.cursor-1)
		case "down", "j":
			p.cursor = min(max(0, n-1), p.cursor+1)
		case "pgdown":
			p.cursor = min(max(0, n-1), p.cursor+10)
		case "pgup":
			p.cursor = max(0, p.cursor-10)
		case "o":
			p.sortBy = (p.sortBy + 1) % len(metaSorts)
			p.cursor = 0
		case "p":
			p.pos = (p.pos + 1) % len(metaPositions)
			p.cursor = 0
		case "m":
			p.excludeMe = !p.excludeMe
		case "enter":
			if rows := p.rows(); p.cursor < len(rows) {
				id := rows[p.cursor].ChampionID
				return Send(Push{Page: NewChampionDetail(champName(ctx, id), id)})
			}
		}
	}
	if !p.srcSet {
		p.srcSet, p.lobbies = true, ctx.OPGG == nil
	}
	if !p.laneSet && len(ctx.Games) > 0 {
		p.laneSet, p.lane = true, mainLane(ctx)
	}
	var ogCmd tea.Cmd
	if !p.lobbies {
		ogCmd = p.ogUpdate(ctx)
	}
	if ctx.Store == nil {
		return ogCmd
	}
	st := ctx.Store
	f := p.filter(ctx)
	key := fmt.Sprintf("%v|%d", f, ctx.Counts.Games)
	cmds := []tea.Cmd{ogCmd}
	if key != p.key && key != p.pending {
		p.pending = key
		cmds = append(cmds, func() tea.Msg {
			cs, n, _ := st.LobbyMeta(f)
			names := map[string]map[int]string{}
			for _, k := range []string{"perk", "perkstyle", "spell"} {
				names[k], _ = st.Names(k)
			}
			return metaLoaded{key: key, champs: cs, matches: n, names: names}
		})
	}
	if rows := p.rows(); p.lobbies && p.cursor < len(rows) && p.pending == "" {
		id := rows[p.cursor].ChampionID
		dk := fmt.Sprintf("%s|%d", key, id)
		if dk != p.detailKey {
			p.detailKey = dk
			keep := func(it int) bool { return buildItem(ctx, it) }
			cmds = append(cmds, func() tea.Msg {
				d, _ := st.ChampMeta(id, f, keep)
				return metaDetailLoaded{key: dk, detail: d}
			})
		}
	}
	return tea.Batch(cmds...)
}

func (p *Meta) View(ctx *Context, width, height int) string {
	t := ctx.Theme
	if !p.lobbies {
		return p.ogView(ctx, width, height)
	}
	if p.key == "" {
		return w.Panel(t, "Lobby meta", t.Faint.Render("loading…"), width, height, true)
	}
	if p.matches == 0 {
		return w.Panel(t, "Lobby meta", t.Faint.Render("No full match records yet for the "+ctx.Filter.String()+" filter.\n"+
			"The meta is built from every player in the games lolstat has recorded."), width, height, true)
	}
	cols := w.Split(width, 1, 1)
	if width >= 140 {
		cols = w.Split(width, 5, 6)
	}
	return w.Row(p.table(ctx, cols[0], height), p.detailView(ctx, cols[1], height))
}

func (p *Meta) table(ctx *Context, width, height int) string {
	t := ctx.Theme
	iw, ih := w.Inner(width, height)
	rows := p.rows()
	scope := "everyone"
	if p.excludeMe {
		scope = "everyone but you"
	}
	pos := "all positions"
	if metaPositions[p.pos] != "" {
		pos = strings.ToLower(metaPositions[p.pos])
	}
	head := []string{
		t.Label.Render(itoa(p.matches)+" matches · "+itoa(len(rows))+" champions · "+scope+" · "+pos) + t.Faint.Render(" · sort: "+metaSorts[p.sortBy]),
		t.Faint.Render("o sort · p position · m your games · ⏎ your deep dive · s OP.GG"),
	}
	nameW := max(8, iw-4-6-7-6-6)
	head = append(head, t.Faint.Render(w.Fit("CHAMPION", nameW)+w.Fit("POS", 4)+w.FitRight("PICKS", 6)+w.FitRight("WIN", 7)+w.FitRight("PICK%", 6)+w.FitRight("BANS", 6)))
	body := ih - len(head)
	p.cursor = min(p.cursor, max(0, len(rows)-1))
	if p.cursor < p.offset {
		p.offset = p.cursor
	}
	if p.cursor >= p.offset+body {
		p.offset = p.cursor - body + 1
	}
	lines := head
	for i := p.offset; i < len(rows) && i < p.offset+body; i++ {
		c := rows[i]
		mark := "  "
		name := t.Value.Render(w.Fit(champName(ctx, c.ChampionID), nameW-2))
		if i == p.cursor {
			mark = t.Accent.Render("▌ ")
			name = t.Me.Render(w.Fit(champName(ctx, c.ChampionID), nameW-2))
		}
		wr := lipgloss.NewStyle().Foreground(wrColor(t, c.WinRate(), c.Picks)).Render(w.FitRight(pct(c.WinRate()), 7))
		lines = append(lines, mark+name+t.Label.Render(w.Fit(posShort[strings.ToLower(c.MainPosition())], 4))+
			t.Value.Render(w.FitRight(itoa(c.Picks), 6))+wr+
			t.Label.Render(w.FitRight(pct(float64(c.Picks)/float64(p.matches)), 6))+t.Label.Render(w.FitRight(itoa(c.Bans), 6)))
	}
	return w.Panel(t, "Lobby meta", strings.Join(lines, "\n"), width, height, true)
}

func (p *Meta) detailView(ctx *Context, width, height int) string {
	t := ctx.Theme
	iw, ih := w.Inner(width, height)
	rows := p.rows()
	if p.cursor >= len(rows) {
		return w.Panel(t, "Champion", "", width, height, false)
	}
	id := rows[p.cursor].ChampionID
	d := p.detail
	name := champName(ctx, id)
	if d.ChampionID != id {
		return w.Panel(t, name, t.Faint.Render("loading…"), width, height, false)
	}
	gold := lipgloss.NewStyle().Foreground(t.Gold)
	rec := func(c store.MetaCount) string {
		return t.Label.Render(w.FitRight(pct(float64(c.Games)/float64(max(1, d.Games))), 5)) +
			lipgloss.NewStyle().Foreground(wrColor(t, c.WinRate(), c.Games)).Render(w.FitRight(itoa(c.Wins)+"-"+itoa(c.Games-c.Wins), 7))
	}
	nm := func(kind string, id int) string {
		if n := p.names[kind][id]; n != "" {
			return n
		}
		return "#" + itoa(id)
	}
	wr := float64(d.Wins) / float64(max(1, d.Games))
	lines := []string{
		t.Big.Render(strings.ToUpper(name)) + t.Faint.Render("  ·  ") + t.Value.Render(itoa(d.Games)) + t.Label.Render(" games by "+itoa(d.Players)+" players  ") +
			lipgloss.NewStyle().Foreground(wrColor(t, wr, d.Games)).Bold(true).Render(pct(wr)),
	}
	if d.Games < 5 {
		lines = append(lines, t.Warn.Render("small sample: a handful of games, read it as anecdotes"))
	}
	section := func(title string, items []string, limit int) {
		if len(items) == 0 {
			return
		}
		lines = append(lines, "", t.Accent.Render(title))
		for i, s := range items {
			if i == limit {
				break
			}
			lines = append(lines, s)
		}
	}
	lw := iw - 12
	var its []string
	for _, c := range d.Items {
		its = append(its, gold.Render(w.Fit(itemName(ctx, c.ID), lw))+rec(c))
	}
	var runes []string
	for _, c := range d.Keystones {
		runes = append(runes, t.Value.Render(w.Fit(nm("perk", c.ID), lw))+rec(c))
	}
	for i, c := range d.Secondary {
		if i == 2 {
			break
		}
		runes = append(runes, t.Label.Render(w.Fit("  + "+nm("perkstyle", c.ID), lw))+rec(c))
	}
	var spells []string
	for _, c := range d.Spells {
		spells = append(spells, t.Value.Render(w.Fit(nm("spell", c.ID)+" + "+nm("spell", c.ID2), lw))+rec(c))
	}
	// matchups: worst first, so what beats it stands out
	ms := append([]store.MetaCount(nil), d.Matchups...)
	sort.SliceStable(ms, func(i, j int) bool {
		if ms[i].WinRate() != ms[j].WinRate() {
			return ms[i].WinRate() < ms[j].WinRate()
		}
		return ms[i].Games > ms[j].Games
	})
	var mus []string
	for _, c := range ms {
		mus = append(mus, t.RedTeam.Render(w.Fit("vs "+champName(ctx, c.ID), lw))+t.Label.Render(w.FitRight(itoa(c.Games)+"g", 5))+
			lipgloss.NewStyle().Foreground(wrColor(t, c.WinRate(), c.Games)).Render(w.FitRight(itoa(c.Wins)+"-"+itoa(c.Games-c.Wins), 7)))
	}
	// share the height: items get the most room
	free := ih - len(lines) - 8
	itemTitle := "CORE ITEMS · kept at the end of the game"
	if len(ctx.ItemClass) == 0 {
		itemTitle += t.Faint.Render(" · may list components until the client is opened once")
	}
	section(itemTitle, its, max(3, free*4/10))
	section("RUNES", runes, 4)
	section("SUMMONER SPELLS", spells, 2)
	section("LANE MATCHUPS · worst first", mus, max(2, ih-len(lines)-2))
	if len(lines) > ih {
		lines = lines[:ih]
	}
	return w.Panel(t, name+" · as everyone played it", strings.Join(lines, "\n"), width, height, false)
}

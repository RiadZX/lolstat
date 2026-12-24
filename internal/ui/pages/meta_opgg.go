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
	w "github.com/RiadZX/lolstat/internal/ui/widgets"
)

// The Meta page's OP.GG view: OP.GG's tier list for a lane, with your own
// record on each champion, and OP.GG's page for the selected one.

type metaOPGGLoaded struct {
	m   opgg.LaneMeta
	at  time.Time
	err error
}

var opggSorts = []string{"tier", "win rate", "pick rate", "ban rate"}

// laneOf maps lolstat's role names to OP.GG's lanes, and back.
var laneOf = map[string]string{"TOP": "top", "JUNGLE": "jungle", "MIDDLE": "mid", "BOTTOM": "adc", "SUPPORT": "support"}
var laneToPos = map[string]string{"top": "TOP", "jungle": "JUNGLE", "mid": "MIDDLE", "adc": "BOTTOM", "support": "UTILITY"}
var laneTitle = map[string]string{"top": "Top", "jungle": "Jungle", "mid": "Mid", "adc": "Bottom", "support": "Support"}

// mainLane is the lane the user played most, top when there are no games.
func mainLane(ctx *Context) int {
	n := map[string]int{}
	for _, g := range ctx.Games {
		n[laneOf[analytics.RoleOf(g)]]++
	}
	best, bi := 0, 0
	for i, l := range opgg.LaneNames {
		if n[l] > best {
			best, bi = n[l], i
		}
	}
	return bi
}

// champIDByName finds a champion id from OP.GG's name. The client also
// names mode-only copies of some champions (Swarm's 60017 Teemo and the
// like): the lowest id is the real one.
func champIDByName(ctx *Context, name string) int {
	key := opgg.ChampionKey(name)
	best := 0
	for id, n := range ctx.ChampNames {
		if opgg.ChampionKey(n) == key && (best == 0 || id < best) {
			best = id
		}
	}
	return best
}

// ogRows is the tier list as shown: the lane, sorted.
func (p *Meta) ogRows() []opgg.LaneChamp {
	rows := append([]opgg.LaneChamp(nil), p.lm[opgg.LaneNames[p.lane]]...)
	sort.SliceStable(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		switch p.ogSort {
		case 1:
			return a.WinRate > b.WinRate
		case 2:
			return a.PickRate > b.PickRate
		case 3:
			return a.BanRate > b.BanRate
		}
		return a.Rank < b.Rank
	})
	return rows
}

// ogUpdate loads the tier list once and OP.GG's page for the cursor.
func (p *Meta) ogUpdate(ctx *Context) tea.Cmd {
	if ctx.OPGG == nil {
		return nil
	}
	var cmds []tea.Cmd
	if !p.lmAsked {
		p.lmAsked = true
		svc := ctx.OPGG
		cmds = append(cmds, func() tea.Msg {
			c, cancel := context.WithTimeout(context.Background(), 25*time.Second)
			defer cancel()
			m, at, err := svc.LaneMeta(c)
			return metaOPGGLoaded{m: m, at: at, err: err}
		})
	}
	if rows := p.ogRows(); p.cursor < len(rows) {
		lane := opgg.LaneNames[p.lane]
		cmds = append(cmds, p.og.want(ctx, rows[p.cursor].Name, laneToPos[lane]))
	}
	return tea.Batch(cmds...)
}

// yourRecord is the user's games on a champion in a lane.
func yourRecord(ctx *Context, id int, lane string) (wins, games int) {
	for _, g := range ctx.Games {
		if g.ChampionID == id && laneOf[analytics.RoleOf(g)] == lane {
			games++
			if g.Win {
				wins++
			}
		}
	}
	return
}

func tierStyle(ctx *Context, tier int) lipgloss.Style {
	t := ctx.Theme
	c := map[int]lipgloss.Color{1: t.Gold, 2: t.Teal, 3: t.Blue, 4: t.Purple, 5: t.Red}[tier]
	if c == "" {
		return t.Faint
	}
	return lipgloss.NewStyle().Foreground(lipgloss.Color("#0B0F16")).Background(c).Bold(true)
}

func opt(show bool, s string) string {
	if show {
		return s
	}
	return ""
}

var tierLabel = map[int]string{1: "OP", 2: "S", 3: "A", 4: "B", 5: "C"}

func (p *Meta) ogView(ctx *Context, width, height int) string {
	t := ctx.Theme
	title := "OP.GG tier list"
	if ctx.OPGG == nil {
		return w.Panel(t, title, t.Faint.Render("OP.GG is off: lolstat was started with --offline.\nPress s for the meta of your own lobbies."), width, height, true)
	}
	if !p.lmLoaded {
		return w.Panel(t, title, t.Faint.Render("asking OP.GG…"), width, height, true)
	}
	if p.lmErr != nil {
		return w.Panel(t, title, t.Faint.Render("OP.GG can't be reached right now and nothing is cached yet.\nPress s for the meta of your own lobbies."), width, height, true)
	}
	cols := w.Split(width, 1, 1)
	if width >= 140 {
		cols = w.Split(width, 5, 6)
	}
	return w.Row(p.ogTable(ctx, cols[0], height), p.ogDetail(ctx, cols[1], height))
}

func (p *Meta) ogTable(ctx *Context, width, height int) string {
	t := ctx.Theme
	iw, ih := w.Inner(width, height)
	rows := p.ogRows()
	lane := opgg.LaneNames[p.lane]

	// lane tabs
	var tabs []string
	for i, l := range opgg.LaneNames {
		if i == p.lane {
			tabs = append(tabs, t.Me.Render(" "+laneTitle[l]+" "))
		} else {
			tabs = append(tabs, t.Faint.Render(" "+laneTitle[l]+" "))
		}
	}
	head := []string{
		strings.Join(tabs, t.Faint.Render("│")) + t.Faint.Render("   p lane"),
		t.Label.Render(itoa(len(rows))+" champions · OP.GG's default ranks · sort: "+opggSorts[p.ogSort]) + t.Faint.Render(" · o sort · c counters · s your lobbies"),
	}
	// columns drop out on narrow screens: games first, then bans
	youW := 8
	showGames, showBan := true, true
	fixed := func() int {
		n := 8 + 4 + 6 + 6 + youW
		if showBan {
			n += 6
		}
		if showGames {
			n += 7
		}
		return n
	}
	if iw-fixed() < 14 {
		showGames = false
	}
	if iw-fixed() < 12 {
		showBan = false
	}
	nameW := max(8, iw-fixed())
	hdr := w.FitRight("#", 3) + " " + w.Fit("", 4) + w.Fit("CHAMPION", nameW) + w.Fit("TIER", 4) + w.FitRight("WIN", 6) + w.FitRight("PICK", 6)
	if showBan {
		hdr += w.FitRight("BAN", 6)
	}
	if showGames {
		hdr += w.FitRight("GAMES", 7)
	}
	head = append(head, t.Faint.Render(hdr+w.FitRight("YOU", youW)))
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
		// movement since OP.GG's last update
		move := t.Faint.Render(w.Fit("", 4))
		if d := c.RankPrev - c.Rank; c.RankPrev > 0 && d > 0 {
			move = t.Win.Render(w.Fit("▲"+itoa(d), 4))
		} else if d < 0 {
			move = t.LossS.Render(w.Fit("▼"+itoa(-d), 4))
		}
		nm := w.Fit(c.Name, nameW-1)
		name := t.Value.Render(nm) + " "
		if i == p.cursor {
			name = t.Me.Render(nm) + " "
		}
		tier := tierStyle(ctx, c.Tier).Render(w.Fit(" "+tierLabel[c.Tier], 3)) + " "
		you := t.Faint.Render(w.FitRight("—", youW))
		if wins, games := yourRecord(ctx, champIDByName(ctx, c.Name), lane); games > 0 {
			you = lipgloss.NewStyle().Foreground(wrColor(t, float64(wins)/float64(games), games)).Render(w.FitRight(itoa(wins)+"-"+itoa(games-wins), youW))
		}
		mark := " "
		if i == p.cursor {
			mark = t.Accent.Render("▌")
		}
		lines = append(lines, mark+t.Faint.Render(w.FitRight(itoa(c.Rank), 2))+" "+move+name+tier+
			lipgloss.NewStyle().Foreground(wrColor(t, c.WinRate, 1000)).Bold(true).Render(w.FitRight(pct(c.WinRate), 6))+
			t.Value.Render(w.FitRight(pct(c.PickRate), 6))+opt(showBan, t.Label.Render(w.FitRight(pct(c.BanRate), 6)))+
			opt(showGames, t.Label.Render(w.FitRight(kNum(c.Games), 7)))+you)
	}
	return w.Panel(t, "OP.GG tier list · "+laneTitle[lane], strings.Join(lines, "\n"), width, height, true)
}

func (p *Meta) ogDetail(ctx *Context, width, height int) string {
	t := ctx.Theme
	iw, ih := w.Inner(width, height)
	rows := p.ogRows()
	if p.cursor >= len(rows) {
		return w.Panel(t, "Champion", "", width, height, false)
	}
	c := rows[p.cursor]
	lane := opgg.LaneNames[p.lane]
	title := c.Name + " · " + laneTitle[lane] + " · OP.GG at your rank"
	tier := opggTier(ctx)
	head := []string{}
	id := champIDByName(ctx, c.Name)
	if wins, games := yourRecord(ctx, id, lane); games > 0 {
		head = append(head, t.Label.Render("you ")+lipgloss.NewStyle().Foreground(wrColor(t, float64(wins)/float64(games), games)).Bold(true).
			Render(itoa(wins)+"-"+itoa(games-wins)+" "+pct(float64(wins)/float64(games)))+t.Label.Render(" in "+itoa(games)+" games here")+t.Faint.Render("   ⏎ your deep dive"))
	} else {
		head = append(head, t.Faint.Render("you have no recorded games on "+c.Name+" "+strings.ToLower(laneTitle[lane])))
	}
	head = append(head, t.Faint.Render("rank filter: "+strings.ReplaceAll(tier, "_plus", "+")), "")
	var body []string
	switch {
	case !p.og.loaded:
		body = []string{t.Faint.Render("asking OP.GG…")}
	case p.og.err != nil:
		body = []string{t.Faint.Render("OP.GG has no " + strings.ToLower(laneTitle[lane]) + " page for " + c.Name + " right now.")}
	default:
		body = opggLines(ctx, p.og.a, iw, ih-len(head), p.names["spell"], nil, false)
	}
	lines := append(head, body...)
	if len(lines) > ih {
		lines = lines[:ih]
	}
	return w.Panel(t, title, strings.Join(lines, "\n"), width, height, false)
}

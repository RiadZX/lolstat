package pages

import (
	"strings"
	"sync/atomic"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/RiadZX/lolstat/internal/analytics"
	"github.com/RiadZX/lolstat/internal/store"
	"github.com/RiadZX/lolstat/internal/ui/theme"
	w "github.com/RiadZX/lolstat/internal/ui/widgets"
)

// Match is the full-screen dossier of one game: scoreboard, timeline, map,
// build and stat comparison, switched with ←/→.
type Match struct {
	id      int64
	matchID string
	gameID  int64

	v        *store.MatchView
	err      error
	loading  bool
	loadedAt time.Time

	tab      int
	cursor   int // scoreboard row in display order
	cmp      int // compared participant id; 0 = lane opponent
	minute   int // time cursor for the timeline and map; -1 = whole game
	feedOff  int
	feedF    int // event feed filter
	buildOff int
	statsOff int
	layers   mapLayers

	// derived on load
	d matchDerived
}

type mapLayers struct{ kills, deaths, path, objectives, players bool }

var matchSeq atomic.Int64

// matchLoaded carries a finished load to the screen that asked for it.
type matchLoaded struct {
	id  int64
	v   store.MatchView
	err error
}

var matchTabs = []string{"SCOREBOARD", "TIMELINE", "MAP", "BUILD", "STATS"}

const (
	tabScore = iota
	tabTimeline
	tabMap
	tabBuild
	tabStats
)

// NewMatch returns the detail screen for one match. Either id may be empty/zero.
func NewMatch(ctx *Context, matchID string, gameID int64) Page {
	return &Match{id: matchSeq.Add(1), matchID: matchID, gameID: gameID, minute: -1, cursor: -1,
		layers: mapLayers{kills: true, deaths: true, path: true, objectives: true}}
}

func (m *Match) Title() string { return "Match" }

func (m *Match) Help() []Binding {
	b := []Binding{{"←→/hl", "view"}}
	switch m.tab {
	case tabScore:
		b = append(b, Binding{"↑↓", "player"}, Binding{"enter", "dossier"})
	case tabTimeline:
		b = append(b, Binding{"↑↓", "scroll feed"}, Binding{"e", "filter"}, Binding{"[ ]", "minute"}, Binding{"c", "compare"})
	case tabMap:
		b = append(b, Binding{"k/d/p/o/s", "layers"}, Binding{"[ ]", "scrub"}, Binding{"x", "whole game"})
	case tabBuild:
		b = append(b, Binding{"↑↓", "scroll"})
	case tabStats:
		b = append(b, Binding{"↑↓", "scroll"}, Binding{"c", "compare"})
	}
	return b
}

func (m *Match) load(ctx *Context) tea.Cmd {
	if ctx.Store == nil {
		return nil
	}
	m.loading = true
	id, mid, gid, st := m.id, m.matchID, m.gameID, ctx.Store
	return func() tea.Msg {
		v, err := st.LoadMatchView(mid, gid)
		return matchLoaded{id: id, v: v, err: err}
	}
}

func (m *Match) Update(msg tea.Msg, ctx *Context) tea.Cmd {
	switch k := msg.(type) {
	case matchLoaded:
		if k.id != m.id {
			return nil
		}
		m.loading = false
		m.loadedAt = time.Now()
		m.err = k.err
		v := k.v
		m.v = &v
		if v.MatchID != "" {
			m.matchID = v.MatchID
		}
		if v.GameID != 0 {
			m.gameID = v.GameID
		}
		m.d = derive(&v)
		if m.cursor < 0 {
			m.cursor = max(0, indexOf(m.d.order, m.d.self))
		}
		return nil
	case WheelMsg:
		if m.v == nil && !m.loading {
			return m.load(ctx)
		}
		m.scroll(k.Delta)
		return nil
	case tea.KeyMsg:
		return m.key(k, ctx)
	}
	// Anything else (e.g. fresh data after a sync): retry when details were missing.
	if m.v != nil && !m.v.Found && !m.loading && time.Since(m.loadedAt) > 2*time.Second {
		return m.load(ctx)
	}
	return nil
}

func (m *Match) scroll(d int) {
	switch m.tab {
	case tabScore:
		m.cursor = clampI(m.cursor+sign(d), 0, max(0, len(m.d.order)-1))
	case tabTimeline:
		m.feedOff = max(0, m.feedOff+d)
	case tabBuild:
		m.buildOff = max(0, m.buildOff+d)
	case tabStats:
		m.statsOff = max(0, m.statsOff+d)
	}
}

func (m *Match) key(k tea.KeyMsg, ctx *Context) tea.Cmd {
	s := k.String()
	switch s {
	case "right", "l":
		m.tab = (m.tab + 1) % len(matchTabs)
		return nil
	case "left", "h":
		m.tab = (m.tab - 1 + len(matchTabs)) % len(matchTabs)
		return nil
	}
	if m.v == nil || !m.v.Found {
		return nil
	}
	switch s {
	case "c":
		m.cycleCompare()
		return nil
	case "[", "]":
		n := m.d.minutes
		if n == 0 {
			return nil
		}
		if m.minute < 0 {
			m.minute = n - 1
		}
		if s == "[" {
			m.minute = max(0, m.minute-1)
		} else {
			m.minute = min(n-1, m.minute+1)
		}
		m.syncFeedToMinute()
		return nil
	case "x":
		m.minute = -1
		return nil
	}
	if m.tab == tabMap {
		switch s {
		case "k":
			m.layers.kills = !m.layers.kills
		case "d":
			m.layers.deaths = !m.layers.deaths
		case "p":
			m.layers.path = !m.layers.path
		case "o":
			m.layers.objectives = !m.layers.objectives
		case "s":
			m.layers.players = !m.layers.players
			if m.layers.players && m.minute < 0 && m.d.minutes > 0 {
				m.minute = m.d.minutes / 2
			}
		}
		return nil
	}
	if m.tab == tabTimeline && s == "e" {
		m.feedF = (m.feedF + 1) % len(feedFilters)
		m.feedOff = 0
		return nil
	}
	if m.tab == tabScore && s == "enter" {
		if i := m.cursor; i >= 0 && i < len(m.d.order) {
			if p := m.v.Player(m.d.order[i]); p != nil && p.PUUID != "" {
				return Send(OpenPlayer{PUUID: p.PUUID})
			}
		}
		return nil
	}
	if d, home, end, ok := listKeys(k, 10); ok {
		switch {
		case home:
			m.scroll(-1 << 20)
		case end:
			m.scroll(1 << 20)
		default:
			m.scroll(d)
		}
	}
	return nil
}

func (m *Match) cycleCompare() {
	if m.v == nil || len(m.v.Players) == 0 {
		return
	}
	cur := m.compared()
	me := m.v.Player(m.d.self)
	// enemies first, then allies, never yourself
	var order []int
	for _, pass := range []bool{true, false} {
		for _, p := range m.v.Players {
			if p.ParticipantID == m.d.self {
				continue
			}
			if me == nil || (p.TeamID != me.TeamID) == pass {
				order = append(order, p.ParticipantID)
			}
		}
	}
	if len(order) == 0 {
		return
	}
	i := indexOf(order, cur)
	m.cmp = order[(i+1)%len(order)]
}

// compared is the participant the timeline and stats compare you with.
func (m *Match) compared() int {
	if m.cmp != 0 {
		return m.cmp
	}
	return m.d.opp
}

func (m *Match) syncFeedToMinute() {
	if m.minute < 0 {
		return
	}
	evs := m.feedEvents()
	for i, e := range evs {
		if int(e.TsMs/60000) >= m.minute {
			m.feedOff = max(0, i-2)
			return
		}
	}
}

// ---- view ----

func (m *Match) View(ctx *Context, width, height int) string {
	t := ctx.Theme
	if m.v == nil {
		return w.Block(m.loadingView(ctx, width, height), width, height)
	}
	head := m.header(ctx, width)
	bh := height - len(head)
	var body string
	switch {
	case m.err != nil:
		body = box(t, "ERROR", "", t.LossS.Render("could not read this match: ")+t.Label.Render(m.err.Error()), width, bh)
	case !m.v.Found:
		body = m.missingView(ctx, width, bh)
	default:
		switch m.tab {
		case tabScore:
			body = m.scoreView(ctx, width, bh)
		case tabTimeline:
			body = m.timelineView(ctx, width, bh)
		case tabMap:
			body = m.mapView(ctx, width, bh)
		case tabBuild:
			body = m.buildView(ctx, width, bh)
		case tabStats:
			body = m.statsView(ctx, width, bh)
		}
	}
	return w.Block(strings.Join(head, "\n")+"\n"+w.Block(body, width, bh), width, height)
}

func (m *Match) loadingView(ctx *Context, width, height int) string {
	t := ctx.Theme
	id := m.matchID
	if id == "" {
		id = "GAME " + itoa64(m.gameID)
	}
	bar := strings.Repeat("▰", 6) + strings.Repeat("▱", 6)
	if ctx.Blink {
		bar = strings.Repeat("▱", 6) + strings.Repeat("▰", 6)
	}
	lines := []string{
		t.Faint.Render("┌" + strings.Repeat("─", 38) + "┐"),
		t.Faint.Render("│") + w.Center(t.Big.Render("ACQUIRING MATCH DOSSIER"), 38) + t.Faint.Render("│"),
		t.Faint.Render("│") + w.Center(t.Label.Render(id), 38) + t.Faint.Render("│"),
		t.Faint.Render("│") + w.Center(theme.Fg(t.Gold).Render(bar), 38) + t.Faint.Render("│"),
		t.Faint.Render("└" + strings.Repeat("─", 38) + "┘"),
	}
	top := max(0, (height-len(lines))/2)
	out := make([]string, top)
	for _, l := range lines {
		out = append(out, w.Center(l, width))
	}
	return strings.Join(out, "\n")
}

// header is three lines: result and identity, the view tabs, a rule.
func (m *Match) header(ctx *Context, width int) []string {
	t := ctx.Theme
	v := m.v
	dark := lipgloss.Color("#0B0F16")

	win, known := false, false
	champ, kda, ratio := "", "", 0.0
	if me := v.Player(m.d.self); v.Found && me != nil {
		win, known = me.Win, true
		champ = m.champ(ctx, me.ChampionID)
		kda = itoa(me.Kills) + "/" + itoa(me.Deaths) + "/" + itoa(me.Assists)
		ratio = kdaRatio(me.Kills, me.Deaths, me.Assists)
	} else if g := v.Game; g != nil {
		win, known = g.Win, true
		champ = g.Champion
		kda = kdaStr(*g)
		ratio = g.KDA()
	}
	badge := lipgloss.NewStyle().Foreground(dark).Background(t.Muted).Bold(true).Render("  UNKNOWN  ")
	if known && v.Duration > 0 && v.Duration < 5*time.Minute {
		badge = lipgloss.NewStyle().Foreground(dark).Background(t.Muted).Bold(true).Render("  REMAKE  ")
	} else if known && win {
		badge = lipgloss.NewStyle().Foreground(dark).Background(t.Green).Bold(true).Render("  VICTORY  ")
	} else if known {
		badge = lipgloss.NewStyle().Foreground(dark).Background(t.Loss).Bold(true).Render("  DEFEAT  ")
	}
	left := badge + "  " + t.Big.Render(strings.ToUpper(champ))
	if kda != "" {
		left += "  " + t.Value.Render(kda) + " " + theme.Fg(kdaColor(t, ratio)).Render(f2(ratio)+" KDA")
	}
	queue := m.queueName()
	meta := []string{
		capKV(t, "QUEUE", queue),
		capKV(t, "DURATION", mmss(v.Duration.Seconds())),
		capKV(t, "DATE", v.CreatedAt.Format("2006-01-02 15:04")),
	}
	if v.Patch != "" {
		meta = append(meta, capKV(t, "PATCH", v.Patch))
	}
	if m.matchID != "" {
		meta = append(meta, capKV(t, "MATCH", m.matchID))
	} else {
		meta = append(meta, capKV(t, "GAME", itoa64(m.gameID)))
	}
	line1 := left
	sep := t.Faint.Render("  │  ")
	first := true
	for _, s := range meta {
		add := "   "
		if first {
			add = sep
		}
		if w.Width(line1+add+s) > width-1 {
			break
		}
		line1 += add + s
		first = false
	}
	line1 = " " + line1

	// tabs
	var tabs strings.Builder
	tabs.WriteString(t.Faint.Render(" ◂ "))
	for i, name := range matchTabs {
		if i == m.tab {
			tabs.WriteString(lipgloss.NewStyle().Foreground(dark).Background(t.Gold).Bold(true).Render(" " + name + " "))
		} else {
			tabs.WriteString(t.Label.Render(" " + name + " "))
		}
		if i < len(matchTabs)-1 {
			tabs.WriteString(t.Faint.Render("│"))
		}
	}
	tabs.WriteString(t.Faint.Render(" ▸"))
	right := ""
	if v.Found && len(v.Players) > 0 {
		bk, rk := m.d.kills[0], m.d.kills[1]
		right = t.BlueTeam.Render("BLUE "+itoa(bk)) + t.Faint.Render(" ─ ") + t.RedTeam.Render(itoa(rk)+" RED")
		if m.minute >= 0 && m.d.minutes > 0 {
			right = t.Label.Render("T+") + t.Accent.Render(itoa(m.minute)+":00") + "   " + right
		}
		right += " "
	}
	line2 := tabs.String()
	if gap := width - w.Width(line2) - w.Width(right); gap > 0 {
		line2 += strings.Repeat(" ", gap) + right
	}
	return []string{w.Fit(line1, width), w.Fit(line2, width), t.Faint.Render(strings.Repeat("─", width))}
}

func (m *Match) queueName() string {
	v := m.v
	if n := v.Names["queue"][v.QueueID]; n != "" {
		return n
	}
	return analytics.QueueName(v.QueueID, v.Mode)
}

func (m *Match) missingView(ctx *Context, width, height int) string {
	t := ctx.Theme
	g := m.v.Game
	notice := t.Warn.Render("▲ FULL MATCH DETAILS NOT FETCHED YET") + t.Label.Render(" — press ") + t.Key.Render("r") +
		t.Label.Render(" to sync. Scoreboard, timeline, map and build appear once the client returns this game.")
	if g == nil {
		body := t.LossS.Render("MATCH NOT FOUND") + "\n\n" + t.Label.Render("No game with this id is stored. ") + notice
		return box(t, "NO DATA", "", body, width, height)
	}
	lw := 14
	row := func(k, v string) string { return t.Label.Render(w.Fit(k, lw)) + v }
	var items []string
	for _, id := range g.Items {
		if id != 0 {
			items = append(items, m.item(ctx, id))
		}
	}
	lines := []string{
		notice, "",
		t.Big.Render("WHAT WE KNOW FROM MATCH HISTORY"), t.Faint.Render(strings.Repeat("─", min(60, width-6))),
		row("CHAMPION", t.Value.Render(g.Champion)+t.Label.Render("  lvl "+itoa(g.Level))),
		row("RESULT", resultWord(t, g.Win)),
		row("K / D / A", t.Value.Render(kdaStr(*g))+"  "+theme.Fg(kdaColor(t, g.KDA())).Render(f2(g.KDA())+" KDA")),
		row("CS", t.Value.Render(itoa(g.CS))+t.Label.Render("  "+f1(g.CSPerMin())+"/min")),
		row("GOLD", t.Value.Render(kNum(g.Gold))+t.Label.Render("  "+f0(g.GoldPerMin())+"/min")),
		row("DAMAGE", theme.Fg(t.Red).Render(kNum(g.Damage))+t.Label.Render("  taken "+kNum(g.DamageTaken))),
		row("VISION", theme.Fg(t.Purple).Render(itoa(g.Vision))),
		row("ROLE", t.Value.Render(strings.Trim(g.Lane+" "+g.Role, " "))),
		row("SPELLS", t.Value.Render(m.spell(ctx, g.Spell1)+" · "+m.spell(ctx, g.Spell2))),
		row("ITEMS", theme.Fg(t.Gold).Render(strings.Join(items, " · "))),
	}
	return box(t, "MATCH SUMMARY", "PARTIAL RECORD", strings.Join(lines, "\n"), width, height)
}

// ---- derived data ----

type matchDerived struct {
	order   []int // participant ids, blue team then red
	self    int
	myTeam  int
	opp     int
	minutes int
	kills   [2]int
	gold    [2]int
	dmg     [2]int
	vision  [2]int
	// per minute, my team minus the enemy
	goldDiff, xpDiff []float64
	teamGold         [2][]float64
}

func teamIdx(team int) int {
	if team == 200 {
		return 1
	}
	return 0
}

func derive(v *store.MatchView) matchDerived {
	var d matchDerived
	if !v.Found {
		return d
	}
	for _, team := range []int{100, 200} {
		for _, p := range v.Players {
			if p.TeamID == team {
				d.order = append(d.order, p.ParticipantID)
			}
		}
	}
	for _, p := range v.Players { // any odd team ids (arena etc.)
		if p.TeamID != 100 && p.TeamID != 200 {
			d.order = append(d.order, p.ParticipantID)
		}
	}
	d.self = v.SelfPID
	if d.self == 0 && len(v.Players) > 0 {
		d.self = v.Players[0].ParticipantID
	}
	d.myTeam = 100
	if me := v.Player(d.self); me != nil {
		d.myTeam = me.TeamID
	}
	for _, p := range v.Players {
		i := teamIdx(p.TeamID)
		d.kills[i] += p.Kills
		d.gold[i] += p.GoldEarned
		d.dmg[i] += p.DmgChampions
		d.vision[i] += p.Vision
	}
	d.opp = laneOpponent(v, d.self)
	d.minutes = v.Minutes()
	teamOf := map[int]int{}
	for _, p := range v.Players {
		teamOf[p.ParticipantID] = p.TeamID
	}
	d.teamGold[0] = make([]float64, d.minutes)
	d.teamGold[1] = make([]float64, d.minutes)
	xp := [2][]float64{make([]float64, d.minutes), make([]float64, d.minutes)}
	for _, f := range v.Frames {
		if f.Minute < 0 || f.Minute >= d.minutes {
			continue
		}
		i := teamIdx(teamOf[f.ParticipantID])
		d.teamGold[i][f.Minute] += float64(f.TotalGold)
		xp[i][f.Minute] += float64(f.XP)
	}
	mi, ei := teamIdx(d.myTeam), 1-teamIdx(d.myTeam)
	for k := 0; k < d.minutes; k++ {
		d.goldDiff = append(d.goldDiff, d.teamGold[mi][k]-d.teamGold[ei][k])
		d.xpDiff = append(d.xpDiff, xp[mi][k]-xp[ei][k])
	}
	return d
}

func laneOpponent(v *store.MatchView, self int) int {
	me := v.Player(self)
	if me == nil {
		return 0
	}
	pos := position(me.Lane, me.Role)
	if pos != "" {
		for _, p := range v.Players {
			if p.TeamID != me.TeamID && position(p.Lane, p.Role) == pos {
				return p.ParticipantID
			}
		}
	}
	// same slot on the other team
	slot := -1
	var mine, theirs []int
	for _, p := range v.Players {
		if p.TeamID == me.TeamID {
			if p.ParticipantID == self {
				slot = len(mine)
			}
			mine = append(mine, p.ParticipantID)
		} else {
			theirs = append(theirs, p.ParticipantID)
		}
	}
	if slot >= 0 && slot < len(theirs) {
		return theirs[slot]
	}
	if len(theirs) > 0 {
		return theirs[0]
	}
	return 0
}

// position turns the match's lane and role into TOP/JGL/MID/BOT/SUP, or "".
func position(lane, role string) string {
	switch strings.ToUpper(lane) {
	case "TOP":
		return "TOP"
	case "JUNGLE":
		return "JGL"
	case "MIDDLE", "MID":
		return "MID"
	case "BOTTOM", "BOT":
		r := strings.ToUpper(role)
		if strings.Contains(r, "SUPPORT") {
			return "SUP"
		}
		return "BOT"
	case "UTILITY", "SUPPORT":
		return "SUP"
	}
	return ""
}

// ---- names ----

func (m *Match) champ(ctx *Context, id int) string {
	if m.v != nil {
		if n := m.v.Names["champion"][id]; n != "" {
			return n
		}
	}
	if n := ctx.ChampNames[id]; n != "" {
		return n
	}
	if id <= 0 {
		return "—"
	}
	return "#" + itoa(id)
}

func (m *Match) item(ctx *Context, id int) string {
	if m.v != nil {
		if n := m.v.Names["item"][id]; n != "" {
			return n
		}
	}
	if n := ctx.ItemNames[id]; n != "" {
		return n
	}
	return "#" + itoa(id)
}

var spellFallback = map[int]string{1: "Cleanse", 3: "Exhaust", 4: "Flash", 6: "Ghost", 7: "Heal", 11: "Smite", 12: "Teleport",
	13: "Clarity", 14: "Ignite", 21: "Barrier", 32: "Mark", 2202: "Flash", 2201: "Flee"}

var styleFallback = map[int]string{8000: "Precision", 8100: "Domination", 8200: "Sorcery", 8300: "Inspiration", 8400: "Resolve"}

var perkFallback = map[int]string{
	8005: "Press the Attack", 8008: "Lethal Tempo", 8021: "Fleet Footwork", 8010: "Conqueror",
	9101: "Absorb Life", 9111: "Triumph", 8009: "Presence of Mind", 9104: "Legend: Alacrity", 9105: "Legend: Haste",
	9103: "Legend: Bloodline", 8014: "Coup de Grace", 8017: "Cut Down", 8299: "Last Stand",
	8112: "Electrocute", 8128: "Dark Harvest", 9923: "Hail of Blades", 8126: "Cheap Shot", 8139: "Taste of Blood",
	8143: "Sudden Impact", 8136: "Zombie Ward", 8120: "Ghost Poro", 8138: "Eyeball Collection", 8135: "Treasure Hunter",
	8134: "Ingenious Hunter", 8105: "Relentless Hunter", 8106: "Ultimate Hunter",
	8214: "Summon Aery", 8229: "Arcane Comet", 8230: "Phase Rush", 8224: "Nullifying Orb", 8226: "Manaflow Band",
	8275: "Nimbus Cloak", 8210: "Transcendence", 8234: "Celerity", 8233: "Absolute Focus", 8237: "Scorch",
	8232: "Waterwalking", 8236: "Gathering Storm",
	8437: "Grasp of the Undying", 8439: "Aftershock", 8465: "Guardian", 8446: "Demolish", 8463: "Font of Life",
	8401: "Shield Bash", 8429: "Conditioning", 8444: "Second Wind", 8473: "Bone Plating", 8451: "Overgrowth",
	8453: "Revitalize", 8242: "Unflinching",
	8351: "Glacial Augment", 8360: "Unsealed Spellbook", 8369: "First Strike", 8306: "Hextech Flashtraption",
	8304: "Magical Footwear", 8321: "Cash Back", 8313: "Triple Tonic", 8352: "Time Warp Tonic", 8345: "Biscuit Delivery",
	8347: "Cosmic Insight", 8410: "Approach Velocity", 8316: "Jack of All Trades",
	5001: "Health Scaling", 5002: "Armor", 5003: "Magic Resist", 5005: "Attack Speed", 5007: "Ability Haste",
	5008: "Adaptive Force", 5010: "Move Speed", 5011: "Health", 5013: "Tenacity",
}

func (m *Match) spell(ctx *Context, id int) string {
	if m.v != nil {
		if n := m.v.Names["spell"][id]; n != "" {
			return n
		}
	}
	if n := spellFallback[id]; n != "" {
		return n
	}
	if id == 0 {
		return "—"
	}
	return "#" + itoa(id)
}

func (m *Match) perk(id int) string {
	if m.v != nil {
		if n := m.v.Names["perk"][id]; n != "" {
			return n
		}
	}
	if n := perkFallback[id]; n != "" {
		return n
	}
	return "#" + itoa(id)
}

func (m *Match) style(id int) string {
	if m.v != nil {
		if n := m.v.Names["perkstyle"][id]; n != "" {
			return n
		}
	}
	if n := styleFallback[id]; n != "" {
		return n
	}
	return "#" + itoa(id)
}

// shortItem abbreviates an item name: initials for several words, the first
// four letters for one.
func shortItem(name string) string {
	if strings.HasPrefix(name, "#") {
		return name
	}
	clean := strings.NewReplacer("'s", "", "'", "", ".", " ", "-", " ", ":", " ").Replace(name)
	words := strings.Fields(clean)
	switch len(words) {
	case 0:
		return "?"
	case 1:
		r := []rune(words[0])
		return string(r[:min(4, len(r))])
	}
	var sb strings.Builder
	for _, wd := range words {
		lw := strings.ToLower(wd)
		if lw == "of" || lw == "the" {
			continue
		}
		sb.WriteString(strings.ToUpper(string([]rune(wd)[:1])))
		if sb.Len() >= 3 {
			break
		}
	}
	return sb.String()
}

// playerName is the Riot ID, or the champion when unknown.
func (m *Match) playerName(ctx *Context, p *store.MVPlayer) string {
	if p == nil {
		return "?"
	}
	if p.RiotID != "" {
		return p.RiotID
	}
	return m.champ(ctx, p.ChampionID)
}

func (m *Match) teamColor(t *theme.Theme, team int) lipgloss.Color {
	if team == 200 {
		return t.Red
	}
	return t.Blue
}

// ---- small helpers ----

// box is a square-cornered panel with an uppercase title on the left and an
// optional note on the right of the top border.
func box(t *theme.Theme, title, note, body string, width, height int) string {
	if width < 6 || height < 2 {
		return w.Block(body, max(0, width), max(0, height))
	}
	b := t.Faint
	inner := width - 2
	ts := ""
	if title != "" {
		ts = t.PanelTitle.Render(" " + strings.ToUpper(title) + " ")
	}
	ns := ""
	if note != "" {
		ns = t.Label.Render(" " + note + " ")
	}
	if w.Width(ts)+w.Width(ns) > inner-2 {
		ns = ""
	}
	if w.Width(ts) > inner-2 {
		ts = w.Fit(ts, inner-2)
	}
	fill := inner - 1 - w.Width(ts) - w.Width(ns)
	if ns != "" {
		fill--
	}
	top := b.Render("┌─") + ts + b.Render(strings.Repeat("─", max(0, fill)))
	if ns != "" {
		top += ns + b.Render("─")
	}
	top += b.Render("┐")
	var sb strings.Builder
	sb.WriteString(top)
	lines := strings.Split(body, "\n")
	side := b.Render("│")
	for i := 0; i < height-2; i++ {
		l := ""
		if i < len(lines) {
			l = lines[i]
		}
		sb.WriteString("\n" + side + " " + w.Fit(l, inner-2) + " " + side)
	}
	sb.WriteString("\n" + b.Render("└"+strings.Repeat("─", inner)+"┘"))
	return sb.String()
}

// boxInner is the usable body size of a box.
func boxInner(width, height int) (int, int) { return max(0, width-4), max(0, height-2) }

func capKV(t *theme.Theme, k, v string) string {
	return t.Faint.Render(k+" ") + t.Value.Render(v)
}

func resultWord(t *theme.Theme, win bool) string {
	if win {
		return t.Win.Render("VICTORY")
	}
	return t.LossS.Render("DEFEAT")
}

func kdaRatio(k, d, a int) float64 {
	if d == 0 {
		return float64(k + a)
	}
	return float64(k+a) / float64(d)
}

func itoa64(n int64) string { return f0(float64(n)) }

func indexOf(xs []int, v int) int {
	for i, x := range xs {
		if x == v {
			return i
		}
	}
	return -1
}

func clampI(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func sign(v int) int {
	switch {
	case v > 0:
		return 1
	case v < 0:
		return -1
	}
	return 0
}

// signedK formats a gold difference as +1.2k / −340.
func signedK(v float64) string {
	s := "+"
	if v < 0 {
		s = "−"
		v = -v
	}
	if v >= 1000 {
		return s + f1(v/1000) + "k"
	}
	return s + f0(v)
}

func tsStr(ms int64) string { return mmss(float64(ms) / 1000) }

// seg is a run of text in one style; cells are built from segments so a
// selected row can get a background without fighting embedded colour codes.
type seg struct {
	s  string
	st lipgloss.Style
}

type cell struct {
	w     int
	right bool
	segs  []seg
}

// renderCells lays cells out separated by one space, all exactly as wide as asked.
func renderCells(cells []cell, bg lipgloss.Color, width int) string {
	var sb strings.Builder
	used := 0
	pad := func(n int) {
		if n <= 0 {
			return
		}
		st := lipgloss.NewStyle()
		if bg != "" {
			st = st.Background(bg)
		}
		sb.WriteString(st.Render(strings.Repeat(" ", n)))
	}
	for i, c := range cells {
		if i > 0 {
			pad(1)
			used++
		}
		tw := 0
		for _, s := range c.segs {
			tw += w.Width(s.s)
		}
		if c.right && tw < c.w {
			pad(c.w - tw)
		}
		left := c.w
		if c.right && tw < c.w {
			left = tw
		}
		for _, s := range c.segs {
			if left <= 0 {
				break
			}
			txt := s.s
			if sw := w.Width(txt); sw > left {
				txt = w.Fit(txt, left) // truncates with …
			}
			st := s.st
			if bg != "" {
				st = st.Background(bg)
			}
			sb.WriteString(st.Render(txt))
			left -= w.Width(txt)
		}
		if !c.right || tw >= c.w {
			pad(left)
		}
		used += c.w
	}
	if bg != "" && used < width {
		pad(width - used)
	}
	return w.Fit(sb.String(), width)
}

// barSegs is a horizontal bar as segments.
func barSegs(frac float64, width int, fg, bg lipgloss.Color) []seg {
	if width <= 0 {
		return nil
	}
	frac = max(0, min(1, frac))
	cells := frac * float64(width)
	full := int(cells)
	rem := int((cells - float64(full)) * 8)
	s := strings.Repeat("█", full)
	if full < width && rem > 0 {
		s += string([]rune(" ▏▎▍▌▋▊▉")[rem])
		full++
	}
	return []seg{{s, lipgloss.NewStyle().Foreground(fg)}, {strings.Repeat("─", width-full), lipgloss.NewStyle().Foreground(bg)}}
}

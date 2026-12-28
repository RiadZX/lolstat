package pages

import (
	"sort"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/RiadZX/lolstat/internal/analytics"
	"github.com/RiadZX/lolstat/internal/source/lcu"
	"github.com/RiadZX/lolstat/internal/source/liveclient"
	"github.com/RiadZX/lolstat/internal/source/netlog"
	"github.com/RiadZX/lolstat/internal/source/opgg"
	"github.com/RiadZX/lolstat/internal/store"
	w "github.com/RiadZX/lolstat/internal/ui/widgets"
)

// Live shows the game in progress: scoreboard, your champion, gold and CS
// against your own history, the kill feed and your ping.
type Live struct {
	chart int  // which chart is shown in the trend panel
	scout bool // scoreboard shows the scouted rank and form of each player

	// players met in earlier games, looked up once per live session
	intel    map[string]store.Intel // by Riot ID as the live API reports it
	intelFor int64                  // session the lookup belongs to
	pending  bool
	champs   store.DraftIntel      // your record against / with each champion in this game
	past     []store.ChampMatchRow // your earlier games on the champion you play now
	og       opggSlot              // OP.GG's build for your champion and lane
}

type liveIntelLoaded struct {
	session int64
	intel   map[string]store.Intel
	champs  store.DraftIntel
	past    []store.ChampMatchRow
}

func NewLive() *Live { return &Live{} }

func (p *Live) Title() string { return "Live" }
func (p *Live) Help() []Binding {
	return []Binding{{"c", "switch chart"}, {"s", "scout players"}}
}

var liveCharts = []string{"CS", "Gold lead (items)", "Your gold"}

func (p *Live) Update(msg tea.Msg, ctx *Context) tea.Cmd {
	switch m := msg.(type) {
	case tea.KeyMsg:
		switch m.String() {
		case "c":
			p.chart = (p.chart + 1) % len(liveCharts)
		case "s":
			p.scout = !p.scout
		}
	case opggLoaded:
		p.og.take(m)
	case liveIntelLoaded:
		p.intel, p.intelFor, p.pending, p.champs, p.past = m.intel, m.session, false, m.champs, m.past
	}
	var ogCmd tea.Cmd
	if ctx.Live != nil && ctx.Live.Data != nil {
		if me := ctx.Live.Data.Me(); me != nil {
			ogCmd = p.og.want(ctx, me.ChampionName, me.Position)
		}
	}
	if ctx.Live == nil || ctx.Live.Data == nil || ctx.Store == nil || p.pending {
		return ogCmd
	}
	sess := ctx.Live.SessionID
	if p.intel != nil && p.intelFor == sess {
		return ogCmd
	}
	var ids []string
	for _, pl := range ctx.Live.Data.AllPlayers {
		if pl.RiotID != "" {
			ids = append(ids, pl.RiotID)
		}
	}
	if len(ids) == 0 {
		return ogCmd
	}
	// champion ids for the record against each enemy champion
	byName := champIDs(ctx)
	var allies, enemies []int
	pos, mine := "", 0
	if me := ctx.Live.Data.Me(); me != nil {
		pos, mine = me.Position, byName[me.ChampionName]
		for _, pl := range ctx.Live.Data.AllPlayers {
			if pl.Team == me.Team {
				if pl.RiotID != me.RiotID {
					allies = append(allies, byName[pl.ChampionName])
				}
			} else {
				enemies = append(enemies, byName[pl.ChampionName])
			}
		}
	}
	p.pending = true
	st := ctx.Store
	load := func() tea.Msg {
		in, _ := st.LiveIntel(ids)
		if in == nil {
			in = map[string]store.Intel{}
		}
		champs, _ := st.DraftIntel(pos, mine, allies, enemies, nil)
		var past []store.ChampMatchRow
		if mine != 0 {
			past, _ = st.ChampMatches(mine)
		}
		return liveIntelLoaded{session: sess, intel: in, champs: champs, past: past}
	}
	if ogCmd != nil {
		return tea.Batch(ogCmd, load)
	}
	return load
}

func (p *Live) View(ctx *Context, width, height int) string {
	if ctx.Live == nil || ctx.Live.Data == nil {
		return p.waiting(ctx, width, height)
	}
	t := ctx.Theme
	d := ctx.Live.Data
	me := d.Me()
	myTeam := "ORDER"
	if me != nil {
		myTeam = me.Team
	}
	enemy := liveclient.EnemyTeam(myTeam)

	// ---- header ----
	gt := d.GameData.GameTime
	live := t.LossS.Render("● LIVE")
	if !ctx.Blink {
		live = t.Faint.Render("● LIVE")
	}
	bk, rk := d.TeamKills("ORDER"), d.TeamKills("CHAOS")
	bg, rg := d.TeamItemGold("ORDER"), d.TeamItemGold("CHAOS")
	score := t.BlueTeam.Render(itoa(bk)) + t.Faint.Render(" vs ") + t.RedTeam.Render(itoa(rk))
	hw, _ := w.Inner(width, 4)
	left := live + "  " + t.Big.Render(mmss(gt)) + "  " + t.Label.Render(modeName(d.GameData.GameMode)+" · "+d.GameData.MapTerrain) + "   Kills " + score
	lead := bg - rg
	if myTeam == "CHAOS" {
		lead = -lead
	}
	leadTxt := t.Label.Render("Item gold lead ") + delta(t, float64(lead)/1000, 1, false) + t.Faint.Render("k")
	line1 := w.Fit(left, hw-w.Width(leadTxt)) + leadTxt
	line2 := t.BlueTeam.Render(w.FitRight(kNum(bg), 6)) + " " + w.SplitBar(float64(bg), float64(rg), max(4, hw-14), t.Blue, t.Red) + " " + t.RedTeam.Render(kNum(rg))
	header := w.Panel(t, "Match", line1+"\n"+line2, width, 4, true)

	rest := height - 4
	top := min(14, rest-8) // 2 team headers + 10 players + border
	bot := rest - top
	cols := w.Split(width, 13, 7)

	// ---- scoreboard ----
	sw, _ := w.Inner(cols[0], top)
	var sb []string
	maxGold := 1
	for _, pl := range d.AllPlayers {
		maxGold = max(maxGold, pl.ItemGold())
	}
	for _, team := range []string{myTeam, enemy} {
		style := t.BlueTeam
		label := "BLUE"
		if team == "CHAOS" {
			style, label = t.RedTeam, "RED"
		}
		if team == myTeam {
			label += " · your team"
		}
		sb = append(sb, style.Render(label))
		players := d.Team(team)
		sort.SliceStable(players, func(i, j int) bool { return posRank(players[i].Position) < posRank(players[j].Position) })
		// your record against each enemy champion (and with each ally's), when wide enough
		recW := 0
		if sw >= 100 {
			recW = 12
		}
		rankW := 0 // each player's rank, from the lookup at game start
		if sw >= 64 {
			rankW = 9
		} else if sw >= 40 {
			rankW = 4 // short: G2, P3
		}
		byName := champIDs(ctx)
		for _, pl := range players {
			isMe := me != nil && pl.RiotID == me.RiotID && pl.SummonerName == me.SummonerName
			badge := ""
			if in, ok := p.intel[pl.RiotID]; ok && !isMe && p.intelFor == ctx.Live.SessionID {
				badge = metBadge(t, in.Games)
			}
			rec := ""
			if recW > 0 && !isMe && p.intelFor == ctx.Live.SessionID {
				r := p.champs.WithAlly[byName[pl.ChampionName]]
				prefix := "with "
				if team != myTeam {
					r, prefix = p.champs.VsAny[byName[pl.ChampionName]], "vs "
				}
				if r.Games > 0 {
					rec = t.Faint.Render(prefix) + lipgloss.NewStyle().Foreground(wrColor(t, r.WinRate(), r.Games)).Render(itoa(r.Wins)+"-"+itoa(r.Games-r.Wins))
				}
			}
			lw := sw - 5 - recW
			if p.scout {
				sb = append(sb, w.Fit(scoutLine(ctx, pl, isMe, lw+recW), lw+recW)+" "+w.FitRight(badge, 4))
				continue
			}
			rk := ""
			if rankW > 0 {
				rk = playerRank(ctx, pl, isMe, rankW)
			}
			sb = append(sb, rk+w.Fit(playerLine(ctx, pl, isMe, maxGold, lw-rankW), lw-rankW)+w.FitRight(rec, recW)+" "+w.FitRight(badge, 4))
		}
	}
	sbTitle, sbNote := "Scoreboard", "s: scout"
	if p.scout {
		n := 0
		if ctx.ScoutFor == ctx.Live.SessionID {
			n = len(ctx.Scout)
		}
		sbTitle, sbNote = "Scout · rank & last 20 games", "s: back · "+itoa(n)+"/9 looked up"
	}
	if sw > 60 {
		sbTitle += "  ·  " + sbNote
	}
	scoreboard := w.Panel(t, sbTitle, strings.Join(sb, "\n"), cols[0], top, false)

	// ---- my champion ----
	cw, _ := w.Inner(cols[1], top)
	var mc []string
	if me != nil {
		cs := d.ActivePlayer.ChampionStats
		mc = append(mc, t.Me.Render(me.ChampionName)+t.Label.Render("  lvl ")+t.Value.Render(itoa(d.ActivePlayer.Level))+
			t.Label.Render("  gold ")+lipgloss.NewStyle().Foreground(t.Gold).Bold(true).Render(f0(d.ActivePlayer.CurrentGold)))
		bw := max(4, cw-16)
		hp := 0.0
		if cs.MaxHealth > 0 {
			hp = cs.CurrentHealth / cs.MaxHealth
		}
		mc = append(mc, t.Label.Render("HP  ")+w.Bar(hp, bw, t.Scale(hp, 0.3, 0.6), t.Dim)+" "+t.Value.Render(f0(cs.CurrentHealth)))
		if cs.ResourceMax > 0 {
			mc = append(mc, t.Label.Render(w.Fit(resName(cs.ResourceType), 4))+w.Bar(cs.ResourceValue/cs.ResourceMax, bw, t.Blue, t.Dim)+" "+t.Value.Render(f0(cs.ResourceValue)))
		}
		stat := func(l, v string) string { return w.Fit(t.Label.Render(l)+" "+t.Value.Render(v), cw/2) }
		mc = append(mc, "",
			stat("AD   ", f0(cs.AttackDamage))+stat("AP   ", f0(cs.AbilityPower)),
			stat("Armor", f0(cs.Armor))+stat("MR   ", f0(cs.MagicResist)),
			stat("AS   ", f2(cs.AttackSpeed))+stat("MS   ", f0(cs.MoveSpeed)),
			stat("Crit ", pct(cs.CritChance))+stat("Haste", f0(cs.AbilityHaste)),
			"")
		mins := gt / 60
		if mins > 0.5 {
			mc = append(mc, t.Label.Render("CS ")+t.Value.Render(itoa(me.Scores.CreepScore))+t.Label.Render("  ("+f1(float64(me.Scores.CreepScore)/mins)+"/min)"))
		}
		b := ctx.Benchmark
		if b.Samples > 0 {
			mc = append(mc, t.Label.Render("vs your avg at "+mmss(gt)+": ")+delta(t, float64(me.Scores.CreepScore)-b.CS, 0, false)+t.Faint.Render(" CS"))
		} else {
			mc = append(mc, t.Faint.Render("CS benchmark appears after a few recorded games"))
		}
	}
	champ := w.Panel(t, "You", strings.Join(mc, "\n"), cols[1], top, false)

	// ---- trend chart ----
	bcols := w.Split(width, 6, 6, 5, 4)
	chw, chh := w.Inner(bcols[0], bot)
	var vals []float64
	color := t.Teal
	var opts w.ChartOpts
	for _, s := range ctx.Live.Snapshots {
		switch p.chart {
		case 0:
			vals = append(vals, float64(s.CS))
		case 1:
			vals = append(vals, float64(s.TeamItemGold-s.EnemyItemGold))
		case 2:
			vals = append(vals, s.Gold)
		}
	}
	switch p.chart {
	case 1:
		color = t.Green
		opts = w.ChartOpts{Ref: ptr(0), NegColor: t.Loss}
		if len(vals) > 0 {
			lo, hi := vals[0], vals[0]
			for _, v := range vals {
				lo, hi = min(lo, v), max(hi, v)
			}
			m := max(abs(lo), abs(hi), 500)
			opts.Min, opts.Max = ptr(-m), ptr(m)
		}
	case 2:
		color = t.Gold
	}
	opts.Color, opts.AxisColor = color, t.Dim
	chartBody := t.Faint.Render("c: switch chart · ") + t.Accent.Render(liveCharts[p.chart]) + "\n" + w.Chart(vals, chw, max(1, chh-1), opts)
	chart := w.Panel(t, "This game", chartBody, bcols[0], bot, false)

	// ---- kill feed ----
	fw, fh := w.Inner(bcols[2], bot)
	evs := d.Events.Events
	var feed []string
	for i := len(evs) - 1; i >= 0 && len(feed) < fh; i-- {
		e := evs[i]
		line := eventLine(ctx, d, e, myTeam)
		if line != "" {
			feed = append(feed, w.Fit(t.Faint.Render(mmss(e.EventTime)+" ")+line, fw))
		}
	}
	if len(feed) == 0 {
		feed = append(feed, t.Faint.Render("quiet so far…"))
	}
	feedP := w.Panel(t, "Feed", strings.Join(feed, "\n"), bcols[2], bot, false)

	// ---- ping ----
	pw, ph := w.Inner(bcols[3], bot)
	var ping []string
	if ctx.Net != nil && len(ctx.Net.Samples) > 0 {
		s := ctx.Net.Samples
		last := s[len(s)-1]
		med := netlog.Median(s)
		var rtts []float64
		spikes, lost := 0, 0
		for _, x := range s {
			rtts = append(rtts, x.RTT)
			if netlog.IsSpike(x.RTT, med) {
				spikes++
			}
			lost += x.Lost
		}
		ping = append(ping,
			t.Label.Render("Ping ")+lipgloss.NewStyle().Foreground(t.Scale(last.RTT, 80, 40)).Bold(true).Render(f0(last.RTT)+" ms")+t.Faint.Render(" "+last.Adapter),
			t.Label.Render("Spikes ")+spikeStr(ctx, spikes)+t.Label.Render("  lost ")+lostStr(ctx, lost))
		ping = append(ping, w.Chart(rtts, pw, max(1, ph-2), w.ChartOpts{Min: ptr(0), Color: t.Teal, AxisColor: t.Dim, Format: func(v float64) string { return f0(v) }}))
	} else {
		ping = append(ping, t.Faint.Render("Waiting for League's"), t.Faint.Render("network log (every 10 s)"))
	}
	pingP := w.Panel(t, "Network", strings.Join(ping, "\n"), bcols[3], bot, false)

	builds := p.pastBuilds(ctx, me, bcols[1], bot)
	return w.Col(header, w.Row(scoreboard, champ), w.Row(chart, builds, feedP, pingP))
}

func (p *Live) waiting(ctx *Context, width, height int) string {
	t := ctx.Theme
	logo := []string{
		"██╗      ██████╗ ██╗     ███████╗████████╗ █████╗ ████████╗",
		"██║     ██╔═══██╗██║     ██╔════╝╚══██╔══╝██╔══██╗╚══██╔══╝",
		"██║     ██║   ██║██║     ███████╗   ██║   ███████║   ██║   ",
		"██║     ██║   ██║██║     ╚════██║   ██║   ██╔══██║   ██║   ",
		"███████╗╚██████╔╝███████╗███████║   ██║   ██║  ██║   ██║   ",
		"╚══════╝ ╚═════╝ ╚══════╝╚══════╝   ╚═╝   ╚═╝  ╚═╝   ╚═╝   ",
	}
	iw, ih := w.Inner(width, height)
	var lines []string
	grad := []lipgloss.Color{"#F0E6D2", "#E4C88E", "#C8AA6E", "#A88B4E", "#86703F", "#6B5A33"}
	for i, l := range logo {
		lines = append(lines, w.Center(lipgloss.NewStyle().Foreground(grad[i]).Render(l), iw))
	}
	phase := ctx.Client.Phase
	status := t.Faint.Render("League client not detected")
	if ctx.Client.Connected {
		status = t.Accent.Render("Client: " + phaseName(phase))
	}
	dots := strings.Repeat("·", 1+int(boolInt(ctx.Blink)))
	lines = append(lines, "", w.Center(t.Big.Render("Waiting for a game "+dots), iw), "", w.Center(status, iw), "")
	c := ctx.Counts
	lines = append(lines,
		w.Center(t.Label.Render("This page fills in automatically when a match starts."), iw),
		w.Center(t.Label.Render("Every game is recorded: CS, gold, kills and ping every 5 seconds."), iw),
		"",
		w.Center(t.Faint.Render("Recorded so far: "+itoa(c.Sessions)+" live games · "+itoa(c.Snapshots)+" snapshots · "+itoa(c.Events)+" events"), iw))
	pad := max(0, (ih-len(lines))/2)
	body := strings.Repeat("\n", pad) + strings.Join(lines, "\n")
	return w.Panel(t, "Live", body, width, height, false)
}

func playerLine(ctx *Context, pl liveclient.Player, isMe bool, maxGold, width int) string {
	t := ctx.Theme
	name := t.Value
	if isMe {
		name = t.Me
	}
	champ := name.Render(w.Fit(pl.ChampionName, 11))
	who := t.Label.Render(w.Fit(pl.Name(), 12))
	lvl := t.Faint.Render("lv") + t.Value.Render(w.FitRight(itoa(pl.Level), 2))
	s := pl.Scores
	kda := w.FitRight(itoa(s.Kills)+"/"+itoa(s.Deaths)+"/"+itoa(s.Assists), 8)
	cs := t.Label.Render(w.FitRight(itoa(s.CreepScore), 4) + "cs")
	vis := lipgloss.NewStyle().Foreground(t.Purple).Render(w.FitRight(f0(s.WardScore), 3) + "v")
	gold := lipgloss.NewStyle().Foreground(t.Gold).Render(w.FitRight(kNum(pl.ItemGold()), 6))
	status := "      "
	if pl.IsDead {
		status = t.LossS.Render(w.Fit(" ☠ "+f0(pl.RespawnTimer)+"s", 6))
	}
	line := champ + " " + who + " " + lvl + " " + t.Value.Render(kda) + " " + cs + " " + vis + " " + gold + status
	if bw := width - w.Width(line) - 1; bw >= 6 {
		c := t.Blue
		if pl.Team == "CHAOS" {
			c = t.Red
		}
		if isMe {
			c = t.Gold
		}
		line += " " + w.Bar(float64(pl.ItemGold())/float64(maxGold), bw, c, t.Dim)
	}
	return w.Fit(line, width)
}

func eventLine(ctx *Context, d *liveclient.AllGameData, e liveclient.Event, myTeam string) string {
	t := ctx.Theme
	teamOf := map[string]string{}
	for _, p := range d.AllPlayers {
		teamOf[p.SummonerName] = p.Team
		teamOf[p.Name()] = p.Team
		teamOf[p.RiotID] = p.Team
	}
	who := func(n string) string {
		short := n
		if i := strings.Index(n, "#"); i > 0 {
			short = n[:i]
		}
		switch teamOf[n] {
		case myTeam:
			return t.BlueTeam.Render(short)
		case "":
			return t.Label.Render(short)
		default:
			return t.RedTeam.Render(short)
		}
	}
	switch e.EventName {
	case "ChampionKill":
		return who(e.KillerName) + t.Faint.Render(" ⚔ ") + who(e.VictimName)
	case "FirstBlood":
		return t.Warn.Render("First blood")
	case "Multikill":
		return who(e.KillerName) + t.Warn.Render(" multikill ×"+itoa(e.KillStreak))
	case "DragonKill":
		return who(e.KillerName) + t.Label.Render(" took ") + t.Warn.Render(e.DragonType+" drake")
	case "BaronKill":
		return who(e.KillerName) + t.Label.Render(" took ") + lipgloss.NewStyle().Foreground(ctx.Theme.Purple).Bold(true).Render("Baron")
	case "HeraldKill":
		return who(e.KillerName) + t.Label.Render(" took Herald")
	case "HordeKill":
		return who(e.KillerName) + t.Label.Render(" took Voidgrubs")
	case "TurretKilled":
		return who(e.KillerName) + t.Label.Render(" destroyed a turret")
	case "InhibKilled":
		return who(e.KillerName) + t.Label.Render(" destroyed an inhibitor")
	case "Ace":
		return t.Warn.Render("ACE")
	case "GameStart":
		return t.Label.Render("Game started")
	case "MinionsSpawning":
		return t.Label.Render("Minions spawned")
	}
	return ""
}

func posRank(p string) int {
	switch p {
	case "TOP":
		return 0
	case "JUNGLE":
		return 1
	case "MIDDLE":
		return 2
	case "BOTTOM":
		return 3
	case "UTILITY":
		return 4
	}
	return 5
}

func modeName(m string) string {
	switch m {
	case "CLASSIC":
		return "Summoner's Rift"
	case "ARAM":
		return "ARAM"
	case "CHERRY":
		return "Arena"
	}
	return m
}

func resName(r string) string {
	switch r {
	case "MANA":
		return "MP"
	case "ENERGY":
		return "EN"
	case "RAGE", "FURY":
		return "RG"
	}
	return "RES"
}

func phaseName(p string) string {
	switch p {
	case "None", "":
		return "idle"
	case "Lobby":
		return "in lobby"
	case "Matchmaking":
		return "in queue"
	case "ReadyCheck":
		return "match found!"
	case "ChampSelect":
		return "champion select"
	case "InProgress", "GameStart":
		return "game loading"
	case "WaitingForStats", "PreEndOfGame", "EndOfGame":
		return "post game"
	}
	return p
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func spikeStr(ctx *Context, n int) string {
	if n == 0 {
		return ctx.Theme.Win.Render("0")
	}
	return ctx.Theme.LossS.Render(itoa(n))
}

func lostStr(ctx *Context, n int) string {
	if n == 0 {
		return ctx.Theme.Win.Render("0")
	}
	return ctx.Theme.Warn.Render(itoa(n))
}

// buildItem reports whether an item belongs in a build summary: finished
// items and boots. Without the client's item classes, trinkets and
// components (ids under 3000) are left out.
func buildItem(ctx *Context, id int) bool {
	if c, ok := ctx.ItemClass[id]; ok {
		return c == lcu.ItemFinal || c == lcu.ItemBoots
	}
	return id >= 3000 && id != 3340 && id != 3363 && id != 3364
}

// pastBuilds shows what you built on this champion before: in your games
// against the current lane opponent, and your usual items, ticking off the
// ones you own now.
func (p *Live) pastBuilds(ctx *Context, me *liveclient.Player, width, height int) string {
	t := ctx.Theme
	iw, ih := w.Inner(width, height)
	if me == nil {
		return w.Panel(t, "Your builds", t.Faint.Render("waiting for your champion…"), width, height, false)
	}
	title := "Your builds · " + me.ChampionName
	if p.intelFor != ctx.Live.SessionID {
		return w.Panel(t, title, t.Faint.Render("loading…"), width, height, false)
	}
	// keep finished items only, so the lists show real builds
	var rows []store.ChampMatchRow
	for _, r := range p.past {
		var items []store.ItemBuy
		for _, b := range r.Items {
			if buildItem(ctx, b.ItemID) {
				items = append(items, b)
			}
		}
		if len(items) > 0 {
			r.Items = items
			rows = append(rows, r)
		}
	}
	if len(rows) == 0 && !p.og.ready() {
		return w.Panel(t, title, t.Faint.Render("No earlier games on "+me.ChampionName+" with a\nknown build yet."), width, height, false)
	}
	owned := map[int]bool{}
	for _, it := range me.Items {
		owned[it.ItemID] = true
	}
	gold := lipgloss.NewStyle().Foreground(t.Gold)
	var top []string
	if p.og.ready() && len(p.og.a.Core.IDs) > 0 {
		// OP.GG's core and later items, ticked when owned; the first missing one is next
		var parts []string
		next := ""
		ids := append([]int{}, p.og.a.Core.IDs...)
		for _, opts := range [][]opgg.Build{p.og.a.Fourth, p.og.a.Fifth, p.og.a.Sixth} {
			if len(opts) > 0 && len(opts[0].IDs) > 0 {
				ids = append(ids, opts[0].IDs[0])
			}
		}
		// item names from the client, else from OP.GG's own answer
		ogNames := map[int]string{}
		for _, b := range append([]opgg.Build{p.og.a.Core, p.og.a.Boots}, append(append(p.og.a.Fourth, p.og.a.Fifth...), p.og.a.Sixth...)...) {
			for i, id := range b.IDs {
				if i < len(b.Names) {
					ogNames[id] = b.Names[i]
				}
			}
		}
		name := func(id int) string {
			if n := ctx.ItemNames[id]; n != "" {
				return n
			}
			if n := ogNames[id]; n != "" {
				return n
			}
			return itemName(ctx, id)
		}
		seen := map[int]bool{}
		for _, id := range ids {
			if seen[id] {
				continue
			}
			seen[id] = true
			if owned[id] {
				parts = append(parts, t.Win.Render("✓")+t.Faint.Render(name(id)))
			} else {
				if next == "" {
					next = name(id)
				}
				parts = append(parts, gold.Render(name(id)))
			}
		}
		top = append(top, t.Accent.Render("OP.GG")+t.Faint.Render(" · "+p.og.a.Tier+" · ")+lipgloss.NewStyle().Foreground(wrColor(t, p.og.a.Core.WinRate(), p.og.a.Core.Games)).Render(pct(p.og.a.Core.WinRate()))+t.Faint.Render(" with this core"))
		for _, l := range wrapPlain(strings.Join(parts, t.Faint.Render(" › ")), iw) {
			top = append(top, l)
		}
		if next != "" {
			top = append(top, t.Label.Render("next: ")+gold.Bold(true).Render(next))
		}
		top = append(top, "")
	}
	itemList := func(r store.ChampMatchRow) string {
		sep, timed := " · ", false
		for _, b := range r.Items {
			if b.TsMs >= 0 {
				sep, timed = " › ", true
				break
			}
		}
		if timed {
			sort.SliceStable(r.Items, func(i, j int) bool { return r.Items[i].TsMs < r.Items[j].TsMs })
		}
		var names []string
		for _, b := range r.Items {
			names = append(names, itemName(ctx, b.ItemID))
		}
		return strings.Join(names, sep)
	}
	lines := top

	// against the current lane opponent
	byName := champIDs(ctx)
	opp := ""
	if me.Position != "" {
		for _, pl := range ctx.Live.Data.AllPlayers {
			if pl.Team != me.Team && pl.Position == me.Position {
				opp = pl.ChampionName
			}
		}
	}
	if oppID := byName[opp]; oppID != 0 {
		var vs []store.ChampMatchRow
		wins := 0
		for _, r := range rows {
			if r.LaneOpp == oppID {
				vs = append(vs, r)
				if r.Win {
					wins++
				}
			}
		}
		if len(vs) == 0 {
			lines = append(lines, t.Label.Render("vs ")+t.RedTeam.Render(opp)+t.Faint.Render(" in lane: never before"))
		} else {
			lines = append(lines, t.Label.Render("vs ")+t.RedTeam.Render(opp)+t.Label.Render(" in lane  ")+
				lipgloss.NewStyle().Foreground(wrColor(t, float64(wins)/float64(len(vs)), len(vs))).Render(itoa(wins)+"-"+itoa(len(vs)-wins)))
			for i, r := range vs {
				if i == 3 || len(lines) >= ih/2 {
					break
				}
				res, rs := resultCell(t, r.Win)
				head := rs.Render(w.Fit(res, 5)) + t.Faint.Render(w.Fit(analytics.Ago(r.CreatedAt), 8)) +
					t.Value.Render(itoa(r.Kills)+"/"+itoa(r.Deaths)+"/"+itoa(r.Assists))
				lines = append(lines, head)
				for _, l := range draftWrap(itemList(r), iw-2) {
					lines = append(lines, "  "+gold.Render(l))
				}
			}
		}
		lines = append(lines, "")
	}

	// usual build over all games on the champion
	if len(rows) == 0 {
		lines = append(lines, t.Faint.Render("No earlier games of yours on "+me.ChampionName+" with a known build."))
		return w.Panel(t, title, strings.Join(lines, "\n"), width, height, false)
	}
	stats, n := store.BuildStats(rows, nil)
	lines = append(lines, t.Label.Render("Usually · "+itoa(n)+" games")+t.Faint.Render("   ✓ = you have it"))
	for _, s := range store.BuildOrder(stats, 0, 0) {
		if len(lines) >= ih {
			break
		}
		mark := t.Faint.Render("  ")
		if owned[s.ItemID] {
			mark = t.Win.Render("✓ ")
		}
		wr := float64(s.Wins) / float64(s.Games)
		lines = append(lines, mark+gold.Render(w.Fit(itemName(ctx, s.ItemID), iw-15))+
			t.Value.Render(w.FitRight(pct(s.Share), 5))+
			lipgloss.NewStyle().Foreground(wrColor(t, wr, s.Games)).Render(w.FitRight(itoa(s.Wins)+"-"+itoa(s.Games-s.Wins), 8)))
	}
	return w.Panel(t, title, strings.Join(lines, "\n"), width, height, false)
}

// scoutLine shows what the client knows about a player: solo rank and
// season record, form over their last 20 games, and how much they play the
// champion they are on.
func scoutLine(ctx *Context, pl liveclient.Player, isMe bool, width int) string {
	t := ctx.Theme
	name := t.Value
	if isMe {
		name = t.Me
	}
	head := name.Render(w.Fit(pl.ChampionName, 11)) + " " + t.Label.Render(w.Fit(pl.Name(), 12)) + " "
	if width < 95 { // compact: no player name
		head = name.Render(w.Fit(pl.ChampionName, 11)) + " "
	}
	if isMe {
		return w.Fit(head+t.Faint.Render("you"), width)
	}
	sp, ok := ctx.Scout[pl.RiotID]
	if !ok || ctx.ScoutFor != ctx.Live.SessionID {
		return w.Fit(head+t.Faint.Render("looking up…"), width)
	}
	if sp.Err != "" {
		return w.Fit(head+t.Faint.Render("— "+sp.Err), width)
	}
	rank := t.Faint.Render(w.Fit("unranked", 15))
	season := w.Fit("", 12)
	if r, ok := sp.Rank("RANKED_SOLO_5x5"); ok {
		rank = lipgloss.NewStyle().Foreground(t.Tier(r.Tier)).Bold(true).Render(w.Fit(rankLabel(r.Tier, r.Division)+" "+itoa(r.LP)+"LP", 15))
		if n := r.Wins + r.Losses; n > 0 {
			wr := float64(r.Wins) / float64(n)
			season = t.Label.Render(w.FitRight(itoa(r.Wins)+"-"+itoa(r.Losses), 7)) + lipgloss.NewStyle().Foreground(wrColor(t, wr, n)).Render(w.FitRight(pct(wr), 5))
		}
	}
	wins, games := sp.Record(0)
	form := t.Faint.Render(w.FitRight("—", 6))
	if games > 0 {
		form = lipgloss.NewStyle().Foreground(wrColor(t, float64(wins)/float64(games), games)).Render(w.FitRight(itoa(wins)+"-"+itoa(games-wins), 6))
	}
	streak := "    "
	if s := sp.Streak(); s >= 3 {
		streak = t.Win.Render(w.FitRight("▲"+itoa(s), 4))
	} else if s <= -3 {
		streak = t.LossS.Render(w.FitRight("▼"+itoa(-s), 4))
	}
	// the champion they are on, in their recent games
	champ := ""
	for id, n := range ctx.ChampNames {
		if n == pl.ChampionName && id == champIDs(ctx)[n] {
			cw, cg := sp.Record(id)
			switch {
			case games == 0:
			case cg == 0:
				champ = t.Warn.Render("not in last " + itoa(games))
			default:
				champ = t.Label.Render("on it "+itoa(cg)+"/"+itoa(games)+" ") +
					lipgloss.NewStyle().Foreground(wrColor(t, float64(cw)/float64(cg), cg)).Render(itoa(cw)+"-"+itoa(cg-cw))
			}
			break
		}
	}
	if width < 95 { // compact: rank, form, champion; the season record goes
		return w.Fit(head+rank+form+streak+"  "+champ, width)
	}
	return w.Fit(head+rank+season+t.Faint.Render(" │ last 20 ")+form+streak+t.Faint.Render(" │ ")+champ, width)
}

// rankLabel is a short rank: "Gold 2", "Plat 4", "Master".
func rankLabel(tier, division string) string {
	lbl := map[string]string{"PLATINUM": "Plat", "EMERALD": "Emer", "DIAMOND": "Dia", "GRANDMASTER": "GM", "CHALLENGER": "Chall"}[tier]
	if lbl == "" && tier != "" {
		lbl = strings.ToUpper(tier[:1]) + strings.ToLower(tier[1:])
	}
	if d := map[string]string{"I": "1", "II": "2", "III": "3", "IV": "4"}[division]; d != "" && tier != "MASTER" && tier != "GRANDMASTER" && tier != "CHALLENGER" {
		lbl += " " + d
	}
	return lbl
}

// rankAbbrev is a rank in two or three letters: G2, P3, M, GM, C.
func rankAbbrev(tier, division string) string {
	lbl := map[string]string{"IRON": "I", "BRONZE": "B", "SILVER": "S", "GOLD": "G", "PLATINUM": "P", "EMERALD": "E", "DIAMOND": "D",
		"MASTER": "M", "GRANDMASTER": "GM", "CHALLENGER": "C"}[tier]
	if d := map[string]string{"I": "1", "II": "2", "III": "3", "IV": "4"}[division]; d != "" && len(lbl) == 1 && tier != "MASTER" && tier != "CHALLENGER" {
		lbl += d
	}
	return lbl
}

// playerRank is a player's solo rank for the scoreboard (flex, marked "f",
// when they have no solo rank), from the lookup made when the game started.
func playerRank(ctx *Context, pl liveclient.Player, isMe bool, width int) string {
	t := ctx.Theme
	short := width < 9
	cell := func(tier, division, mark string) string {
		lbl := rankLabel(tier, division)
		if short {
			lbl = rankAbbrev(tier, division)
			mark = ""
		}
		return lipgloss.NewStyle().Foreground(t.Tier(tier)).Bold(true).Render(w.Fit(lbl+mark, width-1)) + " "
	}
	unranked := "unranked"
	if short {
		unranked = "—"
	}
	if isMe {
		if r, ok := ctx.Rank(); ok {
			mark := ""
			if r.Queue == "RANKED_FLEX_SR" {
				mark = "f"
			}
			return cell(r.Tier, r.Division, mark)
		}
		return t.Faint.Render(w.Fit(unranked, width-1)) + " "
	}
	sp, ok := ctx.Scout[pl.RiotID]
	switch {
	case pl.IsBot:
		return t.Faint.Render(w.Fit("bot", width))
	case !ok || ctx.ScoutFor != ctx.Live.SessionID:
		return t.Faint.Render(w.Fit("…", width))
	case sp.Err != "":
		return t.Faint.Render(w.Fit("?", width))
	}
	if r, ok := sp.Rank("RANKED_SOLO_5x5"); ok {
		return cell(r.Tier, r.Division, "")
	}
	if r, ok := sp.Rank("RANKED_FLEX_SR"); ok {
		return cell(r.Tier, r.Division, "f")
	}
	return t.Faint.Render(w.Fit("unranked", width-1)) + " "
}

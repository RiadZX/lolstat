package pages

import (
	"sort"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/RiadZX/lolstat/internal/source/liveclient"
	"github.com/RiadZX/lolstat/internal/source/netlog"
	"github.com/RiadZX/lolstat/internal/store"
	w "github.com/RiadZX/lolstat/internal/ui/widgets"
)

// Live shows the game in progress: scoreboard, your champion, gold and CS
// against your own history, the kill feed and your ping.
type Live struct {
	chart int // which chart is shown in the trend panel

	// players met in earlier games, looked up once per live session
	intel    map[string]store.Intel // by Riot ID as the live API reports it
	intelFor int64                  // session the lookup belongs to
	pending  bool
	champs   store.DraftIntel // your record against / with each champion in this game
}

type liveIntelLoaded struct {
	session int64
	intel   map[string]store.Intel
	champs  store.DraftIntel
}

func NewLive() *Live { return &Live{} }

func (p *Live) Title() string { return "Live" }
func (p *Live) Help() []Binding {
	return []Binding{{"c", "switch chart"}}
}

var liveCharts = []string{"CS", "Gold lead (items)", "Your gold"}

func (p *Live) Update(msg tea.Msg, ctx *Context) tea.Cmd {
	switch m := msg.(type) {
	case tea.KeyMsg:
		if m.String() == "c" {
			p.chart = (p.chart + 1) % len(liveCharts)
		}
	case liveIntelLoaded:
		p.intel, p.intelFor, p.pending, p.champs = m.intel, m.session, false, m.champs
	}
	if ctx.Live == nil || ctx.Live.Data == nil || ctx.Store == nil || p.pending {
		return nil
	}
	sess := ctx.Live.SessionID
	if p.intel != nil && p.intelFor == sess {
		return nil
	}
	var ids []string
	for _, pl := range ctx.Live.Data.AllPlayers {
		if pl.RiotID != "" {
			ids = append(ids, pl.RiotID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	// champion ids for the record against each enemy champion
	byName := map[string]int{}
	for id, n := range ctx.ChampNames {
		byName[n] = id
	}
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
	return func() tea.Msg {
		in, _ := st.LiveIntel(ids)
		if in == nil {
			in = map[string]store.Intel{}
		}
		champs, _ := st.DraftIntel(pos, mine, allies, enemies, nil)
		return liveIntelLoaded{session: sess, intel: in, champs: champs}
	}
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
		byName := map[string]int{}
		for id, n := range ctx.ChampNames {
			byName[n] = id
		}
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
			sb = append(sb, w.Fit(playerLine(ctx, pl, isMe, maxGold, lw), lw)+w.FitRight(rec, recW)+" "+w.FitRight(badge, 4))
		}
	}
	scoreboard := w.Panel(t, "Scoreboard", strings.Join(sb, "\n"), cols[0], top, false)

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
	bcols := w.Split(width, 9, 6, 5)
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
	fw, fh := w.Inner(bcols[1], bot)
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
	feedP := w.Panel(t, "Feed", strings.Join(feed, "\n"), bcols[1], bot, false)

	// ---- ping ----
	pw, ph := w.Inner(bcols[2], bot)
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
	pingP := w.Panel(t, "Network", strings.Join(ping, "\n"), bcols[2], bot, false)

	return w.Col(header, w.Row(scoreboard, champ), w.Row(chart, feedP, pingP))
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

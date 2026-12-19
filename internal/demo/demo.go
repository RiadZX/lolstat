// Package demo simulates the game and the League client so every screen can be
// tried without League running. It implements the same interfaces as the real
// sources, so the collector and UI cannot tell the difference.
package demo

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"math/rand"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/RiadZX/lolstat/internal/ingest"
	"github.com/RiadZX/lolstat/internal/model"
	"github.com/RiadZX/lolstat/internal/source/lcu"
	"github.com/RiadZX/lolstat/internal/source/liveclient"
	"github.com/RiadZX/lolstat/internal/source/netlog"
	"github.com/RiadZX/lolstat/internal/store"
)

var champions = []string{"Ahri", "Jinx", "Lee Sin", "Thresh", "Darius", "Ezreal", "Lux", "Yasuo", "Vi", "Orianna",
	"Kai'Sa", "Leona", "Garen", "Viego", "Sylas", "Caitlyn", "Nautilus", "Sett", "Graves", "Syndra"}

type itemDef struct {
	id    int
	name  string
	price int
}

var itemPool = []itemDef{{1055, "Doran's Blade", 450}, {1001, "Boots", 300}, {1036, "Long Sword", 350}, {3006, "Berserker's Greaves", 800},
	{1037, "Pickaxe", 875}, {6672, "Kraken Slayer", 1875}, {1018, "Cloak of Agility", 600}, {1038, "B. F. Sword", 1300},
	{3031, "Infinity Edge", 1500}, {3094, "Rapid Firecannon", 2600}, {3036, "Lord Dominik's Regards", 3000}, {3072, "Bloodthirster", 3400}}

func champID(name string) int {
	for i, c := range champions {
		if c == name {
			return 100 + i
		}
	}
	return 0
}

// Sim is the simulated game plus client.
type Sim struct {
	mu       sync.Mutex
	rng      *rand.Rand
	speed    float64
	game     *simGame
	nextAt   time.Time
	finished []lcu.Match
	details  map[int64][2][]byte
	draft    *simDraft // the champion select before the next game
	pages    []demoPage
	nextPage int
	lp       int
	tier     string
	div      int // 0=IV .. 3=I
	wins     int
	losses   int
}

func New() *Sim {
	speed := 8.0
	if v, err := strconv.ParseFloat(os.Getenv("LOLSTAT_DEMO_SPEED"), 64); err == nil && v > 0 {
		speed = v // e.g. 200 to play a whole match in seconds
	}
	return &Sim{rng: rand.New(rand.NewSource(time.Now().UnixNano())), speed: speed, tier: "GOLD", div: 1, lp: 42, wins: 61, losses: 55,
		nextAt: time.Now().Add(draftLength + 2*time.Second)}
}

type simEvent struct {
	t      float64
	name   string
	killer int
	victim int
}

type simPlayer struct {
	champ  string
	name   string
	team   string
	pos    string // TOP, JUNGLE, MIDDLE, BOTTOM, UTILITY
	csRate float64
	gpm    float64
}

type simGame struct {
	start   time.Time
	length  float64
	players []simPlayer
	events  []simEvent
	win     bool
	id      int64
}

func (s *Sim) newGame() *simGame {
	g := &simGame{start: time.Now(), length: float64(22*60 + s.rng.Intn(13*60)), id: time.Now().Unix()}
	perm := s.rng.Perm(len(champions))
	for i := 0; i < 10; i++ {
		team := "ORDER"
		if i >= 5 {
			team = "CHAOS"
		}
		name := fmt.Sprintf("Player%d", i+1)
		if i == 0 {
			name = "You"
		}
		cs := 5.5 + s.rng.Float64()*3
		if i%5 == 4 {
			cs = 1.2
		}
		champ := champions[perm[i]]
		if s.draft != nil {
			champ = s.draft.liveOrder()[i]
		}
		// you (slot 0) play bottom; the rest of your team fills the other roles
		pos := [...]string{"BOTTOM", "TOP", "JUNGLE", "MIDDLE", "UTILITY", "TOP", "JUNGLE", "MIDDLE", "BOTTOM", "UTILITY"}[i]
		g.players = append(g.players, simPlayer{champ: champ, name: name, team: team, pos: pos, csRate: cs, gpm: 330 + s.rng.Float64()*150})
	}
	if s.draft == nil { // no champion select ran: you play your main
		for j := range g.players {
			if g.players[j].champ == "Jinx" {
				g.players[j].champ = g.players[0].champ
			}
		}
		g.players[0].champ = "Jinx"
	}
	g.win = s.rng.Float64() < 0.55
	// kills: winners get more
	for t := 90.0; t < g.length; t += 20 + s.rng.Float64()*70 {
		k := s.rng.Intn(10)
		if g.win && s.rng.Float64() < 0.2 {
			k = s.rng.Intn(5)
		}
		v := s.rng.Intn(5)
		if k < 5 {
			v += 5
		}
		g.events = append(g.events, simEvent{t: t, name: "ChampionKill", killer: k, victim: v})
	}
	for _, t := range []float64{300, 660, 1020, 1380} {
		if t < g.length {
			g.events = append(g.events, simEvent{t: t + s.rng.Float64()*60, name: "DragonKill", killer: s.rng.Intn(10), victim: -1})
		}
	}
	for t := 840.0; t < g.length; t += 120 + s.rng.Float64()*120 {
		g.events = append(g.events, simEvent{t: t, name: "TurretKilled", killer: s.rng.Intn(10), victim: -1})
	}
	sortEvents(g.events)
	return g
}

func sortEvents(e []simEvent) {
	for i := 1; i < len(e); i++ {
		for j := i; j > 0 && e[j].t < e[j-1].t; j-- {
			e[j], e[j-1] = e[j-1], e[j]
		}
	}
}

// AllGameData implements liveclient.Source.
func (s *Sim) AllGameData(_ context.Context) (*liveclient.AllGameData, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	if s.game == nil {
		if now.Before(s.nextAt) {
			return nil, liveclient.ErrNotInGame
		}
		s.game = s.newGame()
		s.draft = nil
	}
	g := s.game
	t := now.Sub(g.start).Seconds() * s.speed
	if t > g.length {
		s.finish(g)
		s.game = nil
		s.nextAt = now.Add(45 * time.Second)
		return nil, liveclient.ErrNotInGame
	}
	return s.render(g, t), nil
}

func (s *Sim) render(g *simGame, t float64) *liveclient.AllGameData {
	d := &liveclient.AllGameData{}
	d.GameData = liveclient.GameData{GameMode: "CLASSIC", GameTime: t, MapName: "Map11", MapNumber: 11, MapTerrain: "Infernal"}
	k := make([]int, 10)
	de := make([]int, 10)
	as := make([]int, 10)
	for i, e := range g.events {
		if e.t > t {
			break
		}
		ev := liveclient.Event{EventID: i, EventName: e.name, EventTime: e.t, KillerName: g.players[e.killer].name}
		if e.name == "ChampionKill" {
			k[e.killer]++
			de[e.victim]++
			ev.VictimName = g.players[e.victim].name
			mate := (e.killer/5)*5 + (e.killer+1+i)%5
			if mate != e.killer {
				as[mate]++
			}
		}
		if e.name == "DragonKill" {
			ev.DragonType = "Infernal"
		}
		d.Events.Events = append(d.Events.Events, ev)
	}
	for i, p := range g.players {
		earned := p.gpm * t / 60
		var items []liveclient.Item
		spent := 0
		for slot, it := range itemPool {
			if spent+it.price > int(earned*0.9) {
				break
			}
			spent += it.price
			items = append(items, liveclient.Item{DisplayName: it.name, ItemID: it.id, Price: it.price, Count: 1, Slot: slot})
		}
		lvl := int(math.Min(18, 1+t/95))
		dead := false
		respawn := 0.0
		for _, e := range g.events {
			if e.name == "ChampionKill" && e.victim == i && t-e.t < 25 && t >= e.t {
				dead = true
				respawn = 25 - (t - e.t)
			}
		}
		d.AllPlayers = append(d.AllPlayers, liveclient.Player{
			ChampionName: p.champ, RiotID: p.name + "#DEMO", SummonerName: p.name, Team: p.team, Level: lvl,
			IsDead: dead, RespawnTimer: respawn, Position: p.pos,
			Scores: liveclient.Scores{Kills: k[i], Deaths: de[i], Assists: as[i], CreepScore: int(p.csRate * t / 60), WardScore: t / 90 * (0.7 + float64(i%5)*0.15) * map[bool]float64{true: 2.2, false: 1}[i%5 == 4]},
			Items:  items,
		})
		if i == 0 {
			lv := float64(lvl)
			d.ActivePlayer = liveclient.ActivePlayer{
				SummonerName: p.name, RiotID: p.name + "#DEMO", Level: lvl, CurrentGold: math.Max(0, earned-float64(spent)),
				ChampionStats: liveclient.ChampionStats{
					AttackDamage: 60 + lv*4 + float64(spent)/60, AbilityPower: 0, Armor: 28 + lv*4.2, MagicResist: 30 + lv*1.3,
					AttackSpeed: 0.65 + lv*0.03 + float64(spent)/30000, MoveSpeed: 330 + float64(len(items))*6, CritChance: math.Min(1, float64(spent)/12000),
					MaxHealth: 640 + lv*100, CurrentHealth: (640 + lv*100) * (0.4 + 0.6*math.Abs(math.Sin(t/40))),
					ResourceType: "MANA", ResourceMax: 300 + lv*40, ResourceValue: (300 + lv*40) * 0.7, AbilityHaste: float64(len(items)) * 5, AttackRange: 525,
				},
			}
		}
	}
	return d
}

func (s *Sim) finish(g *simGame) {
	me := s.render(g, g.length).AllPlayers[0]
	gpm := g.players[0].gpm
	mg := model.Game{GameID: g.id, CreatedAt: g.start, Duration: time.Duration(g.length) * time.Second, QueueID: 420, Mode: "CLASSIC",
		ChampionID: champID(me.ChampionName), Champion: me.ChampionName, Win: g.win, Kills: me.Scores.Kills, Deaths: me.Scores.Deaths,
		Assists: me.Scores.Assists, CS: me.Scores.CreepScore, Gold: int(gpm * g.length / 60), Damage: int(g.length * 14),
		Vision: int(g.length / 80), Level: me.Level, Items: []int{6672, 3031, 3006, 0, 0, 0, 3340}, MultiKill: 1}
	mr, tr := matchDocs(mg)
	if s.details == nil {
		s.details = map[int64][2][]byte{}
	}
	s.details[g.id] = [2][]byte{mr, tr}
	var m lcu.Match
	_ = json.Unmarshal(mr, &m)
	s.finished = append([]lcu.Match{m}, s.finished...)
	if g.win {
		s.lp += 18 + s.rng.Intn(6)
		s.wins++
	} else {
		s.lp -= 15 + s.rng.Intn(6)
		s.losses++
	}
	s.normalizeLP()
}

func (s *Sim) normalizeLP() {
	tiers := []string{"IRON", "BRONZE", "SILVER", "GOLD", "PLATINUM", "EMERALD", "DIAMOND"}
	ti := 0
	for i, t := range tiers {
		if t == s.tier {
			ti = i
		}
	}
	for s.lp >= 100 {
		s.lp -= 100
		s.div++
		if s.div > 3 {
			s.div = 0
			if ti < len(tiers)-1 {
				ti++
			}
		}
	}
	for s.lp < 0 {
		if ti == 0 && s.div == 0 {
			s.lp = 0
			break
		}
		s.lp += 100
		s.div--
		if s.div < 0 {
			s.div = 3
			ti--
		}
	}
	s.tier = tiers[ti]
}

// Frame renders the current (or a new) simulated game at game time t seconds.
func (s *Sim) Frame(t float64) *liveclient.AllGameData {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.game == nil {
		s.game = s.newGame()
	}
	if t > s.game.length {
		t = s.game.length
	}
	return s.render(s.game, t)
}

// ---- ClientSource ----

// GetRaw serves match documents and timelines for finished demo games, and
// the champion select session before each game.
func (s *Sim) GetRaw(_ context.Context, path string) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if path == "/lol-game-data/assets/v1/items.json" {
		var out []lcu.ItemAsset
		for _, it := range itemPool {
			a := lcu.ItemAsset{ID: it.id, Name: it.name, PriceTotal: 3000}
			switch demoItemClass(it.id) {
			case lcu.ItemBoots:
				a.PriceTotal, a.Categories = 1100, []string{"Boots"}
			case lcu.ItemComponent:
				a.PriceTotal, a.To = 400, []int{6672}
			}
			out = append(out, a)
		}
		return json.Marshal(out)
	}
	if b, ok := s.controlRaw(path); ok {
		return b, nil
	}
	if b, ok := s.scoutRaw(path); ok {
		return b, nil
	}
	if path == "/lol-champ-select/v1/session" {
		p := s.draftProgress(time.Now())
		if p < 0 {
			return nil, fmt.Errorf("%s: HTTP 404", path)
		}
		return s.draft.session(p, s.nextAt), nil
	}
	for prefix, idx := range map[string]int{"/lol-match-history/v1/games/": 0, "/lol-match-history/v1/game-timelines/": 1} {
		if strings.HasPrefix(path, prefix) {
			id, _ := strconv.ParseInt(strings.TrimPrefix(path, prefix), 10, 64)
			if d, ok := s.details[id]; ok {
				return d[idx], nil
			}
			return nil, fmt.Errorf("%s: HTTP 404", path)
		}
	}
	return nil, fmt.Errorf("%s: not simulated", path)
}

func (s *Sim) Running() bool { return true }

func (s *Sim) CurrentSummoner(context.Context) (lcu.Summoner, error) {
	return lcu.Summoner{PUUID: "demo-puuid", GameName: "You", TagLine: "DEMO", SummonerLevel: 312, PercentCompleteForNextLevel: 64}, nil
}

func (s *Sim) GameflowPhase(context.Context) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.game != nil {
		return "InProgress", nil
	}
	if s.draftProgress(time.Now()) >= 0 {
		return "ChampSelect", nil
	}
	return "Lobby", nil
}

func (s *Sim) RankedStats(context.Context) ([]lcu.RankedQueue, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return []lcu.RankedQueue{
		{QueueType: "RANKED_SOLO_5x5", Tier: s.tier, Division: [...]string{"IV", "III", "II", "I"}[s.div], LeaguePoints: s.lp, Wins: s.wins, Losses: s.losses},
		{QueueType: "RANKED_FLEX_SR", Tier: "SILVER", Division: "I", LeaguePoints: 77, Wins: 14, Losses: 11},
	}, nil
}

func (s *Sim) MatchHistory(context.Context, int) ([]lcu.Match, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]lcu.Match, len(s.finished))
	copy(out, s.finished)
	return out, nil
}

func (s *Sim) Champions(context.Context) ([]lcu.NamedAsset, error) {
	var out []lcu.NamedAsset
	for _, c := range champions {
		out = append(out, lcu.NamedAsset{ID: champID(c), Name: c})
	}
	return out, nil
}

func (s *Sim) Items(context.Context) ([]lcu.NamedAsset, error) {
	var out []lcu.NamedAsset
	for _, it := range itemPool {
		out = append(out, lcu.NamedAsset{ID: it.id, Name: it.name})
	}
	return out, nil
}

// ---- seeding a fake history ----

// Seed fills an empty demo database with past games, rank history, network
// logs, live snapshots and full ten-player matches with timelines, so every
// view and every table has something in it.
func Seed(st *store.Store) error {
	if st.Counts().Games == 0 {
		if err := seedGames(st); err != nil {
			return err
		}
	}
	if err := st.MarkAccount(SelfPUUID); err != nil {
		return err
	}
	if st.OntologyCounts().Matches > 0 {
		return nil
	}
	games, err := st.Games()
	if err != nil {
		return err
	}
	for _, g := range games {
		m, tl := matchDocs(g)
		if _, err := ingest.MatchDetail(st, m, g.CreatedAt.Add(g.Duration)); err != nil {
			return err
		}
		if err := ingest.Timeline(st, g.GameID, tl, g.CreatedAt.Add(g.Duration)); err != nil {
			return err
		}
	}
	return st.LinkSessions()
}

func seedGames(st *store.Store) error {
	rng := rand.New(rand.NewSource(7))
	main := []string{"Jinx", "Kai'Sa", "Ezreal", "Caitlyn", "Thresh", "Ahri", "Lux", "Yasuo"}
	skill := map[string]float64{"Jinx": 0.60, "Kai'Sa": 0.55, "Ezreal": 0.50, "Caitlyn": 0.47, "Thresh": 0.52, "Ahri": 0.44, "Lux": 0.53, "Yasuo": 0.36}
	queues := []int{420, 420, 420, 420, 440, 400, 450, 490}
	now := time.Now()
	var games []model.Game
	rank := model.RankEntry{Queue: "RANKED_SOLO_5x5", Tier: "SILVER", Division: "I", LP: 30}
	sim := &Sim{tier: "SILVER", div: 3, lp: 30, rng: rng}
	t := now.Add(-75 * 24 * time.Hour)
	for i := 0; i < 160; i++ {
		t = t.Add(time.Duration(6+rng.Intn(14)) * time.Hour)
		if t.Hour() < 9 {
			t = t.Add(10 * time.Hour)
		}
		if t.After(now.Add(-2 * time.Hour)) {
			break
		}
		champ := main[int(math.Abs(rng.NormFloat64()*2.5))%len(main)]
		q := queues[rng.Intn(len(queues))]
		dur := time.Duration(19*60+rng.Intn(19*60)) * time.Second
		p := skill[champ]
		if h := t.Hour(); h >= 0 && h < 3 {
			p -= 0.12 // late-night tilt, so insights have something to find
		}
		if dur > 33*time.Minute {
			p -= 0.08
		}
		win := rng.Float64() < p
		mins := dur.Minutes()
		cspm := 6.2 + rng.NormFloat64()*0.8 + float64(i)/160
		if champ == "Thresh" {
			cspm = 1.1
		}
		kills := rng.Intn(9)
		deaths := 2 + rng.Intn(7)
		if win {
			kills += 3
			deaths = max(0, deaths-2)
		}
		lane, role := "BOTTOM", "DUO_CARRY"
		switch champ {
		case "Thresh":
			role = "DUO_SUPPORT"
		case "Ahri", "Lux", "Yasuo":
			lane, role = "MIDDLE", "SOLO"
		}
		g := model.Game{GameID: int64(9_000_000 + i), CreatedAt: t, Duration: dur, QueueID: q, Mode: "CLASSIC",
			ChampionID: champID(champ), Champion: champ, Win: win, Kills: kills, Deaths: deaths, Assists: rng.Intn(14),
			CS: int(cspm * mins), Gold: int((350 + rng.Float64()*120) * mins), Damage: int((550 + rng.Float64()*500) * mins),
			DamageTaken: int((500 + rng.Float64()*400) * mins), Vision: int(mins * (0.7 + rng.Float64()*0.8)), Level: min(18, 10+int(mins/4)),
			Lane: lane, Role: role, Items: []int{6672, 3031, 3006, 3094, 0, 0, 3340}, MultiKill: 1 + rng.Intn(3)}
		if q == 450 {
			g.Mode = "ARAM"
		}
		if rng.Float64() < 0.03 {
			g.MultiKill = 4
		}
		if rng.Float64() < 0.008 {
			g.MultiKill = 5
		}
		games = append(games, g)
		if q == 420 {
			if win {
				sim.lp += 17 + rng.Intn(8)
				rank.Wins++
			} else {
				sim.lp -= 14 + rng.Intn(6)
				rank.Losses++
			}
			sim.normalizeLP()
			rank.Tier, rank.Division, rank.LP = sim.tier, [...]string{"IV", "III", "II", "I"}[sim.div], sim.lp
			rank.At = t.Add(dur + time.Minute)
			if _, err := st.RecordRank(rank); err != nil {
				return err
			}
		}
		// network log for this game
		folder := t.Format("2006-01-02T15-04-05")
		var samples []model.NetSample
		base := 10 + rng.Float64()*2
		for gt := 10.0; gt < dur.Seconds(); gt += 10 {
			x := model.NetSample{GameTime: gt, RTT: base + rng.Float64()*1.2, Jitter: 0.3 + rng.Float64()*0.6, Adapter: "Ethernet"}
			if rng.Float64() < 0.002 {
				x.RTT = 40 + rng.Float64()*900
				x.Jitter = 5 + rng.Float64()*30
			}
			if rng.Float64() < 0.003 {
				x.Lost = 1 + rng.Intn(2)
			}
			samples = append(samples, x)
		}
		ns := netlog.Summarize(netlog.Session{Folder: folder, Start: t}, samples)
		if err := st.UpsertNet(ns, samples, t.Unix()); err != nil {
			return err
		}
		// live snapshots for recent games, so live benchmarks work
		if t.After(now.Add(-25 * 24 * time.Hour)) {
			sid, err := st.StartSession(t, g.Mode, champ)
			if err != nil {
				return err
			}
			// recorded the way the real collector does: your skills in your
			// snapshots, your items in the all-players snapshots
			if err := st.SaveLivePlayers(sid, []model.LivePlayer{{Slot: 0, RiotID: "You#DEMO", Champion: champ, Team: "ORDER"}}); err != nil {
				return err
			}
			var lps []model.LivePlayerSnapshot
			var held []int
			for gt := 30.0; gt < dur.Seconds(); gt += 30 {
				m := gt / 60
				level := min(18, 1+int(gt/95))
				if err := st.AddSnapshot(model.Snapshot{SessionID: sid, GameTime: gt, Gold: 500 + rng.Float64()*800,
					CS: int(cspm * m * (0.85 + rng.Float64()*0.3)), Level: level,
					Kills: int(float64(kills) * gt / dur.Seconds()), Deaths: int(float64(deaths) * gt / dur.Seconds()),
					Skills: skillsAt(level)}); err != nil {
					return err
				}
				if gt == 30 || int(gt)%240 == 0 { // a shop visit every 4 minutes
					if len(held) < 6 {
						held = append(held, itemPool[(len(held)+int(g.GameID))%len(itemPool)].id)
					}
				}
				lps = append(lps, model.LivePlayerSnapshot{Slot: 0, GameTime: gt, Level: level, Items: append([]int(nil), held...)})
			}
			if err := st.SaveLivePlayerSnapshots(sid, lps); err != nil {
				return err
			}
		}
	}
	// newest first, as stored
	for i, j := 0, len(games)-1; i < j; i, j = i+1, j-1 {
		games[i], games[j] = games[j], games[i]
	}
	if _, err := st.UpsertGames(games); err != nil {
		return err
	}
	if err := st.LinkSessions(); err != nil {
		return err
	}
	names := map[int]string{}
	for _, c := range champions {
		names[champID(c)] = c
	}
	if err := st.SaveNames("champion", names); err != nil {
		return err
	}
	items := map[int]string{3340: "Stealth Ward"}
	classes := map[int]string{3340: lcu.ItemTrinket}
	for _, it := range itemPool {
		items[it.id] = it.name
		classes[it.id] = demoItemClass(it.id)
	}
	if err := st.SaveNames("item_class", classes); err != nil {
		return err
	}
	return st.SaveNames("item", items)
}

// skillsAt is a usual skill order: R at 6, 11 and 16, max Q, then E, then W.
func skillsAt(level int) [4]int {
	order := []int{0, 2, 1, 0, 0, 3, 0, 2, 0, 2, 3, 2, 2, 1, 1, 3, 1, 1}
	var lv [4]int
	for i := 0; i < level && i < len(order); i++ {
		lv[order[i]]++
	}
	return lv
}

// demoItemClass sorts the demo items: the finished ones, boots, and the rest
// are components.
func demoItemClass(id int) string {
	switch id {
	case 6672, 3031, 3094, 3036, 3072:
		return lcu.ItemFinal
	case 3006:
		return lcu.ItemBoots
	}
	return lcu.ItemComponent
}

// scoutRaw answers the player lookups the lobby scout makes, with made-up but
// stable data per player: rank, and 20 recent games where some players are
// on their main and some on a champion they never play.
func (s *Sim) scoutRaw(path string) ([]byte, bool) {
	seed := func(name string) *rand.Rand {
		h := int64(0)
		for _, r := range name {
			h = h*31 + int64(r)
		}
		return rand.New(rand.NewSource(h))
	}
	switch {
	case strings.HasPrefix(path, "/lol-summoner/v1/alias/lookup?"):
		q := path[strings.Index(path, "?")+1:]
		vals, _ := url.ParseQuery(q)
		name := vals.Get("gameName")
		if name == "" {
			return nil, false
		}
		b, _ := json.Marshal(map[string]any{"puuid": "demo-" + name, "gameName": name, "tagLine": vals.Get("tagLine")})
		return b, true
	case strings.HasPrefix(path, "/lol-summoner/v2/summoners/puuid/demo-"):
		name := strings.TrimPrefix(path, "/lol-summoner/v2/summoners/puuid/demo-")
		b, _ := json.Marshal(map[string]any{"puuid": "demo-" + name, "gameName": name, "tagLine": "DEMO"})
		return b, true
	case strings.HasPrefix(path, "/lol-ranked/v1/ranked-stats/demo-"):
		name := strings.TrimPrefix(path, "/lol-ranked/v1/ranked-stats/demo-")
		r := seed(name)
		tiers := []string{"SILVER", "GOLD", "GOLD", "PLATINUM", "EMERALD"}
		w, l := 20+r.Intn(60), 20+r.Intn(60)
		b, _ := json.Marshal(map[string]any{"queues": []map[string]any{
			{"queueType": "RANKED_SOLO_5x5", "tier": tiers[r.Intn(len(tiers))], "division": []string{"IV", "III", "II", "I"}[r.Intn(4)],
				"leaguePoints": r.Intn(100), "wins": w, "losses": l},
			{"queueType": "RANKED_FLEX_SR", "tier": "NONE", "division": "NA"}}})
		return b, true
	case strings.HasPrefix(path, "/lol-match-history/v1/products/lol/demo-"):
		rest := strings.TrimPrefix(path, "/lol-match-history/v1/products/lol/demo-")
		name := rest[:strings.Index(rest, "/")]
		r := seed(name)
		champ := 0
		if s.game != nil {
			for _, p := range s.game.players {
				if p.name == name {
					champ = champID(p.champ)
				}
			}
		} else if s.draft != nil {
			for i, c := range s.draft.liveOrder() {
				if fmt.Sprintf("Player%d", i+1) == name {
					champ = champID(c)
				}
			}
		}
		onChamp := []float64{0, 0.15, 0.5, 0.8}[r.Intn(4)] // 0: never plays it
		wr := 0.35 + r.Float64()*0.3
		var games []map[string]any
		at := time.Now().Add(-time.Hour)
		for i := 0; i < 20; i++ {
			c := 100 + r.Intn(len(champions))
			if r.Float64() < onChamp && champ != 0 {
				c = champ
			} else if c == champ {
				c = 100 + (c-100+1)%len(champions)
			}
			games = append(games, map[string]any{"gameId": 9000 + i, "gameCreation": at.UnixMilli(), "gameDuration": 1500 + r.Intn(900), "queueId": 420,
				"participants":          []map[string]any{{"participantId": 1, "championId": c, "stats": map[string]any{"win": r.Float64() < wr, "kills": r.Intn(12), "deaths": r.Intn(9), "assists": r.Intn(14)}}},
				"participantIdentities": []map[string]any{{"participantId": 1, "player": map[string]any{"puuid": "demo-" + name}}}})
			at = at.Add(-time.Duration(3+r.Intn(30)) * time.Hour)
		}
		b, _ := json.Marshal(map[string]any{"games": map[string]any{"games": games}})
		return b, true
	}
	return nil, false
}

// ---- the user's actions through the client ----

type demoPage struct {
	ID         int    `json:"id"`
	Name       string `json:"name"`
	IsEditable bool   `json:"isEditable"`
	Current    bool   `json:"current"`
	Primary    int    `json:"primaryStyleId"`
	Sub        int    `json:"subStyleId"`
	Perks      []int  `json:"selectedPerkIds"`
}

func (s *Sim) runePages() []demoPage {
	if s.pages == nil {
		s.pages = []demoPage{{ID: 1, Name: "My page", IsEditable: true, Current: true}, {ID: 2, Name: "Ranged", IsEditable: true},
			{ID: 50, Name: "Recommended", IsEditable: false}}
		s.nextPage = 100
	}
	return s.pages
}

// controlRaw answers the reads champion select control makes.
func (s *Sim) controlRaw(path string) ([]byte, bool) {
	switch path {
	case "/lol-champ-select/v1/pickable-champion-ids", "/lol-champ-select/v1/bannable-champion-ids":
		if s.draftProgress(time.Now()) < 0 {
			return nil, false
		}
		var ids []int
		for _, c := range champions {
			ids = append(ids, champID(c))
		}
		b, _ := json.Marshal(ids)
		return b, true
	case "/lol-perks/v1/pages":
		b, _ := json.Marshal(s.runePages())
		return b, true
	case "/lol-perks/v1/inventory":
		return []byte(`{"ownedPageCount":3}`), true
	}
	return nil, false
}

// RunePages returns the simulated rune pages (for tests).
func (s *Sim) RunePages() []demoPage {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]demoPage(nil), s.runePages()...)
}

// Do takes the writes lolstat makes in champion select.
func (s *Sim) Do(_ context.Context, method, path string, body any) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	b, _ := json.Marshal(body)
	var m map[string]any
	_ = json.Unmarshal(b, &m)
	n := func(k string) int { f, _ := m[k].(float64); return int(f) }
	if strings.HasPrefix(path, "/lol-champ-select/") && (s.draftProgress(time.Now()) < 0 || s.draft == nil) {
		return nil, fmt.Errorf("client: no active champion select")
	}
	d := s.draft
	switch {
	case method == "PATCH" && path == fmt.Sprintf("/lol-champ-select/v1/session/actions/%d", userPickAction):
		if d.userLocked {
			return nil, fmt.Errorf("client: already locked in")
		}
		d.userHover = n("championId")
	case method == "PATCH" && path == fmt.Sprintf("/lol-champ-select/v1/session/actions/%d", userBanAction):
		if d.userBanned {
			return nil, fmt.Errorf("client: ban already done")
		}
		d.userBan = n("championId")
	case method == "POST" && path == fmt.Sprintf("/lol-champ-select/v1/session/actions/%d/complete", userPickAction):
		d.lockUser()
	case method == "POST" && path == fmt.Sprintf("/lol-champ-select/v1/session/actions/%d/complete", userBanAction):
		d.userBanned = true
	case method == "PATCH" && path == "/lol-champ-select/v1/session/my-selection":
		d.spell1, d.spell2 = n("spell1Id"), n("spell2Id")
	case method == "POST" && path == "/lol-perks/v1/pages":
		pages := s.runePages()
		editable := 0
		for _, p := range pages {
			if p.IsEditable {
				editable++
			}
		}
		if editable >= 3 {
			return nil, fmt.Errorf("client: max pages reached")
		}
		for i := range pages {
			pages[i].Current = false
		}
		s.nextPage++
		perks, _ := m["selectedPerkIds"].([]any)
		var ids []int
		for _, x := range perks {
			f, _ := x.(float64)
			ids = append(ids, int(f))
		}
		name, _ := m["name"].(string)
		s.pages = append(pages, demoPage{ID: s.nextPage, Name: name, IsEditable: true, Current: true, Primary: n("primaryStyleId"), Sub: n("subStyleId"), Perks: ids})
	case method == "DELETE" && strings.HasPrefix(path, "/lol-perks/v1/pages/"):
		id, _ := strconv.Atoi(strings.TrimPrefix(path, "/lol-perks/v1/pages/"))
		pages := s.runePages()
		for i, p := range pages {
			if p.ID == id {
				s.pages = append(pages[:i], pages[i+1:]...)
				return nil, nil
			}
		}
		return nil, fmt.Errorf("client: no such page")
	default:
		return nil, fmt.Errorf("%s %s: not simulated", method, path)
	}
	return nil, nil
}

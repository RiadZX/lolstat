// Package collector watches the game, the League client and the network logs,
// stores what it sees, and reports changes through a bus.Sink. Each source runs
// in its own loop, so one failing source never stops the others.
package collector

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/RiadZX/lolstat/internal/bus"
	"github.com/RiadZX/lolstat/internal/config"
	"github.com/RiadZX/lolstat/internal/ingest"
	"github.com/RiadZX/lolstat/internal/model"
	"github.com/RiadZX/lolstat/internal/scout"
	"github.com/RiadZX/lolstat/internal/source/lcu"
	"github.com/RiadZX/lolstat/internal/source/liveclient"
	"github.com/RiadZX/lolstat/internal/source/netlog"
	"github.com/RiadZX/lolstat/internal/store"
)

// ClientSource is the part of the League client API the collector needs.
// *lcu.Client implements it, and so does the demo simulator.
type ClientSource interface {
	Running() bool
	CurrentSummoner(ctx context.Context) (lcu.Summoner, error)
	GameflowPhase(ctx context.Context) (string, error)
	RankedStats(ctx context.Context) ([]lcu.RankedQueue, error)
	MatchHistory(ctx context.Context, max int) ([]lcu.Match, error)
	Champions(ctx context.Context) ([]lcu.NamedAsset, error)
	Items(ctx context.Context) ([]lcu.NamedAsset, error)
	GetRaw(ctx context.Context, path string) ([]byte, error)
}

type Collector struct {
	cfg    config.Config
	st     *store.Store
	live   liveclient.Source
	client ClientSource
	sink   bus.Sink

	syncReq chan struct{}
	inGame  atomic.Bool

	mu     sync.Mutex
	puuid  string
	champs map[int]string
}

func New(cfg config.Config, st *store.Store, live liveclient.Source, client ClientSource, sink bus.Sink) *Collector {
	champs, _ := st.Names("champion")
	if champs == nil {
		champs = map[int]string{}
	}
	return &Collector{cfg: cfg, st: st, live: live, client: client, sink: sink,
		syncReq: make(chan struct{}, 1), champs: champs}
}

// InGame reports whether a live game is being watched right now.
func (c *Collector) InGame() bool { return c.inGame.Load() }

// RequestSync asks for a match-history sync as soon as the client is reachable.
func (c *Collector) RequestSync() {
	select {
	case c.syncReq <- struct{}{}:
	default:
	}
}

// Run blocks until ctx is cancelled.
func (c *Collector) Run(ctx context.Context) {
	var wg sync.WaitGroup
	for _, loop := range []func(context.Context){c.liveLoop, c.clientLoop, c.netLoop, c.draftLoop} {
		wg.Add(1)
		go func(f func(context.Context)) {
			defer wg.Done()
			f(ctx)
		}(loop)
	}
	wg.Wait()
}

func (c *Collector) logf(err bool, format string, a ...any) {
	c.sink(bus.Log{Text: fmt.Sprintf(format, a...), Err: err})
}

// ---- live game ----

func (c *Collector) liveLoop(ctx context.Context) {
	t := time.NewTicker(c.cfg.LivePoll)
	defer t.Stop()

	var (
		session   int64
		lastSnap  = -1e9
		lastRaw   = -1e9
		lastEvent = -1
		misses    int
		snaps     []model.Snapshot
		lastData  *liveclient.AllGameData
	)
	end := func() {
		if lastData != nil {
			c.recordLive(session, lastData, "end")
		}
		lastData, lastRaw = nil, -1e9
		c.inGame.Store(false)
		c.sink(bus.LiveEnded{SessionID: session})
		c.logf(false, "Game ended — match history will sync shortly")
		session, lastSnap, lastEvent, misses, snaps = 0, -1e9, -1, 0, nil
		for _, d := range c.cfg.SyncAfterGame {
			time.AfterFunc(d, c.RequestSync)
		}
	}

	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		d, err := c.live.AllGameData(ctx)
		if err != nil {
			if session != 0 {
				misses++
				if misses >= 5 {
					end()
				}
			}
			continue
		}
		misses = 0
		c.inGame.Store(true)
		gt := d.GameData.GameTime
		if session != 0 && gt < lastSnap-60 {
			end() // a new game started without a gap
		}
		me := d.Me()
		if session == 0 {
			champ := ""
			if me != nil {
				champ = me.ChampionName
			}
			start := time.Now().Add(-time.Duration(gt * float64(time.Second)))
			id, err := c.st.StartSession(start, d.GameData.GameMode, champ)
			if err != nil {
				c.logf(true, "store: %v", err)
				continue
			}
			session = id
			if err := c.st.SaveLivePlayers(id, ingest.LivePlayers(d)); err != nil {
				c.logf(true, "store: %v", err)
			}
			c.logf(false, "Game detected: %s on %s", champ, d.GameData.GameMode)
			go c.scoutGame(ctx, id, d)
		}
		lastData = d
		if gt-lastRaw >= 60 {
			c.recordLive(session, d, strconv.Itoa(int(gt)))
			lastRaw = gt
		}
		if gt-lastSnap >= c.cfg.SnapshotEvery && me != nil {
			team := me.Team
			sn := model.Snapshot{
				SessionID: session, GameTime: gt, Gold: d.ActivePlayer.CurrentGold,
				CS: me.Scores.CreepScore, Level: me.Level,
				Kills: me.Scores.Kills, Deaths: me.Scores.Deaths, Assists: me.Scores.Assists,
				TeamItemGold: d.TeamItemGold(team), EnemyItemGold: d.TeamItemGold(liveclient.EnemyTeam(team)),
				Skills: d.ActivePlayer.SkillLevels(),
			}
			if err := c.st.AddSnapshot(sn); err != nil {
				c.logf(true, "store: %v", err)
			}
			if err := c.st.SaveLivePlayerSnapshots(session, ingest.LiveSnapshots(d)); err != nil {
				c.logf(true, "store: %v", err)
			}
			snaps = append(snaps, sn)
			lastSnap = gt
		}
		var evs []model.GameEvent
		for _, e := range d.Events.Events {
			if e.EventID > lastEvent {
				evs = append(evs, model.GameEvent{SessionID: session, EventID: e.EventID, GameTime: e.EventTime,
					Name: e.EventName, Killer: e.KillerName, Victim: e.VictimName})
				lastEvent = e.EventID
			}
		}
		if len(evs) > 0 {
			if err := c.st.AddEvents(evs); err != nil {
				c.logf(true, "store: %v", err)
			}
		}
		cp := make([]model.Snapshot, len(snaps))
		copy(cp, snaps)
		c.sink(bus.Live{Data: d, SessionID: session, Snapshots: cp})
	}
}

// ---- League client ----

func (c *Collector) clientLoop(ctx context.Context) {
	t := time.NewTicker(c.cfg.ClientPoll)
	defer t.Stop()
	connected := false
	lastPhase := ""
	tick := func() {
		if !c.client.Running() {
			if connected {
				connected = false
				c.sink(bus.Client{Connected: false})
				c.logf(false, "League client closed")
			}
			return
		}
		sum, err := c.client.CurrentSummoner(ctx)
		if err != nil {
			if connected {
				connected = false
				c.sink(bus.Client{Connected: false})
			}
			return
		}
		c.mu.Lock()
		c.puuid = sum.PUUID
		c.mu.Unlock()
		_ = c.st.MarkAccount(sum.PUUID)
		phase, _ := c.client.GameflowPhase(ctx)
		c.recordPhase(ctx, lastPhase, phase)
		lastPhase = phase
		c.recordRaw(ctx, ingest.SrcRanked, "current", "/lol-ranked/v1/current-ranked-stats")
		var ranks []model.RankEntry
		if qs, err := c.client.RankedStats(ctx); err == nil {
			now := time.Now()
			changed := false
			for _, q := range qs {
				r := q.ToRank(now)
				ranks = append(ranks, r)
				if r.Tier != "" && r.Tier != "NONE" {
					if ok, _ := c.st.RecordRank(r); ok {
						changed = true
					}
				}
			}
			if changed {
				c.sink(bus.DataChanged{Reason: "rank"})
			}
		}
		c.sink(bus.Client{Connected: true, Phase: phase, Summoner: sum.ToSummoner(), Ranks: ranks})
		if !connected {
			connected = true
			c.logf(false, "Connected to League client as %s", sum.ToSummoner().RiotID())
			c.recordRaw(ctx, ingest.SrcSummoner, sum.PUUID, "/lol-summoner/v1/current-summoner")
			c.syncNames(ctx)
			c.syncHistory(ctx)
		}
	}
	tick()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			tick()
		case <-c.syncReq:
			if connected {
				c.syncHistory(ctx)
			} else {
				c.logf(false, "Sync skipped: League client is not open")
			}
		}
	}
}

func (c *Collector) syncNames(ctx context.Context) {
	if ch, err := c.client.Champions(ctx); err == nil {
		m := map[int]string{}
		for _, x := range ch {
			if x.ID > 0 {
				m[x.ID] = x.Name
			}
		}
		_ = c.st.SaveNames("champion", m)
		c.mu.Lock()
		c.champs = m
		c.mu.Unlock()
	}
	if it, err := c.client.Items(ctx); err == nil {
		m := map[int]string{}
		for _, x := range it {
			if x.ID > 0 {
				m[x.ID] = x.Name
			}
		}
		_ = c.st.SaveNames("item", m)
	}
	// item classes (finished, boots, component...) from the raw items.json
	if raw, err := c.client.GetRaw(ctx, "/lol-game-data/assets/v1/items.json"); err == nil {
		_ = ingest.Raw(c.st, ingest.SrcGameData, "item", raw, time.Now())
		var list []lcu.ItemAsset
		if json.Unmarshal(raw, &list) == nil {
			cl := map[int]string{}
			for _, x := range list {
				if x.ID > 0 {
					cl[x.ID] = x.Class()
				}
			}
			_ = c.st.SaveNames("item_class", cl)
		}
	}
	// More reference data: kept raw, and as id -> name where the shape is simple.
	refs := []struct{ kind, path, listKey string }{
		{"spell", "/lol-game-data/assets/v1/summoner-spells.json", ""},
		{"perk", "/lol-game-data/assets/v1/perks.json", ""},
		{"perkstyle", "/lol-game-data/assets/v1/perkstyles.json", "styles"},
		{"queue", "/lol-game-queues/v1/queues", ""},
		{"map", "/lol-maps/v1/maps", ""},
	}
	for _, r := range refs {
		raw, err := c.client.GetRaw(ctx, r.path)
		if err != nil {
			continue
		}
		_ = ingest.Raw(c.st, ingest.SrcGameData, r.kind, raw, time.Now())
		var list []lcu.NamedAsset
		if r.listKey == "" {
			_ = json.Unmarshal(raw, &list)
		} else {
			var wrap map[string]json.RawMessage
			if json.Unmarshal(raw, &wrap) == nil {
				_ = json.Unmarshal(wrap[r.listKey], &list)
			}
		}
		m := map[int]string{}
		for _, x := range list {
			if x.ID != 0 && x.Name != "" {
				m[x.ID] = x.Name
			}
		}
		if len(m) > 0 {
			_ = c.st.SaveNames(r.kind, m)
		}
	}
}

func (c *Collector) syncHistory(ctx context.Context) {
	matches, err := c.client.MatchHistory(ctx, 100)
	if err != nil {
		c.logf(true, "Match history: %v", err)
		return
	}
	c.mu.Lock()
	puuid, champs := c.puuid, c.champs
	c.mu.Unlock()
	var games []model.Game
	for _, m := range matches {
		if g, ok := m.ToGame(puuid, champs); ok {
			games = append(games, g)
		}
	}
	added, err := c.st.UpsertGames(games)
	if err != nil {
		c.logf(true, "store: %v", err)
		return
	}
	_ = c.st.LinkSessions()
	_ = c.st.Set("last_sync", time.Now().Format(time.RFC3339))
	c.logf(false, "Synced %d games from match history (%d new)", len(games), added)
	c.sink(bus.DataChanged{Reason: "games"})
	c.syncDetails(ctx)
}

// syncDetails fetches the full record (all ten players) and the timeline of
// games that only have the player's own summary so far.
func (c *Collector) syncDetails(ctx context.Context) {
	ids, err := c.st.MissingMatchDetails(50)
	if err != nil {
		c.logf(true, "store: %v", err)
		return
	}
	got := 0
	for _, id := range ids {
		if ctx.Err() != nil {
			return
		}
		key := strconv.FormatInt(id, 10)
		raw, err := c.client.GetRaw(ctx, "/lol-match-history/v1/games/"+key)
		if err == nil {
			_, err = ingest.MatchDetail(c.st, raw, time.Now())
		}
		c.st.LogFetch("match", key, err)
		if err == nil {
			got++
		}
		time.Sleep(100 * time.Millisecond)
	}
	tl, _ := c.st.MissingTimelines(50)
	gotTL := 0
	for _, id := range tl {
		if ctx.Err() != nil {
			return
		}
		key := strconv.FormatInt(id, 10)
		raw, err := c.client.GetRaw(ctx, "/lol-match-history/v1/game-timelines/"+key)
		if err == nil {
			err = ingest.Timeline(c.st, id, raw, time.Now())
		}
		c.st.LogFetch("timeline", key, err)
		if err == nil {
			gotTL++
		}
		time.Sleep(100 * time.Millisecond)
	}
	_ = c.st.LinkSessions()
	if got+gotTL > 0 {
		c.logf(false, "Recorded %d full matches (all players) and %d timelines", got, gotTL)
		c.sink(bus.DataChanged{Reason: "matches"})
	}
}

// recordRaw stores any client endpoint untouched.
func (c *Collector) recordRaw(ctx context.Context, source, key, path string) {
	if raw, err := c.client.GetRaw(ctx, path); err == nil {
		_ = ingest.Raw(c.st, source, key, raw, time.Now())
	}
}

// recordPhase captures champion select, the end-of-game screen and every
// phase change while they are visible.
func (c *Collector) recordPhase(ctx context.Context, prev, phase string) {
	now := time.Now()
	if phase != prev {
		if raw, err := c.client.GetRaw(ctx, "/lol-gameflow/v1/session"); err == nil {
			key := phase
			var s struct {
				GameData struct {
					GameID int64 `json:"gameId"`
				} `json:"gameData"`
			}
			if json.Unmarshal(raw, &s) == nil && s.GameData.GameID != 0 {
				key = strconv.FormatInt(s.GameData.GameID, 10) + ":" + phase
			}
			_ = ingest.Raw(c.st, ingest.SrcGameflow, key, raw, now)
		}
	}
	switch phase {
	case "ChampSelect":
		if raw, err := c.client.GetRaw(ctx, "/lol-champ-select/v1/session"); err == nil {
			_, _ = ingest.ChampSelect(c.st, raw, now)
		}
	case "PreEndOfGame", "WaitingForStats", "EndOfGame":
		if raw, err := c.client.GetRaw(ctx, "/lol-end-of-game/v1/eog-stats-block"); err == nil {
			var s struct {
				GameID int64 `json:"gameId"`
			}
			_ = json.Unmarshal(raw, &s)
			_ = ingest.Raw(c.st, ingest.SrcEndOfGame, strconv.FormatInt(s.GameID, 10), raw, now)
		}
	}
}

// recordLive stores the live game payload untouched (or re-encoded when the
// source cannot give the original bytes).
func (c *Collector) recordLive(session int64, d *liveclient.AllGameData, tag string) {
	var raw []byte
	if rs, ok := c.live.(liveclient.RawSource); ok {
		raw = rs.LastRaw()
	}
	if raw == nil {
		raw, _ = json.Marshal(d)
	}
	_ = ingest.Raw(c.st, ingest.SrcLive, strconv.FormatInt(session, 10)+":"+tag, raw, time.Now())
}

// ---- network logs ----

func (c *Collector) netLoop(ctx context.Context) {
	t := time.NewTicker(10 * time.Second)
	defer t.Stop()
	first := true
	for {
		c.scanNet(first)
		first = false
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (c *Collector) scanNet(first bool) {
	sessions, err := netlog.List(c.cfg.GameLogsDir())
	if err != nil {
		return
	}
	changed := 0
	for _, s := range sessions {
		mt := s.ModTime.Unix()
		if c.st.NetFileMTime(s.Folder) == mt {
			continue
		}
		samples, err := netlog.Read(s.Path)
		if err != nil {
			continue
		}
		if err := c.st.UpsertNet(netlog.Summarize(s, samples), samples, mt); err != nil {
			c.logf(true, "store: %v", err)
			continue
		}
		changed++
		if time.Since(s.ModTime) < time.Minute {
			c.sink(bus.Net{Folder: s.Folder, Samples: samples})
		}
	}
	if changed > 0 {
		if first {
			c.logf(false, "Imported network logs from %d games", changed)
		}
		c.sink(bus.DataChanged{Reason: "net"})
	}
}

// draftLoop follows champion select closely (once a second) so the dashboard
// can react to every hover, ban and pick. Storing still happens on the slower
// client loop, so the raw history doesn't fill with near-identical documents.
func (c *Collector) draftLoop(ctx context.Context) {
	t := time.NewTicker(time.Second)
	defer t.Stop()
	active := false
	scouted := map[string]bool{} // teammates looked up in this champion select
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		inDraft := false
		if c.client.Running() {
			if phase, err := c.client.GameflowPhase(ctx); err == nil && phase == "ChampSelect" {
				if raw, err := c.client.GetRaw(ctx, "/lol-champ-select/v1/session"); err == nil {
					if cs, err := ingest.ParseChampSelect(raw); err == nil {
						inDraft = true
						c.sink(bus.ChampSelect{Active: true, State: cs})
						c.mu.Lock()
						mine := c.puuid
						c.mu.Unlock()
						var todo []string
						for _, m := range cs.Members {
							if m.Team == 1 && m.PUUID != "" && m.PUUID != mine && m.CellID != cs.MyCell && !scouted[m.PUUID] {
								scouted[m.PUUID] = true
								todo = append(todo, m.PUUID)
							}
						}
						if len(todo) > 0 {
							go func() {
								for _, id := range todo {
									p := scout.LookupPUUID(ctx, c.client, id, 20, func(kind, key string, raw []byte) {
										_ = ingest.Raw(c.st, "lcu.scout."+kind, key, raw, time.Now())
									})
									c.sink(bus.DraftScout{Player: p})
								}
							}()
						}
					}
				}
			}
		}
		if active && !inDraft {
			c.sink(bus.ChampSelect{Active: false})
			scouted = map[string]bool{}
		}
		active = inDraft
	}
}

// scoutGame looks up the other nine players through the client, one at a
// time, and keeps every response raw.
func (c *Collector) scoutGame(ctx context.Context, session int64, d *liveclient.AllGameData) {
	me := d.Me()
	for _, pl := range d.AllPlayers {
		if pl.IsBot || pl.RiotID == "" || me != nil && pl.RiotID == me.RiotID {
			continue
		}
		if ctx.Err() != nil || !c.client.Running() {
			return
		}
		p := scout.Lookup(ctx, c.client, pl.RiotID, 20, func(kind, key string, raw []byte) {
			_ = ingest.Raw(c.st, "lcu.scout."+kind, key, raw, time.Now())
		})
		c.sink(bus.Scout{SessionID: session, Player: p})
	}
}

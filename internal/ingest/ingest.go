// Package ingest turns raw documents into the normalized match ontology.
//
// The rule is "record first, understand second": every function here stores the
// payload untouched in raw_document before parsing it, so a parsing bug or a
// format change never loses data. Rebuild re-parses every stored document, which
// is how fixes and new columns are applied to old games.
package ingest

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/RiadZX/lolstat/internal/model"
	"github.com/RiadZX/lolstat/internal/source/liveclient"
	"github.com/RiadZX/lolstat/internal/store"
)

// Raw document sources.
const (
	SrcMatch       = "lcu.match"
	SrcTimeline    = "lcu.timeline"
	SrcChampSelect = "lcu.champselect"
	SrcEndOfGame   = "lcu.eog"
	SrcGameflow    = "lcu.gameflow"
	SrcSummoner    = "lcu.summoner"
	SrcRanked      = "lcu.ranked"
	SrcHistory     = "lcu.history"
	SrcGameData    = "lcu.gamedata"
	SrcLive        = "live.allgamedata"
)

// MatchDetail records and projects a full match (all ten players).
func MatchDetail(st *store.Store, raw []byte, at time.Time) (model.Match, error) {
	key := strconv.FormatInt(peekInt(raw, "gameId"), 10)
	if _, _, err := st.SaveRaw(SrcMatch, key, raw, at); err != nil {
		return model.Match{}, err
	}
	m, err := ParseMatch(raw)
	if err != nil {
		return m, err
	}
	return m, st.SaveMatch(m)
}

// Timeline records and projects a match timeline.
func Timeline(st *store.Store, gameID int64, raw []byte, at time.Time) error {
	if _, _, err := st.SaveRaw(SrcTimeline, strconv.FormatInt(gameID, 10), raw, at); err != nil {
		return err
	}
	return projectTimeline(st, gameID, raw)
}

func projectTimeline(st *store.Store, gameID int64, raw []byte) error {
	matchID := st.MatchIDForGame(gameID)
	if matchID == "" {
		return fmt.Errorf("timeline for unknown game %d", gameID)
	}
	frames, events, err := ParseTimeline(raw)
	if err != nil {
		return err
	}
	return st.SaveTimeline(matchID, frames, events)
}

// ChampSelect records a champion-select state and projects the final one.
func ChampSelect(st *store.Store, raw []byte, at time.Time) (model.ChampSelect, error) {
	key := strconv.FormatInt(peekInt(raw, "gameId"), 10)
	id, _, err := st.SaveRaw(SrcChampSelect, key, raw, at)
	if err != nil {
		return model.ChampSelect{}, err
	}
	cs, err := ParseChampSelect(raw)
	if err != nil || cs.GameID == 0 {
		return cs, err
	}
	return cs, st.SaveChampSelect(cs, id)
}

// Raw just records a document. Use it for payloads not yet projected anywhere.
func Raw(st *store.Store, source, key string, raw []byte, at time.Time) error {
	_, _, err := st.SaveRaw(source, key, raw, at)
	return err
}

// Rebuild re-projects every stored match, timeline and champion select.
func Rebuild(st *store.Store) (matches, timelines, champSelects int, err error) {
	err = st.LatestRaw(SrcMatch, func(d store.RawDoc) error {
		m, perr := ParseMatch(d.Body)
		if perr != nil {
			return nil // keep going; the raw document stays for a future fix
		}
		if serr := st.SaveMatch(m); serr != nil {
			return serr
		}
		matches++
		return nil
	})
	if err != nil {
		return
	}
	err = st.LatestRaw(SrcTimeline, func(d store.RawDoc) error {
		id, _ := strconv.ParseInt(d.Key, 10, 64)
		if projectTimeline(st, id, d.Body) == nil {
			timelines++
		}
		return nil
	})
	if err != nil {
		return
	}
	err = st.LatestRaw(SrcChampSelect, func(d store.RawDoc) error {
		cs, perr := ParseChampSelect(d.Body)
		if perr == nil && cs.GameID != 0 && st.SaveChampSelect(cs, d.ID) == nil {
			champSelects++
		}
		return nil
	})
	return
}

// ---- parsers ----

// ParseMatch reads the League client's match document
// (/lol-match-history/v1/games/{id}). It is deliberately forgiving: unknown or
// missing fields become zero values instead of errors.
func ParseMatch(raw []byte) (model.Match, error) {
	var g obj
	if err := json.Unmarshal(raw, &g); err != nil {
		return model.Match{}, err
	}
	m := model.Match{
		GameID:   g.int64("gameId"),
		Platform: g.str("platformId"),
		QueueID:  g.int("queueId"),
		MapID:    g.int("mapId"),
		SeasonID: g.int("seasonId"),
		Mode:     g.str("gameMode"),
		Type:     g.str("gameType"),
		Version:  g.str("gameVersion"),
	}
	if m.GameID == 0 {
		return m, fmt.Errorf("match document has no gameId")
	}
	m.MatchID = MatchID(m.Platform, m.GameID)
	m.Patch = patchOf(m.Version)
	m.CreatedAt = time.UnixMilli(g.int64("gameCreation"))
	d := g.int64("gameDuration")
	if d > 20000 { // milliseconds in some older documents
		d /= 1000
	}
	m.Duration = time.Duration(d) * time.Second

	for _, t := range g.list("teams") {
		team := model.MatchTeam{
			TeamID:         t.int("teamId"),
			Win:            t.bool("win"),
			FirstBlood:     t.bool("firstBlood"),
			FirstTower:     t.bool("firstTower"),
			FirstBaron:     t.bool("firstBaron"),
			FirstDragon:    t.bool("firstDragon", "firstDargon"), // the client has long spelled it "firstDargon"
			FirstInhibitor: t.bool("firstInhibitor"),
			FirstHerald:    t.bool("firstRiftHerald"),
			Towers:         t.int("towerKills"),
			Inhibitors:     t.int("inhibitorKills"),
			Barons:         t.int("baronKills"),
			Dragons:        t.int("dragonKills"),
			Heralds:        t.int("riftHeraldKills"),
			Hordes:         t.int("hordeKills"),
		}
		m.Teams = append(m.Teams, team)
		for _, b := range t.list("bans") {
			m.Bans = append(m.Bans, model.MatchBan{TeamID: team.TeamID, PickTurn: b.int("pickTurn"), ChampionID: b.int("championId")})
		}
	}

	players := map[int]model.Player{}
	for _, id := range g.list("participantIdentities") {
		p := id.obj("player")
		name := p.str("gameName")
		if name == "" {
			name = p.str("summonerName")
		}
		players[id.int("participantId")] = model.Player{
			PUUID: p.str("puuid"), GameName: name, TagLine: p.str("tagLine"), Platform: p.str("platformId", "currentPlatformId"),
			SummonerID: p.str("summonerId"), ProfileIcon: p.int("profileIcon"),
		}
	}
	for _, p := range g.list("participants") {
		s := p.obj("stats")
		rawStats, _ := json.Marshal(map[string]any(s))
		pid := p.int("participantId")
		part := model.Participant{
			ParticipantID: pid,
			TeamID:        p.int("teamId"),
			ChampionID:    p.int("championId"),
			Spell1:        p.int("spell1Id"),
			Spell2:        p.int("spell2Id"),
			Lane:          p.obj("timeline").str("lane"),
			Role:          p.obj("timeline").str("role"),
			Player:        players[pid],
			Win:           s.bool("win"),
			PerkPrimary:   s.int("perkPrimaryStyle"),
			PerkSub:       s.int("perkSubStyle"),
			RawStats:      string(rawStats),
			Stats: model.ParticipantStats{
				Kills: s.int("kills"), Deaths: s.int("deaths"), Assists: s.int("assists"), Level: s.int("champLevel"),
				CSMinions: s.int("totalMinionsKilled"), CSJungle: s.int("neutralMinionsKilled"),
				GoldEarned: s.int("goldEarned"), GoldSpent: s.int("goldSpent"),
				DmgChampions: s.int("totalDamageDealtToChampions"), DmgTotal: s.int("totalDamageDealt"),
				DmgTaken: s.int("totalDamageTaken"), DmgMitigated: s.int("damageSelfMitigated"), Heal: s.int("totalHeal"),
				CCTime: s.int("timeCCingOthers", "totalTimeCrowdControlDealt"), Vision: s.int("visionScore"),
				WardsPlaced: s.int("wardsPlaced"), WardsKilled: s.int("wardsKilled"),
				ControlWards:     s.int("visionWardsBoughtInGame", "detectorWardsPlaced"),
				LargestMultiKill: s.int("largestMultiKill"), LargestSpree: s.int("largestKillingSpree"),
				Doubles: s.int("doubleKills"), Triples: s.int("tripleKills"), Quadras: s.int("quadraKills"), Pentas: s.int("pentaKills"),
				FirstBlood: s.bool("firstBloodKill"), TurretKills: s.int("turretKills"), InhibitorKills: s.int("inhibitorKills"),
			},
		}
		for i := 0; i <= 6; i++ {
			part.Items = append(part.Items, s.int("item"+strconv.Itoa(i)))
		}
		for i := 0; i <= 5; i++ {
			part.Perks = append(part.Perks, s.int("perk"+strconv.Itoa(i)))
		}
		if part.TeamID == 0 { // fall back on participant order
			part.TeamID = 100
			if pid > 5 {
				part.TeamID = 200
			}
		}
		m.Participants = append(m.Participants, part)
	}
	InferPositions(&m)
	for _, p := range g.list("participants") {
		if p.obj("stats").bool("gameEndedInEarlySurrender") {
			m.Remake = true
		}
	}
	if d > 0 && d < 240 { // no flag in older documents: very short games are remakes
		m.Remake = true
	}
	return m, nil
}

// ParseTimeline reads /lol-match-history/v1/game-timelines/{id}.
func ParseTimeline(raw []byte) ([]model.TimelineFrame, []model.TimelineEvent, error) {
	var t obj
	if err := json.Unmarshal(raw, &t); err != nil {
		return nil, nil, err
	}
	var frames []model.TimelineFrame
	var events []model.TimelineEvent
	seq := 0
	for minute, f := range t.list("frames") {
		ts := f.int64("timestamp")
		for _, v := range f.obj("participantFrames") {
			pf, ok := v.(map[string]any)
			if !ok {
				continue
			}
			p := obj(pf)
			pos := p.obj("position")
			frames = append(frames, model.TimelineFrame{
				Minute: minute, TsMs: ts, ParticipantID: p.int("participantId"), Level: p.int("level"), XP: p.int("xp"),
				CurrentGold: p.int("currentGold"), TotalGold: p.int("totalGold"),
				CSMinions: p.int("minionsKilled"), CSJungle: p.int("jungleMinionsKilled"), X: pos.int("x"), Y: pos.int("y"),
			})
		}
		for _, e := range f.list("events") {
			detail, _ := json.Marshal(map[string]any(e))
			pos := e.obj("position")
			pid := e.int("participantId", "creatorId")
			events = append(events, model.TimelineEvent{
				Seq: seq, TsMs: e.int64("timestamp"), Type: e.str("type"), ParticipantID: pid,
				KillerID: e.int("killerId"), VictimID: e.int("victimId"), TeamID: e.int("teamId"),
				ItemID: e.int("itemId"), SkillSlot: e.int("skillSlot"), X: pos.int("x"), Y: pos.int("y"), Detail: string(detail),
			})
			seq++
		}
	}
	return frames, events, nil
}

// ParseChampSelect reads /lol-champ-select/v1/session.
func ParseChampSelect(raw []byte) (model.ChampSelect, error) {
	var s obj
	if err := json.Unmarshal(raw, &s); err != nil {
		return model.ChampSelect{}, err
	}
	cs := model.ChampSelect{GameID: s.int64("gameId"), QueueID: s.int("queueId"), MyCell: s.int("localPlayerCellId"),
		Phase: s.obj("timer").str("phase"), TimeLeftMs: s.obj("timer").int64("adjustedTimeLeftInPhase")}
	for turn, group := range s.lists("actions") {
		for _, a := range group {
			cs.Actions = append(cs.Actions, model.ChampSelectAction{
				ActionID: a.int("id"), Turn: turn, ActorCell: a.int("actorCellId"), Type: a.str("type"),
				ChampionID: a.int("championId"), Ally: a.bool("isAllyAction"), Completed: a.bool("completed"), InProgress: a.bool("isInProgress"),
			})
		}
	}
	for team, key := range []string{"myTeam", "theirTeam"} {
		for _, m := range s.list(key) {
			cs.Members = append(cs.Members, model.ChampSelectMember{
				CellID: m.int("cellId"), Team: team + 1, ChampionID: m.int("championId"),
				Spell1: m.int("spell1Id"), Spell2: m.int("spell2Id"), Position: m.str("assignedPosition"), PUUID: m.str("puuid"),
				Intent: m.int("championPickIntent"),
			})
		}
	}
	return cs, nil
}

// LivePlayers describes all ten players of a live game.
func LivePlayers(d *liveclient.AllGameData) []model.LivePlayer {
	var out []model.LivePlayer
	for i, p := range d.AllPlayers {
		id := p.RiotID
		if id == "" {
			id = p.SummonerName
		}
		out = append(out, model.LivePlayer{
			Slot: i, RiotID: id, Champion: p.ChampionName, Team: p.Team, Position: p.Position, IsBot: p.IsBot, SkinID: p.SkinID,
			Spell1: p.SummonerSpells.One.DisplayName, Spell2: p.SummonerSpells.Two.DisplayName,
			Keystone: p.Runes.Keystone.ID, PrimaryTree: p.Runes.PrimaryRuneTree.ID, SecondaryTree: p.Runes.SecondaryRuneTree.ID,
		})
	}
	return out
}

// LiveSnapshots captures every player's state at the current game time.
func LiveSnapshots(d *liveclient.AllGameData) []model.LivePlayerSnapshot {
	var out []model.LivePlayerSnapshot
	for i, p := range d.AllPlayers {
		var items []int
		for _, it := range p.Items {
			items = append(items, it.ItemID)
		}
		out = append(out, model.LivePlayerSnapshot{
			Slot: i, GameTime: d.GameData.GameTime, Level: p.Level, Kills: p.Scores.Kills, Deaths: p.Scores.Deaths,
			Assists: p.Scores.Assists, CS: p.Scores.CreepScore, WardScore: p.Scores.WardScore, ItemGold: p.ItemGold(),
			Items: items, IsDead: p.IsDead, Respawn: p.RespawnTimer,
		})
	}
	return out
}

// MatchID builds PLATFORM_gameId.
func MatchID(platform string, gameID int64) string {
	if platform == "" {
		platform = "UNKNOWN"
	}
	return strings.ToUpper(platform) + "_" + strconv.FormatInt(gameID, 10)
}

func patchOf(version string) string {
	parts := strings.Split(version, ".")
	if len(parts) >= 2 {
		return parts[0] + "." + parts[1]
	}
	return version
}

func peekInt(raw []byte, key string) int64 {
	var o obj
	if json.Unmarshal(raw, &o) != nil {
		return 0
	}
	return o.int64(key)
}

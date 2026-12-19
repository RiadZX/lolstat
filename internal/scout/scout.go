// Package scout looks up the other players of a game through the League
// client: their rank and their recent games. It is what sites like op.gg show
// on a "live game" page, fetched from the client instead of a website.
package scout

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"time"
)

// Getter fetches a League client endpoint: lcu.Client and the demo sim both are.
type Getter interface {
	GetRaw(ctx context.Context, path string) ([]byte, error)
}

// Rank is one ranked queue entry.
type Rank struct {
	Queue    string `json:"queueType"`
	Tier     string `json:"tier"`
	Division string `json:"division"`
	LP       int    `json:"leaguePoints"`
	Wins     int    `json:"wins"`
	Losses   int    `json:"losses"`
}

// Ranked reports whether the entry holds a real rank.
func (r Rank) Ranked() bool { return r.Tier != "" && r.Tier != "NONE" }

// Game is one of the player's recent games.
type Game struct {
	GameID     int64
	ChampionID int
	QueueID    int
	At         time.Time
	DurationS  int
	Win        bool
	Remake     bool
	Kills      int
	Deaths     int
	Assists    int
}

// Player is what the client tells about one player.
type Player struct {
	RiotID string
	PUUID  string
	Ranks  []Rank
	Games  []Game // newest first, remakes included (see Remake)
	Err    string // set when a lookup failed: nothing below it is known
}

// Rank returns the rank in a queue ("RANKED_SOLO_5x5", "RANKED_FLEX_SR").
func (p Player) Rank(queue string) (Rank, bool) {
	for _, r := range p.Ranks {
		if r.Queue == queue && r.Ranked() {
			return r, true
		}
	}
	return Rank{}, false
}

// Record counts wins and games among the recent games, remakes left out.
// With champion 0 every game counts.
func (p Player) Record(champion int) (wins, games int) {
	for _, g := range p.Games {
		if g.Remake || champion != 0 && g.ChampionID != champion {
			continue
		}
		games++
		if g.Win {
			wins++
		}
	}
	return
}

// Streak is the run of wins (>0) or losses (<0) at the start of the recent
// games, remakes skipped.
func (p Player) Streak() int {
	s := 0
	for _, g := range p.Games {
		if g.Remake {
			continue
		}
		switch {
		case s == 0 && g.Win:
			s = 1
		case s == 0:
			s = -1
		case s > 0 && g.Win:
			s++
		case s < 0 && !g.Win:
			s--
		default:
			return s
		}
	}
	return s
}

// Sink receives every raw response so nothing fetched is lost.
type Sink func(kind, key string, raw []byte)

// Lookup fetches one player by Riot ID ("Name#TAG"). It never panics on odd
// responses: whatever could not be read is left empty and Err says why.
func Lookup(ctx context.Context, g Getter, riotID string, games int, sink Sink) Player {
	p := Player{RiotID: riotID}
	name, tag, ok := strings.Cut(riotID, "#")
	if !ok || name == "" {
		p.Err = "no Riot ID"
		return p
	}
	puuid, err := lookupPUUID(ctx, g, name, tag, sink)
	if err != nil {
		p.Err = err.Error()
		return p
	}
	q := LookupPUUID(ctx, g, puuid, games, sink)
	q.RiotID = riotID
	return q
}

// LookupPUUID fetches a player the client already identified, as in
// champion select where teammates come with a PUUID but no name.
func LookupPUUID(ctx context.Context, g Getter, puuid string, games int, sink Sink) Player {
	p := Player{PUUID: puuid}
	if raw, err := g.GetRaw(ctx, "/lol-summoner/v2/summoners/puuid/"+url.PathEscape(puuid)); err == nil {
		var s struct {
			GameName string `json:"gameName"`
			TagLine  string `json:"tagLine"`
		}
		if json.Unmarshal(raw, &s) == nil && s.GameName != "" {
			sink("summoner", puuid, raw)
			p.RiotID = s.GameName + "#" + s.TagLine
		}
	}
	if raw, err := g.GetRaw(ctx, "/lol-ranked/v1/ranked-stats/"+url.PathEscape(puuid)); err == nil {
		sink("ranked", puuid, raw)
		p.Ranks = ParseRanks(raw)
	}
	path := fmt.Sprintf("/lol-match-history/v1/products/lol/%s/matches?begIndex=0&endIndex=%d", url.PathEscape(puuid), max(1, games-1))
	if raw, err := g.GetRaw(ctx, path); err == nil {
		sink("history", puuid, raw)
		p.Games = ParseHistory(raw, puuid)
	} else if p.Ranks == nil {
		p.Err = "client refused the lookup"
	}
	return p
}

func lookupPUUID(ctx context.Context, g Getter, name, tag string, sink Sink) (string, error) {
	var s struct {
		PUUID string `json:"puuid"`
	}
	paths := []string{
		"/lol-summoner/v1/alias/lookup?gameName=" + url.QueryEscape(name) + "&tagLine=" + url.QueryEscape(tag),
		"/lol-summoner/v1/summoners?name=" + url.QueryEscape(name+"#"+tag),
	}
	for _, path := range paths {
		raw, err := g.GetRaw(ctx, path)
		if err != nil {
			continue
		}
		if json.Unmarshal(raw, &s) == nil && s.PUUID != "" {
			sink("summoner", name+"#"+tag, raw)
			return s.PUUID, nil
		}
	}
	return "", fmt.Errorf("player not found")
}

// ParseRanks reads /lol-ranked/v1/ranked-stats/{puuid}.
func ParseRanks(raw []byte) []Rank {
	var r struct {
		Queues []Rank `json:"queues"`
	}
	if json.Unmarshal(raw, &r) != nil {
		return nil
	}
	return r.Queues
}

// ParseHistory reads /lol-match-history/v1/products/lol/{puuid}/matches and
// keeps the player's own line of every game.
func ParseHistory(raw []byte, puuid string) []Game {
	var r struct {
		Games struct {
			Games []struct {
				GameID       int64 `json:"gameId"`
				GameCreation int64 `json:"gameCreation"`
				GameDuration int   `json:"gameDuration"`
				QueueID      int   `json:"queueId"`
				Participants []struct {
					ParticipantID int `json:"participantId"`
					ChampionID    int `json:"championId"`
					Stats         struct {
						Win                       bool `json:"win"`
						Kills                     int  `json:"kills"`
						Deaths                    int  `json:"deaths"`
						Assists                   int  `json:"assists"`
						GameEndedInEarlySurrender bool `json:"gameEndedInEarlySurrender"`
					} `json:"stats"`
				} `json:"participants"`
				Identities []struct {
					ParticipantID int `json:"participantId"`
					Player        struct {
						PUUID string `json:"puuid"`
					} `json:"player"`
				} `json:"participantIdentities"`
			} `json:"games"`
		} `json:"games"`
	}
	if json.Unmarshal(raw, &r) != nil {
		return nil
	}
	var out []Game
	for _, m := range r.Games.Games {
		pid := -1
		for _, id := range m.Identities {
			if id.Player.PUUID == puuid {
				pid = id.ParticipantID
			}
		}
		for i, pt := range m.Participants {
			// the player's line: by identity, or the only line the summary has
			if pt.ParticipantID != pid && !(pid == -1 && len(m.Participants) == 1 && i == 0) {
				continue
			}
			dur := m.GameDuration
			if dur > 100000 { // milliseconds in some client versions
				dur /= 1000
			}
			out = append(out, Game{GameID: m.GameID, ChampionID: pt.ChampionID, QueueID: m.QueueID,
				At: time.UnixMilli(m.GameCreation), DurationS: dur, Win: pt.Stats.Win,
				Remake: pt.Stats.GameEndedInEarlySurrender || dur > 0 && dur < 240,
				Kills:  pt.Stats.Kills, Deaths: pt.Stats.Deaths, Assists: pt.Stats.Assists})
			break
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].At.After(out[j].At) }) // newest first
	return out
}

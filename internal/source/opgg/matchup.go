package opgg

import (
	"context"
	"encoding/json"
	"strings"
	"unicode"
)

// Matchup is OP.GG's lane matchup guide for one champion against another:
// the first champion's record against every lane opponent, and how it is
// played into this one.
type Matchup struct {
	Champion, Opponent string
	Position           string // OP.GG lane

	// Lane is the champion's record against each lane opponent, all of them,
	// from the champion's side: Wins are the champion's wins.
	Lane []LaneRecord

	// how the champion is played into the opponent
	Runes         []MatchupRunes
	Boots         []Build
	Spells        []Build
	LaneAdvantage string // champion with the lane advantage
	SoloKills     string // champion with more solo kills in lane
	PlayStyle     string // OP.GG's advice: aggressive, defensive …
	Tip           string
}

// LaneRecord is a champion's games and wins against one lane opponent.
type LaneRecord struct {
	ChampionID int
	Name       string
	Games      int
	Wins       int
}

func (r LaneRecord) WinRate() float64 {
	if r.Games == 0 {
		return 0
	}
	return float64(r.Wins) / float64(r.Games)
}

// MatchupRunes is a rune page used in the matchup.
type MatchupRunes struct {
	Keystone           string
	Primary, Secondary string
	Runes              []string // the rest, primary then secondary
	PerkIDs            []int    // all 9, for a rune page
	PrimaryID          int
	SecondaryID        int
	Games, Wins        int
	PickRate           float64
}

func (r MatchupRunes) WinRate() float64 {
	if r.Games == 0 {
		return 0
	}
	return float64(r.Wins) / float64(r.Games)
}

// MatchupArgs asks for the guide of champion against opponent in a lane.
func MatchupArgs(champion, opponent, position string) map[string]any {
	return map[string]any{"position": position, "my_champion": MatchupKey(champion), "opponent_champion": MatchupKey(opponent), "lang": "en_US"}
}

// MatchupKey is a champion's name as the matchup tool takes it, stricter
// than the other tools: upper case, words joined by "_", other marks left
// out (Dr. Mundo → DR_MUNDO, Kai'Sa → KAISA, Nunu & Willump → NUNU_WILLUMP).
func MatchupKey(name string) string {
	var words []string
	for _, f := range strings.Fields(name) {
		var b strings.Builder
		for _, r := range f {
			if unicode.IsLetter(r) || unicode.IsDigit(r) {
				b.WriteRune(unicode.ToUpper(r))
			}
		}
		if b.Len() > 0 {
			words = append(words, b.String())
		}
	}
	return strings.Join(words, "_")
}

// MatchupText fetches the guide as OP.GG sends it.
func (c *Client) MatchupText(ctx context.Context, champion, opponent, position string) (string, error) {
	return c.Call(ctx, "lol_get_lane_matchup_guide", MatchupArgs(champion, opponent, position))
}

// ParseMatchup reads the guide. OP.GG sends it as JSON; the compact notation
// of its other tools is read too.
func ParseMatchup(text string) (Matchup, error) {
	var v any
	if strings.HasPrefix(strings.TrimSpace(text), "{") {
		if err := json.Unmarshal([]byte(text), &v); err != nil {
			return Matchup{}, err
		}
	} else {
		var err error
		if v, err = Parse(text); err != nil {
			return Matchup{}, err
		}
	}
	d := get(v, "data")
	if d == nil {
		return Matchup{}, ErrNotFound
	}
	m := Matchup{Champion: str(get(v, "my_champion")), Opponent: str(get(v, "opponent_champion")), Position: str(get(v, "position")),
		LaneAdvantage: str(get(d, "lane_advantage_champion")), SoloKills: str(get(d, "lane_solo_kill_advantage_champion")),
		PlayStyle: str(get(d, "recommended_play_style")), Tip: str(get(d, "opponent_champion_tip"))}
	for _, c := range list(get(d, "counters")) {
		m.Lane = append(m.Lane, LaneRecord{ChampionID: int(num(get(c, "champion_id"))), Name: str(get(c, "champion_name")),
			Games: int(num(get(c, "play"))), Wins: int(num(get(c, "win")))})
	}
	for _, r := range list(get(d, "runes")) {
		prim := strs(get(r, "primary_rune_names"))
		mr := MatchupRunes{Primary: str(get(r, "primary_page_name")), Secondary: str(get(r, "secondary_page_name")),
			PrimaryID: int(num(get(r, "primary_page_id"))), SecondaryID: int(num(get(r, "secondary_page_id"))),
			Games: int(num(get(r, "play"))), Wins: int(num(get(r, "win"))), PickRate: num(get(r, "pick_rate"))}
		if len(prim) > 0 {
			mr.Keystone = prim[0]
			mr.Runes = append(append(mr.Runes, prim[1:]...), strs(get(r, "secondary_rune_names"))...)
		}
		mr.PerkIDs = append(append(append(mr.PerkIDs, ints(get(r, "primary_rune_ids"))...), ints(get(r, "secondary_rune_ids"))...), ints(get(r, "stat_mod_ids"))...)
		m.Runes = append(m.Runes, mr)
	}
	builds := func(x any) []Build {
		var out []Build
		for _, b := range list(x) {
			out = append(out, Build{IDs: ints(get(b, "ids")), Names: strs(get(b, "ids_names")), Games: int(num(get(b, "play"))),
				Wins: int(num(get(b, "win"))), PickRate: num(get(b, "pick_rate"))})
		}
		return out
	}
	m.Boots, m.Spells = builds(get(d, "boots")), builds(get(d, "summoner_spells"))
	return m, nil
}

// Against is the champion's record against one lane opponent, by name.
func (m Matchup) Against(name string) (LaneRecord, bool) {
	key := ChampionKey(name)
	for _, r := range m.Lane {
		if ChampionKey(r.Name) == key {
			return r, true
		}
	}
	return LaneRecord{}, false
}

package store

import (
	"strings"
	"time"
)

// Intel is what the user's history says about one other player.
type Intel struct {
	PUUID        string
	RiotID       string
	Games        int
	GamesWith    int
	WinsWith     int
	GamesAgainst int
	WinsAgainst  int // games against them that the user won
	FirstMet     time.Time
	LastMet      time.Time
}

// Wins is the user's wins in all shared games.
func (i Intel) Wins() int { return i.WinsWith + i.WinsAgainst }

// Losses is the user's losses in all shared games.
func (i Intel) Losses() int { return i.Games - i.Wins() }

// SplitRiotID splits "Name#TAG" into its parts.
func SplitRiotID(id string) (name, tag string) {
	if i := strings.LastIndex(id, "#"); i >= 0 {
		return strings.TrimSpace(id[:i]), strings.TrimSpace(id[i+1:])
	}
	return strings.TrimSpace(id), ""
}

// LiveIntel looks up players by Riot ID ("Name#TAG", as the live game API
// reports them) in every name ever seen, and returns the user's history with
// each one that has been met before. Keys are the Riot IDs as given.
func (s *Store) LiveIntel(riotIDs []string) (map[string]Intel, error) {
	out := map[string]Intel{}
	for _, id := range riotIDs {
		name, tag := SplitRiotID(id)
		if name == "" {
			continue
		}
		q := `SELECT r.puuid, COALESCE(r.riot_id,''), r.games, r.games_with, r.wins_with, r.games_against, r.wins_against, r.first_met, r.last_met
			FROM v_player_relationship r
			WHERE r.puuid IN (SELECT puuid FROM player_alias WHERE game_name = ? COLLATE NOCASE AND (? = '' OR tag_line = ? COLLATE NOCASE))
			ORDER BY r.games DESC LIMIT 1`
		var in Intel
		var first, last int64
		err := s.db.QueryRow(q, name, tag, tag).Scan(&in.PUUID, &in.RiotID, &in.Games, &in.GamesWith, &in.WinsWith,
			&in.GamesAgainst, &in.WinsAgainst, &first, &last)
		if err != nil || in.Games == 0 {
			continue // never met: no row
		}
		in.FirstMet, in.LastMet = time.Unix(first, 0), time.Unix(last, 0)
		if in.RiotID == "" {
			in.RiotID = id
		}
		out[id] = in
	}
	return out, nil
}

// RecentEncounter is a player from one of the user's latest matches who had
// been met in some other match too.
type RecentEncounter struct {
	Intel
	GameID     int64  // the latest of the recent matches they were in
	MatchID    string // same match
	ChampionID int    // their champion in that match
	Relation   string // ally or enemy in that match
	Won        bool   // whether the user won that match
}

// RecentEncounters looks at the user's last `matches` matches and returns the
// players in them who appear in at least two matches overall, most recent first.
func (s *Store) RecentEncounters(matches, limit int) ([]RecentEncounter, error) {
	rows, err := s.db.Query(`WITH recent AS (
			SELECT DISTINCT match_id, created_at FROM v_encounter ORDER BY created_at DESC LIMIT ?),
		hits AS (
			SELECT e.puuid, e.match_id, e.champion_id, e.relation, e.i_won, e.created_at,
				ROW_NUMBER() OVER (PARTITION BY e.puuid ORDER BY e.created_at DESC) AS rn
			FROM v_encounter e JOIN recent r ON r.match_id = e.match_id)
		SELECT h.puuid, COALESCE(rel.riot_id,''), rel.games, rel.games_with, rel.wins_with, rel.games_against, rel.wins_against,
			rel.first_met, rel.last_met, m.game_id, h.match_id, h.champion_id, h.relation, h.i_won
		FROM hits h JOIN v_player_relationship rel ON rel.puuid = h.puuid JOIN match m ON m.match_id = h.match_id
		WHERE h.rn = 1 AND rel.games >= 2
		ORDER BY h.created_at DESC, rel.games DESC LIMIT ?`, matches, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []RecentEncounter
	for rows.Next() {
		var e RecentEncounter
		var first, last int64
		var won int
		if err := rows.Scan(&e.PUUID, &e.RiotID, &e.Games, &e.GamesWith, &e.WinsWith, &e.GamesAgainst, &e.WinsAgainst,
			&first, &last, &e.GameID, &e.MatchID, &e.ChampionID, &e.Relation, &won); err != nil {
			return nil, err
		}
		e.FirstMet, e.LastMet, e.Won = time.Unix(first, 0), time.Unix(last, 0), won == 1
		out = append(out, e)
	}
	return out, rows.Err()
}

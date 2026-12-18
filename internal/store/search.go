package store

import "time"

// Queries behind the command palette: every named player and the user's recent
// matches, small enough to load whole and rank in memory.

// PlayerHit is one player the palette can jump to.
type PlayerHit struct {
	PUUID    string
	RiotID   string
	Games    int // matches shared with the user
	With     int // of which as an ally
	Against  int
	LastSeen time.Time
	Self     bool // one of the user's own accounts
}

// SearchPlayers returns every player with a known name, the ones met most
// often first.
func (s *Store) SearchPlayers(limit int) ([]PlayerHit, error) {
	rows, err := s.db.Query(`
		SELECT n.puuid, n.riot_id, COALESCE(r.games, 0), COALESCE(r.games_with, 0), COALESCE(r.games_against, 0),
			COALESCE(r.last_met, p.last_seen, 0), n.puuid IN (SELECT puuid FROM account)
		FROM v_player_name n
		LEFT JOIN v_player_relationship r ON r.puuid = n.puuid
		LEFT JOIN player p ON p.puuid = n.puuid
		WHERE n.riot_id <> ''
		GROUP BY n.puuid
		ORDER BY 7 DESC, 3 DESC, 6 DESC
		LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []PlayerHit
	for rows.Next() {
		var h PlayerHit
		var last int64
		if err := rows.Scan(&h.PUUID, &h.RiotID, &h.Games, &h.With, &h.Against, &last, &h.Self); err != nil {
			return nil, err
		}
		if last > 0 {
			h.LastSeen = time.Unix(last, 0)
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

// MatchHit is one of the user's matches as the palette lists it.
type MatchHit struct {
	MatchID                string
	GameID                 int64
	Champion               string
	Win                    bool
	Kills, Deaths, Assists int
	QueueID                int
	Mode                   string
	CreatedAt              time.Time
	Duration               time.Duration
}

// RecentMatches returns the user's newest matches from the ontology.
func (s *Store) RecentMatches(limit int) ([]MatchHit, error) {
	rows, err := s.db.Query(`
		SELECT v.match_id, COALESCE(m.game_id, 0), COALESCE(n.name, ''), v.win, v.kills, v.deaths, v.assists,
			COALESCE(v.queue_id, 0), COALESCE(m.mode, ''), COALESCE(v.created_at, 0), COALESCE(v.duration_s, 0)
		FROM v_my_participation v
		JOIN match m ON m.match_id = v.match_id
		LEFT JOIN names n ON n.kind = 'champion' AND n.id = v.champion_id
		ORDER BY v.created_at DESC
		LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []MatchHit
	for rows.Next() {
		var h MatchHit
		var created, dur int64
		if err := rows.Scan(&h.MatchID, &h.GameID, &h.Champion, &h.Win, &h.Kills, &h.Deaths, &h.Assists,
			&h.QueueID, &h.Mode, &created, &dur); err != nil {
			return nil, err
		}
		h.CreatedAt = time.Unix(created, 0)
		h.Duration = time.Duration(dur) * time.Second
		out = append(out, h)
	}
	return out, rows.Err()
}

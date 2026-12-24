package store

import (
	"strconv"
	"strings"
)

// Record is a win/loss count.
type Record struct{ Games, Wins int }

// WinRate is Wins/Games, 0 with no games.
func (r Record) WinRate() float64 {
	if r.Games == 0 {
		return 0
	}
	return float64(r.Wins) / float64(r.Games)
}

// PoolChamp is one champion the user has played in a position.
type PoolChamp struct {
	ChampionID int
	Record
	Kills, Deaths, Assists float64 // averages
	VsPicks                Record  // games against any of the revealed enemy champions
}

// DraftIntel is what champion select needs from history. Remakes are left out.
type DraftIntel struct {
	VsAny      map[int]Record // enemy champion -> your record against it (any position)
	VsLane     map[int]Record // enemy champion -> your record when it was your lane opponent
	VsWithMine map[int]Record // enemy champion -> your record against it on your current champion
	WithAlly   map[int]Record // ally champion -> your record with it on your team
	Pool       []PoolChamp    // your champions in your assigned position, most played first
	Met        map[string]Record
	Nemeses    []ChampRecord // lane opponents you lose to most in this position (ban ideas)
}

// ChampRecord is a record against or with one champion.
type ChampRecord struct {
	ChampionID int
	Record
}

// DraftIntel answers champion select questions. position is the assigned
// position as the client gives it (top, jungle, middle, bottom, utility);
// myChamp is the locked or hovered champion (0 if none).
func (s *Store) DraftIntel(position string, myChamp int, allies, enemies []int, puuids []string) (DraftIntel, error) {
	d := DraftIntel{VsAny: map[int]Record{}, VsLane: map[int]Record{}, VsWithMine: map[int]Record{}, WithAlly: map[int]Record{}, Met: map[string]Record{}}
	pos := strings.ToUpper(position)
	collect := func(dst map[int]Record, q string, args ...any) error {
		rows, err := s.db.Query(q, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id int
			var r Record
			if err := rows.Scan(&id, &r.Games, &r.Wins); err != nil {
				return err
			}
			dst[id] = r
		}
		return rows.Err()
	}
	const mine = `FROM match_participant me
		JOIN account ac ON ac.puuid = me.puuid
		JOIN match m ON m.match_id = me.match_id AND COALESCE(m.remake,0) = 0`
	if ids := idList(enemies); ids != "" {
		if err := collect(d.VsAny, `SELECT champion_id, COUNT(*), COALESCE(SUM(i_won),0) FROM v_encounter
			WHERE relation = 'enemy' AND champion_id IN (`+ids+`) GROUP BY champion_id`); err != nil {
			return d, err
		}
		if err := collect(d.VsLane, `SELECT o.champion_id, COUNT(*), COALESCE(SUM(me.win),0) `+mine+`
			JOIN match_participant o ON o.match_id = me.match_id AND o.team_id <> me.team_id AND o.position = me.position
			WHERE COALESCE(me.position,'') <> '' AND o.champion_id IN (`+ids+`) GROUP BY o.champion_id`); err != nil {
			return d, err
		}
		if myChamp != 0 {
			if err := collect(d.VsWithMine, `SELECT o.champion_id, COUNT(*), COALESCE(SUM(me.win),0) `+mine+`
				JOIN match_participant o ON o.match_id = me.match_id AND o.team_id <> me.team_id
				WHERE me.champion_id = ? AND o.champion_id IN (`+ids+`) GROUP BY o.champion_id`, myChamp); err != nil {
				return d, err
			}
		}
	}
	if ids := idList(allies); ids != "" {
		if err := collect(d.WithAlly, `SELECT champion_id, COUNT(*), COALESCE(SUM(i_won),0) FROM v_encounter
			WHERE relation = 'ally' AND champion_id IN (`+ids+`) GROUP BY champion_id`); err != nil {
			return d, err
		}
	}
	// the user's pool in this position (any position when unknown, e.g. blind pick)
	where, args := "", []any{}
	if pos != "" {
		where, args = "WHERE me.position = ?", []any{pos}
	}
	rows, err := s.db.Query(`SELECT me.champion_id, COUNT(*), COALESCE(SUM(me.win),0), AVG(me.kills), AVG(me.deaths), AVG(me.assists) `+mine+`
		`+where+` GROUP BY me.champion_id ORDER BY COUNT(*) DESC, SUM(me.win) DESC LIMIT 12`, args...)
	if err != nil {
		return d, err
	}
	idx := map[int]int{}
	for rows.Next() {
		var p PoolChamp
		if err := rows.Scan(&p.ChampionID, &p.Games, &p.Wins, &p.Kills, &p.Deaths, &p.Assists); err != nil {
			rows.Close()
			return d, err
		}
		idx[p.ChampionID] = len(d.Pool)
		d.Pool = append(d.Pool, p)
	}
	rows.Close()
	if ids := idList(enemies); ids != "" && len(d.Pool) > 0 {
		vs := map[int]Record{}
		if err := collect(vs, `SELECT me.champion_id, COUNT(DISTINCT me.match_id),
				COUNT(DISTINCT CASE WHEN me.win = 1 THEN me.match_id END) `+mine+`
			JOIN match_participant o ON o.match_id = me.match_id AND o.team_id <> me.team_id AND o.champion_id IN (`+ids+`)
			`+where+` GROUP BY me.champion_id`, args...); err != nil {
			return d, err
		}
		for id, r := range vs {
			if i, ok := idx[id]; ok {
				d.Pool[i].VsPicks = r
			}
		}
	}
	// lane opponents you struggle against in this position
	if pos != "" {
		rows, err := s.db.Query(`SELECT o.champion_id, COUNT(*), COALESCE(SUM(me.win),0) `+mine+`
			JOIN match_participant o ON o.match_id = me.match_id AND o.team_id <> me.team_id AND o.position = me.position
			WHERE me.position = ? GROUP BY o.champion_id
			HAVING COUNT(*) >= 2 AND SUM(me.win) * 2 < COUNT(*)
			ORDER BY SUM(me.win) * 1.0 / COUNT(*), COUNT(*) DESC LIMIT 5`, pos)
		if err != nil {
			return d, err
		}
		for rows.Next() {
			var c ChampRecord
			if err := rows.Scan(&c.ChampionID, &c.Games, &c.Wins); err != nil {
				rows.Close()
				return d, err
			}
			d.Nemeses = append(d.Nemeses, c)
		}
		rows.Close()
	}
	// players the client shows (it hides most names in ranked)
	for _, p := range puuids {
		if p == "" {
			continue
		}
		var r Record
		if s.db.QueryRow(`SELECT COUNT(*), COALESCE(SUM(i_won),0) FROM v_encounter WHERE puuid = ?`, p).Scan(&r.Games, &r.Wins) == nil && r.Games > 0 {
			d.Met[p] = r
		}
	}
	return d, nil
}

func idList(ids []int) string {
	var parts []string
	for _, id := range ids {
		if id > 0 {
			parts = append(parts, strconv.Itoa(id))
		}
	}
	return strings.Join(parts, ",")
}

// LaneRecords is the user's history in one position (TOP, JUNGLE, MIDDLE,
// BOTTOM, UTILITY): their record on champ against each lane opponent, and
// their record on every champion they played there. Remakes are left out.
func (s *Store) LaneRecords(position string, champ int) (vsLane, pool map[int]Record, err error) {
	vsLane, pool = map[int]Record{}, map[int]Record{}
	const mine = `FROM match_participant me
		JOIN account ac ON ac.puuid = me.puuid
		JOIN match m ON m.match_id = me.match_id AND COALESCE(m.remake,0) = 0`
	collect := func(dst map[int]Record, q string, args ...any) error {
		rows, err := s.db.Query(q, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id int
			var r Record
			if err := rows.Scan(&id, &r.Games, &r.Wins); err != nil {
				return err
			}
			dst[id] = r
		}
		return rows.Err()
	}
	pos := strings.ToUpper(position)
	if err = collect(vsLane, `SELECT o.champion_id, COUNT(*), COALESCE(SUM(me.win),0) `+mine+`
		JOIN match_participant o ON o.match_id = me.match_id AND o.team_id <> me.team_id AND o.position = me.position
		WHERE me.position = ? AND me.champion_id = ? GROUP BY o.champion_id`, pos, champ); err != nil {
		return
	}
	err = collect(pool, `SELECT me.champion_id, COUNT(*), COALESCE(SUM(me.win),0) `+mine+`
		WHERE me.position = ? GROUP BY me.champion_id`, pos)
	return
}

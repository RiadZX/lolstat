package store

import (
	"encoding/json"
	"sort"
	"time"
)

// Queries behind the History side panel and the champion deep-dive screen.
// They read the match ontology (match, match_participant, timeline_*) and
// return plain rows; aggregation helpers at the bottom are pure functions so
// the UI can apply its queue filter before summarising.

// BriefPlayer is one of the ten players of a match, as shown in a mini scoreboard.
type BriefPlayer struct {
	ParticipantID int
	TeamID        int
	ChampionID    int
	Champion      string // from the names table, "" when unknown
	PUUID         string
	RiotID        string
	Lane, Role    string
	Kills         int
	Deaths        int
	Assists       int
	CS            int
	Gold          int
	Damage        int
	Vision        int
	Win           bool
	Me            bool
	MetBefore     int // earlier matches the user shared with this player
	MetWins       int // of those, how many the user won
}

// MatchBrief is a compact view of one stored match.
type MatchBrief struct {
	MatchID   string
	GameID    int64
	CreatedAt time.Time
	MyTeam    int
	Players   []BriefPlayer // ordered by participant id
	GoldDiff  []float64     // my team's total gold minus the enemy's, one value a minute
}

// Known reports whether any player in the match had been met before.
func (b MatchBrief) Known() int {
	n := 0
	for _, p := range b.Players {
		if !p.Me && p.MetBefore > 0 {
			n++
		}
	}
	return n
}

// MatchBriefByGame loads the brief for a game id. ok is false when the match
// details have not been fetched yet.
func (s *Store) MatchBriefByGame(gameID int64) (MatchBrief, bool, error) {
	var b MatchBrief
	var created int64
	err := s.db.QueryRow(`SELECT match_id, game_id, COALESCE(created_at,0) FROM match WHERE game_id=?`, gameID).Scan(&b.MatchID, &b.GameID, &created)
	if err != nil {
		return b, false, nil //nolint:nilerr // not fetched yet is not an error
	}
	b.CreatedAt = time.Unix(created, 0)
	rows, err := s.db.Query(`SELECT mp.participant_id, mp.team_id, mp.champion_id, COALESCE(n.name,''), COALESCE(mp.puuid,''),
			COALESCE((SELECT CASE WHEN a.tag_line <> '' THEN a.game_name || '#' || a.tag_line ELSE a.game_name END
				FROM player_alias a WHERE a.puuid = mp.puuid ORDER BY a.last_seen DESC LIMIT 1), ''),
			`+laneSQL("mp")+`, `+roleSQL("mp")+`, mp.kills, mp.deaths, mp.assists, mp.cs_minions + mp.cs_jungle,
			mp.gold_earned, mp.dmg_to_champions, mp.vision_score, mp.win,
			EXISTS(SELECT 1 FROM account ac WHERE ac.puuid = mp.puuid),
			(SELECT COUNT(*) FROM v_encounter e WHERE e.puuid = mp.puuid AND e.created_at < ?),
			(SELECT COALESCE(SUM(e.i_won),0) FROM v_encounter e WHERE e.puuid = mp.puuid AND e.created_at < ?)
		FROM match_participant mp
		LEFT JOIN names n ON n.kind = 'champion' AND n.id = mp.champion_id
		WHERE mp.match_id = ? ORDER BY mp.participant_id`, created, created, b.MatchID)
	if err != nil {
		return b, false, err
	}
	for rows.Next() {
		var p BriefPlayer
		var win, me int
		if err := rows.Scan(&p.ParticipantID, &p.TeamID, &p.ChampionID, &p.Champion, &p.PUUID, &p.RiotID, &p.Lane, &p.Role,
			&p.Kills, &p.Deaths, &p.Assists, &p.CS, &p.Gold, &p.Damage, &p.Vision, &win, &me, &p.MetBefore, &p.MetWins); err != nil {
			rows.Close()
			return b, false, err
		}
		p.Win, p.Me = win == 1, me == 1
		if p.Me {
			b.MyTeam = p.TeamID
			p.MetBefore, p.MetWins = 0, 0
		}
		b.Players = append(b.Players, p)
	}
	rows.Close()
	if b.MyTeam == 0 {
		b.MyTeam = 100
	}
	gd, err := s.db.Query(`SELECT f.minute, SUM(CASE WHEN mp.team_id = ? THEN f.total_gold ELSE -f.total_gold END)
		FROM timeline_frame f JOIN match_participant mp ON mp.match_id = f.match_id AND mp.participant_id = f.participant_id
		WHERE f.match_id = ? GROUP BY f.minute ORDER BY f.minute`, b.MyTeam, b.MatchID)
	if err != nil {
		return b, true, err
	}
	defer gd.Close()
	for gd.Next() {
		var m int
		var v float64
		if err := gd.Scan(&m, &v); err != nil {
			return b, true, err
		}
		b.GoldDiff = append(b.GoldDiff, v)
	}
	return b, true, gd.Err()
}

// MetBeforeCounts returns, for every game id with match details, how many of
// the other nine players the user had already met in an earlier match.
func (s *Store) MetBeforeCounts() (map[int64]int, error) {
	rows, err := s.db.Query(`WITH e AS (SELECT match_id, puuid, created_at FROM v_encounter),
		f AS (SELECT puuid, MIN(created_at) AS first FROM e GROUP BY puuid)
		SELECT m.game_id, COUNT(*) FROM e JOIN f ON f.puuid = e.puuid JOIN match m ON m.match_id = e.match_id
		WHERE e.created_at > f.first GROUP BY m.game_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]int{}
	for rows.Next() {
		var id int64
		var n int
		if err := rows.Scan(&id, &n); err != nil {
			return nil, err
		}
		out[id] = n
	}
	return out, rows.Err()
}

// ---- champion deep dive ----

// ItemBuy is one item the user bought in a match. TsMs is the purchase time,
// or -1 when only the final build is known (the client's match timeline has
// no purchase events; times exist only for games watched live).
type ItemBuy struct {
	ItemID int
	TsMs   int64
}

// ChampMatchRow is one of the user's matches on a champion.
type ChampMatchRow struct {
	GameID      int64
	MatchID     string
	CreatedAt   time.Time
	DurationS   int
	Win         bool
	Lane, Role  string
	LaneOpp     int  // lane opponent's champion id, 0 when unknown
	HasGD10     bool // gold difference to the lane opponent at 10 minutes is known
	GD10        int
	Enemies     []int // enemy champion ids
	Allies      []int // allied champion ids, excluding the user
	Items       []ItemBuy
	OppPUUID    string
	OppRiotID   string
	Kills       int
	Deaths      int
	Assists     int
	DmgChampion int
	// vision: wards placed, wards killed, control wards bought, vision score;
	// Opp* for the lane opponent (HasOpp false when unknown)
	Wards, WardsKilled, Control, Vision             int
	OppWards, OppWardsKilled, OppControl, OppVision int
	HasOpp                                          bool
}

// ChampMatches returns every match the user played on a champion, newest first.
func (s *Store) ChampMatches(championID int) ([]ChampMatchRow, error) {
	rows, err := s.db.Query(`WITH me AS (
			SELECT mp.match_id, mp.participant_id, mp.team_id, `+laneSQL("mp")+` AS lane, `+roleSQL("mp")+` AS role, mp.win,
				mp.kills, mp.deaths, mp.assists, mp.dmg_to_champions, m.game_id, m.created_at, m.duration_s,
				COALESCE(mp.wards_placed,0) AS wp, COALESCE(mp.wards_killed,0) AS wk, COALESCE(mp.control_wards,0) AS cw, COALESCE(mp.vision_score,0) AS vs,
				(SELECT o.participant_id FROM match_participant o WHERE o.match_id = mp.match_id AND o.team_id <> mp.team_id
					AND ((COALESCE(mp.position,'') <> '' AND o.position = mp.position)
						OR (COALESCE(mp.position,'') = '' AND o.lane = mp.lane AND o.role = mp.role AND mp.lane NOT IN ('', 'NONE')))
					ORDER BY o.participant_id LIMIT 1) AS opp
			FROM match_participant mp JOIN account ac ON ac.puuid = mp.puuid JOIN match m ON m.match_id = mp.match_id
			WHERE mp.champion_id = ? AND COALESCE(m.remake,0) = 0)
		SELECT me.game_id, me.match_id, COALESCE(me.created_at,0), COALESCE(me.duration_s,0), me.win, me.lane, me.role,
			COALESCE(o.champion_id, 0), COALESCE(o.puuid,''),
			COALESCE((SELECT CASE WHEN a.tag_line <> '' THEN a.game_name || '#' || a.tag_line ELSE a.game_name END
				FROM player_alias a WHERE a.puuid = o.puuid ORDER BY a.last_seen DESC LIMIT 1), ''),
			fm.total_gold IS NOT NULL AND fo.total_gold IS NOT NULL, COALESCE(fm.total_gold,0) - COALESCE(fo.total_gold,0),
			me.kills, me.deaths, me.assists, me.dmg_to_champions, me.wp, me.wk, me.cw, me.vs,
			o.participant_id IS NOT NULL, COALESCE(o.wards_placed,0), COALESCE(o.wards_killed,0), COALESCE(o.control_wards,0), COALESCE(o.vision_score,0)
		FROM me
		LEFT JOIN match_participant o ON o.match_id = me.match_id AND o.participant_id = me.opp
		LEFT JOIN timeline_frame fm ON fm.match_id = me.match_id AND fm.participant_id = me.participant_id AND fm.minute = 10
		LEFT JOIN timeline_frame fo ON fo.match_id = me.match_id AND fo.participant_id = me.opp AND fo.minute = 10
		ORDER BY me.created_at DESC`, championID)
	if err != nil {
		return nil, err
	}
	var out []ChampMatchRow
	idx := map[string]int{}
	for rows.Next() {
		var r ChampMatchRow
		var created int64
		var win, has, hasOpp int
		if err := rows.Scan(&r.GameID, &r.MatchID, &created, &r.DurationS, &win, &r.Lane, &r.Role, &r.LaneOpp, &r.OppPUUID, &r.OppRiotID,
			&has, &r.GD10, &r.Kills, &r.Deaths, &r.Assists, &r.DmgChampion, &r.Wards, &r.WardsKilled, &r.Control, &r.Vision,
			&hasOpp, &r.OppWards, &r.OppWardsKilled, &r.OppControl, &r.OppVision); err != nil {
			rows.Close()
			return nil, err
		}
		r.CreatedAt, r.Win, r.HasGD10, r.HasOpp = time.Unix(created, 0), win == 1, has == 1, hasOpp == 1
		idx[r.MatchID] = len(out)
		out = append(out, r)
	}
	rows.Close()
	if len(out) == 0 {
		return nil, nil
	}

	others, err := s.db.Query(`SELECT mp.match_id, o.champion_id, o.team_id <> mp.team_id
		FROM match_participant mp JOIN account ac ON ac.puuid = mp.puuid
		JOIN match_participant o ON o.match_id = mp.match_id AND o.participant_id <> mp.participant_id
		WHERE mp.champion_id = ? ORDER BY mp.match_id, o.participant_id`, championID)
	if err != nil {
		return out, err
	}
	for others.Next() {
		var mid string
		var champ, enemy int
		if err := others.Scan(&mid, &champ, &enemy); err != nil {
			others.Close()
			return out, err
		}
		if i, ok := idx[mid]; ok {
			if enemy == 1 {
				out[i].Enemies = append(out[i].Enemies, champ)
			} else {
				out[i].Allies = append(out[i].Allies, champ)
			}
		}
	}
	others.Close()

	buys, err := s.db.Query(`SELECT mp.match_id, e.item_id, e.ts_ms
		FROM match_participant mp JOIN account ac ON ac.puuid = mp.puuid
		JOIN timeline_event e ON e.match_id = mp.match_id AND e.participant_id = mp.participant_id AND e.type = 'ITEM_PURCHASED'
		WHERE mp.champion_id = ? ORDER BY mp.match_id, e.ts_ms`, championID)
	if err != nil {
		return out, err
	}
	defer buys.Close()
	for buys.Next() {
		var mid string
		var b ItemBuy
		if err := buys.Scan(&mid, &b.ItemID, &b.TsMs); err != nil {
			return out, err
		}
		if i, ok := idx[mid]; ok {
			out[i].Items = append(out[i].Items, b)
		}
	}
	if err := buys.Err(); err != nil {
		return out, err
	}
	buys.Close()
	// No purchase events in the timeline: use the live recording, then the final build.
	for i := range out {
		if len(out[i].Items) == 0 {
			out[i].Items = s.liveBuys(out[i].GameID, championID)
		}
		if len(out[i].Items) == 0 {
			out[i].Items = s.finalBuild(out[i].MatchID)
		}
	}
	return out, nil
}

// liveBuys is the first time each item appeared in the user's inventory in a
// game watched live.
func (s *Store) liveBuys(gameID int64, championID int) []ItemBuy {
	rows, err := s.db.Query(`SELECT lps.game_time, COALESCE(lps.items,'[]')
		FROM live_sessions ls
		JOIN live_player lp ON lp.session_id = ls.id
		JOIN names n ON n.kind = 'champion' AND n.name = lp.champion AND n.id = ?
		JOIN live_player_snapshot lps ON lps.session_id = ls.id AND lps.slot = lp.slot
		WHERE ls.game_id = ? ORDER BY lps.game_time`, championID, gameID)
	if err != nil {
		return nil
	}
	defer rows.Close()
	seen := map[int]bool{}
	var out []ItemBuy
	for rows.Next() {
		var gt float64
		var raw string
		if rows.Scan(&gt, &raw) != nil {
			return out
		}
		var items []int
		_ = json.Unmarshal([]byte(raw), &items)
		for _, it := range items {
			if it != 0 && !seen[it] {
				seen[it] = true
				out = append(out, ItemBuy{ItemID: it, TsMs: int64(gt * 1000)})
			}
		}
	}
	return out
}

// finalBuild is the user's items at the end of a match, without times.
func (s *Store) finalBuild(matchID string) []ItemBuy {
	var raw string
	if s.db.QueryRow(`SELECT COALESCE(mp.items,'[]') FROM match_participant mp JOIN account ac ON ac.puuid = mp.puuid
		WHERE mp.match_id = ?`, matchID).Scan(&raw) != nil {
		return nil
	}
	var items []int
	_ = json.Unmarshal([]byte(raw), &items)
	var out []ItemBuy
	for _, it := range items {
		if it != 0 {
			out = append(out, ItemBuy{ItemID: it, TsMs: -1})
		}
	}
	return out
}

// Matchup is the user's record against one enemy champion.
type Matchup struct {
	ChampionID int
	Games      int
	Wins       int
	GD10Sum    int
	GD10N      int
}

func (m Matchup) WinRate() float64 {
	if m.Games == 0 {
		return 0
	}
	return float64(m.Wins) / float64(m.Games)
}

// AvgGD10 is the average gold lead over the lane opponent at 10 minutes.
func (m Matchup) AvgGD10() (float64, bool) {
	if m.GD10N == 0 {
		return 0, false
	}
	return float64(m.GD10Sum) / float64(m.GD10N), true
}

// Matchups aggregates rows by opponent champion. With lane set only the lane
// opponent counts; otherwise every enemy champion in the match does. keep, if
// not nil, selects which games to include. The result is sorted by games.
func Matchups(rows []ChampMatchRow, keep func(gameID int64) bool, lane bool) []Matchup {
	acc := map[int]*Matchup{}
	add := func(champ int, r ChampMatchRow, gd bool) {
		if champ == 0 {
			return
		}
		m := acc[champ]
		if m == nil {
			m = &Matchup{ChampionID: champ}
			acc[champ] = m
		}
		m.Games++
		if r.Win {
			m.Wins++
		}
		if gd && r.HasGD10 {
			m.GD10Sum += r.GD10
			m.GD10N++
		}
	}
	for _, r := range rows {
		if keep != nil && !keep(r.GameID) {
			continue
		}
		if lane {
			add(r.LaneOpp, r, true)
			continue
		}
		for _, c := range r.Enemies {
			add(c, r, c == r.LaneOpp)
		}
	}
	out := make([]Matchup, 0, len(acc))
	for _, m := range acc {
		out = append(out, *m)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Games != out[j].Games {
			return out[i].Games > out[j].Games
		}
		if out[i].Wins != out[j].Wins {
			return out[i].Wins > out[j].Wins
		}
		return out[i].ChampionID < out[j].ChampionID
	})
	return out
}

// ItemStat summarises how often and when an item is bought on a champion.
type ItemStat struct {
	ItemID int
	Games  int     // matches in which it was bought
	Share  float64 // Games / matches with any purchase data
	AvgMin float64 // average minute of the first purchase; -1 when no match had times
	Wins   int     // wins among those matches
	Timed  int     // matches where the purchase time is known
}

// BuildStats aggregates item purchases, first purchase per match only. The
// result is sorted by how often the item is bought, then by when.
func BuildStats(rows []ChampMatchRow, keep func(gameID int64) bool) (stats []ItemStat, matches int) {
	acc := map[int]*ItemStat{}
	sums := map[int]float64{}
	for _, r := range rows {
		if keep != nil && !keep(r.GameID) {
			continue
		}
		if len(r.Items) == 0 {
			continue
		}
		matches++
		seen := map[int]bool{}
		for _, b := range r.Items {
			if seen[b.ItemID] || b.ItemID == 0 {
				continue
			}
			seen[b.ItemID] = true
			st := acc[b.ItemID]
			if st == nil {
				st = &ItemStat{ItemID: b.ItemID}
				acc[b.ItemID] = st
			}
			st.Games++
			if r.Win {
				st.Wins++
			}
			if b.TsMs >= 0 {
				st.Timed++
				sums[b.ItemID] += float64(b.TsMs) / 60000
			}
		}
	}
	for id, st := range acc {
		st.AvgMin = -1
		if st.Timed > 0 {
			st.AvgMin = sums[id] / float64(st.Timed)
		}
		st.Share = float64(st.Games) / float64(matches)
		stats = append(stats, *st)
	}
	sort.Slice(stats, func(i, j int) bool {
		if stats[i].Games != stats[j].Games {
			return stats[i].Games > stats[j].Games
		}
		return stats[i].AvgMin < stats[j].AvgMin
	})
	return stats, matches
}

// BuildOrder picks the items bought in at least minShare of matches and orders
// them by average first-purchase time: the typical build path.
func BuildOrder(stats []ItemStat, minShare float64, limit int) []ItemStat {
	var out []ItemStat
	for _, s := range stats {
		if s.Share >= minShare {
			out = append(out, s)
		}
	}
	if limit > 0 && len(out) > limit {
		out = out[:limit] // stats are sorted by popularity: keep the most bought
	}
	// untimed items (final builds only) keep their popularity order, after timed ones
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i].AvgMin, out[j].AvgMin
		if a < 0 || b < 0 {
			return a >= 0 && b < 0
		}
		return a < b
	})
	return out
}

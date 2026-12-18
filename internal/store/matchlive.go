package store

import (
	"encoding/json"
	"sort"
)

// The League client's match timeline only has champion kills, epic monster
// kills and building kills: no item purchases, no skill level-ups, no wards.
// For games lolstat watched live, purchases are rebuilt from the item lists
// recorded for all ten players every snapshot, and the user's skill order from
// the ability levels in their own snapshots. Events made this way are marked
// with LiveDerived on the view, and their times are accurate to the snapshot
// interval (5 s).

// mvLiveDerived adds ITEM_PURCHASED and SKILL_LEVEL_UP events from live data
// when the timeline has none.
func (s *Store) mvLiveDerived(v *MatchView) error {
	for _, e := range v.Events {
		if e.Type == "ITEM_PURCHASED" || e.Type == "SKILL_LEVEL_UP" {
			return nil // a timeline that has them (demo data, future sources) wins
		}
	}
	gameID := v.GameID
	if gameID == 0 {
		_ = s.db.QueryRow(`SELECT game_id FROM match WHERE match_id=?`, v.MatchID).Scan(&gameID)
	}
	var session int64
	if err := s.db.QueryRow(`SELECT id FROM live_sessions WHERE game_id=? ORDER BY id DESC LIMIT 1`, gameID).Scan(&session); err != nil {
		return nil //nolint:nilerr // not watched live
	}
	v.LiveSession = session

	// live slot -> participant id, matched by champion (unique within a game)
	slotPID := map[int]int{}
	rows, err := s.db.Query(`SELECT lp.slot, mp.participant_id FROM live_player lp
		JOIN names n ON n.kind = 'champion' AND n.name = lp.champion
		JOIN match_participant mp ON mp.match_id = ? AND mp.champion_id = n.id
		WHERE lp.session_id = ?`, v.MatchID, session)
	if err != nil {
		return err
	}
	for rows.Next() {
		var slot, pid int
		if err := rows.Scan(&slot, &pid); err != nil {
			rows.Close()
			return err
		}
		slotPID[slot] = pid
	}
	rows.Close()

	var derived []MVEvent
	// purchases: items that appear between one snapshot and the next
	rows, err = s.db.Query(`SELECT slot, game_time, COALESCE(items,'[]') FROM live_player_snapshot
		WHERE session_id = ? ORDER BY slot, game_time`, session)
	if err != nil {
		return err
	}
	prev := map[int]map[int]int{}
	for rows.Next() {
		var slot int
		var gt float64
		var raw string
		if err := rows.Scan(&slot, &gt, &raw); err != nil {
			rows.Close()
			return err
		}
		var items []int
		_ = json.Unmarshal([]byte(raw), &items)
		cur := map[int]int{}
		for _, it := range items {
			if it != 0 {
				cur[it]++
			}
		}
		pid, known := slotPID[slot]
		if p, seen := prev[slot]; seen && known {
			for it, n := range cur {
				for k := p[it]; k < n; k++ {
					derived = append(derived, MVEvent{Type: "ITEM_PURCHASED", TsMs: int64(gt * 1000), PID: pid, ItemID: it})
				}
			}
		} else if known { // first snapshot: the starting items
			for it, n := range cur {
				for k := 0; k < n; k++ {
					derived = append(derived, MVEvent{Type: "ITEM_PURCHASED", TsMs: int64(gt * 1000), PID: pid, ItemID: it})
				}
			}
		}
		prev[slot] = cur
	}
	rows.Close()

	// skill order: the user's ability levels between snapshots
	if v.SelfPID != 0 {
		rows, err = s.db.Query(`SELECT game_time, skills FROM snapshots WHERE session_id = ? AND skills IS NOT NULL ORDER BY game_time`, session)
		if err != nil {
			return err
		}
		var last [4]int
		for rows.Next() {
			var gt float64
			var raw string
			if err := rows.Scan(&gt, &raw); err != nil {
				rows.Close()
				return err
			}
			var lv [4]int
			if json.Unmarshal([]byte(raw), &lv) != nil {
				continue
			}
			for slot := 0; slot < 4; slot++ {
				for k := last[slot]; k < lv[slot]; k++ {
					derived = append(derived, MVEvent{Type: "SKILL_LEVEL_UP", TsMs: int64(gt * 1000), PID: v.SelfPID, SkillSlot: slot + 1, LevelUp: "NORMAL"})
				}
			}
			last = lv
		}
		rows.Close()
	}
	if len(derived) == 0 {
		return nil
	}
	v.LiveDerived = true
	v.Events = append(v.Events, derived...)
	sort.SliceStable(v.Events, func(i, j int) bool { return v.Events[i].TsMs < v.Events[j].TsMs })
	return nil
}

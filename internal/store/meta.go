package store

import (
	"encoding/json"
	"sort"
)

// The lobby meta: what every player in the user's recorded games picked,
// banned, built and won with. It is what stats sites show, computed from the
// lobbies the user actually plays in, so it grows with every game. Remakes
// are left out; ARAM and other modes without positions count only when the
// queue filter lets them in.

// MetaChamp is one champion across all recorded players.
type MetaChamp struct {
	ChampionID int
	Picks      int
	Wins       int
	Bans       int
	Positions  map[string]int // picks by position (TOP, JUNGLE, MIDDLE, BOTTOM, UTILITY)
}

// WinRate is wins over picks.
func (m MetaChamp) WinRate() float64 {
	if m.Picks == 0 {
		return 0
	}
	return float64(m.Wins) / float64(m.Picks)
}

// MainPosition is the position the champion is picked in most, "" if none.
func (m MetaChamp) MainPosition() string {
	best, n := "", 0
	for _, p := range []string{"TOP", "JUNGLE", "MIDDLE", "BOTTOM", "UTILITY"} {
		if m.Positions[p] > n {
			best, n = p, m.Positions[p]
		}
	}
	return best
}

// MetaFilter narrows the games the meta is built from.
type MetaFilter struct {
	Queues        []int // empty: every queue
	ExcludeQueues []int // leave these queues out
	ExcludeMe     bool  // leave the user's own games out
}

func (f MetaFilter) where(alias string) (string, []any) {
	w := " AND COALESCE(m.remake,0) = 0"
	var args []any
	w += f.queueSQL()
	if f.ExcludeMe {
		w += " AND " + alias + ".puuid NOT IN (SELECT puuid FROM account)"
	}
	return w, args
}

func (f MetaFilter) queueSQL() string {
	w := ""
	if len(f.Queues) > 0 {
		w += " AND m.queue_id IN (" + idList(f.Queues) + ")"
	}
	if len(f.ExcludeQueues) > 0 {
		w += " AND m.queue_id NOT IN (" + idList(f.ExcludeQueues) + ")"
	}
	return w
}

// LobbyMeta returns every champion seen in the recorded games, most picked
// first, and the number of matches it covers.
func (s *Store) LobbyMeta(f MetaFilter) ([]MetaChamp, int, error) {
	w, args := f.where("mp")
	var matches int
	mw := " WHERE COALESCE(m.remake,0) = 0" + f.queueSQL()
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM match m` + mw).Scan(&matches); err != nil {
		return nil, 0, err
	}
	rows, err := s.db.Query(`SELECT mp.champion_id, COALESCE(mp.position,''), COUNT(*), SUM(mp.win)
		FROM match_participant mp JOIN match m ON m.match_id = mp.match_id
		WHERE mp.champion_id > 0`+w+` GROUP BY 1, 2`, args...)
	if err != nil {
		return nil, 0, err
	}
	acc := map[int]*MetaChamp{}
	get := func(id int) *MetaChamp {
		c := acc[id]
		if c == nil {
			c = &MetaChamp{ChampionID: id, Positions: map[string]int{}}
			acc[id] = c
		}
		return c
	}
	for rows.Next() {
		var id, n, wins int
		var pos string
		if err := rows.Scan(&id, &pos, &n, &wins); err != nil {
			rows.Close()
			return nil, 0, err
		}
		c := get(id)
		c.Picks += n
		c.Wins += wins
		if pos != "" {
			c.Positions[pos] += n
		}
	}
	rows.Close()
	brows, err := s.db.Query(`SELECT b.champion_id, COUNT(*) FROM match_ban b JOIN match m ON m.match_id = b.match_id
		` + mw + ` AND b.champion_id > 0 GROUP BY 1`)
	if err != nil {
		return nil, 0, err
	}
	for brows.Next() {
		var id, n int
		if err := brows.Scan(&id, &n); err != nil {
			brows.Close()
			return nil, 0, err
		}
		get(id).Bans += n
	}
	brows.Close()
	out := make([]MetaChamp, 0, len(acc))
	for _, c := range acc {
		out = append(out, *c)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Picks != out[j].Picks {
			return out[i].Picks > out[j].Picks
		}
		return out[i].ChampionID < out[j].ChampionID
	})
	return out, matches, nil
}

// MetaCount is how often a choice (item, keystone, spell pair, opponent) was
// made and how often it won.
type MetaCount struct {
	ID    int // item, perk or champion id
	ID2   int // second spell for spell pairs
	Games int
	Wins  int
}

// WinRate is wins over games.
func (c MetaCount) WinRate() float64 {
	if c.Games == 0 {
		return 0
	}
	return float64(c.Wins) / float64(c.Games)
}

// MetaDetail is one champion as everyone in the recorded games played it.
type MetaDetail struct {
	ChampionID int
	Games      int
	Wins       int
	Players    int         // different players behind those games
	Items      []MetaCount // finished items kept by the end of the game (see keep)
	Keystones  []MetaCount
	Secondary  []MetaCount // secondary rune tree
	Spells     []MetaCount // summoner spell pairs, order ignored
	Matchups   []MetaCount // lane opponents: ID is their champion, Wins are this champion's
}

// ChampMeta collects builds, runes, spells and lane matchups of a champion.
// keepItem decides which items count as build items (nil keeps all but 0).
func (s *Store) ChampMeta(championID int, f MetaFilter, keepItem func(int) bool) (MetaDetail, error) {
	d := MetaDetail{ChampionID: championID}
	w, args := f.where("mp")
	rows, err := s.db.Query(`SELECT mp.win, COALESCE(mp.items,'[]'), COALESCE(mp.perks,'[]'), COALESCE(mp.perk_sub_style,0),
			COALESCE(mp.spell1_id,0), COALESCE(mp.spell2_id,0), COALESCE(mp.puuid,''), COALESCE(o.champion_id,0)
		FROM match_participant mp JOIN match m ON m.match_id = mp.match_id
		LEFT JOIN match_participant o ON o.match_id = mp.match_id AND o.team_id <> mp.team_id
			AND COALESCE(mp.position,'') <> '' AND o.position = mp.position
		WHERE mp.champion_id = ?`+w, append([]any{championID}, args...)...)
	if err != nil {
		return d, err
	}
	defer rows.Close()
	items, keys, subs, spells, opps := map[int]*MetaCount{}, map[int]*MetaCount{}, map[int]*MetaCount{}, map[[2]int]*MetaCount{}, map[int]*MetaCount{}
	add := func(m map[int]*MetaCount, id int, win bool) {
		if id == 0 {
			return
		}
		c := m[id]
		if c == nil {
			c = &MetaCount{ID: id}
			m[id] = c
		}
		c.Games++
		if win {
			c.Wins++
		}
	}
	players := map[string]bool{}
	for rows.Next() {
		var win, sub, s1, s2, opp int
		var rawItems, rawPerks, puuid string
		if err := rows.Scan(&win, &rawItems, &rawPerks, &sub, &s1, &s2, &puuid, &opp); err != nil {
			return d, err
		}
		won := win == 1
		d.Games++
		if won {
			d.Wins++
		}
		if puuid != "" {
			players[puuid] = true
		}
		var its, perks []int
		_ = json.Unmarshal([]byte(rawItems), &its)
		_ = json.Unmarshal([]byte(rawPerks), &perks)
		seen := map[int]bool{}
		for _, it := range its {
			if it != 0 && !seen[it] && (keepItem == nil || keepItem(it)) {
				seen[it] = true
				add(items, it, won)
			}
		}
		if len(perks) > 0 {
			add(keys, perks[0], won)
		}
		add(subs, sub, won)
		if s1 > s2 {
			s1, s2 = s2, s1
		}
		if s1 != 0 || s2 != 0 {
			k := [2]int{s1, s2}
			c := spells[k]
			if c == nil {
				c = &MetaCount{ID: s1, ID2: s2}
				spells[k] = c
			}
			c.Games++
			if won {
				c.Wins++
			}
		}
		add(opps, opp, won)
	}
	d.Players = len(players)
	list := func(m map[int]*MetaCount) []MetaCount {
		var out []MetaCount
		for _, c := range m {
			out = append(out, *c)
		}
		sortCounts(out)
		return out
	}
	d.Items, d.Keystones, d.Secondary, d.Matchups = list(items), list(keys), list(subs), list(opps)
	for _, c := range spells {
		d.Spells = append(d.Spells, *c)
	}
	sortCounts(d.Spells)
	return d, rows.Err()
}

func sortCounts(c []MetaCount) {
	sort.Slice(c, func(i, j int) bool {
		if c[i].Games != c[j].Games {
			return c[i].Games > c[j].Games
		}
		if c[i].Wins != c[j].Wins {
			return c[i].Wins > c[j].Wins
		}
		return c[i].ID < c[j].ID
	})
}

package store

import (
	"database/sql"
	"sort"
	"strings"
	"time"
)

// Player intelligence: everyone the user has shared a match with, built from
// the match ontology (match, match_participant, player_alias, account).
// Everything is read in a few flat queries and aggregated in Go, which keeps
// the SQL simple and is fast enough for tens of thousands of encounters.

// ChampCount is one champion a player used in the user's games.
type ChampCount struct {
	ChampionID int
	Name       string
	Games      int
	Wins       int // games the player won on it
	Kills      int
	Deaths     int
	Assists    int
}

// KDA is (kills+assists)/max(1,deaths).
func (c ChampCount) KDA() float64 { return kda(c.Kills, c.Deaths, c.Assists) }

// PlayerRow is one player in the index of everyone met.
type PlayerRow struct {
	PUUID        string
	Name         string // latest Riot ID, "" when unknown
	Games        int
	GamesWith    int
	WinsWith     int // games together that the user won
	GamesAgainst int
	WinsAgainst  int // games against them that the user won
	FirstMet     time.Time
	LastMet      time.Time
	Kills        int // their totals in the user's games
	Deaths       int
	Assists      int
	Champs       []ChampCount // most played first
	Position     string       // most played position in the user's games, "" if unknown
	InLastGame   bool         // played in the user's most recent match
	LastRelation string       // "ally" or "enemy" in the most recent shared match
}

// KDA is the player's KDA over every shared match.
func (p PlayerRow) KDA() float64 { return kda(p.Kills, p.Deaths, p.Assists) }

// LossesAgainst is how many times they beat the user.
func (p PlayerRow) LossesAgainst() int { return p.GamesAgainst - p.WinsAgainst }

// DayContacts counts the players met on one day, split into first meetings and repeats.
type DayContacts struct {
	Day       time.Time
	New       int
	Returning int
}

// PlayerIndex is the Players tab's data.
type PlayerIndex struct {
	Players     []PlayerRow // most met first
	Matches     int         // matches analysed
	Encounters  int         // player-match pairs
	LastMatchID string
	LastMatchAt time.Time
	Days        []DayContacts // oldest first, only days with matches
}

type encounterRow struct {
	puuid    string
	matchID  string
	at       int64
	queue    int
	ally     bool
	iWon     bool
	champ    int
	k, d, a  int
	theirWin bool
	pos      string
}

// PlayerIndex aggregates everyone met in the user's matches. keep, if not nil,
// selects matches by queue id.
func (s *Store) PlayerIndex(keep func(queueID int) bool) (PlayerIndex, error) {
	var idx PlayerIndex
	rows, err := s.db.Query(`SELECT other.puuid, me.match_id, COALESCE(m.created_at,0), COALESCE(m.queue_id,0),
			other.team_id = me.team_id, COALESCE(me.win,0), COALESCE(other.champion_id,0),
			COALESCE(other.kills,0), COALESCE(other.deaths,0), COALESCE(other.assists,0), COALESCE(other.win,0),
			` + laneSQL("other") + `, ` + roleSQL("other") + `
		FROM match_participant me
		JOIN account ac ON ac.puuid = me.puuid
		JOIN match m ON m.match_id = me.match_id
		JOIN match_participant other ON other.match_id = me.match_id AND other.participant_id <> me.participant_id
		WHERE other.puuid IS NOT NULL AND other.puuid <> '' AND other.puuid NOT IN (SELECT puuid FROM account)
			AND COALESCE(m.remake,0) = 0
		ORDER BY m.created_at, me.match_id`)
	if err != nil {
		return idx, err
	}
	var enc []encounterRow
	for rows.Next() {
		var e encounterRow
		var lane, role string
		if err := rows.Scan(&e.puuid, &e.matchID, &e.at, &e.queue, &e.ally, &e.iWon, &e.champ, &e.k, &e.d, &e.a, &e.theirWin, &lane, &role); err != nil {
			rows.Close()
			return idx, err
		}
		e.pos = Position(lane, role)
		enc = append(enc, e)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return idx, err
	}
	names, err := s.playerNames()
	if err != nil {
		return idx, err
	}
	champs, _ := s.Names("champion")

	// the most recent match, whatever the filter
	for _, e := range enc {
		if e.at >= idx.LastMatchAt.Unix() || idx.LastMatchID == "" {
			idx.LastMatchID, idx.LastMatchAt = e.matchID, time.Unix(e.at, 0)
		}
	}

	byID := map[string]*PlayerRow{}
	champIdx := map[string]map[int]*ChampCount{}
	posIdx := map[string]map[string]int{}
	matches := map[string]bool{}
	type dayKey struct{ y, m, d int }
	dayNew := map[dayKey]map[string]bool{}
	dayRet := map[dayKey]map[string]bool{}
	var dayOrder []dayKey
	for _, e := range enc {
		if keep != nil && !keep(e.queue) {
			continue
		}
		matches[e.matchID] = true
		idx.Encounters++
		p := byID[e.puuid]
		at := time.Unix(e.at, 0)
		isNew := p == nil
		if p == nil {
			p = &PlayerRow{PUUID: e.puuid, Name: names[e.puuid], FirstMet: at}
			byID[e.puuid] = p
			champIdx[e.puuid] = map[int]*ChampCount{}
			posIdx[e.puuid] = map[string]int{}
		}
		if e.pos != "" {
			posIdx[e.puuid][e.pos]++
		}
		p.Games++
		if e.ally {
			p.GamesWith++
			if e.iWon {
				p.WinsWith++
			}
		} else {
			p.GamesAgainst++
			if e.iWon {
				p.WinsAgainst++
			}
		}
		p.Kills += e.k
		p.Deaths += e.d
		p.Assists += e.a
		p.LastMet = at
		p.LastRelation = map[bool]string{true: "ally", false: "enemy"}[e.ally]
		if e.matchID == idx.LastMatchID {
			p.InLastGame = true
		}
		c := champIdx[e.puuid][e.champ]
		if c == nil {
			c = &ChampCount{ChampionID: e.champ, Name: champs[e.champ]}
			champIdx[e.puuid][e.champ] = c
		}
		c.Games++
		if e.theirWin {
			c.Wins++
		}
		c.Kills += e.k
		c.Deaths += e.d
		c.Assists += e.a

		lt := at.Local()
		dk := dayKey{lt.Year(), int(lt.Month()), lt.Day()}
		if dayNew[dk] == nil {
			dayNew[dk], dayRet[dk] = map[string]bool{}, map[string]bool{}
			dayOrder = append(dayOrder, dk)
		}
		if isNew || dayNew[dk][e.puuid] {
			dayNew[dk][e.puuid] = true
		} else {
			dayRet[dk][e.puuid] = true
		}
	}
	idx.Matches = len(matches)
	for _, dk := range dayOrder {
		idx.Days = append(idx.Days, DayContacts{Day: time.Date(dk.y, time.Month(dk.m), dk.d, 0, 0, 0, 0, time.Local),
			New: len(dayNew[dk]), Returning: len(dayRet[dk])})
	}
	for id, p := range byID {
		for _, c := range champIdx[id] {
			p.Champs = append(p.Champs, *c)
		}
		sortChamps(p.Champs)
		best := 0
		for pos, n := range posIdx[id] {
			if n > best || (n == best && pos < p.Position) {
				p.Position, best = pos, n
			}
		}
		idx.Players = append(idx.Players, *p)
	}
	sort.Slice(idx.Players, func(i, j int) bool {
		a, b := idx.Players[i], idx.Players[j]
		if a.Games != b.Games {
			return a.Games > b.Games
		}
		if !a.LastMet.Equal(b.LastMet) {
			return a.LastMet.After(b.LastMet)
		}
		return a.PUUID < b.PUUID
	})
	return idx, nil
}

func sortChamps(cs []ChampCount) {
	sort.Slice(cs, func(i, j int) bool {
		if cs[i].Games != cs[j].Games {
			return cs[i].Games > cs[j].Games
		}
		return cs[i].Name < cs[j].Name
	})
}

// playerNames maps every puuid to its latest Riot ID.
func (s *Store) playerNames() (map[string]string, error) {
	rows, err := s.db.Query(`SELECT puuid, riot_id FROM v_player_name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var id string
		var name sql.NullString
		if err := rows.Scan(&id, &name); err != nil {
			return nil, err
		}
		if name.String != "" {
			out[id] = name.String
		}
	}
	return out, rows.Err()
}

// ---- the dossier of one player ----

// Alias is one Riot ID a player used, with when it was seen.
type Alias struct {
	GameName, TagLine string
	FirstSeen         time.Time
	LastSeen          time.Time
}

// RiotID is "name#tag".
func (a Alias) RiotID() string {
	if a.TagLine == "" {
		return a.GameName
	}
	return a.GameName + "#" + a.TagLine
}

// Perf is one participant's line in a match.
type Perf struct {
	ChampionID int
	Champion   string
	Position   string // TOP, JGL, MID, BOT, SUP or ""
	Kills      int
	Deaths     int
	Assists    int
	Damage     int
	Gold       int
	CS         int
	Vision     int
	Level      int
}

// KDA is (kills+assists)/max(1,deaths).
func (p Perf) KDA() float64 { return kda(p.Kills, p.Deaths, p.Assists) }

// SharedMatch is one match the user played with or against the player.
type SharedMatch struct {
	MatchID  string
	GameID   int64
	At       time.Time
	QueueID  int
	Mode     string
	Duration time.Duration
	Ally     bool // on the user's team
	IWon     bool
	Their    Perf
	Mine     Perf
}

// PerfAvg averages a set of Perf lines.
type PerfAvg struct {
	Games                         int
	Kills, Deaths, Assists        float64
	Damage, Gold, CS, Vision, KDA float64
}

// CoPlayer is someone who repeatedly appeared in the same matches as the player.
type CoPlayer struct {
	PUUID    string
	Name     string
	Games    int // matches with both of them in it
	SameTeam int // of those, on the player's team
	Wins     int // same-team games they won together
}

// RoleCount is how often the player was in one position.
type RoleCount struct {
	Position string
	Games    int
}

// PlayerDossier is everything known about one player.
type PlayerDossier struct {
	PUUID       string
	Name        string
	Found       bool
	Platform    string
	ProfileIcon int
	FirstSeen   time.Time // first and last match they were seen in, from the player table
	LastSeen    time.Time
	Aliases     []Alias       // newest first
	Matches     []SharedMatch // newest first
	Champs      []ChampCount
	Roles       []RoleCount
	CoPlayers   []CoPlayer
	// Opposed compares the player with the user in matches on opposite teams;
	// Allied in matches on the same team.
	TheirOpposed, MineOpposed PerfAvg
	TheirAllied, MineAllied   PerfAvg
	// HistoryStart is the date of the user's first stored match, for timelines.
	HistoryStart time.Time
}

// Split counts games and the user's wins with and against the player.
func (d PlayerDossier) Split() (with, winsWith, against, winsAgainst int) {
	for _, m := range d.Matches {
		if m.Ally {
			with++
			if m.IWon {
				winsWith++
			}
		} else {
			against++
			if m.IWon {
				winsAgainst++
			}
		}
	}
	return
}

// PlayerDossier loads the dossier of one player.
func (s *Store) PlayerDossier(puuid string) (PlayerDossier, error) {
	d := PlayerDossier{PUUID: puuid}
	var first, last sql.NullInt64
	var platform sql.NullString
	var icon sql.NullInt64
	err := s.db.QueryRow(`SELECT platform, profile_icon, first_seen, last_seen FROM player WHERE puuid=?`, puuid).Scan(&platform, &icon, &first, &last)
	switch {
	case err == sql.ErrNoRows:
	case err != nil:
		return d, err
	default:
		d.Found = true
		d.Platform, d.ProfileIcon = platform.String, int(icon.Int64)
		d.FirstSeen, d.LastSeen = time.Unix(first.Int64, 0), time.Unix(last.Int64, 0)
	}
	var hs sql.NullInt64
	_ = s.db.QueryRow(`SELECT MIN(m.created_at) FROM match m JOIN match_participant mp ON mp.match_id = m.match_id
		WHERE mp.puuid IN (SELECT puuid FROM account)`).Scan(&hs)
	if hs.Valid {
		d.HistoryStart = time.Unix(hs.Int64, 0)
	}

	// aliases
	rows, err := s.db.Query(`SELECT COALESCE(game_name,''), COALESCE(tag_line,''), COALESCE(first_seen,0), COALESCE(last_seen,0)
		FROM player_alias WHERE puuid=? ORDER BY last_seen DESC, first_seen DESC`, puuid)
	if err != nil {
		return d, err
	}
	for rows.Next() {
		var a Alias
		var f, l int64
		if err := rows.Scan(&a.GameName, &a.TagLine, &f, &l); err != nil {
			rows.Close()
			return d, err
		}
		a.FirstSeen, a.LastSeen = time.Unix(f, 0), time.Unix(l, 0)
		d.Aliases = append(d.Aliases, a)
	}
	rows.Close()
	if len(d.Aliases) > 0 {
		d.Name = d.Aliases[0].RiotID()
	}

	champs, _ := s.Names("champion")
	if err := s.loadSharedMatches(&d, champs); err != nil {
		return d, err
	}
	if err := s.loadCoPlayers(&d); err != nil {
		return d, err
	}
	d.aggregate()
	return d, nil
}

var perfCols = `COALESCE(%[1]s.champion_id,0), ` + laneSQL("%[1]s") + `, ` + roleSQL("%[1]s") + `,
	COALESCE(%[1]s.kills,0), COALESCE(%[1]s.deaths,0), COALESCE(%[1]s.assists,0),
	COALESCE(%[1]s.dmg_to_champions,0), COALESCE(%[1]s.gold_earned,0),
	COALESCE(%[1]s.cs_minions,0) + COALESCE(%[1]s.cs_jungle,0), COALESCE(%[1]s.vision_score,0), COALESCE(%[1]s.champ_level,0)`

func perfSelect(alias string) string { return strings.ReplaceAll(perfCols, "%[1]s", alias) }

func (s *Store) loadSharedMatches(d *PlayerDossier, champs map[int]string) error {
	rows, err := s.db.Query(`SELECT m.match_id, COALESCE(m.game_id,0), COALESCE(m.created_at,0), COALESCE(m.queue_id,0),
			COALESCE(m.mode,''), COALESCE(m.duration_s,0), t.team_id = me.team_id, COALESCE(me.win,0),
			`+perfSelect("t")+`, `+perfSelect("me")+`
		FROM match_participant t
		JOIN match m ON m.match_id = t.match_id
		JOIN match_participant me ON me.match_id = t.match_id AND me.participant_id <> t.participant_id
			AND me.puuid IN (SELECT puuid FROM account)
		WHERE t.puuid = ? AND COALESCE(m.remake,0) = 0
		ORDER BY m.created_at DESC, m.match_id`, d.PUUID)
	if err != nil {
		return err
	}
	defer rows.Close()
	seen := map[string]bool{}
	for rows.Next() {
		var m SharedMatch
		var at, durS int64
		var tl, tr, ml, mr string
		t, me := &m.Their, &m.Mine
		if err := rows.Scan(&m.MatchID, &m.GameID, &at, &m.QueueID, &m.Mode, &durS, &m.Ally, &m.IWon,
			&t.ChampionID, &tl, &tr, &t.Kills, &t.Deaths, &t.Assists, &t.Damage, &t.Gold, &t.CS, &t.Vision, &t.Level,
			&me.ChampionID, &ml, &mr, &me.Kills, &me.Deaths, &me.Assists, &me.Damage, &me.Gold, &me.CS, &me.Vision, &me.Level); err != nil {
			return err
		}
		if seen[m.MatchID] { // two of the user's accounts in one match
			continue
		}
		seen[m.MatchID] = true
		m.At, m.Duration = time.Unix(at, 0), time.Duration(durS)*time.Second
		t.Position, me.Position = Position(tl, tr), Position(ml, mr)
		t.Champion, me.Champion = champs[t.ChampionID], champs[me.ChampionID]
		d.Matches = append(d.Matches, m)
	}
	return rows.Err()
}

func (s *Store) loadCoPlayers(d *PlayerDossier) error {
	rows, err := s.db.Query(`SELECT o.puuid, COUNT(*), SUM(o.team_id = t.team_id), SUM(o.team_id = t.team_id AND COALESCE(t.win,0))
		FROM match_participant t
		JOIN match_participant o ON o.match_id = t.match_id AND o.participant_id <> t.participant_id
		WHERE t.puuid = ? AND o.puuid IS NOT NULL AND o.puuid <> '' AND o.puuid NOT IN (SELECT puuid FROM account)
			AND t.match_id IN (SELECT match_id FROM match_participant WHERE puuid IN (SELECT puuid FROM account))
		GROUP BY o.puuid HAVING COUNT(*) >= 2
		ORDER BY SUM(o.team_id = t.team_id) DESC, COUNT(*) DESC, o.puuid LIMIT 30`, d.PUUID)
	if err != nil {
		return err
	}
	var out []CoPlayer
	for rows.Next() {
		var c CoPlayer
		if err := rows.Scan(&c.PUUID, &c.Games, &c.SameTeam, &c.Wins); err != nil {
			rows.Close()
			return err
		}
		out = append(out, c)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	if len(out) > 0 {
		names, err := s.playerNames()
		if err != nil {
			return err
		}
		for i := range out {
			out[i].Name = names[out[i].PUUID]
		}
	}
	d.CoPlayers = out
	return nil
}

func (d *PlayerDossier) aggregate() {
	champ := map[int]*ChampCount{}
	role := map[string]int{}
	var tO, mO, tA, mA []Perf
	for _, m := range d.Matches {
		c := champ[m.Their.ChampionID]
		if c == nil {
			c = &ChampCount{ChampionID: m.Their.ChampionID, Name: m.Their.Champion}
			champ[m.Their.ChampionID] = c
		}
		c.Games++
		if m.Ally == m.IWon { // they won
			c.Wins++
		}
		c.Kills += m.Their.Kills
		c.Deaths += m.Their.Deaths
		c.Assists += m.Their.Assists
		if m.Their.Position != "" {
			role[m.Their.Position]++
		}
		if m.Ally {
			tA, mA = append(tA, m.Their), append(mA, m.Mine)
		} else {
			tO, mO = append(tO, m.Their), append(mO, m.Mine)
		}
	}
	for _, c := range champ {
		d.Champs = append(d.Champs, *c)
	}
	sortChamps(d.Champs)
	for p, n := range role {
		d.Roles = append(d.Roles, RoleCount{Position: p, Games: n})
	}
	sort.Slice(d.Roles, func(i, j int) bool {
		if d.Roles[i].Games != d.Roles[j].Games {
			return d.Roles[i].Games > d.Roles[j].Games
		}
		return d.Roles[i].Position < d.Roles[j].Position
	})
	d.TheirOpposed, d.MineOpposed = Average(tO), Average(mO)
	d.TheirAllied, d.MineAllied = Average(tA), Average(mA)
}

// Average averages Perf lines; KDA is computed from the summed totals.
func Average(ps []Perf) PerfAvg {
	a := PerfAvg{Games: len(ps)}
	if len(ps) == 0 {
		return a
	}
	var k, d, as int
	for _, p := range ps {
		k += p.Kills
		d += p.Deaths
		as += p.Assists
		a.Damage += float64(p.Damage)
		a.Gold += float64(p.Gold)
		a.CS += float64(p.CS)
		a.Vision += float64(p.Vision)
	}
	n := float64(len(ps))
	a.Kills, a.Deaths, a.Assists = float64(k)/n, float64(d)/n, float64(as)/n
	a.Damage /= n
	a.Gold /= n
	a.CS /= n
	a.Vision /= n
	a.KDA = kda(k, d, as)
	return a
}

// Position turns the match API's lane and role into TOP, JGL, MID, BOT or SUP.
func Position(lane, role string) string {
	switch strings.ToUpper(lane) {
	case "TOP":
		return "TOP"
	case "JUNGLE":
		return "JGL"
	case "MIDDLE", "MID":
		return "MID"
	case "BOTTOM", "BOT":
		if strings.Contains(strings.ToUpper(role), "SUPPORT") {
			return "SUP"
		}
		return "BOT"
	case "UTILITY", "SUPPORT":
		return "SUP"
	}
	return ""
}

func kda(k, d, a int) float64 { return float64(k+a) / float64(max(1, d)) }

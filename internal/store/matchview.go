package store

import (
	"database/sql"
	"encoding/json"
	"sort"
	"strings"
	"time"

	"github.com/RiadZX/lolstat/internal/model"
)

// MatchView is everything the match detail screen shows about one game, read
// in one go. Found is false when the game has no full match record yet; Game
// is then the summary from the games table, if there is one.
type MatchView struct {
	Found     bool
	MatchID   string
	GameID    int64
	Platform  string
	QueueID   int
	MapID     int
	Mode      string
	Version   string
	Patch     string
	CreatedAt time.Time
	Duration  time.Duration

	Game *model.Game // the user's games-table row, when one exists

	Teams   []MVTeam
	Bans    []MVBan
	Players []MVPlayer // ordered by participant id
	SelfPID int        // participant id of the user's own account, 0 if none

	Frames []MVFrame // ordered by minute, then participant
	Events []MVEvent // ordered by time

	// LiveSession is the live session that watched this game (0 if none).
	// LiveDerived is set when item and skill events were rebuilt from it,
	// because the client's timeline has none.
	LiveSession int64
	LiveDerived bool

	// Names maps kind (champion, item, spell, perk, perkstyle, queue, map) to id → name.
	Names map[string]map[int]string
}

// MVTeam is one side's result and objectives.
type MVTeam struct {
	TeamID                                                                     int
	Win, FirstBlood, FirstTower, FirstBaron, FirstDragon, FirstInhib, FirstHer bool
	Towers, Inhibitors, Barons, Dragons, Heralds, Hordes                       int
}

// MVBan is one banned champion.
type MVBan struct{ TeamID, PickTurn, ChampionID int }

// MVPlayer is one participant with every stored stat.
type MVPlayer struct {
	ParticipantID, TeamID, ChampionID int
	PUUID, RiotID, Lane, Role         string
	Spell1, Spell2                    int
	Win, Self                         bool

	Kills, Deaths, Assists, Level                          int
	CSMinions, CSJungle, GoldEarned, GoldSpent             int
	DmgChampions, DmgTotal, DmgTaken, DmgMitigated, Heal   int
	CCTime, Vision, WardsPlaced, WardsKilled, ControlWards int
	LargestMultiKill, LargestSpree                         int
	Doubles, Triples, Quadras, Pentas                      int
	FirstBlood                                             bool
	TurretKills, InhibitorKills                            int

	Items                 []int
	PerkPrimary, PerkSub  int
	Perks                 []int
	Extra                 map[string]float64 // every numeric field of the raw stats object
	OtherGames            int                // other matches the user shared with this player
	GamesWith, WinsWith   int                // ... on the same team, and how many the user won
	GamesVs, WinsVs       int                // ... on the other team
	LastMet               time.Time          // most recent other shared match
	MetBefore             int                // shared matches that started before this one
	ExtraKeys             []string           // sorted keys of Extra
	CS                    int                // minions + jungle
	TeamKills, TeamDamage int                // filled by the loader for share calculations
	TeamGold              int
}

// MVFrame is one participant's state at one minute.
type MVFrame struct {
	Minute, ParticipantID, Level, XP, CurrentGold, TotalGold, CSMinions, CSJungle, X, Y int
}

// MVEvent is one timeline event with the useful parts of its JSON pulled out.
type MVEvent struct {
	Seq       int
	TsMs      int64
	Type      string
	PID       int // participantId / creatorId
	KillerID  int
	VictimID  int
	TeamID    int
	ItemID    int
	SkillSlot int
	X, Y      int
	Assists   []int
	Monster   string // monsterType
	MonsterSu string // monsterSubType
	Building  string // buildingType
	Tower     string // towerType
	Lane      string // laneType
	KillerTm  int    // killerTeamId
	Bounty    int
	BeforeID  int // ITEM_UNDO
	AfterID   int // ITEM_UNDO
	WardType  string
	LevelUp   string // levelUpType
}

// LoadMatchView reads one match by match id or, when matchID is empty, by game id.
func (s *Store) LoadMatchView(matchID string, gameID int64) (MatchView, error) {
	var v MatchView
	if matchID == "" && gameID != 0 {
		matchID = s.MatchIDForGame(gameID)
	}
	v.MatchID, v.GameID = matchID, gameID
	v.Names = map[string]map[int]string{}
	for _, k := range []string{"champion", "item", "spell", "perk", "perkstyle", "queue", "map"} {
		n, _ := s.Names(k)
		if n == nil {
			n = map[int]string{}
		}
		v.Names[k] = n
	}

	if matchID != "" {
		var created, dur int64
		err := s.db.QueryRow(`SELECT match_id, game_id, COALESCE(platform,''), COALESCE(queue_id,0), COALESCE(map_id,0),
			COALESCE(mode,''), COALESCE(version,''), COALESCE(patch,''), COALESCE(created_at,0), COALESCE(duration_s,0)
			FROM match WHERE match_id=?`, matchID).Scan(&v.MatchID, &v.GameID, &v.Platform, &v.QueueID, &v.MapID,
			&v.Mode, &v.Version, &v.Patch, &created, &dur)
		switch {
		case err == sql.ErrNoRows:
		case err != nil:
			return v, err
		default:
			v.Found = true
			v.CreatedAt = time.Unix(created, 0)
			v.Duration = time.Duration(dur) * time.Second
		}
	}
	if v.GameID != 0 {
		if g, ok := s.gameByID(v.GameID); ok {
			v.Game = &g
			if !v.Found {
				v.QueueID, v.Mode, v.CreatedAt, v.Duration = g.QueueID, g.Mode, g.CreatedAt, g.Duration
			}
		}
	}
	if !v.Found {
		return v, nil
	}
	if err := s.mvTeams(&v); err != nil {
		return v, err
	}
	if err := s.mvPlayers(&v); err != nil {
		return v, err
	}
	if err := s.mvFrames(&v); err != nil {
		return v, err
	}
	if err := s.mvEvents(&v); err != nil {
		return v, err
	}
	if err := s.mvLiveDerived(&v); err != nil {
		return v, err
	}
	return v, nil
}

func (s *Store) gameByID(id int64) (model.Game, bool) {
	var g model.Game
	var created, dur int64
	var win int
	var items string
	var remake int
	err := s.db.QueryRow(`SELECT game_id, created_at, duration, queue_id, COALESCE(mode,''), champion_id, COALESCE(champion,''), win,
		kills, deaths, assists, cs, gold, damage, damage_taken, vision, level, `+gamesCols+`, COALESCE(items,'[]'),
		multikill, spell1, spell2 FROM games WHERE game_id=?`, id).Scan(&g.GameID, &created, &dur, &g.QueueID, &g.Mode,
		&g.ChampionID, &g.Champion, &win, &g.Kills, &g.Deaths, &g.Assists, &g.CS, &g.Gold, &g.Damage, &g.DamageTaken,
		&g.Vision, &g.Level, &g.Lane, &g.Role, &remake, &items, &g.MultiKill, &g.Spell1, &g.Spell2)
	g.Remake = remake == 1
	if err != nil {
		return g, false
	}
	g.CreatedAt = time.Unix(created, 0)
	g.Duration = time.Duration(dur) * time.Second
	g.Win = win == 1
	_ = json.Unmarshal([]byte(items), &g.Items)
	return g, true
}

func (s *Store) mvTeams(v *MatchView) error {
	rows, err := s.db.Query(`SELECT team_id, win, first_blood, first_tower, first_baron, first_dragon, first_inhibitor, first_herald,
		tower_kills, inhibitor_kills, baron_kills, dragon_kills, herald_kills, horde_kills FROM match_team WHERE match_id=? ORDER BY team_id`, v.MatchID)
	if err != nil {
		return err
	}
	for rows.Next() {
		var t MVTeam
		var win, fb, ft, fbar, fd, fi, fh sql.NullInt64
		var tw, in, ba, dr, he, ho sql.NullInt64
		if err := rows.Scan(&t.TeamID, &win, &fb, &ft, &fbar, &fd, &fi, &fh, &tw, &in, &ba, &dr, &he, &ho); err != nil {
			rows.Close()
			return err
		}
		t.Win, t.FirstBlood, t.FirstTower, t.FirstBaron = win.Int64 == 1, fb.Int64 == 1, ft.Int64 == 1, fbar.Int64 == 1
		t.FirstDragon, t.FirstInhib, t.FirstHer = fd.Int64 == 1, fi.Int64 == 1, fh.Int64 == 1
		t.Towers, t.Inhibitors, t.Barons, t.Dragons = int(tw.Int64), int(in.Int64), int(ba.Int64), int(dr.Int64)
		t.Heralds, t.Hordes = int(he.Int64), int(ho.Int64)
		v.Teams = append(v.Teams, t)
	}
	rows.Close()
	rows, err = s.db.Query(`SELECT team_id, pick_turn, champion_id FROM match_ban WHERE match_id=? ORDER BY team_id, pick_turn`, v.MatchID)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var b MVBan
		if err := rows.Scan(&b.TeamID, &b.PickTurn, &b.ChampionID); err != nil {
			return err
		}
		v.Bans = append(v.Bans, b)
	}
	return rows.Err()
}

func (s *Store) mvPlayers(v *MatchView) error {
	rows, err := s.db.Query(`SELECT mp.participant_id, COALESCE(mp.puuid,''), mp.team_id, mp.champion_id, `+laneSQL("mp")+`, `+roleSQL("mp")+`,
		COALESCE(mp.spell1_id,0), COALESCE(mp.spell2_id,0), COALESCE(mp.win,0),
		COALESCE(mp.kills,0), COALESCE(mp.deaths,0), COALESCE(mp.assists,0), COALESCE(mp.champ_level,0),
		COALESCE(mp.cs_minions,0), COALESCE(mp.cs_jungle,0), COALESCE(mp.gold_earned,0), COALESCE(mp.gold_spent,0),
		COALESCE(mp.dmg_to_champions,0), COALESCE(mp.dmg_total,0), COALESCE(mp.dmg_taken,0), COALESCE(mp.dmg_mitigated,0), COALESCE(mp.heal_total,0),
		COALESCE(mp.cc_time,0), COALESCE(mp.vision_score,0), COALESCE(mp.wards_placed,0), COALESCE(mp.wards_killed,0), COALESCE(mp.control_wards,0),
		COALESCE(mp.largest_multikill,0), COALESCE(mp.largest_spree,0), COALESCE(mp.double_kills,0), COALESCE(mp.triple_kills,0),
		COALESCE(mp.quadra_kills,0), COALESCE(mp.penta_kills,0), COALESCE(mp.first_blood_kill,0), COALESCE(mp.turret_kills,0), COALESCE(mp.inhibitor_kills,0),
		COALESCE(mp.items,'[]'), COALESCE(mp.perk_primary_style,0), COALESCE(mp.perk_sub_style,0), COALESCE(mp.perks,'[]'), COALESCE(mp.stats,'{}'),
		COALESCE(n.riot_id,''), (SELECT COUNT(*) FROM account a WHERE a.puuid = mp.puuid)
		FROM match_participant mp LEFT JOIN v_player_name n ON n.puuid = mp.puuid
		WHERE mp.match_id=? ORDER BY mp.participant_id`, v.MatchID)
	if err != nil {
		return err
	}
	for rows.Next() {
		var p MVPlayer
		var win, fb, self int
		var items, perks, stats string
		if err := rows.Scan(&p.ParticipantID, &p.PUUID, &p.TeamID, &p.ChampionID, &p.Lane, &p.Role, &p.Spell1, &p.Spell2, &win,
			&p.Kills, &p.Deaths, &p.Assists, &p.Level, &p.CSMinions, &p.CSJungle, &p.GoldEarned, &p.GoldSpent,
			&p.DmgChampions, &p.DmgTotal, &p.DmgTaken, &p.DmgMitigated, &p.Heal, &p.CCTime, &p.Vision, &p.WardsPlaced,
			&p.WardsKilled, &p.ControlWards, &p.LargestMultiKill, &p.LargestSpree, &p.Doubles, &p.Triples, &p.Quadras,
			&p.Pentas, &fb, &p.TurretKills, &p.InhibitorKills, &items, &p.PerkPrimary, &p.PerkSub, &perks, &stats,
			&p.RiotID, &self); err != nil {
			rows.Close()
			return err
		}
		p.Win, p.FirstBlood, p.Self = win == 1, fb == 1, self > 0
		p.CS = p.CSMinions + p.CSJungle
		_ = json.Unmarshal([]byte(items), &p.Items)
		_ = json.Unmarshal([]byte(perks), &p.Perks)
		var raw map[string]any
		_ = json.Unmarshal([]byte(stats), &raw)
		p.Extra = map[string]float64{}
		for k, x := range raw {
			switch n := x.(type) {
			case float64:
				p.Extra[k] = n
			case bool:
				if n {
					p.Extra[k] = 1
				} else {
					p.Extra[k] = 0
				}
			}
		}
		for k := range p.Extra {
			p.ExtraKeys = append(p.ExtraKeys, k)
		}
		sort.Strings(p.ExtraKeys)
		if p.Self && v.SelfPID == 0 {
			v.SelfPID = p.ParticipantID
		}
		v.Players = append(v.Players, p)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}

	// team totals for share calculations
	for i := range v.Players {
		for _, q := range v.Players {
			if q.TeamID == v.Players[i].TeamID {
				v.Players[i].TeamKills += q.Kills
				v.Players[i].TeamDamage += q.DmgChampions
				v.Players[i].TeamGold += q.GoldEarned
			}
		}
	}

	// history with every other player, excluding this match
	var ids []string
	var args []any
	for _, p := range v.Players {
		if p.PUUID != "" && !p.Self {
			ids = append(ids, "?")
			args = append(args, p.PUUID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	created := v.CreatedAt.Unix()
	q := `SELECT puuid, COUNT(*), SUM(relation='ally'), SUM(relation='ally' AND i_won), SUM(relation='enemy'), SUM(relation='enemy' AND i_won),
		MAX(created_at), SUM(created_at < ?) FROM v_encounter WHERE match_id <> ? AND puuid IN (` + strings.Join(ids, ",") + `) GROUP BY puuid`
	rows, err = s.db.Query(q, append([]any{created, v.MatchID}, args...)...)
	if err != nil {
		return err
	}
	defer rows.Close()
	byPUUID := map[string]int{}
	for i, p := range v.Players {
		byPUUID[p.PUUID] = i
	}
	for rows.Next() {
		var puuid string
		var n, gw, ww, gv, wv, before int
		var last int64
		if err := rows.Scan(&puuid, &n, &gw, &ww, &gv, &wv, &last, &before); err != nil {
			return err
		}
		if i, ok := byPUUID[puuid]; ok {
			p := &v.Players[i]
			p.OtherGames, p.GamesWith, p.WinsWith, p.GamesVs, p.WinsVs = n, gw, ww, gv, wv
			p.LastMet, p.MetBefore = time.Unix(last, 0), before
		}
	}
	return rows.Err()
}

func (s *Store) mvFrames(v *MatchView) error {
	rows, err := s.db.Query(`SELECT minute, participant_id, COALESCE(level,0), COALESCE(xp,0), COALESCE(current_gold,0), COALESCE(total_gold,0),
		COALESCE(cs_minions,0), COALESCE(cs_jungle,0), COALESCE(x,0), COALESCE(y,0)
		FROM timeline_frame WHERE match_id=? ORDER BY minute, participant_id`, v.MatchID)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var f MVFrame
		if err := rows.Scan(&f.Minute, &f.ParticipantID, &f.Level, &f.XP, &f.CurrentGold, &f.TotalGold, &f.CSMinions, &f.CSJungle, &f.X, &f.Y); err != nil {
			return err
		}
		v.Frames = append(v.Frames, f)
	}
	return rows.Err()
}

func (s *Store) mvEvents(v *MatchView) error {
	rows, err := s.db.Query(`SELECT seq, COALESCE(ts_ms,0), COALESCE(type,''), COALESCE(participant_id,0), COALESCE(killer_id,0),
		COALESCE(victim_id,0), COALESCE(team_id,0), COALESCE(item_id,0), COALESCE(skill_slot,0), COALESCE(x,0), COALESCE(y,0), COALESCE(detail,'{}')
		FROM timeline_event WHERE match_id=? AND type NOT IN ('WARD_KILL') ORDER BY ts_ms, seq`, v.MatchID)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var e MVEvent
		var detail string
		if err := rows.Scan(&e.Seq, &e.TsMs, &e.Type, &e.PID, &e.KillerID, &e.VictimID, &e.TeamID, &e.ItemID, &e.SkillSlot, &e.X, &e.Y, &detail); err != nil {
			return err
		}
		var d struct {
			Assists   []int  `json:"assistingParticipantIds"`
			Monster   string `json:"monsterType"`
			MonsterSu string `json:"monsterSubType"`
			Building  string `json:"buildingType"`
			Tower     string `json:"towerType"`
			Lane      string `json:"laneType"`
			KillerTm  int    `json:"killerTeamId"`
			Bounty    int    `json:"bounty"`
			BeforeID  int    `json:"beforeId"`
			AfterID   int    `json:"afterId"`
			WardType  string `json:"wardType"`
			LevelUp   string `json:"levelUpType"`
		}
		_ = json.Unmarshal([]byte(detail), &d)
		e.Assists, e.Monster, e.MonsterSu, e.Building, e.Tower, e.Lane = d.Assists, d.Monster, d.MonsterSu, d.Building, d.Tower, d.Lane
		e.KillerTm, e.Bounty, e.BeforeID, e.AfterID, e.WardType, e.LevelUp = d.KillerTm, d.Bounty, d.BeforeID, d.AfterID, d.WardType, d.LevelUp
		v.Events = append(v.Events, e)
	}
	return rows.Err()
}

// Player returns the participant with the given id, or nil.
func (v *MatchView) Player(pid int) *MVPlayer {
	for i := range v.Players {
		if v.Players[i].ParticipantID == pid {
			return &v.Players[i]
		}
	}
	return nil
}

// Team returns the team record, or a zero one.
func (v *MatchView) Team(id int) MVTeam {
	for _, t := range v.Teams {
		if t.TeamID == id {
			return t
		}
	}
	return MVTeam{TeamID: id}
}

// Minutes is the number of timeline frames (0 when there is no timeline).
func (v *MatchView) Minutes() int {
	if len(v.Frames) == 0 {
		return 0
	}
	return v.Frames[len(v.Frames)-1].Minute + 1
}

// Frame returns one participant's frame at a minute, or a zero frame.
func (v *MatchView) Frame(minute, pid int) MVFrame {
	// frames are sorted by minute then participant: binary search the minute
	i := sort.Search(len(v.Frames), func(i int) bool {
		f := v.Frames[i]
		return f.Minute > minute || (f.Minute == minute && f.ParticipantID >= pid)
	})
	if i < len(v.Frames) && v.Frames[i].Minute == minute && v.Frames[i].ParticipantID == pid {
		return v.Frames[i]
	}
	return MVFrame{Minute: minute, ParticipantID: pid}
}

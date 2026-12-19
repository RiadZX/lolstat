package model

import "time"

// The types below describe whole matches, not just the user's side of them.
// They are filled from raw client documents (see internal/ingest) and stored as
// normalized tables (see docs/DATA.md).

// Player is anyone seen in a match. PUUID is Riot's permanent account id;
// names can change, so every name ever seen is kept as an alias.
type Player struct {
	PUUID       string
	GameName    string
	TagLine     string
	Platform    string
	SummonerID  string
	ProfileIcon int
}

// Match is a full game with both teams.
type Match struct {
	MatchID      string // PLATFORM_gameId, the same form Riot's match-v5 API uses
	GameID       int64
	Platform     string
	QueueID      int
	MapID        int
	SeasonID     int
	Mode         string
	Type         string
	Version      string // full game version, e.g. 16.24.712.4512
	Patch        string // major.minor, e.g. 16.24
	CreatedAt    time.Time
	Duration     time.Duration
	Remake       bool // ended by a remake vote (early surrender)
	Teams        []MatchTeam
	Bans         []MatchBan
	Participants []Participant
}

type MatchTeam struct {
	TeamID                                                                       int // 100 blue, 200 red
	Win                                                                          bool
	FirstBlood, FirstTower, FirstBaron, FirstDragon, FirstInhibitor, FirstHerald bool
	Towers, Inhibitors, Barons, Dragons, Heralds, Hordes                         int
}

type MatchBan struct {
	TeamID     int
	PickTurn   int
	ChampionID int
}

// Participant is one of the (usually) ten players in a match.
type Participant struct {
	ParticipantID int
	TeamID        int
	ChampionID    int
	Spell1        int
	Spell2        int
	Lane          string // the client's lane guess, as recorded
	Role          string // the client's role guess, as recorded
	Position      string // inferred: TOP, JUNGLE, MIDDLE, BOTTOM or UTILITY ("" when unknown)
	Player        Player
	Win           bool
	Stats         ParticipantStats
	Items         []int
	PerkPrimary   int
	PerkSub       int
	Perks         []int
	RawStats      string // the complete stats object as JSON, for fields not broken out
}

type ParticipantStats struct {
	Kills, Deaths, Assists, Level     int
	CSMinions, CSJungle               int
	GoldEarned, GoldSpent             int
	DmgChampions, DmgTotal, DmgTaken  int
	DmgMitigated, Heal                int
	CCTime                            int
	Vision, WardsPlaced, WardsKilled  int
	ControlWards                      int
	LargestMultiKill, LargestSpree    int
	Doubles, Triples, Quadras, Pentas int
	TurretKills, InhibitorKills       int
	FirstBlood                        bool
}

// TimelineFrame is one participant's state at one minute.
type TimelineFrame struct {
	Minute        int
	TsMs          int64
	ParticipantID int
	Level         int
	XP            int
	CurrentGold   int
	TotalGold     int
	CSMinions     int
	CSJungle      int
	X, Y          int
}

// TimelineEvent is one event from the match timeline: kills, item buys,
// skill level-ups, wards, buildings, monsters. Detail keeps the full event JSON.
type TimelineEvent struct {
	Seq           int
	TsMs          int64
	Type          string
	ParticipantID int
	KillerID      int
	VictimID      int
	TeamID        int
	ItemID        int
	SkillSlot     int
	X, Y          int
	Detail        string
}

// ChampSelect is the final state of champion select as the client showed it.
// Names the client hides (enemies, ranked teammates) are never revealed.
type ChampSelect struct {
	GameID     int64
	QueueID    int
	MyCell     int
	Phase      string // timer phase: PLANNING, BAN_PICK, FINALIZATION, GAME_STARTING
	TimeLeftMs int64  // time left in the phase
	Actions    []ChampSelectAction
	Members    []ChampSelectMember
}

// Me returns the user's own member entry, if present.
func (c ChampSelect) Me() (ChampSelectMember, bool) {
	for _, m := range c.Members {
		if m.Team == 1 && m.CellID == c.MyCell {
			return m, true
		}
	}
	return ChampSelectMember{}, false
}

// Champion is the member's locked champion, else the one they are hovering.
func (m ChampSelectMember) Champion() (id int, locked bool) {
	if m.ChampionID != 0 {
		return m.ChampionID, true
	}
	return m.Intent, false
}

// Bans lists the completed bans of both teams.
func (c ChampSelect) Bans() (mine, theirs []int) {
	for _, a := range c.Actions {
		if a.Type == "ban" && a.Completed && a.ChampionID != 0 {
			if a.Ally {
				mine = append(mine, a.ChampionID)
			} else {
				theirs = append(theirs, a.ChampionID)
			}
		}
	}
	return mine, theirs
}

type ChampSelectAction struct {
	ActionID   int
	Turn       int
	ActorCell  int
	Type       string // ban or pick
	ChampionID int
	Ally       bool
	Completed  bool
	InProgress bool // the action's turn is now
}

type ChampSelectMember struct {
	CellID     int
	Team       int // 1 my team, 2 enemy team
	ChampionID int
	Spell1     int
	Spell2     int
	Position   string
	PUUID      string // empty when the client hides it
	Intent     int    // champion being hovered (championPickIntent), 0 if none
}

// LivePlayer is one player as the live game API describes them.
type LivePlayer struct {
	Slot          int
	RiotID        string
	Champion      string
	Team          string
	Position      string
	IsBot         bool
	SkinID        int
	Spell1        string
	Spell2        string
	Keystone      int
	PrimaryTree   int
	SecondaryTree int
}

// LivePlayerSnapshot is one player's state at one moment of a live game.
type LivePlayerSnapshot struct {
	Slot      int
	GameTime  float64
	Level     int
	Kills     int
	Deaths    int
	Assists   int
	CS        int
	WardScore float64
	ItemGold  int
	Items     []int
	IsDead    bool
	Respawn   float64
}

// Encounter summarises everything known about one other player.
type Encounter struct {
	PUUID        string
	Name         string
	GamesWith    int
	WinsWith     int
	GamesAgainst int
	WinsAgainst  int // games against them that the user won
	FirstMet     time.Time
	LastMet      time.Time
}

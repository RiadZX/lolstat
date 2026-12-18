// Package model holds the plain data types shared by every other package.
// It has no dependencies, so sources, storage, analytics and the UI can all
// talk about the same things without importing each other.
package model

import (
	"strconv"
	"time"
)

// Game is one finished match from the player's point of view.
type Game struct {
	Remake      bool // ended in an early surrender (remake vote); left out of all stats
	GameID      int64
	CreatedAt   time.Time
	Duration    time.Duration
	QueueID     int
	Mode        string
	ChampionID  int
	Champion    string
	Win         bool
	Kills       int
	Deaths      int
	Assists     int
	CS          int
	Gold        int
	Damage      int
	DamageTaken int
	Vision      int
	Level       int
	Lane        string
	Role        string
	Items       []int
	MultiKill   int
	Spell1      int
	Spell2      int
}

// Minutes is the game length in minutes, never zero, so per-minute stats are safe.
func (g Game) Minutes() float64 {
	m := g.Duration.Minutes()
	if m < 1 {
		return 1
	}
	return m
}

// KDA is (kills+assists)/deaths, treating zero deaths as one.
func (g Game) KDA() float64 {
	d := g.Deaths
	if d == 0 {
		d = 1
	}
	return float64(g.Kills+g.Assists) / float64(d)
}

func (g Game) CSPerMin() float64   { return float64(g.CS) / g.Minutes() }
func (g Game) GoldPerMin() float64 { return float64(g.Gold) / g.Minutes() }
func (g Game) DmgPerMin() float64  { return float64(g.Damage) / g.Minutes() }

// Snapshot is the player's state at one moment of a live game.
type Snapshot struct {
	SessionID     int64
	GameTime      float64
	Gold          float64
	CS            int
	Level         int
	Kills         int
	Deaths        int
	Assists       int
	TeamItemGold  int
	EnemyItemGold int
	Skills        [4]int // Q, W, E, R levels; all zero in snapshots recorded before they were tracked
}

// LiveSession is one live game as watched by the collector.
type LiveSession struct {
	ID           int64
	StartedAt    time.Time
	Mode         string
	Champion     string
	GameID       int64
	LastGameTime float64
}

// GameEvent is a kill, objective or other event seen in a live game.
type GameEvent struct {
	SessionID int64
	EventID   int
	GameTime  float64
	Name      string
	Killer    string
	Victim    string
}

// NetSample is one 10-second network sample from League's own netstats log.
type NetSample struct {
	GameTime   float64
	RTT        float64 // milliseconds
	Jitter     float64 // milliseconds
	Lost       int
	Reconnects int
	Adapter    string
}

// NetSession summarises the network quality of one game.
type NetSession struct {
	Folder     string
	StartedAt  time.Time
	Samples    int
	RTTAvg     float64
	RTTMax     float64
	JitterMax  float64
	Lost       int
	Reconnects int
	Spikes     int
	Adapter    string
}

// RankEntry is the ranked standing of one queue at one point in time.
type RankEntry struct {
	At       time.Time
	Queue    string
	Tier     string
	Division string
	LP       int
	Wins     int
	Losses   int
}

// Label renders e.g. "GOLD II 45 LP".
func (r RankEntry) Label() string {
	if r.Tier == "" || r.Tier == "NONE" {
		return "Unranked"
	}
	if r.Division == "" || r.Division == "NA" {
		return r.Tier + " " + itoa(r.LP) + " LP"
	}
	return r.Tier + " " + r.Division + " " + itoa(r.LP) + " LP"
}

// Score maps a rank to one number so LP can be charted across divisions.
func (r RankEntry) Score() int {
	tiers := map[string]int{"IRON": 0, "BRONZE": 1, "SILVER": 2, "GOLD": 3, "PLATINUM": 4,
		"EMERALD": 5, "DIAMOND": 6, "MASTER": 7, "GRANDMASTER": 7, "CHALLENGER": 7}
	divs := map[string]int{"IV": 0, "III": 1, "II": 2, "I": 3}
	t, ok := tiers[r.Tier]
	if !ok {
		return 0
	}
	if t >= 7 {
		return 7*400 + r.LP
	}
	return t*400 + divs[r.Division]*100 + r.LP
}

// Summoner is the logged-in player.
type Summoner struct {
	PUUID       string
	GameName    string
	TagLine     string
	Level       int
	LevelPct    int
	ProfileIcon int
}

func (s Summoner) RiotID() string {
	if s.TagLine == "" {
		return s.GameName
	}
	return s.GameName + "#" + s.TagLine
}

func itoa(n int) string { return strconv.Itoa(n) }

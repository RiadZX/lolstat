// Package bus defines the messages the collector sends out. The UI receives them
// as Bubble Tea messages; the headless collector just logs them. Neither side
// needs to know about the other.
package bus

import (
	"github.com/RiadZX/lolstat/internal/model"
	"github.com/RiadZX/lolstat/internal/scout"
	"github.com/RiadZX/lolstat/internal/source/liveclient"
)

// Sink receives messages. It must not block for long.
type Sink func(msg any)

// Live is sent every poll while a game is running.
type Live struct {
	Data      *liveclient.AllGameData
	SessionID int64
	Snapshots []model.Snapshot // this game's history so far
}

// LiveEnded is sent when the game closes.
type LiveEnded struct{ SessionID int64 }

// Client describes the League client's state.
type Client struct {
	Connected bool
	Phase     string
	Summoner  model.Summoner
	Ranks     []model.RankEntry
}

// ChampSelect is sent about once a second during champion select, and once
// with Active false when it ends.
type ChampSelect struct {
	Active bool
	State  model.ChampSelect
}

// Scout is one other player of the live game, looked up through the client.
// One is sent per player as the lookups finish.
type Scout struct {
	SessionID int64
	Player    scout.Player
}

// DraftScout is a teammate in champion select, looked up by PUUID.
type DraftScout struct{ Player scout.Player }

// DataChanged means stored data changed and views should reload.
type DataChanged struct{ Reason string }

// Net carries the current game's network samples as League writes them.
type Net struct {
	Folder  string
	Samples []model.NetSample
}

// Log is a status line for the user.
type Log struct {
	Text string
	Err  bool
}

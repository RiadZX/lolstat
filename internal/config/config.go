// Package config holds paths and timings, with defaults that can be overridden
// by flags or environment variables.
package config

import (
	"os"
	"path/filepath"
	"time"
)

type Config struct {
	LeagueDir     string
	DataDir       string
	LivePoll      time.Duration // how often to ask the game for live data
	ClientPoll    time.Duration // how often to ask the League client for profile and phase
	SnapshotEvery float64       // seconds of game time between stored snapshots
	SyncAfterGame []time.Duration
	Demo          bool
}

func Default() Config {
	league := os.Getenv("LOLSTAT_LEAGUE_DIR")
	if league == "" {
		league = `C:\Riot Games\League of Legends`
	}
	data := os.Getenv("LOLSTAT_DATA_DIR")
	if data == "" {
		base, err := os.UserConfigDir()
		if err != nil {
			base = "."
		}
		data = filepath.Join(base, "lolstat")
	}
	return Config{
		LeagueDir:     league,
		DataDir:       data,
		LivePoll:      time.Second,
		ClientPoll:    5 * time.Second,
		SnapshotEvery: 5,
		SyncAfterGame: []time.Duration{20 * time.Second, 90 * time.Second, 5 * time.Minute},
	}
}

func (c Config) DBPath() string {
	if c.Demo {
		return filepath.Join(c.DataDir, "demo.db")
	}
	return filepath.Join(c.DataDir, "lolstat.db")
}

func (c Config) GameLogsDir() string  { return filepath.Join(c.LeagueDir, "Logs", "GameLogs") }
func (c Config) LockfilePath() string { return filepath.Join(c.LeagueDir, "lockfile") }

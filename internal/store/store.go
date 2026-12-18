// Package store keeps everything lolstat collects in one SQLite file, so the
// history grows with every game. It uses a pure-Go SQLite driver (no C compiler needed).
package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite"

	"github.com/RiadZX/lolstat/internal/model"
)

type Store struct {
	db *sql.DB
}

const schema = `
CREATE TABLE IF NOT EXISTS games(
	game_id INTEGER PRIMARY KEY, created_at INTEGER, duration INTEGER, queue_id INTEGER, mode TEXT,
	champion_id INTEGER, champion TEXT, win INTEGER, kills INTEGER, deaths INTEGER, assists INTEGER,
	cs INTEGER, gold INTEGER, damage INTEGER, damage_taken INTEGER, vision INTEGER, level INTEGER,
	lane TEXT, role TEXT, items TEXT, multikill INTEGER, spell1 INTEGER, spell2 INTEGER);
CREATE INDEX IF NOT EXISTS games_created ON games(created_at);
CREATE TABLE IF NOT EXISTS live_sessions(
	id INTEGER PRIMARY KEY AUTOINCREMENT, started_at INTEGER, mode TEXT, champion TEXT,
	game_id INTEGER, last_game_time REAL);
CREATE TABLE IF NOT EXISTS snapshots(
	session_id INTEGER, game_time REAL, gold REAL, cs INTEGER, level INTEGER,
	kills INTEGER, deaths INTEGER, assists INTEGER, team_item_gold INTEGER, enemy_item_gold INTEGER,
	PRIMARY KEY(session_id, game_time));
CREATE TABLE IF NOT EXISTS events(
	session_id INTEGER, event_id INTEGER, game_time REAL, name TEXT, killer TEXT, victim TEXT,
	PRIMARY KEY(session_id, event_id));
CREATE TABLE IF NOT EXISTS net_sessions(
	folder TEXT PRIMARY KEY, started_at INTEGER, samples INTEGER, rtt_avg REAL, rtt_max REAL,
	jitter_max REAL, lost INTEGER, reconnects INTEGER, spikes INTEGER, adapter TEXT, file_mtime INTEGER);
CREATE TABLE IF NOT EXISTS net_samples(
	folder TEXT, game_time REAL, rtt REAL, jitter REAL, lost INTEGER, reconnects INTEGER,
	PRIMARY KEY(folder, game_time));
CREATE TABLE IF NOT EXISTS rank_history(
	ts INTEGER, queue TEXT, tier TEXT, division TEXT, lp INTEGER, wins INTEGER, losses INTEGER,
	PRIMARY KEY(ts, queue));
CREATE TABLE IF NOT EXISTS names(kind TEXT, id INTEGER, name TEXT, PRIMARY KEY(kind, id));
CREATE TABLE IF NOT EXISTS kv(k TEXT PRIMARY KEY, v TEXT);
`

func Open(path string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if err := migrate(db); err != nil {
		db.Close()
		return nil, fmt.Errorf("upgrade database: %w", err)
	}
	return &Store{db: db}, nil
}

func (s *Store) Close() error { return s.db.Close() }

// ---- games ----

func (s *Store) UpsertGames(games []model.Game) (added int, err error) {
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback() //nolint:errcheck
	for _, g := range games {
		var exists int
		_ = tx.QueryRow(`SELECT COUNT(*) FROM games WHERE game_id=?`, g.GameID).Scan(&exists)
		items, _ := json.Marshal(g.Items)
		_, err := tx.Exec(`INSERT OR REPLACE INTO games VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			g.GameID, g.CreatedAt.Unix(), int64(g.Duration.Seconds()), g.QueueID, g.Mode,
			g.ChampionID, g.Champion, b2i(g.Win), g.Kills, g.Deaths, g.Assists,
			g.CS, g.Gold, g.Damage, g.DamageTaken, g.Vision, g.Level,
			g.Lane, g.Role, string(items), g.MultiKill, g.Spell1, g.Spell2)
		if err != nil {
			return 0, err
		}
		if exists == 0 {
			added++
		}
	}
	return added, tx.Commit()
}

// Games returns all stored games, newest first.
func (s *Store) Games() ([]model.Game, error) {
	// lane and role come from the inferred position of the user's row in the
	// full match when it is known, which is more reliable than the client's guess.
	rows, err := s.db.Query(`SELECT game_id, created_at, duration, queue_id, mode, champion_id, champion, win,
		kills, deaths, assists, cs, gold, damage, damage_taken, vision, level, ` + gamesCols + `,
		items, multikill, spell1, spell2
		FROM games ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.Game
	for rows.Next() {
		var g model.Game
		var created, dur int64
		var win int
		var items string
		var remake int
		if err := rows.Scan(&g.GameID, &created, &dur, &g.QueueID, &g.Mode, &g.ChampionID, &g.Champion, &win,
			&g.Kills, &g.Deaths, &g.Assists, &g.CS, &g.Gold, &g.Damage, &g.DamageTaken, &g.Vision, &g.Level,
			&g.Lane, &g.Role, &remake, &items, &g.MultiKill, &g.Spell1, &g.Spell2); err != nil {
			return nil, err
		}
		g.Remake = remake == 1
		g.CreatedAt = time.Unix(created, 0)
		g.Duration = time.Duration(dur) * time.Second
		g.Win = win == 1
		_ = json.Unmarshal([]byte(items), &g.Items)
		out = append(out, g)
	}
	return out, rows.Err()
}

// ---- live sessions ----

func (s *Store) StartSession(startedAt time.Time, mode, champion string) (int64, error) {
	res, err := s.db.Exec(`INSERT INTO live_sessions(started_at, mode, champion, game_id, last_game_time) VALUES(?,?,?,0,0)`,
		startedAt.Unix(), mode, champion)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func (s *Store) AddSnapshot(sn model.Snapshot) error {
	var skills any // NULL when unknown
	if sn.Skills != [4]int{} {
		b, _ := json.Marshal(sn.Skills)
		skills = string(b)
	}
	_, err := s.db.Exec(`INSERT OR REPLACE INTO snapshots(session_id, game_time, gold, cs, level, kills, deaths, assists,
		team_item_gold, enemy_item_gold, skills) VALUES(?,?,?,?,?,?,?,?,?,?,?)`,
		sn.SessionID, sn.GameTime, sn.Gold, sn.CS, sn.Level, sn.Kills, sn.Deaths, sn.Assists, sn.TeamItemGold, sn.EnemyItemGold, skills)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`UPDATE live_sessions SET last_game_time=? WHERE id=?`, sn.GameTime, sn.SessionID)
	return err
}

func (s *Store) AddEvents(evs []model.GameEvent) error {
	for _, e := range evs {
		if _, err := s.db.Exec(`INSERT OR IGNORE INTO events VALUES(?,?,?,?,?,?)`,
			e.SessionID, e.EventID, e.GameTime, e.Name, e.Killer, e.Victim); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) Snapshots(sessionID int64) ([]model.Snapshot, error) {
	rows, err := s.db.Query(`SELECT session_id, game_time, gold, cs, level, kills, deaths, assists, team_item_gold, enemy_item_gold
		FROM snapshots WHERE session_id=? ORDER BY game_time`, sessionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.Snapshot
	for rows.Next() {
		var x model.Snapshot
		if err := rows.Scan(&x.SessionID, &x.GameTime, &x.Gold, &x.CS, &x.Level, &x.Kills, &x.Deaths, &x.Assists, &x.TeamItemGold, &x.EnemyItemGold); err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

func (s *Store) Sessions() ([]model.LiveSession, error) {
	rows, err := s.db.Query(`SELECT id, started_at, mode, champion, game_id, last_game_time FROM live_sessions ORDER BY started_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.LiveSession
	for rows.Next() {
		var x model.LiveSession
		var ts int64
		if err := rows.Scan(&x.ID, &ts, &x.Mode, &x.Champion, &x.GameID, &x.LastGameTime); err != nil {
			return nil, err
		}
		x.StartedAt = time.Unix(ts, 0)
		out = append(out, x)
	}
	return out, rows.Err()
}

// LinkSessions attaches live sessions to finished games that started within
// five minutes of each other and use the same champion.
func (s *Store) LinkSessions() error {
	_, err := s.db.Exec(`UPDATE live_sessions SET game_id = (
		SELECT g.game_id FROM games g
		WHERE ABS(g.created_at - live_sessions.started_at) < 300 AND g.champion = live_sessions.champion
		ORDER BY ABS(g.created_at - live_sessions.started_at) LIMIT 1)
	WHERE (game_id IS NULL OR game_id = 0)`)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`UPDATE live_sessions SET game_id=0 WHERE game_id IS NULL`)
	return err
}

// Benchmark is the player's past average at a given minute of the game.
type Benchmark struct {
	Samples int
	CS      float64
	Gold    float64
}

// BenchmarkAt averages snapshots from earlier sessions within 30 s of gameTime.
func (s *Store) BenchmarkAt(gameTime float64, excludeSession int64, champion string) (Benchmark, error) {
	var b Benchmark
	q := `SELECT COUNT(*), COALESCE(AVG(sn.cs),0), COALESCE(AVG(sn.gold),0) FROM snapshots sn
		JOIN live_sessions ls ON ls.id = sn.session_id
		WHERE sn.game_time BETWEEN ? AND ? AND sn.session_id <> ?`
	args := []any{gameTime - 30, gameTime + 30, excludeSession}
	if champion != "" {
		q += ` AND ls.champion = ?`
		args = append(args, champion)
	}
	err := s.db.QueryRow(q, args...).Scan(&b.Samples, &b.CS, &b.Gold)
	return b, err
}

// ---- network ----

// NetFileMTime returns the stored file time for a log folder, so unchanged logs are skipped.
func (s *Store) NetFileMTime(folder string) int64 {
	var m int64
	_ = s.db.QueryRow(`SELECT file_mtime FROM net_sessions WHERE folder=?`, folder).Scan(&m)
	return m
}

func (s *Store) UpsertNet(ns model.NetSession, samples []model.NetSample, mtime int64) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck
	if _, err := tx.Exec(`INSERT OR REPLACE INTO net_sessions VALUES(?,?,?,?,?,?,?,?,?,?,?)`,
		ns.Folder, ns.StartedAt.Unix(), ns.Samples, ns.RTTAvg, ns.RTTMax, ns.JitterMax, ns.Lost, ns.Reconnects, ns.Spikes, ns.Adapter, mtime); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM net_samples WHERE folder=?`, ns.Folder); err != nil {
		return err
	}
	for _, x := range samples {
		if _, err := tx.Exec(`INSERT OR REPLACE INTO net_samples VALUES(?,?,?,?,?,?)`, ns.Folder, x.GameTime, x.RTT, x.Jitter, x.Lost, x.Reconnects); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) NetSessions() ([]model.NetSession, error) {
	rows, err := s.db.Query(`SELECT folder, started_at, samples, rtt_avg, rtt_max, jitter_max, lost, reconnects, spikes, adapter
		FROM net_sessions WHERE samples > 0 ORDER BY started_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.NetSession
	for rows.Next() {
		var x model.NetSession
		var ts int64
		if err := rows.Scan(&x.Folder, &ts, &x.Samples, &x.RTTAvg, &x.RTTMax, &x.JitterMax, &x.Lost, &x.Reconnects, &x.Spikes, &x.Adapter); err != nil {
			return nil, err
		}
		x.StartedAt = time.Unix(ts, 0)
		out = append(out, x)
	}
	return out, rows.Err()
}

func (s *Store) NetSamples(folder string) ([]model.NetSample, error) {
	rows, err := s.db.Query(`SELECT game_time, rtt, jitter, lost, reconnects FROM net_samples WHERE folder=? ORDER BY game_time`, folder)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.NetSample
	for rows.Next() {
		var x model.NetSample
		if err := rows.Scan(&x.GameTime, &x.RTT, &x.Jitter, &x.Lost, &x.Reconnects); err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

// ---- rank ----

// RecordRank stores a rank entry only if it differs from the last one for that queue.
func (s *Store) RecordRank(r model.RankEntry) (bool, error) {
	var tier, div string
	var lp, w, l int
	err := s.db.QueryRow(`SELECT tier, division, lp, wins, losses FROM rank_history WHERE queue=? ORDER BY ts DESC LIMIT 1`, r.Queue).
		Scan(&tier, &div, &lp, &w, &l)
	if err == nil && tier == r.Tier && div == r.Division && lp == r.LP && w == r.Wins && l == r.Losses {
		return false, nil
	}
	_, err = s.db.Exec(`INSERT OR REPLACE INTO rank_history VALUES(?,?,?,?,?,?,?)`, r.At.Unix(), r.Queue, r.Tier, r.Division, r.LP, r.Wins, r.Losses)
	return err == nil, err
}

func (s *Store) RankHistory(queue string) ([]model.RankEntry, error) {
	rows, err := s.db.Query(`SELECT ts, queue, tier, division, lp, wins, losses FROM rank_history WHERE queue=? ORDER BY ts`, queue)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.RankEntry
	for rows.Next() {
		var x model.RankEntry
		var ts int64
		if err := rows.Scan(&ts, &x.Queue, &x.Tier, &x.Division, &x.LP, &x.Wins, &x.Losses); err != nil {
			return nil, err
		}
		x.At = time.Unix(ts, 0)
		out = append(out, x)
	}
	return out, rows.Err()
}

// ---- names (champions, items) and key/value ----

func (s *Store) SaveNames(kind string, names map[int]string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck
	for id, n := range names {
		if _, err := tx.Exec(`INSERT OR REPLACE INTO names VALUES(?,?,?)`, kind, id, n); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) Names(kind string) (map[int]string, error) {
	rows, err := s.db.Query(`SELECT id, name FROM names WHERE kind=?`, kind)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int]string{}
	for rows.Next() {
		var id int
		var n string
		if err := rows.Scan(&id, &n); err != nil {
			return nil, err
		}
		out[id] = n
	}
	return out, rows.Err()
}

func (s *Store) Set(k, v string) error {
	_, err := s.db.Exec(`INSERT OR REPLACE INTO kv VALUES(?,?)`, k, v)
	return err
}

func (s *Store) Get(k string) string {
	var v string
	_ = s.db.QueryRow(`SELECT v FROM kv WHERE k=?`, k).Scan(&v)
	return v
}

// Counts reports how much data has been collected.
type Counts struct {
	Games, Sessions, Snapshots, Events, NetGames, RankPoints int
}

func (s *Store) Counts() Counts {
	var c Counts
	q := func(sql string, dst *int) { _ = s.db.QueryRow(sql).Scan(dst) }
	q(`SELECT COUNT(*) FROM games`, &c.Games)
	q(`SELECT COUNT(*) FROM live_sessions`, &c.Sessions)
	q(`SELECT COUNT(*) FROM snapshots`, &c.Snapshots)
	q(`SELECT COUNT(*) FROM events`, &c.Events)
	q(`SELECT COUNT(*) FROM net_sessions WHERE samples > 0`, &c.NetGames)
	q(`SELECT COUNT(*) FROM rank_history`, &c.RankPoints)
	return c
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

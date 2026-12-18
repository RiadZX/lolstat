package store

import (
	"database/sql"
	"fmt"
)

// migrations are applied in order and never edited once released: to change
// the schema, append a new one. The database's PRAGMA user_version records how
// many have run.
var migrations = []string{
	// 1: the original dashboard tables (games, live sessions, snapshots, events,
	// network logs, rank history, names, key/value).
	schema,

	// 2: the match ontology. See docs/DATA.md.
	`
-- Layer 1: raw documents, append-only. Every payload exactly as received, so the
-- normalized tables below can always be rebuilt (lolstat rebuild).
CREATE TABLE raw_document(
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	source TEXT NOT NULL,        -- lcu.match, lcu.timeline, lcu.champselect, lcu.eog, live.allgamedata, ...
	key TEXT NOT NULL,           -- natural key within the source, usually the game id
	fetched_at INTEGER NOT NULL, -- unix milliseconds
	sha256 TEXT NOT NULL,
	body TEXT NOT NULL);
CREATE INDEX raw_document_key ON raw_document(source, key, fetched_at);
CREATE UNIQUE INDEX raw_document_dedupe ON raw_document(source, key, sha256);

-- What was fetched, so failing fetches are not retried forever.
CREATE TABLE fetch_log(kind TEXT, key TEXT, attempts INTEGER, last_at INTEGER, ok INTEGER, error TEXT,
	PRIMARY KEY(kind, key));

-- Layer 2: entities.
CREATE TABLE account(puuid TEXT PRIMARY KEY, first_seen INTEGER, last_seen INTEGER); -- the user's own accounts
CREATE TABLE player(puuid TEXT PRIMARY KEY, platform TEXT, summoner_id TEXT, profile_icon INTEGER,
	first_seen INTEGER, last_seen INTEGER);
CREATE TABLE player_alias(puuid TEXT, game_name TEXT, tag_line TEXT, first_seen INTEGER, last_seen INTEGER,
	PRIMARY KEY(puuid, game_name, tag_line));
CREATE INDEX player_alias_name ON player_alias(game_name COLLATE NOCASE, tag_line COLLATE NOCASE);

CREATE TABLE match(
	match_id TEXT PRIMARY KEY, game_id INTEGER UNIQUE, platform TEXT, queue_id INTEGER, map_id INTEGER,
	season_id INTEGER, mode TEXT, type TEXT, version TEXT, patch TEXT,
	created_at INTEGER, duration_s INTEGER, ingested_at INTEGER);
CREATE INDEX match_created ON match(created_at);

CREATE TABLE match_team(
	match_id TEXT, team_id INTEGER, win INTEGER,
	first_blood INTEGER, first_tower INTEGER, first_baron INTEGER, first_dragon INTEGER,
	first_inhibitor INTEGER, first_herald INTEGER,
	tower_kills INTEGER, inhibitor_kills INTEGER, baron_kills INTEGER, dragon_kills INTEGER,
	herald_kills INTEGER, horde_kills INTEGER,
	PRIMARY KEY(match_id, team_id));

CREATE TABLE match_ban(match_id TEXT, team_id INTEGER, pick_turn INTEGER, champion_id INTEGER,
	PRIMARY KEY(match_id, team_id, pick_turn));

CREATE TABLE match_participant(
	match_id TEXT, participant_id INTEGER, puuid TEXT, team_id INTEGER, champion_id INTEGER,
	lane TEXT, role TEXT, spell1_id INTEGER, spell2_id INTEGER, win INTEGER,
	kills INTEGER, deaths INTEGER, assists INTEGER, champ_level INTEGER,
	cs_minions INTEGER, cs_jungle INTEGER, gold_earned INTEGER, gold_spent INTEGER,
	dmg_to_champions INTEGER, dmg_total INTEGER, dmg_taken INTEGER, dmg_mitigated INTEGER, heal_total INTEGER,
	cc_time INTEGER, vision_score INTEGER, wards_placed INTEGER, wards_killed INTEGER, control_wards INTEGER,
	largest_multikill INTEGER, largest_spree INTEGER, double_kills INTEGER, triple_kills INTEGER,
	quadra_kills INTEGER, penta_kills INTEGER, first_blood_kill INTEGER, turret_kills INTEGER, inhibitor_kills INTEGER,
	items TEXT,             -- JSON array, item0..item6
	perk_primary_style INTEGER, perk_sub_style INTEGER,
	perks TEXT,             -- JSON array, perk0..perk5
	stats TEXT,             -- the complete stats object; query extra fields with json_extract
	PRIMARY KEY(match_id, participant_id));
CREATE INDEX match_participant_puuid ON match_participant(puuid);
CREATE INDEX match_participant_champion ON match_participant(champion_id);

CREATE TABLE timeline_frame(
	match_id TEXT, minute INTEGER, ts_ms INTEGER, participant_id INTEGER, level INTEGER, xp INTEGER,
	current_gold INTEGER, total_gold INTEGER, cs_minions INTEGER, cs_jungle INTEGER, x INTEGER, y INTEGER,
	PRIMARY KEY(match_id, minute, participant_id));

CREATE TABLE timeline_event(
	match_id TEXT, seq INTEGER, ts_ms INTEGER, type TEXT, participant_id INTEGER, killer_id INTEGER,
	victim_id INTEGER, team_id INTEGER, item_id INTEGER, skill_slot INTEGER, x INTEGER, y INTEGER,
	detail TEXT,            -- the full event JSON
	PRIMARY KEY(match_id, seq));
CREATE INDEX timeline_event_type ON timeline_event(type);

-- Champion select as the client showed it. Hidden names are never revealed.
CREATE TABLE champ_select(game_id INTEGER PRIMARY KEY, captured_at INTEGER, queue_id INTEGER, my_cell INTEGER, raw_id INTEGER);
CREATE TABLE champ_select_action(game_id INTEGER, action_id INTEGER, turn INTEGER, actor_cell INTEGER, type TEXT,
	champion_id INTEGER, ally INTEGER, completed INTEGER, PRIMARY KEY(game_id, action_id));
CREATE TABLE champ_select_member(game_id INTEGER, cell_id INTEGER, team INTEGER, champion_id INTEGER, position TEXT,
	spell1_id INTEGER, spell2_id INTEGER, puuid TEXT, PRIMARY KEY(game_id, cell_id));

-- All ten players as seen live, and their state every snapshot.
CREATE TABLE live_player(session_id INTEGER, slot INTEGER, riot_id TEXT, champion TEXT, team TEXT, position TEXT,
	is_bot INTEGER, skin_id INTEGER, spell1 TEXT, spell2 TEXT, keystone_id INTEGER, primary_tree INTEGER,
	secondary_tree INTEGER, PRIMARY KEY(session_id, slot));
CREATE TABLE live_player_snapshot(session_id INTEGER, game_time REAL, slot INTEGER, level INTEGER, kills INTEGER,
	deaths INTEGER, assists INTEGER, cs INTEGER, ward_score REAL, item_gold INTEGER, items TEXT, is_dead INTEGER,
	respawn REAL, PRIMARY KEY(session_id, game_time, slot));

-- Layer 3: views. Saved questions over the entities.

-- Latest known name for every player.
CREATE VIEW v_player_name AS
SELECT a.puuid, a.game_name, a.tag_line,
	CASE WHEN a.tag_line <> '' THEN a.game_name || '#' || a.tag_line ELSE a.game_name END AS riot_id
FROM player_alias a
WHERE a.last_seen = (SELECT MAX(b.last_seen) FROM player_alias b WHERE b.puuid = a.puuid);

-- The user's own row in every match.
CREATE VIEW v_my_participation AS
SELECT mp.*, m.created_at, m.queue_id, m.duration_s, m.patch
FROM match_participant mp JOIN account ac ON ac.puuid = mp.puuid JOIN match m ON m.match_id = mp.match_id;

-- Every other player in every one of the user's matches, as ally or enemy.
CREATE VIEW v_encounter AS
SELECT me.match_id, m.created_at, m.queue_id, other.puuid, other.champion_id, other.team_id,
	CASE WHEN other.team_id = me.team_id THEN 'ally' ELSE 'enemy' END AS relation,
	me.win AS i_won, me.champion_id AS my_champion_id
FROM match_participant me
JOIN account ac ON ac.puuid = me.puuid
JOIN match_participant other ON other.match_id = me.match_id AND other.participant_id <> me.participant_id
JOIN match m ON m.match_id = me.match_id
WHERE other.puuid IS NOT NULL AND other.puuid <> '' AND other.puuid NOT IN (SELECT puuid FROM account);

-- One row per player met: how often, which side, and how those games went.
CREATE VIEW v_player_relationship AS
SELECT e.puuid, n.riot_id,
	SUM(e.relation = 'ally') AS games_with, SUM(e.relation = 'ally' AND e.i_won) AS wins_with,
	SUM(e.relation = 'enemy') AS games_against, SUM(e.relation = 'enemy' AND e.i_won) AS wins_against,
	COUNT(*) AS games, MIN(e.created_at) AS first_met, MAX(e.created_at) AS last_met
FROM v_encounter e LEFT JOIN v_player_name n ON n.puuid = e.puuid
GROUP BY e.puuid;

-- Live players matched to their account once the match details arrive.
CREATE VIEW v_live_player_identity AS
SELECT lp.session_id, lp.slot, lp.riot_id, lp.champion, mp.puuid, m.match_id
FROM live_player lp
JOIN live_sessions ls ON ls.id = lp.session_id
JOIN match m ON m.game_id = ls.game_id
JOIN names n ON n.kind = 'champion' AND n.name = lp.champion
JOIN match_participant mp ON mp.match_id = m.match_id AND mp.champion_id = n.id;
`,
	// 3: inferred position (TOP, JUNGLE, MIDDLE, BOTTOM, UTILITY) next to the
	// client's unreliable lane/role guess. Filled by ingest; lolstat re-derives
	// it from the raw documents for matches stored before this migration.
	`ALTER TABLE match_participant ADD COLUMN position TEXT;
CREATE INDEX match_participant_position ON match_participant(match_id, team_id, position);`,
	// 4: the user's ability levels in each live snapshot (JSON [Q,W,E,R]). The
	// client's match timeline has no skill or item events, so skill order and
	// purchase order come from what was recorded live.
	`ALTER TABLE snapshots ADD COLUMN skills TEXT;`,
	// 5: remakes (early surrender votes) are flagged and left out of encounters.
	`ALTER TABLE match ADD COLUMN remake INTEGER;
DROP VIEW v_encounter;
CREATE VIEW v_encounter AS
SELECT me.match_id, m.created_at, m.queue_id, other.puuid, other.champion_id, other.team_id,
	CASE WHEN other.team_id = me.team_id THEN 'ally' ELSE 'enemy' END AS relation,
	me.win AS i_won, me.champion_id AS my_champion_id
FROM match_participant me
JOIN account ac ON ac.puuid = me.puuid
JOIN match_participant other ON other.match_id = me.match_id AND other.participant_id <> me.participant_id
JOIN match m ON m.match_id = me.match_id
WHERE other.puuid IS NOT NULL AND other.puuid <> '' AND other.puuid NOT IN (SELECT puuid FROM account)
	AND COALESCE(m.remake, 0) = 0;`,
}

func migrate(db *sql.DB) error {
	var v int
	if err := db.QueryRow(`PRAGMA user_version`).Scan(&v); err != nil {
		return err
	}
	for i := v; i < len(migrations); i++ {
		tx, err := db.Begin()
		if err != nil {
			return err
		}
		if _, err := tx.Exec(migrations[i]); err != nil {
			tx.Rollback() //nolint:errcheck
			return fmt.Errorf("migration %d: %w", i+1, err)
		}
		if _, err := tx.Exec(fmt.Sprintf(`PRAGMA user_version = %d`, i+1)); err != nil {
			tx.Rollback() //nolint:errcheck
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}

// SchemaVersion reports how many migrations have run.
func (s *Store) SchemaVersion() int {
	var v int
	_ = s.db.QueryRow(`PRAGMA user_version`).Scan(&v)
	return v
}

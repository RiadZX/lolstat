# lolstat data model

Everything lives in one SQLite file (`%APPDATA%\lolstat\lolstat.db`). Open it
with any SQLite tool, or use `lolstat query "SELECT ..."`.

The model has three layers. Data only flows downward, and every lower layer can
be rebuilt from the one above it.

```
 Layer 1  raw_document        every payload exactly as received, append-only
             │  internal/ingest (parsers)       lolstat rebuild re-runs this
             ▼
 Layer 2  entities            players, matches, teams, participants,
                              timelines, champion select, live observations
             │  SQL views
             ▼
 Layer 3  v_* views           saved questions: encounters, relationships, ...
```

**Record now, decide later.** Payloads are stored before they are parsed, so
no data is lost if parsing fails, Riot changes a format, or a field becomes
interesting later. To use new fields on old games, update the parser and run
`lolstat rebuild`. Identical payloads are stored once (deduplicated by SHA-256
per source and key), so polling costs almost nothing.

## Layer 1: raw documents

`raw_document(id, source, key, fetched_at, sha256, body)`

| source | key | what | when |
|---|---|---|---|
| `lcu.match` | game id | full match, all 10 players, both teams, bans | after every game, and backfilled for history |
| `lcu.timeline` | game id | per-minute frames and every event | same |
| `lcu.champselect` | game id | champion select state, every distinct state | during champion select |
| `lcu.eog` | game id | end-of-game screen stats | post game |
| `lcu.gameflow` | `gameId:phase` | session at each phase change (lobby, queue, champ select, in game…) | each phase change |
| `lcu.summoner` | puuid | the logged-in account | on connect |
| `lcu.ranked` | `current` | full ranked state, a new row whenever it changes | every poll |
| `lcu.gamedata` | spell, perk, perkstyle, queue, map | reference data | on connect |
| `live.allgamedata` | `session:gametime` or `session:end` | complete live payload | every 60 s of game time and at the end |

Query raw JSON directly with SQLite's JSON functions:

```sql
SELECT json_extract(body, '$.gameVersion') FROM raw_document WHERE source = 'lcu.match';
```

## Layer 2: entities

### Identity

| table | key | notes |
|---|---|---|
| `account` | puuid | the user's own accounts (more than one is supported) |
| `player` | puuid | anyone ever seen; `first_seen`/`last_seen` from match times |
| `player_alias` | puuid, game_name, tag_line | every name a player has used, with when it was seen |

PUUID is Riot's permanent account id. Names change, PUUIDs don't, so everything
links by PUUID and names are only labels.

### Matches

| table | key | notes |
|---|---|---|
| `match` | match_id (`EUW1_123…`, same form as Riot's match-v5) | queue, map, mode, version, patch, season, created_at, duration_s |
| `match_team` | match_id, team_id (100 blue, 200 red) | win, firsts (blood, tower, baron, dragon, inhib, herald), objective counts |
| `match_ban` | match_id, team_id, pick_turn | banned champion |
| `match_participant` | match_id, participant_id | all 10 players: puuid, champion, lane/role, spells, runes (`perks` JSON), items (JSON), ~30 stat columns, and `stats`: the **complete** stats object as JSON |
| `timeline_frame` | match_id, minute, participant_id | level, xp, current/total gold, minion and jungle CS, map position |
| `timeline_event` | match_id, seq | type, timestamp, participant/killer/victim/team, item, skill, position, and `detail`: the full event JSON |

Event types include `CHAMPION_KILL`, `ITEM_PURCHASED`, `ITEM_SOLD`, `ITEM_UNDO`,
`SKILL_LEVEL_UP`, `WARD_PLACED`, `WARD_KILL`, `BUILDING_KILL`,
`ELITE_MONSTER_KILL` and others. The full JSON is always kept in `detail`.

### Champion select

`champ_select`, `champ_select_action` (every ban/pick with turn order and the
cell that made it) and `champ_select_member` (cell, champion, position, spells,
and puuid only when the client shows it). lolstat never tries to reveal names
the client hides.

### Live observation

| table | notes |
|---|---|
| `live_sessions` | one row per game watched live; `game_id` links to `match` once details arrive |
| `snapshots` | the user's own state every 5 s (gold, CS, KDA, team item gold) |
| `live_player` | all 10 players: Riot ID, champion, team, position, skin, spells, keystone and rune trees |
| `live_player_snapshot` | all 10 players every 5 s: level, KDA, CS, ward score, item gold, items, dead/respawn |
| `events` | live events (kills, objectives) |

### Everything else

`games` (the user's own summary per game, which drives the dashboard),
`rank_history`, `net_sessions` and `net_samples` (League's network log),
`names` (id → name for champions, items, spells, perks, perk styles, queues,
maps), `fetch_log` (what was fetched and what failed), `kv` (settings).

## Layer 3: views

| view | answers |
|---|---|
| `v_player_name` | the latest name of every player |
| `v_my_participation` | the user's own row in every match, with queue, patch and duration |
| `v_encounter` | every other player in every one of the user's matches, as ally or enemy, and whether the user won |
| `v_player_relationship` | per player: games with/against, wins with/against, first and last met |
| `v_live_player_identity` | live players matched to their PUUID |

## Example questions

```sql
-- Who have I played against more than once, and how did it go?
SELECT riot_id, games_against, wins_against, date(last_met, 'unixepoch') AS last
FROM v_player_relationship WHERE games_against > 1 ORDER BY games_against DESC;

-- Have I met the players in my latest game before?
SELECT n.riot_id, e.relation, r.games AS times_met
FROM v_encounter e JOIN v_player_relationship r USING (puuid) LEFT JOIN v_player_name n USING (puuid)
WHERE e.match_id = (SELECT match_id FROM match ORDER BY created_at DESC LIMIT 1)
ORDER BY times_met DESC;

-- My win rate against each enemy champion
SELECT c.name, COUNT(*) AS games, ROUND(AVG(e.i_won) * 100) AS win_pct
FROM v_encounter e JOIN names c ON c.kind = 'champion' AND c.id = e.champion_id
WHERE e.relation = 'enemy' GROUP BY c.name HAVING games >= 3 ORDER BY win_pct;

-- Gold difference to my lane opponent at 10 minutes
SELECT me.match_id, fm.total_gold - fo.total_gold AS gold_diff_10
FROM v_my_participation me
JOIN match_participant opp ON opp.match_id = me.match_id AND opp.team_id <> me.team_id AND opp.lane = me.lane AND opp.role = me.role
JOIN timeline_frame fm ON fm.match_id = me.match_id AND fm.participant_id = me.participant_id AND fm.minute = 10
JOIN timeline_frame fo ON fo.match_id = me.match_id AND fo.participant_id = opp.participant_id AND fo.minute = 10;

-- When do I die? (minute of every death)
SELECT e.ts_ms / 60000 AS minute, COUNT(*) AS deaths
FROM timeline_event e JOIN v_my_participation me ON me.match_id = e.match_id AND e.victim_id = me.participant_id
WHERE e.type = 'CHAMPION_KILL' GROUP BY minute;

-- What did I build first, by champion?
SELECT c.name, i.name AS item, COUNT(*) AS times
FROM timeline_event e
JOIN v_my_participation me ON me.match_id = e.match_id AND e.participant_id = me.participant_id
JOIN names c ON c.kind = 'champion' AND c.id = me.champion_id
JOIN names i ON i.kind = 'item' AND i.id = e.item_id
WHERE e.type = 'ITEM_PURCHASED' GROUP BY c.name, i.name ORDER BY times DESC;

-- Does lag cost me games? (network quality vs result)
SELECT CASE WHEN n.rtt_max > 500 THEN 'freeze' WHEN n.spikes > 2 THEN 'spiky' ELSE 'clean' END AS net,
       COUNT(*) AS games, ROUND(AVG(g.win) * 100) AS win_pct
FROM games g JOIN net_sessions n ON ABS(n.started_at - g.created_at) < 300 GROUP BY net;
```

## Changing the schema

Schema changes are migrations in `internal/store/migrate.go`. Append a new
one and never edit a released one; `PRAGMA user_version` records how far a
database has been upgraded. To change how a document is parsed, edit
`internal/ingest` and run `lolstat rebuild`.

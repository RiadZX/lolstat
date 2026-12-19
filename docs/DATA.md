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

## Diagrams

```mermaid
flowchart LR
    subgraph SRC["Sources (local only)"]
        LCU["League client API<br/>(LCU)"]
        LIVE["Live game API<br/>:2999"]
        NET["League network logs<br/>*_netstats.csv"]
    end

    subgraph L1["Layer 1 · raw"]
        RAW[("raw_document<br/>every payload as received<br/>append-only, deduped by SHA-256")]
    end

    subgraph L2["Layer 2 · entities"]
        ID["Identity<br/>account · player · player_alias"]
        MATCH["Matches<br/>match · match_team · match_ban<br/>match_participant"]
        TL["Timelines<br/>timeline_frame · timeline_event"]
        CS["Champion select<br/>champ_select · champ_select_action<br/>champ_select_member"]
        LV["Live observation<br/>live_sessions · live_player<br/>live_player_snapshot · snapshots · events"]
        OWN["Dashboard<br/>games · rank_history · names"]
        NETT["Network<br/>net_sessions · net_samples"]
    end

    subgraph L3["Layer 3 · views"]
        V1["v_player_name"]
        V2["v_my_participation"]
        V3["v_encounter"]
        V4["v_player_relationship"]
        V5["v_live_player_identity"]
    end

    LCU --> RAW
    LIVE --> RAW
    RAW -- "ingest<br/>(lolstat rebuild re-runs it)" --> MATCH & TL & CS & ID
    LCU --> OWN
    LIVE --> LV
    NET --> NETT

    ID --> V1
    MATCH --> V2 & V3
    V3 --> V4
    V1 --> V4
    LV --> V5
    MATCH --> V5
```

```mermaid
erDiagram
    raw_document {
        int id PK
        text source "lcu.match, lcu.timeline, live.allgamedata, ..."
        text key "usually the game id"
        int fetched_at
        text sha256
        text body "payload as received"
    }
    account {
        text puuid PK "the user's own accounts"
    }
    player {
        text puuid PK "permanent Riot account id"
        text platform
        int profile_icon
        int first_seen
        int last_seen
    }
    player_alias {
        text puuid PK, FK
        text game_name PK
        text tag_line PK
        int first_seen
        int last_seen
    }
    match {
        text match_id PK "EUW1_123..."
        int game_id UK
        int queue_id
        int map_id
        text patch
        int created_at
        int duration_s
    }
    match_team {
        text match_id PK, FK
        int team_id PK "100 blue, 200 red"
        bool win
        bool first_blood
        bool first_tower
        int dragon_kills
        int baron_kills
    }
    match_ban {
        text match_id PK, FK
        int team_id PK, FK
        int pick_turn PK
        int champion_id
    }
    match_participant {
        text match_id PK, FK
        int participant_id PK "1-10"
        text puuid FK
        int team_id FK
        int champion_id
        text lane
        text role
        int kills
        int deaths
        int assists
        int cs_minions
        int cs_jungle
        int gold_earned
        int dmg_to_champions
        int vision_score
        json items
        json perks
        json stats "complete stats object, ~30 more columns"
    }
    timeline_frame {
        text match_id PK, FK
        int minute PK
        int participant_id PK, FK
        int level
        int xp
        int total_gold
        int cs_minions
        int cs_jungle
        int x "map position"
        int y
    }
    timeline_event {
        text match_id PK, FK
        int seq PK
        int ts_ms
        text type "CHAMPION_KILL, ITEM_PURCHASED, ..."
        int participant_id FK
        int killer_id FK
        int victim_id FK
        int item_id
        int x
        int y
        json detail "full event"
    }
    champ_select {
        int game_id PK, FK
        int my_cell
        int raw_id FK
    }
    champ_select_action {
        int game_id PK, FK
        int action_id PK
        int turn
        int actor_cell
        text type "ban or pick"
        int champion_id
    }
    champ_select_member {
        int game_id PK, FK
        int cell_id PK
        int champion_id
        text position
        text puuid FK "only if the client shows it"
    }
    live_sessions {
        int id PK
        int started_at
        text champion
        int game_id FK
    }
    live_player {
        int session_id PK, FK
        int slot PK
        text riot_id
        text champion
        text team
        text position
        int keystone_id
    }
    live_player_snapshot {
        int session_id PK, FK
        real game_time PK "every 5 s"
        int slot PK, FK
        int level
        int kills
        int cs
        int item_gold
        json items
        bool is_dead
    }
    snapshots {
        int session_id PK, FK
        real game_time PK
        real gold
        int cs
        int team_item_gold
    }
    events {
        int session_id PK, FK
        int event_id PK
        text name
        text killer
        text victim
    }
    games {
        int game_id PK, FK
        int champion_id
        bool win
        int kills
        int deaths
        int cs
    }
    rank_history {
        int ts PK
        text queue PK
        text tier
        int lp
    }
    net_sessions {
        text folder PK
        int started_at
        real rtt_avg
        real rtt_max
        int lost
        int spikes
    }
    net_samples {
        text folder PK, FK
        real game_time PK
        real rtt
        real jitter
    }
    names {
        text kind PK "champion, item, spell, perk, queue, map"
        int id PK
        text name
    }

    raw_document ||..o{ match : "parsed into"
    raw_document ||..o{ timeline_frame : "parsed into"
    raw_document ||--o| champ_select : "raw_id"
    account |o--|| player : "is"
    player ||--|{ player_alias : "known as"
    player ||--o{ match_participant : "plays as"
    match ||--|{ match_team : "has"
    match ||--|{ match_participant : "has"
    match_team ||--o{ match_ban : "bans"
    match_team ||--|{ match_participant : "fields"
    match_participant ||--o{ timeline_frame : "every minute"
    match ||--o{ timeline_event : "has"
    match_participant ||--o{ timeline_event : "acts in"
    match ||--o| champ_select : "drafted in"
    champ_select ||--|{ champ_select_action : "has"
    champ_select ||--|{ champ_select_member : "has"
    champ_select_member }o..o| player : "if visible"
    live_sessions }o..o| match : "game_id"
    live_sessions ||--|{ live_player : "watched"
    live_player ||--o{ live_player_snapshot : "every 5 s"
    live_sessions ||--o{ snapshots : "has"
    live_sessions ||--o{ events : "has"
    games |o..|| match : "game_id"
    net_sessions ||--|{ net_samples : "has"
    names ||..o{ match_participant : "names ids"
```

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
| `match` | match_id (`EUW1_123…`, same form as Riot's match-v5) | queue, map, mode, version, patch, season, created_at (unix seconds), duration_s, `remake` (1 when the game ended in an early surrender or ran under 4 minutes; excluded from every win rate) |
| `match_team` | match_id, team_id (100 blue, 200 red) | win, firsts (blood, tower, baron, dragon, inhib, herald), objective counts |
| `match_ban` | match_id, team_id, pick_turn | banned champion |
| `match_participant` | match_id, participant_id | all 10 players: puuid, champion, `position` (TOP, JUNGLE, MIDDLE, BOTTOM, UTILITY: see below), lane/role (the client's own guess, often wrong), spells, runes (`perks` JSON), items (JSON), ~30 stat columns, and `stats`: the **complete** stats object as JSON |
| `timeline_frame` | match_id, minute, participant_id | level, xp, current/total gold, minion and jungle CS, map position |
| `timeline_event` | match_id, seq | type, timestamp, participant/killer/victim/team, item, skill, position, and `detail`: the full event JSON |

The League client's match timeline only holds `CHAMPION_KILL`,
`ELITE_MONSTER_KILL` and `BUILDING_KILL`. It has no item, skill or ward events.
The full JSON is always kept in `detail`. Item buys and skill order exist only
for games lolstat watched live: they are rebuilt from `live_player_snapshot`
(items every 5 s) and `snapshots.skills` (your Q/W/E/R levels).

**Position.** The client's `timeline.lane`/`role` guess is wrong in about a
third of games. In role-select queues (Solo/Duo, Flex, Draft, Clash, Swiftplay)
the client lists each team in order TOP, JUNGLE, MIDDLE, BOTTOM, UTILITY, so
`position` comes from that order (checked against Smite holders: 48 of 48).
In other queues it is picked from evidence (Smite, jungle CS, support item,
spells). ARAM gets no position.

### Champion select

`champ_select`, `champ_select_action` (every ban/pick with turn order and the
cell that made it) and `champ_select_member` (cell, champion, position, spells,
and puuid only when the client shows it). lolstat never tries to reveal names
the client hides.

### Live observation

| table | notes |
|---|---|
| `live_sessions` | one row per game watched live; `game_id` links to `match` once details arrive |
| `snapshots` | the user's own state every 5 s (gold, CS, KDA, team item gold, `skills`: Q/W/E/R levels as JSON) |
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
WHERE e.relation = 'enemy' GROUP BY c.name -- v_encounter already leaves remakes out HAVING games >= 3 ORDER BY win_pct;

-- Gold difference to my lane opponent at 10 minutes
SELECT me.match_id, fm.total_gold - fo.total_gold AS gold_diff_10
FROM v_my_participation me
JOIN match_participant opp ON opp.match_id = me.match_id AND opp.team_id <> me.team_id AND opp.position = me.position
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

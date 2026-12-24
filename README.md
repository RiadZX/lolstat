# lolstat

[![Certified AI Slop Pro Max](https://narusenia.github.io/ai-slop-badge/badges/ai-slop-deluxe-clean.svg)](https://narusenia.github.io/ai-slop-badge/)

![lolstat demo: animated intro, match history, full match drill-down with map and build, player dossiers, command palette, trends](docs/media/demo.gif)

<sub>Recorded with demo data (`lolstat --demo`). Re-record with [VHS](https://github.com/charmbracelet/vhs): `vhs docs/media/demo.tape`.</sub>

A terminal dashboard for League of Legends, made for a second screen. It records
every game it sees into a local SQLite database, so the more you play, the more it
can show: trends, per-champion stats, live benchmarks against your own history,
LP over time and per-game connection quality.

It only uses data on your own PC:

| Source | What it gives | When |
|---|---|---|
| Live Client Data API (`127.0.0.1:2999`) | scoreboard, your stats, items, kill feed | during a match |
| League client API (via `lockfile`) | profile, rank, match history, champion/item names | while the client is open |
| `Logs/GameLogs/*/…_netstats.csv` | ping, jitter, packet loss every 10 s | every match, including old ones |

No Riot API key, no memory reading, nothing that touches the game itself.

## Run

```powershell
go build -o lolstat.exe ./cmd/lolstat

.\lolstat.exe            # dashboard
.\lolstat.exe --demo     # try it with simulated data (separate demo.db)
.\lolstat.exe collect    # record without the dashboard
.\lolstat.exe stats      # text summary
.\lolstat.exe export > games.csv
.\lolstat.exe query "SELECT * FROM v_player_relationship ORDER BY games DESC LIMIT 20"
.\lolstat.exe rebuild   # re-derive every match table from the stored raw documents
```

## Data

lolstat records every player in every game (teammates and opponents, by their
permanent account id), full match stats for all ten, minute-by-minute
timelines with every event, champion select, all ten players every 5 seconds
while you play, and the raw payload of everything, so the data can be
re-read in new ways later. See [docs/DATA.md](docs/DATA.md) for the model
and example queries (players you keep meeting, win rate per enemy champion,
gold difference at 10 minutes, whether lag costs you games).

### How data flows

Everything is stored as received first, then parsed into tables, so the
tables can be rebuilt from the raw data at any time.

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

### The full ontology

Every table and how they link. Solid lines are foreign keys; dotted lines are
looser links (parsed from, or matched by game id). Players are identified by
their permanent PUUID, so name changes never split a player's history.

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

## Backups

The database is never part of this repository. To keep it in sync with a
private repository of your own, run once:

```powershell
gh repo create lolstat-data --private
.\lolstat.exe --backup-repo https://github.com/<you>/lolstat-data.git
```

The URL is remembered. From then on, while the dashboard or `collect` runs,
lolstat pushes a snapshot whenever new data has come in (at most every 10
minutes, never during a game) and once more on exit. Each snapshot is a
consistent copy of the database, gzipped and split into parts under GitHub's
file size limit, and it replaces the previous commit, so the repository stays
the size of one snapshot. Push uses your normal git credentials.

```powershell
.\lolstat.exe backup                  # push a snapshot now
.\lolstat.exe restore --backup-repo URL   # download it on a new machine
.\lolstat.exe --backup-repo off       # stop backing up
```

Demo data is never backed up.

Flags: `--league-dir` (default `C:\Riot Games\League of Legends`), `--data-dir`
(default `%APPDATA%\lolstat`). The same can be set with `LOLSTAT_LEAGUE_DIR` and
`LOLSTAT_DATA_DIR`. The terminal must be at least 90×26. If colours look
washed out (some terminals don't announce truecolor support), set
`LOLSTAT_TRUECOLOR=1`; `--no-intro` skips the intro.

## OP.GG

Champion stats (builds, runes, skill order, counters, win rates by rank) come from OP.GG's public MCP endpoint (`https://mcp-api.op.gg/mcp`), filtered to your own rank tier. lolstat sends only champion names, positions and a rank tier, never your name or anything else about you. The tier list and each champion page are fetched at most once a day, cached in the database (raw, as `opgg.lanemeta` and `opgg.champion` documents) and still shown when offline. Start with `--offline` to never go online.

Writing to the client (hover, lock in, ban, rune page, summoner spells) happens only on your key press. Lock in and ban need the key twice. Rune pages: lolstat only ever replaces a page it made itself (named `lolstat …`); with no free slot it says so instead of touching your pages.

## Pages

Press `?` on any page for a guide to it: what it shows, where the numbers come from, how to read them and every key it takes.

1. **Overview**: profile, rank (Solo or Flex, whichever you play or filter), headline stats with last-10 deltas, form, rolling win rate, LP chart, top champions, recent games, insights
2. **Live**: switches on automatically in game; scoreboard with item-gold bars, your record against each enemy champion and with each ally, players you've met before; `s` scouts the lobby through the League client (solo rank, season record, last 20 games, streak, how often they play their champion); your past builds on your champion and against your lane opponent; your champion's stats, CS against your own average at the same minute, kill feed and live ping
3. **Champions**: sortable table and per-champion deep dive: lane matchups, build order, vision (wards placed/killed/control vs your lane opponent), recent games
4. **History**: every game; open one for scoreboard, map, timeline and build
5. **Trends**: rolling win rate, KDA, CS/min and damage/min, plus win rate by time of day, weekday, game length and role
6. **Network**: connection quality for every match, from League's own logs
7. **Players**: everyone you've played with or against
8. **Draft**: opens by itself in champion select and works as a remote for it. Browse your pool for your position (best fit ★, taken picks struck out) or search every champion with `/`; each shows your record and OP.GG's page for your rank: win/pick/ban rate, core items, boots, 4th to 6th item options with win rates, runes, spells, a skill order grid, and good and bad matchups. `⏎` hovers the champion in the client, `L` twice locks it in (or bans it on your ban turn, with ban suggestions from the lane opponents you lose to and the counters of your pick), `R` saves OP.GG's rune page and selects it, `F` sets OP.GG's summoner spells with Flash on the key you keep it on. Also your record with each ally's champion and against each enemy pick, teammates' rank and games on their pick, and your recent games on the champion
9. **Meta**: OP.GG's tier list for each lane (tier, win, pick and ban rate, games, rank movement) with your own record on every champion, and OP.GG's build, runes, skills and matchups at your rank for the selected one. `s` switches to the meta of your own lobbies: every player in your recorded games, with their builds, runes and matchups

**Counters** (`c` on the Meta tab, on the Draft page or in a champion's deep dive): every lane opponent with the champion's win rate against it on OP.GG and your own record in that matchup, counters and best matchups apart (`t`). For the selected opponent: who has the lane advantage and OP.GG's advice on how to play it, the runes and boots players take into it with their win rates, and the champions that beat it, yours first, to pick into it instead (`→` then `⏎` opens their counters).

Player lookup: open the command palette (`ctrl+k`) and type any Riot ID with its tag, like `Name#EUW`, then pick "Look up". It shows their solo and flex rank, last 20 games, champions, streak and the games you've shared, all read from the League client.

Keys: `tab`/`1-9` switch pages, `f` queue filter, `r` sync now, `?` help, `q` quit.
Mouse: click tabs, scroll lists.

## Layout

```
cmd/lolstat           entry point and subcommands
internal/model        plain data types shared by everything
internal/source/      one package per data source (liveclient, lcu, netlog)
internal/ingest       raw documents -> normalized match ontology (and rebuild)
internal/collector    polls sources, writes the store, emits bus messages
internal/bus          messages from the collector to whoever listens
internal/store        SQLite persistence
internal/backup       snapshot the database to a private git repository
internal/analytics    pure functions: summaries, rolling trends, buckets, insights
internal/demo         simulated game and client implementing the source interfaces
internal/ui           Bubble Tea root model (tabs, keys, mouse)
internal/ui/pages     one file per page, each implementing pages.Page
internal/ui/widgets   panels, tables, bars, sparklines and charts
internal/ui/theme     colours and styles
```

### Adding a page

Write a type with `Title()`, `Update(msg, ctx)`, `View(ctx, w, h)` and `Help()`,
then add it to the list in `cmd/lolstat/main.go`. Shared data (games, live
state, network sessions, rank history) is on `pages.Context`.

### Adding a data source

Make it a package under `internal/source`, add a loop to the collector that
stores what it reads and sends a `bus` message, and add a table to the store's
schema if it needs one.

## Tests

`go test ./...` covers the analytics, the netstats parser, the ingest
parsers (round trip, renames, dedupe, rebuild), and a render test
that draws every page with demo data at two sizes and checks each frame fits
the terminal exactly. Set `LOLSTAT_RENDER_DIR` to save the frames.

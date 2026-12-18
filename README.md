# lolstat

[![Certified AI Slop Pro Max](https://narusenia.github.io/ai-slop-badge/badges/ai-slop-deluxe-clean.svg)](https://narusenia.github.io/ai-slop-badge/)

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
`LOLSTAT_DATA_DIR`. The terminal must be at least 90×26.

## Pages

1. **Overview**: profile, rank, headline stats with last-10 deltas, form, rolling win rate, LP chart, top champions, recent games, insights
2. **Live**: switches on automatically in game; scoreboard with item-gold bars, your champion's stats, CS against your own average at the same minute, charts for CS, gold lead and gold, kill feed and live ping
3. **Champions**: sortable table and per-champion detail
4. **History**: every game, compared with your averages, plus a minute-by-minute chart for games lolstat watched live
5. **Trends**: rolling win rate, KDA, CS/min and damage/min, plus win rate by time of day, weekday, game length and role
6. **Network**: connection quality for every match, from League's own logs

Keys: `tab`/`1-6` switch pages, `f` queue filter, `r` sync now, `?` help, `q` quit.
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

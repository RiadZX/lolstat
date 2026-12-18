package store

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/RiadZX/lolstat/internal/model"
)

// ---- raw documents ----

// SaveRaw stores a payload exactly as received. An identical body for the same
// source and key is stored only once; inserted reports whether it was new.
func (s *Store) SaveRaw(source, key string, body []byte, at time.Time) (id int64, inserted bool, err error) {
	sum := sha256.Sum256(body)
	h := hex.EncodeToString(sum[:])
	res, err := s.db.Exec(`INSERT OR IGNORE INTO raw_document(source, key, fetched_at, sha256, body) VALUES(?,?,?,?,?)`,
		source, key, at.UnixMilli(), h, string(body))
	if err != nil {
		return 0, false, err
	}
	if n, _ := res.RowsAffected(); n > 0 {
		id, _ = res.LastInsertId()
		return id, true, nil
	}
	err = s.db.QueryRow(`SELECT id FROM raw_document WHERE source=? AND key=? AND sha256=?`, source, key, h).Scan(&id)
	return id, false, err
}

// RawDoc is one stored raw document.
type RawDoc struct {
	ID        int64
	Source    string
	Key       string
	FetchedAt time.Time
	Body      []byte
}

// LatestRaw calls fn with the newest document for every key of a source.
func (s *Store) LatestRaw(source string, fn func(RawDoc) error) error {
	rows, err := s.db.Query(`SELECT id, source, key, fetched_at, body FROM raw_document r
		WHERE source=? AND fetched_at = (SELECT MAX(fetched_at) FROM raw_document x WHERE x.source=r.source AND x.key=r.key)
		ORDER BY fetched_at`, source)
	if err != nil {
		return err
	}
	var docs []RawDoc
	for rows.Next() {
		var d RawDoc
		var ms int64
		var body string
		if err := rows.Scan(&d.ID, &d.Source, &d.Key, &ms, &body); err != nil {
			rows.Close()
			return err
		}
		d.FetchedAt = time.UnixMilli(ms)
		d.Body = []byte(body)
		docs = append(docs, d)
	}
	rows.Close()
	for _, d := range docs {
		if err := fn(d); err != nil {
			return err
		}
	}
	return nil
}

// ---- fetch bookkeeping ----

func (s *Store) LogFetch(kind, key string, fetchErr error) {
	ok, msg := 1, ""
	if fetchErr != nil {
		ok, msg = 0, fetchErr.Error()
	}
	_, _ = s.db.Exec(`INSERT INTO fetch_log VALUES(?,?,1,?,?,?)
		ON CONFLICT(kind, key) DO UPDATE SET attempts=attempts+1, last_at=excluded.last_at, ok=excluded.ok, error=excluded.error`,
		kind, key, time.Now().Unix(), ok, msg)
}

// MissingMatchDetails returns recent games with no full match record yet,
// skipping ones that failed three times.
func (s *Store) MissingMatchDetails(limit int) ([]int64, error) {
	return s.ids(`SELECT g.game_id FROM games g
		WHERE g.game_id NOT IN (SELECT game_id FROM match)
		AND NOT EXISTS (SELECT 1 FROM fetch_log f WHERE f.kind='match' AND f.key=CAST(g.game_id AS TEXT) AND f.ok=0 AND f.attempts>=3)
		ORDER BY g.created_at DESC LIMIT ?`, limit)
}

// MissingTimelines returns matches with no timeline yet.
func (s *Store) MissingTimelines(limit int) ([]int64, error) {
	return s.ids(`SELECT m.game_id FROM match m
		WHERE NOT EXISTS (SELECT 1 FROM timeline_frame t WHERE t.match_id = m.match_id)
		AND NOT EXISTS (SELECT 1 FROM fetch_log f WHERE f.kind='timeline' AND f.key=CAST(m.game_id AS TEXT) AND (f.ok=1 OR f.attempts>=3))
		ORDER BY m.created_at DESC LIMIT ?`, limit)
}

func (s *Store) ids(q string, args ...any) ([]int64, error) {
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// MatchIDForGame returns the match id for a game id, or "".
func (s *Store) MatchIDForGame(gameID int64) string {
	var id string
	_ = s.db.QueryRow(`SELECT match_id FROM match WHERE game_id=?`, gameID).Scan(&id)
	return id
}

// ---- accounts and players ----

// MarkAccount records one of the user's own accounts.
func (s *Store) MarkAccount(puuid string) error {
	if puuid == "" {
		return nil
	}
	now := time.Now().Unix()
	_, err := s.db.Exec(`INSERT INTO account VALUES(?,?,?) ON CONFLICT(puuid) DO UPDATE SET last_seen=excluded.last_seen`, puuid, now, now)
	return err
}

func upsertPlayer(tx *sql.Tx, p model.Player, at int64) error {
	if p.PUUID == "" {
		return nil
	}
	if _, err := tx.Exec(`INSERT INTO player VALUES(?,?,?,?,?,?)
		ON CONFLICT(puuid) DO UPDATE SET
			platform=COALESCE(NULLIF(excluded.platform,''), platform),
			summoner_id=COALESCE(NULLIF(excluded.summoner_id,''), summoner_id),
			profile_icon=CASE WHEN excluded.last_seen >= last_seen THEN excluded.profile_icon ELSE profile_icon END,
			first_seen=MIN(first_seen, excluded.first_seen), last_seen=MAX(last_seen, excluded.last_seen)`,
		p.PUUID, p.Platform, p.SummonerID, p.ProfileIcon, at, at); err != nil {
		return err
	}
	if p.GameName == "" {
		return nil
	}
	_, err := tx.Exec(`INSERT INTO player_alias VALUES(?,?,?,?,?)
		ON CONFLICT(puuid, game_name, tag_line) DO UPDATE SET
			first_seen=MIN(first_seen, excluded.first_seen), last_seen=MAX(last_seen, excluded.last_seen)`,
		p.PUUID, p.GameName, p.TagLine, at, at)
	return err
}

// ---- matches ----

// SaveMatch replaces everything stored about one match.
func (s *Store) SaveMatch(m model.Match) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck
	created := m.CreatedAt.Unix()
	for _, t := range []string{"match_team", "match_ban", "match_participant"} {
		if _, err := tx.Exec(`DELETE FROM `+t+` WHERE match_id=?`, m.MatchID); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(`INSERT OR REPLACE INTO match VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		m.MatchID, m.GameID, m.Platform, m.QueueID, m.MapID, m.SeasonID, m.Mode, m.Type, m.Version, m.Patch,
		created, int64(m.Duration.Seconds()), time.Now().Unix(), b2i(m.Remake)); err != nil {
		return err
	}
	for _, t := range m.Teams {
		if _, err := tx.Exec(`INSERT INTO match_team VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			m.MatchID, t.TeamID, b2i(t.Win), b2i(t.FirstBlood), b2i(t.FirstTower), b2i(t.FirstBaron), b2i(t.FirstDragon),
			b2i(t.FirstInhibitor), b2i(t.FirstHerald), t.Towers, t.Inhibitors, t.Barons, t.Dragons, t.Heralds, t.Hordes); err != nil {
			return err
		}
	}
	for _, b := range m.Bans {
		if _, err := tx.Exec(`INSERT OR REPLACE INTO match_ban VALUES(?,?,?,?)`, m.MatchID, b.TeamID, b.PickTurn, b.ChampionID); err != nil {
			return err
		}
	}
	for _, p := range m.Participants {
		if err := upsertPlayer(tx, p.Player, created); err != nil {
			return err
		}
		st := p.Stats
		items, _ := json.Marshal(p.Items)
		perks, _ := json.Marshal(p.Perks)
		if _, err := tx.Exec(`INSERT INTO match_participant VALUES(`+placeholders(43)+`)`,
			m.MatchID, p.ParticipantID, p.Player.PUUID, p.TeamID, p.ChampionID, p.Lane, p.Role, p.Spell1, p.Spell2, b2i(p.Win),
			st.Kills, st.Deaths, st.Assists, st.Level, st.CSMinions, st.CSJungle, st.GoldEarned, st.GoldSpent,
			st.DmgChampions, st.DmgTotal, st.DmgTaken, st.DmgMitigated, st.Heal, st.CCTime, st.Vision, st.WardsPlaced, st.WardsKilled, st.ControlWards,
			st.LargestMultiKill, st.LargestSpree, st.Doubles, st.Triples, st.Quadras, st.Pentas, b2i(st.FirstBlood), st.TurretKills, st.InhibitorKills,
			string(items), p.PerkPrimary, p.PerkSub, string(perks), p.RawStats, p.Position); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// SaveTimeline replaces a match's timeline.
func (s *Store) SaveTimeline(matchID string, frames []model.TimelineFrame, events []model.TimelineEvent) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck
	if _, err := tx.Exec(`DELETE FROM timeline_frame WHERE match_id=?`, matchID); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM timeline_event WHERE match_id=?`, matchID); err != nil {
		return err
	}
	fs, err := tx.Prepare(`INSERT OR REPLACE INTO timeline_frame VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`)
	if err != nil {
		return err
	}
	defer fs.Close()
	for _, f := range frames {
		if _, err := fs.Exec(matchID, f.Minute, f.TsMs, f.ParticipantID, f.Level, f.XP, f.CurrentGold, f.TotalGold, f.CSMinions, f.CSJungle, f.X, f.Y); err != nil {
			return err
		}
	}
	es, err := tx.Prepare(`INSERT OR REPLACE INTO timeline_event VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)`)
	if err != nil {
		return err
	}
	defer es.Close()
	for _, e := range events {
		if _, err := es.Exec(matchID, e.Seq, e.TsMs, e.Type, e.ParticipantID, e.KillerID, e.VictimID, e.TeamID, e.ItemID, e.SkillSlot, e.X, e.Y, e.Detail); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// ---- champion select ----

func (s *Store) SaveChampSelect(cs model.ChampSelect, rawID int64) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck
	if _, err := tx.Exec(`INSERT OR REPLACE INTO champ_select VALUES(?,?,?,?,?)`, cs.GameID, time.Now().Unix(), cs.QueueID, cs.MyCell, rawID); err != nil {
		return err
	}
	for _, t := range []string{"champ_select_action", "champ_select_member"} {
		if _, err := tx.Exec(`DELETE FROM `+t+` WHERE game_id=?`, cs.GameID); err != nil {
			return err
		}
	}
	for _, a := range cs.Actions {
		if _, err := tx.Exec(`INSERT OR REPLACE INTO champ_select_action VALUES(?,?,?,?,?,?,?,?)`,
			cs.GameID, a.ActionID, a.Turn, a.ActorCell, a.Type, a.ChampionID, b2i(a.Ally), b2i(a.Completed)); err != nil {
			return err
		}
	}
	for _, m := range cs.Members {
		if _, err := tx.Exec(`INSERT OR REPLACE INTO champ_select_member VALUES(?,?,?,?,?,?,?,?)`,
			cs.GameID, m.CellID, m.Team, m.ChampionID, m.Position, m.Spell1, m.Spell2, m.PUUID); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// ---- live players ----

func (s *Store) SaveLivePlayers(session int64, ps []model.LivePlayer) error {
	for _, p := range ps {
		if _, err := s.db.Exec(`INSERT OR REPLACE INTO live_player VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			session, p.Slot, p.RiotID, p.Champion, p.Team, p.Position, b2i(p.IsBot), p.SkinID, p.Spell1, p.Spell2,
			p.Keystone, p.PrimaryTree, p.SecondaryTree); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) SaveLivePlayerSnapshots(session int64, ps []model.LivePlayerSnapshot) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck
	for _, p := range ps {
		items, _ := json.Marshal(p.Items)
		if _, err := tx.Exec(`INSERT OR REPLACE INTO live_player_snapshot VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			session, p.GameTime, p.Slot, p.Level, p.Kills, p.Deaths, p.Assists, p.CS, p.WardScore, p.ItemGold,
			string(items), b2i(p.IsDead), p.Respawn); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// ---- questions ----

// Encounters returns the players met most often.
func (s *Store) Encounters(limit int) ([]model.Encounter, error) {
	rows, err := s.db.Query(`SELECT puuid, COALESCE(riot_id, ''), games_with, wins_with, games_against, wins_against, first_met, last_met
		FROM v_player_relationship ORDER BY games DESC, last_met DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.Encounter
	for rows.Next() {
		var e model.Encounter
		var first, last int64
		if err := rows.Scan(&e.PUUID, &e.Name, &e.GamesWith, &e.WinsWith, &e.GamesAgainst, &e.WinsAgainst, &first, &last); err != nil {
			return nil, err
		}
		e.FirstMet, e.LastMet = time.Unix(first, 0), time.Unix(last, 0)
		out = append(out, e)
	}
	return out, rows.Err()
}

// Query runs any read-only SQL and returns column names and rows as text.
func (s *Store) Query(q string, args ...any) ([]string, [][]string, error) {
	trim := strings.ToUpper(strings.TrimSpace(q))
	if !strings.HasPrefix(trim, "SELECT") && !strings.HasPrefix(trim, "WITH") && !strings.HasPrefix(trim, "PRAGMA") {
		return nil, nil, fmt.Errorf("only SELECT, WITH and PRAGMA queries are allowed")
	}
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	cols, _ := rows.Columns()
	var out [][]string
	for rows.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, nil, err
		}
		row := make([]string, len(cols))
		for i, v := range vals {
			switch x := v.(type) {
			case nil:
				row[i] = ""
			case []byte:
				row[i] = string(x)
			default:
				row[i] = fmt.Sprint(x)
			}
		}
		out = append(out, row)
	}
	return cols, out, rows.Err()
}

// OntologyCounts reports how much of the match ontology is filled.
type OntologyCounts struct {
	RawDocs, Players, Aliases, Matches, Participants, Frames, Events, ChampSelects, LivePlayerSnaps int
}

func (s *Store) OntologyCounts() OntologyCounts {
	var c OntologyCounts
	q := func(sql string, dst *int) { _ = s.db.QueryRow(sql).Scan(dst) }
	q(`SELECT COUNT(*) FROM raw_document`, &c.RawDocs)
	q(`SELECT COUNT(*) FROM player`, &c.Players)
	q(`SELECT COUNT(*) FROM player_alias`, &c.Aliases)
	q(`SELECT COUNT(*) FROM match`, &c.Matches)
	q(`SELECT COUNT(*) FROM match_participant`, &c.Participants)
	q(`SELECT COUNT(*) FROM timeline_frame`, &c.Frames)
	q(`SELECT COUNT(*) FROM timeline_event`, &c.Events)
	q(`SELECT COUNT(*) FROM champ_select`, &c.ChampSelects)
	q(`SELECT COUNT(*) FROM live_player_snapshot`, &c.LivePlayerSnaps)
	return c
}

// VacuumInto writes a consistent, compacted copy of the database to path.
// It is safe while other connections are writing.
func (s *Store) VacuumInto(path string) error {
	_, err := s.db.Exec(`VACUUM INTO ?`, path)
	return err
}

// Fingerprint changes whenever collected data changes; it is cheap to compute.
func (s *Store) Fingerprint() string {
	var a, b, c, d, e int64
	_ = s.db.QueryRow(`SELECT (SELECT COALESCE(MAX(id),0) FROM raw_document), (SELECT COUNT(*) FROM games),
		(SELECT COUNT(*) FROM snapshots), (SELECT COUNT(*) FROM net_samples), (SELECT COUNT(*) FROM rank_history)`).Scan(&a, &b, &c, &d, &e)
	return fmt.Sprintf("%d-%d-%d-%d-%d", a, b, c, d, e)
}

// laneSQL and roleSQL give a participant's lane and role for display and
// pairing: the inferred position when there is one, otherwise the client's
// guess. a is the match_participant table alias.
func laneSQL(a string) string {
	return `(CASE ` + a + `.position WHEN 'UTILITY' THEN 'BOTTOM' WHEN '' THEN COALESCE(` + a + `.lane,'') ELSE COALESCE(` + a + `.position, ` + a + `.lane, '') END)`
}

func roleSQL(a string) string {
	return `(CASE ` + a + `.position WHEN 'UTILITY' THEN 'SUPPORT' WHEN 'BOTTOM' THEN 'CARRY' WHEN 'JUNGLE' THEN 'NONE'
		WHEN 'TOP' THEN 'SOLO' WHEN 'MIDDLE' THEN 'SOLO' ELSE COALESCE(` + a + `.role,'') END)`
}

// gamesCols are the games-table columns lane, role and remake as the rest of
// lolstat should see them: from the full match record when it exists (inferred
// position, explicit remake flag), otherwise from the games row itself. The
// games table must be unaliased ("games").
var gamesCols = `COALESCE((SELECT ` + laneSQL("mp") + ` FROM match_participant mp JOIN match m ON m.match_id = mp.match_id
		JOIN account ac ON ac.puuid = mp.puuid WHERE m.game_id = games.game_id AND COALESCE(mp.position,'') <> ''), games.lane, ''),
	COALESCE((SELECT ` + roleSQL("mp") + ` FROM match_participant mp JOIN match m ON m.match_id = mp.match_id
		JOIN account ac ON ac.puuid = mp.puuid WHERE m.game_id = games.game_id AND COALESCE(mp.position,'') <> ''), games.role, ''),
	COALESCE((SELECT m.remake FROM match m WHERE m.game_id = games.game_id), games.duration < ` + remakeSecondsSQL + `, 0)`

// remakeSecondsSQL: games shorter than this are remakes when no explicit flag is known.
const remakeSecondsSQL = "240"

// NeedsRederive reports whether stored matches predate fields derived at
// ingest (inferred positions, the remake flag), so they must be re-read from
// their raw documents.
func (s *Store) NeedsRederive() bool {
	var n int
	_ = s.db.QueryRow(`SELECT (SELECT COUNT(*) FROM match_participant WHERE position IS NULL) + (SELECT COUNT(*) FROM match WHERE remake IS NULL)`).Scan(&n)
	return n > 0
}

func placeholders(n int) string {
	return strings.TrimSuffix(strings.Repeat("?,", n), ",")
}

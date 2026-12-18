package ingest

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/RiadZX/lolstat/internal/store"
)

// A trimmed match document in the League client's format, including its quirks:
// "Win"/"Fail" strings, the "firstDargon" spelling and summonerName without gameName.
const matchDoc = `{
 "gameId": 7234567890, "platformId": "EUW1", "gameCreation": 1766011542000, "gameDuration": 1553,
 "queueId": 420, "mapId": 11, "seasonId": 15, "gameVersion": "16.24.712.4512", "gameMode": "CLASSIC", "gameType": "MATCHED_GAME",
 "teams": [
  {"teamId": 100, "win": "Win", "firstBlood": true, "firstDargon": true, "towerKills": 9, "bans": [{"championId": 157, "pickTurn": 1}]},
  {"teamId": 200, "win": "Fail", "towerKills": 2, "bans": [{"championId": 238, "pickTurn": 6}]}
 ],
 "participants": [
  {"participantId": 1, "teamId": 100, "championId": 222, "spell1Id": 4, "spell2Id": 7,
   "stats": {"win": true, "kills": 9, "deaths": 2, "assists": 7, "totalMinionsKilled": 210, "neutralMinionsKilled": 12,
             "item0": 6672, "item6": 3363, "perk0": 8008, "perkPrimaryStyle": 8000, "someNewField": 42},
   "timeline": {"lane": "BOTTOM", "role": "DUO_CARRY"}},
  {"participantId": 6, "teamId": 200, "championId": 412,
   "stats": {"win": false, "kills": 1, "deaths": 8}, "timeline": {"lane": "BOTTOM", "role": "DUO_SUPPORT"}}
 ],
 "participantIdentities": [
  {"participantId": 1, "player": {"puuid": "me", "gameName": "You", "tagLine": "EUW", "platformId": "EUW1"}},
  {"participantId": 6, "player": {"puuid": "them", "summonerName": "OldName", "platformId": "EUW1"}}
 ]
}`

const timelineDoc = `{"frames": [
 {"timestamp": 0, "participantFrames": {"1": {"participantId": 1, "level": 1, "totalGold": 500, "position": {"x": 500, "y": 400}}}, "events": []},
 {"timestamp": 60000, "participantFrames": {"1": {"participantId": 1, "level": 2, "totalGold": 820, "minionsKilled": 4}},
  "events": [{"type": "CHAMPION_KILL", "timestamp": 61234, "killerId": 1, "victimId": 6, "position": {"x": 9000, "y": 2000}},
             {"type": "WARD_PLACED", "timestamp": 62000, "creatorId": 6, "wardType": "YELLOW_TRINKET"}]}
]}`

const champSelectDoc = `{"gameId": 7234567890, "localPlayerCellId": 2,
 "actions": [[{"id": 1, "actorCellId": 2, "championId": 157, "type": "ban", "completed": true, "isAllyAction": true}],
             [{"id": 7, "actorCellId": 2, "championId": 222, "type": "pick", "completed": true, "isAllyAction": true}]],
 "myTeam": [{"cellId": 2, "championId": 222, "assignedPosition": "bottom", "spell1Id": 4, "spell2Id": 7, "puuid": "me"}],
 "theirTeam": [{"cellId": 7, "championId": 412, "puuid": ""}]}`

func TestIngestRoundTrip(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.MarkAccount("me"); err != nil {
		t.Fatal(err)
	}
	m, err := MatchDetail(st, []byte(matchDoc), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if m.MatchID != "EUW1_7234567890" || m.Patch != "16.24" || len(m.Participants) != 2 {
		t.Fatalf("match %+v", m)
	}
	if !m.Teams[0].Win || m.Teams[1].Win || !m.Teams[0].FirstDragon {
		t.Fatalf("teams %+v", m.Teams)
	}
	if m.Participants[1].Player.GameName != "OldName" || m.Participants[0].Stats.CSJungle != 12 {
		t.Fatalf("participants %+v", m.Participants)
	}
	if err := Timeline(st, 7234567890, []byte(timelineDoc), time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err := ChampSelect(st, []byte(champSelectDoc), time.Now()); err != nil {
		t.Fatal(err)
	}

	// fields not broken out are still queryable
	_, rows, err := st.Query(`SELECT json_extract(stats, '$.someNewField') FROM match_participant WHERE puuid='me'`)
	if err != nil || len(rows) != 1 || rows[0][0] != "42" {
		t.Fatalf("json_extract: %v %v", rows, err)
	}
	enc, err := st.Encounters(10)
	if err != nil || len(enc) != 1 || enc[0].GamesAgainst != 1 || enc[0].WinsAgainst != 1 || enc[0].Name != "OldName" {
		t.Fatalf("encounters %+v %v", enc, err)
	}
	_, rows, _ = st.Query(`SELECT type, participant_id FROM timeline_event ORDER BY seq`)
	if len(rows) != 2 || rows[1][1] != "6" {
		t.Fatalf("events %v", rows)
	}
	_, rows, _ = st.Query(`SELECT COUNT(*) FROM champ_select_action WHERE game_id=7234567890`)
	if rows[0][0] != "2" {
		t.Fatalf("champ select actions %v", rows)
	}

	// storing the same document twice keeps one raw copy
	if _, err := MatchDetail(st, []byte(matchDoc), time.Now()); err != nil {
		t.Fatal(err)
	}
	_, rows, _ = st.Query(`SELECT COUNT(*) FROM raw_document WHERE source='lcu.match'`)
	if rows[0][0] != "1" {
		t.Fatalf("raw dedupe: %v", rows)
	}

	// a player's new name is added as an alias, and the latest wins
	renamed := []byte(`{"gameId": 7234567999, "platformId": "EUW1", "gameCreation": 1766111542000, "gameDuration": 1500,
	 "participants": [{"participantId": 1, "teamId": 100, "stats": {"win": false}}, {"participantId": 2, "teamId": 100, "stats": {"win": false}}],
	 "participantIdentities": [{"participantId": 1, "player": {"puuid": "me"}},
	   {"participantId": 2, "player": {"puuid": "them", "gameName": "NewName", "tagLine": "999"}}]}`)
	if _, err := MatchDetail(st, renamed, time.Now()); err != nil {
		t.Fatal(err)
	}
	enc, _ = st.Encounters(10)
	if enc[0].Name != "NewName#999" || enc[0].GamesWith != 1 || enc[0].GamesAgainst != 1 {
		t.Fatalf("after rename %+v", enc)
	}

	// rebuild from raw reproduces everything
	m2, t2, c2, err := Rebuild(st)
	if err != nil || m2 != 2 || t2 != 1 || c2 != 1 {
		t.Fatalf("rebuild %d %d %d %v", m2, t2, c2, err)
	}
}

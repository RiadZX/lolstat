package store_test

import (
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/RiadZX/lolstat/internal/demo"
	"github.com/RiadZX/lolstat/internal/store"
)

var (
	seedOnce  sync.Once
	seedStore *store.Store
	seedErr   error
)

// seeded returns one demo database shared by the tests in this file (they only read it).
func seeded(t *testing.T) *store.Store {
	t.Helper()
	seedOnce.Do(func() {
		dir, err := os.MkdirTemp("", "lolstat-store-test")
		if err != nil {
			seedErr = err
			return
		}
		seedStore, seedErr = store.Open(filepath.Join(dir, "t.db"))
		if seedErr == nil {
			seedErr = demo.Seed(seedStore)
		}
	})
	if seedErr != nil {
		t.Fatal(seedErr)
	}
	return seedStore
}

func TestMatchBrief(t *testing.T) {
	st := seeded(t)
	games, _ := st.Games()
	g := games[0]
	b, ok, err := st.MatchBriefByGame(g.GameID)
	if err != nil || !ok {
		t.Fatalf("brief: ok=%v err=%v", ok, err)
	}
	if len(b.Players) != 10 {
		t.Fatalf("players = %d", len(b.Players))
	}
	mine := 0
	for _, p := range b.Players {
		if p.Me {
			mine++
			if p.Champion != g.Champion || p.Kills != g.Kills {
				t.Errorf("my row = %+v, game %+v", p, g)
			}
		}
		if p.RiotID == "" {
			t.Errorf("player %d has no name", p.ParticipantID)
		}
	}
	if mine != 1 {
		t.Errorf("my rows = %d", mine)
	}
	if len(b.GoldDiff) < 15 {
		t.Errorf("gold diff has %d points", len(b.GoldDiff))
	}
	if b.Known() == 0 {
		t.Error("newest game should contain someone met before (demo has regulars)")
	}
	if _, ok, _ := st.MatchBriefByGame(1); ok {
		t.Error("unknown game should not be ok")
	}

	met, err := st.MetBeforeCounts()
	if err != nil {
		t.Fatal(err)
	}
	if met[g.GameID] != b.Known() {
		t.Errorf("MetBeforeCounts = %d, brief says %d", met[g.GameID], b.Known())
	}
	oldest := games[len(games)-1]
	if met[oldest.GameID] != 0 {
		t.Errorf("nobody can be met before the first game, got %d", met[oldest.GameID])
	}
}

func TestChampMatches(t *testing.T) {
	st := seeded(t)
	games, _ := st.Games()
	want := 0
	for _, g := range games {
		if g.Champion == "Jinx" {
			want++
		}
	}
	rows, err := st.ChampMatches(games[0].ChampionID)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) == 0 {
		t.Fatal("no rows")
	}
	jinxID := 0
	for _, g := range games {
		if g.Champion == "Jinx" {
			jinxID = g.ChampionID
		}
	}
	rows, err = st.ChampMatches(jinxID)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != want {
		t.Fatalf("rows = %d, want %d", len(rows), want)
	}
	withOpp, withItems := 0, 0
	for i, r := range rows {
		if len(r.Enemies) != 5 || len(r.Allies) != 4 {
			t.Fatalf("row %d: %d enemies %d allies", i, len(r.Enemies), len(r.Allies))
		}
		if i > 0 && r.CreatedAt.After(rows[i-1].CreatedAt) {
			t.Fatal("not newest first")
		}
		if r.LaneOpp != 0 {
			withOpp++
		}
		if len(r.Items) > 0 {
			withItems++
		}
	}
	if withOpp == 0 {
		t.Error("no lane opponents found")
	}
	ms := store.Matchups(rows, nil, true)
	total := 0
	for _, m := range ms {
		total += m.Games
	}
	if total != withOpp {
		t.Errorf("lane matchups cover %d games, want %d", total, withOpp)
	}
	all := store.Matchups(rows, nil, false)
	total = 0
	for _, m := range all {
		total += m.Games
	}
	if total != 5*len(rows) {
		t.Errorf("enemy matchups cover %d, want %d", total, 5*len(rows))
	}
	none := store.Matchups(rows, func(int64) bool { return false }, false)
	if len(none) != 0 {
		t.Error("keep filter ignored")
	}
	stats, n := store.BuildStats(rows, nil)
	if n != withItems {
		t.Errorf("build matches %d, want %d", n, withItems)
	}
	order := store.BuildOrder(stats, 0, 3)
	for i := 1; i < len(order); i++ {
		if order[i].AvgMin < order[i-1].AvgMin {
			t.Error("build order not by time")
		}
	}
}

func TestLiveIntel(t *testing.T) {
	st := seeded(t)
	encs, err := st.Encounters(3)
	if err != nil || len(encs) == 0 {
		t.Fatal(err)
	}
	top := encs[0]
	got, err := st.LiveIntel([]string{top.Name, "Nobody#0000", "You#DEMO", ""})
	if err != nil {
		t.Fatal(err)
	}
	in, ok := got[top.Name]
	if !ok {
		t.Fatalf("%q not found in %v", top.Name, got)
	}
	if in.Games != top.GamesWith+top.GamesAgainst || in.Wins()+in.Losses() != in.Games {
		t.Errorf("intel %+v vs encounter %+v", in, top)
	}
	if _, ok := got["Nobody#0000"]; ok {
		t.Error("unknown player matched")
	}
	if _, ok := got["You#DEMO"]; ok {
		t.Error("the user is not someone they met")
	}
	name, _ := store.SplitRiotID(top.Name)
	if got, _ := st.LiveIntel([]string{name}); len(got) != 1 {
		t.Error("name without tag should still match")
	}

	rec, err := st.RecentEncounters(5, 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(rec) == 0 {
		t.Fatal("no recent encounters in demo data")
	}
	seen := map[string]bool{}
	for _, r := range rec {
		if r.Games < 2 || seen[r.PUUID] || r.GameID == 0 || r.ChampionID == 0 {
			t.Errorf("bad encounter %+v", r)
		}
		seen[r.PUUID] = true
	}
}

package store_test

import (
	"path/filepath"
	"testing"

	"github.com/RiadZX/lolstat/internal/demo"
	"github.com/RiadZX/lolstat/internal/store"
)

func TestLoadMatchView(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := demo.Seed(st); err != nil {
		t.Fatal(err)
	}
	games, err := st.Games()
	if err != nil || len(games) == 0 {
		t.Fatal("no games", err)
	}
	g := games[0]

	v, err := st.LoadMatchView("", g.GameID)
	if err != nil {
		t.Fatal(err)
	}
	if !v.Found || v.MatchID == "" {
		t.Fatalf("match not found for game %d", g.GameID)
	}
	if len(v.Players) != 10 || len(v.Teams) != 2 {
		t.Fatalf("got %d players, %d teams", len(v.Players), len(v.Teams))
	}
	me := v.Player(v.SelfPID)
	if me == nil || !me.Self {
		t.Fatal("own participant not marked")
	}
	if me.Kills != g.Kills || me.ChampionID != g.ChampionID {
		t.Errorf("own row %d kills champ %d, want %d / %d", me.Kills, me.ChampionID, g.Kills, g.ChampionID)
	}
	if v.Game == nil || v.Game.GameID != g.GameID {
		t.Error("games row not attached")
	}
	if v.Minutes() == 0 || len(v.Events) == 0 {
		t.Error("no timeline loaded")
	}
	if f := v.Frame(1, 3); f.ParticipantID != 3 || f.Minute != 1 || f.TotalGold == 0 {
		t.Errorf("frame lookup: %+v", f)
	}
	met := 0
	for _, p := range v.Players {
		if p.RiotID == "" {
			t.Errorf("participant %d has no name", p.ParticipantID)
		}
		met += p.OtherGames
		if p.MetBefore > p.OtherGames {
			t.Errorf("met before %d > other games %d", p.MetBefore, p.OtherGames)
		}
	}
	if met == 0 {
		t.Error("expected some repeat encounters in demo data")
	}

	// by match id gives the same match
	v2, err := st.LoadMatchView(v.MatchID, 0)
	if err != nil || !v2.Found || v2.GameID != g.GameID {
		t.Fatalf("lookup by match id: %v found=%v game=%d", err, v2.Found, v2.GameID)
	}

	// unknown game: not found, no error
	v3, err := st.LoadMatchView("", 42)
	if err != nil || v3.Found || v3.Game != nil {
		t.Fatalf("unknown game: %v %+v", err, v3.Found)
	}
}

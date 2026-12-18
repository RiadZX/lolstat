package analytics

import (
	"testing"
	"time"

	"github.com/RiadZX/lolstat/internal/model"
)

func TestStreaks(t *testing.T) {
	// newest first: W W L L L W
	got := Streaks(games(true, true, false, false, false, true))
	want := []int{2, 1, -3, -2, -1, 1}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("Streaks = %v, want %v", got, want)
		}
	}
}

func TestSortGames(t *testing.T) {
	gs := games(true, false, true)
	gs[1].Kills = 20
	s := OrderGames(gs, GameByKDA, false)
	if s[0].Kills != 20 {
		t.Errorf("KDA sort: %+v", s[0])
	}
	if gs[0].Kills != 5 {
		t.Error("input modified")
	}
	s = OrderGames(gs, GameByDate, true)
	if !s[0].CreatedAt.Before(s[2].CreatedAt) {
		t.Error("ascending date sort")
	}
	if GameByGold.Next() != GameByDate {
		t.Error("sort should wrap")
	}
}

func TestMatchSearch(t *testing.T) {
	g := model.Game{Champion: "Kai'Sa", Win: true, QueueID: 420, Mode: "CLASSIC", Lane: "BOTTOM", Role: "DUO_CARRY",
		CreatedAt: time.Date(2026, 12, 3, 21, 5, 0, 0, time.Local), MultiKill: 5}
	for q, want := range map[string]bool{
		"": true, "kai": true, "KAI solo": true, "w": true, "l": false, "loss": false, "dec 3": true, "penta": true,
		"aram": false, "bottom": true, "thu": true, "jinx": false,
	} {
		if got := MatchSearch(g, q); got != want {
			t.Errorf("MatchSearch(%q) = %v, want %v", q, got, want)
		}
	}
}

func TestSession(t *testing.T) {
	now := time.Date(2026, 12, 18, 22, 0, 0, 0, time.Local)
	at := func(h int) model.Game {
		return model.Game{CreatedAt: now.Add(-time.Duration(h) * time.Hour), Duration: 30 * time.Minute}
	}
	s, today := Session([]model.Game{at(1), at(3), at(30)}, now)
	if !today || len(s) != 2 {
		t.Errorf("today: %d %v", len(s), today)
	}
	s, today = Session([]model.Game{at(25), at(26), at(27), at(40)}, now)
	if today || len(s) != 3 {
		t.Errorf("last session: %d %v", len(s), today)
	}
	if PlayTime(s) != 90*time.Minute {
		t.Error("play time")
	}
}

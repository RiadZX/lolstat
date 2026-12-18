package analytics

import (
	"testing"
	"time"

	"github.com/RiadZX/lolstat/internal/model"
)

func games(results ...bool) []model.Game {
	var gs []model.Game
	for i, w := range results {
		gs = append(gs, model.Game{Champion: "A", Win: w, Kills: 5, Deaths: 2, Assists: 5, CS: 180,
			Duration: 30 * time.Minute, CreatedAt: time.Date(2026, 12, 1, 20, 0, 0, 0, time.Local).Add(-time.Duration(i) * time.Hour)})
	}
	return gs
}

func TestSummarizeStreakAndRates(t *testing.T) {
	s := Summarize(games(true, true, true, false, true), 20)
	if s.Games != 5 || s.Wins != 4 || s.Streak != 3 {
		t.Fatalf("%+v", s)
	}
	if s.KDA != 5 || s.CSPerMin != 6 {
		t.Fatalf("kda %v cs %v", s.KDA, s.CSPerMin)
	}
	if l := Summarize(games(false, false, true), 0); l.Streak != -2 {
		t.Fatalf("loss streak %d", l.Streak)
	}
}

func TestRollingIsOldestFirst(t *testing.T) {
	// newest first: W L L L -> oldest first L L L W
	r := Rolling(games(true, false, false, false), 2, WinValue)
	want := []float64{0, 0, 0, 50}
	for i := range want {
		if r[i] != want[i] {
			t.Fatalf("got %v want %v", r, want)
		}
	}
}

func TestFilter(t *testing.T) {
	gs := []model.Game{{QueueID: 420}, {QueueID: 450}, {QueueID: 1700}}
	if n := len(Filter(gs, FilterSolo)); n != 1 {
		t.Fatal("solo", n)
	}
	if n := len(Filter(gs, FilterOther)); n != 1 {
		t.Fatal("other", n)
	}
}

package store_test

import (
	"path/filepath"
	"testing"

	"github.com/RiadZX/lolstat/internal/demo"
	"github.com/RiadZX/lolstat/internal/store"
)

func TestPlayerIndexAndDossier(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	// an empty database gives an empty index, not an error
	idx, err := st.PlayerIndex(nil)
	if err != nil || len(idx.Players) != 0 || idx.Matches != 0 {
		t.Fatalf("empty index: %+v %v", idx, err)
	}

	if err := demo.Seed(st); err != nil {
		t.Fatal(err)
	}
	idx, err = st.PlayerIndex(nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(idx.Players) < 20 || idx.Matches == 0 || idx.Encounters != idx.Matches*9 {
		t.Fatalf("players=%d matches=%d encounters=%d", len(idx.Players), idx.Matches, idx.Encounters)
	}
	inLast, newSum := 0, 0
	for i, p := range idx.Players {
		if p.PUUID == demo.SelfPUUID {
			t.Fatal("the user is listed as a player")
		}
		if p.Games != p.GamesWith+p.GamesAgainst || p.WinsWith > p.GamesWith || p.WinsAgainst > p.GamesAgainst {
			t.Fatalf("bad split: %+v", p)
		}
		if p.Name == "" || len(p.Champs) == 0 || p.LastMet.Before(p.FirstMet) {
			t.Fatalf("incomplete row: %+v", p)
		}
		if i > 0 && p.Games > idx.Players[i-1].Games {
			t.Fatal("not sorted by games")
		}
		if p.InLastGame {
			inLast++
		}
	}
	if inLast != 9 {
		t.Errorf("%d players flagged in the last game, want 9", inLast)
	}
	for _, d := range idx.Days {
		newSum += d.New
	}
	if newSum != len(idx.Players) {
		t.Errorf("new players per day sum to %d, want %d", newSum, len(idx.Players))
	}
	if idx.Players[0].Games < 5 {
		t.Errorf("demo regulars should repeat: top player met %d times", idx.Players[0].Games)
	}

	// the queue filter
	solo, err := st.PlayerIndex(func(q int) bool { return q == 420 })
	if err != nil || solo.Matches == 0 || solo.Matches >= idx.Matches {
		t.Fatalf("filtered: %d of %d matches, %v", solo.Matches, idx.Matches, err)
	}

	// the dossier of the most-met player
	top := idx.Players[0]
	d, err := st.PlayerDossier(top.PUUID)
	if err != nil {
		t.Fatal(err)
	}
	if !d.Found || d.Name != top.Name || len(d.Aliases) == 0 {
		t.Fatalf("dossier header: %+v", d)
	}
	if len(d.Matches) != top.Games {
		t.Fatalf("%d shared matches, want %d", len(d.Matches), top.Games)
	}
	with, ww, against, wa := d.Split()
	if with != top.GamesWith || ww != top.WinsWith || against != top.GamesAgainst || wa != top.WinsAgainst {
		t.Errorf("split %d/%d %d/%d, want %+v", with, ww, against, wa, top)
	}
	for i := 1; i < len(d.Matches); i++ {
		if d.Matches[i].At.After(d.Matches[i-1].At) {
			t.Fatal("matches not newest first")
		}
	}
	m := d.Matches[0]
	if m.MatchID == "" || m.Their.Champion == "" || m.Mine.Champion == "" || m.Their.Position == "" {
		t.Errorf("shared match incomplete: %+v", m)
	}
	if d.TheirOpposed.Games+d.TheirAllied.Games != len(d.Matches) || len(d.Champs) == 0 || len(d.Roles) == 0 {
		t.Errorf("aggregates: opposed %d allied %d champs %d roles %d", d.TheirOpposed.Games, d.TheirAllied.Games, len(d.Champs), len(d.Roles))
	}
	if len(d.CoPlayers) == 0 {
		t.Error("no co-players for a regular")
	}
	for _, c := range d.CoPlayers {
		if c.PUUID == top.PUUID || c.PUUID == demo.SelfPUUID || c.Games < 2 || c.SameTeam > c.Games {
			t.Fatalf("bad co-player %+v", c)
		}
	}

	// an unknown player
	u, err := st.PlayerDossier("nobody")
	if err != nil || u.Found || len(u.Matches) != 0 {
		t.Fatalf("unknown player: %+v %v", u, err)
	}
}

func TestPosition(t *testing.T) {
	cases := map[[2]string]string{
		{"TOP", "SOLO"}: "TOP", {"JUNGLE", "NONE"}: "JGL", {"MIDDLE", "SOLO"}: "MID",
		{"BOTTOM", "DUO_CARRY"}: "BOT", {"BOTTOM", "DUO_SUPPORT"}: "SUP", {"NONE", "NONE"}: "",
	}
	for in, want := range cases {
		if got := store.Position(in[0], in[1]); got != want {
			t.Errorf("Position(%q,%q) = %q, want %q", in[0], in[1], got, want)
		}
	}
}

package store_test

import (
	"path/filepath"
	"testing"

	"github.com/RiadZX/lolstat/internal/demo"
	"github.com/RiadZX/lolstat/internal/store"
)

func TestSearch(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := demo.Seed(st); err != nil {
		t.Fatal(err)
	}

	ps, err := st.SearchPlayers(500)
	if err != nil {
		t.Fatal(err)
	}
	if len(ps) < 10 {
		t.Fatalf("got %d players", len(ps))
	}
	seen := map[string]bool{}
	for _, p := range ps {
		if p.RiotID == "" || p.PUUID == "" {
			t.Errorf("empty player %+v", p)
		}
		if seen[p.PUUID] {
			t.Errorf("duplicate player %s", p.PUUID)
		}
		seen[p.PUUID] = true
	}
	if !ps[0].Self {
		t.Errorf("own account should come first, got %+v", ps[0])
	}
	if ps[1].Games < ps[len(ps)-1].Games {
		t.Errorf("players not ordered by games met")
	}

	ms, err := st.RecentMatches(20)
	if err != nil {
		t.Fatal(err)
	}
	if len(ms) != 20 {
		t.Fatalf("got %d matches", len(ms))
	}
	for i, m := range ms {
		if m.MatchID == "" || m.Champion == "" || m.CreatedAt.Year() < 2000 {
			t.Errorf("bad match %+v", m)
		}
		if i > 0 && m.CreatedAt.After(ms[i-1].CreatedAt) {
			t.Errorf("matches not newest first")
		}
	}
}

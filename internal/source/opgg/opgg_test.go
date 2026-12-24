package opgg

import (
	"context"
	"os"
	"testing"
	"time"
)

func TestParseAnalysisFixture(t *testing.T) {
	raw, err := os.ReadFile("testdata/gwen_top.txt")
	if err != nil {
		t.Fatal(err)
	}
	a, err := ParseAnalysis(string(raw))
	if err != nil {
		t.Fatal(err)
	}
	if a.Games != 39307 || a.WinRate != 0.51 || a.OPTier != 4 {
		t.Fatalf("summary: %+v", a)
	}
	if len(a.Core.Names) != 3 || a.Core.Names[0] != "Dusk and Dawn" || a.Core.IDs[1] != 4645 || a.Core.Games != 3657 {
		t.Fatalf("core: %+v", a.Core)
	}
	if a.Runes.PrimaryRunes[0] != "Conqueror" || a.Runes.Secondary != "Resolve" {
		t.Fatalf("runes: %+v", a.Runes)
	}
	if got := SkillMaxOrder(a.Skills.Order); got != "Q > E > W" {
		t.Fatalf("skill max order %q", got)
	}
	if len(a.Beats) != 3 || a.Beats[0].Name != "Cho'Gath" || a.Beats[0].Games != 405 {
		t.Fatalf("counters: %+v", a.Beats)
	}
}

func TestParseNotation(t *testing.T) {
	v, err := Parse("class A: x,y\nclass B: s\nA(B(\"a \\\"q\\\" b\"),[1,-2.5,null])")
	if err != nil {
		t.Fatal(err)
	}
	if str(get(v, "x", "s")) != `a "q" b` || len(list(get(v, "y"))) != 3 || num(list(get(v, "y"))[1]) != -2.5 {
		t.Fatalf("parsed %#v", v)
	}
	if _, err := Parse("A(1"); err == nil {
		t.Fatal("want an error for a cut answer")
	}
}

func TestChampionKey(t *testing.T) {
	for in, want := range map[string]string{"Kai'Sa": "KAISA", "Dr. Mundo": "DRMUNDO", "Wukong": "MONKEYKING", "Lee Sin": "LEESIN", "Nunu & Willump": "NUNU"} {
		if got := ChampionKey(in); got != want {
			t.Errorf("%s: %s, want %s", in, got, want)
		}
	}
}

// TestLive calls the real endpoint; set LOLSTAT_OPGG_LIVE=1 to run it.
func TestLive(t *testing.T) {
	if os.Getenv("LOLSTAT_OPGG_LIVE") == "" {
		t.Skip("set LOLSTAT_OPGG_LIVE=1")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	c := New()
	text, err := c.ChampionAnalysis(ctx, "Gwen", "top", "bronze")
	if err != nil {
		t.Fatal(err)
	}
	a, err := ParseAnalysis(text)
	if err != nil {
		t.Fatalf("%v\n%s", err, text)
	}
	if len(a.Runes.PerkIDs) != 9 || a.Runes.PrimaryID == 0 || a.Runes.SecondaryID == 0 || len(a.Spells.IDs) != 2 {
		t.Fatalf("rune page or spells incomplete: %+v spells %+v", a.Runes, a.Spells)
	}
	t.Logf("games %d wr %.2f core %v boots %v spells %v runes %v/%v skills %s beats %d beatenBy %d fourth %d",
		a.Games, a.WinRate, a.Core.Names, a.Boots.Names, a.Spells.Names, a.Runes.PrimaryRunes, a.Runes.SecondaryRunes,
		SkillMaxOrder(a.Skills.Order), len(a.Beats), len(a.BeatenBy), len(a.Fourth))
	if a.Games == 0 || len(a.Core.Names) == 0 || len(a.BeatenBy) == 0 {
		t.Fatal("missing data")
	}
	if _, err := c.ChampionAnalysis(ctx, "Not A Champ", "top", ""); err != ErrNotFound {
		t.Fatalf("unknown champion: %v", err)
	}
}

func TestParseLaneMeta(t *testing.T) {
	b, err := os.ReadFile("testdata/lane_meta.txt")
	if err != nil {
		t.Fatal(err)
	}
	m, err := ParseLaneMeta(string(b))
	if err != nil {
		t.Fatal(err)
	}
	for _, lane := range LaneNames {
		if len(m[lane]) < 10 {
			t.Fatalf("%s: %d champions", lane, len(m[lane]))
		}
	}
	top := m["top"][0]
	if top.Name != "Malphite" || top.Games != 60511 || top.WinRate != 0.51 || top.Tier != 1 || top.Rank != 1 || top.BanRate != 0.18 {
		t.Fatalf("top[0] = %+v", top)
	}
}

func TestParseMatchup(t *testing.T) {
	read := func(f string) Matchup {
		b, err := os.ReadFile("testdata/" + f)
		if err != nil {
			t.Fatal(err)
		}
		m, err := ParseMatchup(string(b))
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	g := read("gwen_vs_darius.txt")
	if len(g.Lane) != 62 || g.LaneAdvantage != "Darius" || g.PlayStyle != "defensive" {
		t.Fatalf("gwen vs darius: %d lane, %q, %q", len(g.Lane), g.LaneAdvantage, g.PlayStyle)
	}
	if len(g.Runes) == 0 || g.Runes[0].Keystone != "Conqueror" || len(g.Runes[0].PerkIDs) != 9 || len(g.Boots) == 0 {
		t.Fatalf("matchup build: %+v / %+v", g.Runes, g.Boots)
	}
	// both lists count the first champion's wins: they add up to the games
	d := read("darius_vs_gwen.txt")
	gd, ok1 := g.Against("Darius")
	dg, ok2 := d.Against("Gwen")
	if !ok1 || !ok2 || gd.Wins != 433 || gd.Games != 835 || dg.Wins+gd.Wins != dg.Games {
		t.Fatalf("Gwen vs Darius %+v, Darius vs Gwen %+v", gd, dg)
	}
	if m := read("gwen_vs_gwen.txt"); len(m.Lane) != 62 {
		t.Fatalf("mirror: %d", len(m.Lane))
	}
}

func TestMatchupKey(t *testing.T) {
	for in, want := range map[string]string{"Dr. Mundo": "DR_MUNDO", "Lee Sin": "LEE_SIN", "Kai'Sa": "KAISA", "Wukong": "WUKONG",
		"Nunu & Willump": "NUNU_WILLUMP", "Renata Glasc": "RENATA_GLASC", "Kha'Zix": "KHAZIX", "Jarvan IV": "JARVAN_IV", "Gwen": "GWEN"} {
		if got := MatchupKey(in); got != want {
			t.Errorf("MatchupKey(%q) = %q, want %q", in, got, want)
		}
	}
}

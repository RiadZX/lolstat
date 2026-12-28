package ui

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/RiadZX/lolstat/internal/bus"
	"github.com/RiadZX/lolstat/internal/demo"
	"github.com/RiadZX/lolstat/internal/model"
	"github.com/RiadZX/lolstat/internal/scout"
	"github.com/RiadZX/lolstat/internal/store"
	"github.com/RiadZX/lolstat/internal/ui/pages"
	"github.com/RiadZX/lolstat/internal/ui/theme"
)

// TestRenderAllPages draws every page with demo data at a few sizes and checks
// that each frame is exactly the terminal size. Frames are written to
// $LOLSTAT_RENDER_DIR (if set) for a visual check.
func TestRenderAllPages(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := demo.Seed(st); err != nil {
		t.Fatal(err)
	}
	ctx := &pages.Context{Store: st, Theme: theme.Default(), Demo: true}
	ps := []pages.Page{pages.NewOverview(), pages.NewLive(), pages.NewChampions(), pages.NewHistory(), pages.NewTrends(), pages.NewNetwork(), pages.NewPlayers(), pages.NewDraft(), pages.NewMeta()}
	app := New(ctx, ps, nil)

	feed := func(msg tea.Msg) {
		_, cmd := app.Update(msg)
		drain(app, cmd, 0)
	}
	feed(load(st)())
	if len(ctx.AllGames) == 0 {
		t.Fatal("no games loaded")
	}
	feed(bus.Client{Connected: true, Phase: "InProgress", Summoner: model.Summoner{GameName: "You", TagLine: "DEMO", Level: 312, LevelPct: 64},
		Ranks: []model.RankEntry{{Queue: "RANKED_SOLO_5x5", Tier: "GOLD", Division: "II", LP: 42, Wins: 61, Losses: 55}}})

	outDir := os.Getenv("LOLSTAT_RENDER_DIR")
	sizes := [][2]int{{160, 45}, {100, 30}}

	render := func(name string) {
		for _, sz := range sizes {
			app.Update(tea.WindowSizeMsg{Width: sz[0], Height: sz[1]})
			frame := app.View()
			lines := strings.Split(frame, "\n")
			if len(lines) != sz[1] {
				t.Errorf("%s at %dx%d: %d lines, want %d", name, sz[0], sz[1], len(lines), sz[1])
			}
			for i, l := range lines {
				if wd := ansi.StringWidth(l); wd > sz[0] {
					t.Errorf("%s at %dx%d: line %d is %d wide", name, sz[0], sz[1], i, wd)
					break
				}
			}
			if outDir != "" {
				base := filepath.Join(outDir, name+"_"+itoa(sz[0])+"x"+itoa(sz[1]))
				_ = os.WriteFile(base+".ans", []byte(frame), 0o644)
				_ = os.WriteFile(base+".txt", []byte(ansi.Strip(frame)), 0o644)
			}
		}
	}

	// pages with no live game
	for i, p := range ps {
		app.active = i
		render(strings.ToLower(p.Title()) + "_idle")
	}

	// a live game, 14 simulated minutes in
	sim := demo.New()
	d := sim.Frame(14 * 60)
	var snaps []model.Snapshot
	for gt := 5.0; gt <= 14*60; gt += 5 {
		snaps = append(snaps, model.Snapshot{GameTime: gt, CS: int(gt / 60 * 7), Gold: 300 + gt, TeamItemGold: int(gt * 20), EnemyItemGold: int(gt*19 + 300)})
	}
	feed(bus.Live{Data: d, SessionID: 999, Snapshots: snaps})
	var net []model.NetSample
	for gt := 10.0; gt < 14*60; gt += 10 {
		x := model.NetSample{GameTime: gt, RTT: 11, Jitter: 0.4, Adapter: "Ethernet"}
		if int(gt)%370 == 0 {
			x.RTT = 420
		}
		net = append(net, x)
	}
	feed(bus.Net{Folder: "x", Samples: net})
	feed(benchMsg(store.Benchmark{Samples: 12, CS: 80, Gold: 900}))
	app.active = 1
	render("live_ingame")

	// the lobby scout: every other player looked up through the (simulated) client
	for _, pl := range d.AllPlayers {
		if me := d.Me(); me != nil && pl.RiotID == me.RiotID {
			continue
		}
		sp := scout.Lookup(context.Background(), sim, pl.RiotID, 20, func(string, string, []byte) {})
		if sp.Err != "" || len(sp.Games) != 20 {
			t.Fatalf("scout %s: err %q, %d games", pl.RiotID, sp.Err, len(sp.Games))
		}
		feed(bus.Scout{SessionID: 999, Player: sp})
	}
	// ranks show on the normal scoreboard too, without scout mode
	render("live_ranks")
	app.Update(tea.WindowSizeMsg{Width: 160, Height: 45})
	if f := ansi.Strip(app.View()); !strings.Contains(f, "unranked") && !regexp.MustCompile(`(Iron|Bronze|Silver|Gold|Plat|Emer|Dia) [1-4]`).MatchString(f) {
		t.Fatalf("no ranks on the Live scoreboard:\n%s", f)
	}
	feed(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("s")})
	render("live_scout")
	feed(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("s")})

	// help overlay and the filter
	app.showHelp = true
	render("help")
	app.showHelp = false
	app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'f'}})
	app.active = 0
	render("overview_solo")
}

// drain runs commands synchronously (skipping timers) so lazy loads complete.
func drain(a *App, cmd tea.Cmd, depth int) {
	if cmd == nil || depth > 4 {
		return
	}
	done := make(chan tea.Msg, 1)
	go func() { done <- cmd() }()
	var msg tea.Msg
	select {
	case msg = <-done:
	case <-time.After(300 * time.Millisecond):
		return // a timer (tick): skip it
	}
	switch m := msg.(type) {
	case nil:
	case tea.BatchMsg:
		for _, c := range m {
			drain(a, c, depth+1)
		}
	case tickMsg:
	default:
		_, next := a.Update(m)
		drain(a, next, depth+1)
	}
}

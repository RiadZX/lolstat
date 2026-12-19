package ui

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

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

// TestRenderDraft drives champion select through hover, picks and bans and
// checks that the app switches to the Draft page and every frame fits.
func TestRenderDraft(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := demo.Seed(st); err != nil {
		t.Fatal(err)
	}
	ctx := &pages.Context{Store: st, Theme: theme.Default(), Demo: true}
	ps := []pages.Page{pages.NewOverview(), pages.NewLive(), pages.NewPlayers(), pages.NewDraft()}
	app := New(ctx, ps, nil)
	feed := func(msg tea.Msg) {
		_, cmd := app.Update(msg)
		drain(app, cmd, 0)
	}
	feed(load(st)())

	// demo champion ids are 100 + index: Jinx 101, Thresh 103, Ezreal 105, Kai'Sa 110, Caitlyn 115
	cs := model.ChampSelect{QueueID: 420, MyCell: 3, Phase: "BAN_PICK", TimeLeftMs: 23000}
	for i, pos := range []string{"top", "jungle", "middle", "bottom", "utility"} {
		cs.Members = append(cs.Members, model.ChampSelectMember{CellID: i, Team: 1, Position: pos})
		cs.Members = append(cs.Members, model.ChampSelectMember{CellID: 5 + i, Team: 2})
	}
	stages := []func(){
		func() {},                                 // nothing picked
		func() { cs.Members[6].Intent = 110 },     // hovering Kai'Sa (cell 3 is index 6)
		func() { cs.Members[1].ChampionID = 112 }, // an enemy locks
		func() { cs.Members[3].ChampionID = 103 }, // another enemy locks
		func() { cs.Members[0].ChampionID = 104 }, // an ally locks
		func() { cs.Members[6].ChampionID = 110 }, // you lock Kai'Sa
		func() {
			cs.Phase = "FINALIZATION"
			cs.Actions = []model.ChampSelectAction{{Type: "ban", ChampionID: 107, Ally: true, Completed: true}, {Type: "ban", ChampionID: 108, Completed: true}}
		},
	}
	// teammates come with a PUUID: they are scouted through the client
	sim := demo.New()
	for i, name := range []string{"Player2", "Player3"} {
		cs.Members[2*i].PUUID = "demo-" + name
		sp := scout.LookupPUUID(context.Background(), sim, "demo-"+name, 20, func(string, string, []byte) {})
		if sp.RiotID != name+"#DEMO" || len(sp.Games) != 20 {
			t.Fatalf("draft scout %s: %+v", name, sp)
		}
		feed(bus.DraftScout{Player: sp})
	}
	outDir := os.Getenv("LOLSTAT_RENDER_DIR")
	for si, stage := range stages {
		stage()
		feed(bus.ChampSelect{Active: true, State: cs})
		if got := ps[app.active].Title(); got != "Draft" {
			t.Fatalf("stage %d: active page %q, want Draft", si, got)
		}
		for _, sz := range [][2]int{{160, 45}, {100, 30}} {
			app.Update(tea.WindowSizeMsg{Width: sz[0], Height: sz[1]})
			frame := app.View()
			lines := strings.Split(frame, "\n")
			if len(lines) != sz[1] {
				t.Errorf("stage %d %dx%d: %d lines", si, sz[0], sz[1], len(lines))
			}
			for i, l := range lines {
				if wd := ansi.StringWidth(l); wd > sz[0] {
					t.Errorf("stage %d %dx%d: line %d is %d wide", si, sz[0], sz[1], i, wd)
				}
			}
			if outDir != "" {
				_ = os.WriteFile(filepath.Join(outDir, "draft"+itoa(si)+"_"+itoa(sz[0])+".txt"), []byte(ansi.Strip(frame)), 0o644)
			}
		}
	}
	feed(bus.ChampSelect{Active: false})
	if ctx.Draft != nil {
		t.Fatal("draft not cleared")
	}
}

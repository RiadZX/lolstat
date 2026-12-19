package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/RiadZX/lolstat/internal/bus"
	"github.com/RiadZX/lolstat/internal/demo"
	"github.com/RiadZX/lolstat/internal/model"
	"github.com/RiadZX/lolstat/internal/store"
	"github.com/RiadZX/lolstat/internal/ui/pages"
	"github.com/RiadZX/lolstat/internal/ui/theme"
)

// shellApp builds an app over a seeded demo database with a controllable clock.
func shellApp(t *testing.T, opts ...Option) (*App, *time.Time, *store.Store) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if err := demo.Seed(st); err != nil {
		t.Fatal(err)
	}
	clock := time.Date(2026, 12, 18, 21, 40, 13, 0, time.Local)
	ctx := &pages.Context{Store: st, Theme: theme.Default(), Demo: true}
	ps := []pages.Page{pages.NewOverview(), pages.NewLive(), pages.NewChampions(), pages.NewHistory(), pages.NewTrends(), pages.NewNetwork(), pages.NewPlayers()}
	app := New(ctx, ps, nil, append([]Option{withClock(func() time.Time { return clock })}, opts...)...)
	app.Update(load(st)())
	app.Update(bus.Client{Connected: true, Summoner: model.Summoner{GameName: "You", TagLine: "DEMO"},
		// both queues: which one shows follows the latest ranked game, and the
		// demo games fall differently by the hour of day
		Ranks: []model.RankEntry{{Queue: "RANKED_SOLO_5x5", Tier: "GOLD", Division: "II", LP: 42}, {Queue: "RANKED_FLEX_SR", Tier: "GOLD", Division: "II", LP: 42}}})
	return app, &clock, st
}

// checkFrame asserts the frame is exactly w×h and saves it for a visual check.
func checkFrame(t *testing.T, name, frame string, wd, h int) string {
	t.Helper()
	lines := strings.Split(frame, "\n")
	if len(lines) != h {
		t.Errorf("%s: %d lines, want %d", name, len(lines), h)
	}
	for i, l := range lines {
		if got := ansi.StringWidth(l); got != wd {
			t.Errorf("%s: line %d is %d wide, want %d", name, i, got, wd)
			break
		}
	}
	plain := ansi.Strip(frame)
	if dir := os.Getenv("LOLSTAT_RENDER_DIR"); dir != "" {
		base := filepath.Join(dir, fmt.Sprintf("%s_%dx%d", name, wd, h))
		_ = os.WriteFile(base+".ans", []byte(frame), 0o644)
		_ = os.WriteFile(base+".txt", []byte(plain), 0o644)
	}
	return plain
}

func TestIntro(t *testing.T) {
	for _, sz := range [][2]int{{160, 45}, {100, 30}, {90, 26}} {
		app, clock, st := shellApp(t, WithIntro())
		app.Update(loadIntroStats(st)())
		start := *clock
		_, cmd := app.Update(tea.WindowSizeMsg{Width: sz[0], Height: sz[1]})
		if cmd == nil || !app.introActive() {
			t.Fatal("intro should start once the size is known")
		}
		for _, ms := range []int{80, 300, 600, 900, 1250, 1650, 2100, 2600, 2850, 3000, 3150} {
			*clock = start.Add(time.Duration(ms) * time.Millisecond)
			plain := checkFrame(t, fmt.Sprintf("intro_%04d", ms), app.View(), sz[0], sz[1])
			if ms == 2100 {
				for _, want := range []string{"██████╗", "R I F T", "indexing", "matches", "players", "[ OK ]"} {
					if !strings.Contains(plain, want) {
						t.Errorf("intro at %dms (%dx%d) missing %q", ms, sz[0], sz[1], want)
					}
				}
			}
		}
		*clock = start.Add(introLen + time.Millisecond)
		app.Update(frameMsg{})
		if app.introActive() {
			t.Error("intro should end after introLen")
		}
		if !strings.Contains(ansi.Strip(app.View()), "Overview") {
			t.Error("dashboard should show after the intro")
		}
	}

	// skippable with any key
	app, _, _ := shellApp(t, WithIntro())
	app.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'x'}})
	if app.introActive() {
		t.Error("a key should skip the intro")
	}

	// never shown in a small terminal
	app, _, _ = shellApp(t, WithIntro())
	app.Update(tea.WindowSizeMsg{Width: 80, Height: 20})
	if app.introActive() {
		t.Error("intro must not play in a small terminal")
	}
}

func TestPalette(t *testing.T) {
	app, clock, st := shellApp(t)
	wd, h := 140, 40
	app.Update(tea.WindowSizeMsg{Width: wd, Height: h})
	key := func(s string) tea.Cmd {
		var k tea.KeyMsg
		switch s {
		case "ctrl+k":
			k = tea.KeyMsg{Type: tea.KeyCtrlK}
		case "enter":
			k = tea.KeyMsg{Type: tea.KeyEnter}
		case "esc":
			k = tea.KeyMsg{Type: tea.KeyEsc}
		case "down":
			k = tea.KeyMsg{Type: tea.KeyDown}
		default:
			k = tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)}
		}
		_, cmd := app.Update(k)
		return cmd
	}

	key("ctrl+k")
	if !app.pal.open {
		t.Fatal("ctrl+k should open the palette")
	}
	app.Update(loadPaletteIndex(st)())
	if len(app.pal.players) == 0 || len(app.pal.matches) == 0 {
		t.Fatal("palette index is empty")
	}
	for _, sz := range [][2]int{{140, 40}, {90, 26}} {
		app.Update(tea.WindowSizeMsg{Width: sz[0], Height: sz[1]})
		plain := checkFrame(t, "palette_empty", app.View(), sz[0], sz[1])
		if !strings.Contains(plain, "COMMAND") || !strings.Contains(plain, "MATCHES") {
			t.Errorf("empty palette at %v should list recent matches", sz)
		}
	}
	app.Update(tea.WindowSizeMsg{Width: wd, Height: h})

	for _, r := range "thr" {
		key(string(r))
	}
	plain := checkFrame(t, "palette_thr", app.View(), wd, h)
	if !strings.Contains(plain, "Thresh") {
		t.Error("query thr should find Thresh")
	}
	if app.pal.hits[0].item.title != "Thresh" && !strings.HasPrefix(app.pal.hits[0].item.title, "Thresh") {
		t.Errorf("best hit for thr = %q", app.pal.hits[0].item.title)
	}

	// clear, search a page, jump to it
	key("esc")
	if !app.pal.open || len(app.pal.query) != 0 {
		t.Fatal("esc should first clear the query")
	}
	for _, r := range "netw" {
		key(string(r))
	}
	checkFrame(t, "palette_netw", app.View(), wd, h)
	key("enter")
	if app.pal.open || app.pages[app.active].Title() != "Network" {
		t.Errorf("enter on 'netw' should open Network, got %s", app.pages[app.active].Title())
	}

	// open a match from the palette: the command yields OpenMatch
	key(":")
	for _, r := range "jinx win" {
		key(string(r))
	}
	checkFrame(t, "palette_jinx", app.View(), wd, h)
	cmd := key("enter")
	if cmd == nil {
		t.Fatal("enter on a match should return a command")
	}
	msg := cmd()
	om, ok := msg.(pages.OpenMatch)
	if !ok || om.MatchID == "" {
		t.Fatalf("got %#v, want OpenMatch with a match id", msg)
	}
	app.Update(om)
	if len(app.stack) != 1 {
		t.Fatal("match screen should be pushed")
	}

	// a player too: header shows the breadcrumb
	key("ctrl+k")
	app.Update(loadPaletteIndex(st)())
	app.pal.query = []rune(app.pal.players[1].RiotID[:4])
	app.filterPalette()
	for app.pal.sel < len(app.pal.hits) && app.pal.hits[app.pal.sel].item.cat != catPlayer {
		key("down")
	}
	msg = key("enter")()
	if _, ok := msg.(pages.OpenPlayer); !ok {
		t.Fatalf("got %#v, want OpenPlayer", msg)
	}
	app.Update(msg)
	plain = checkFrame(t, "breadcrumb", app.View(), wd, h)
	header := strings.Split(plain, "\n")[1]
	if !strings.Contains(header, "Network › Match › DOSSIER") {
		t.Errorf("breadcrumb missing: %q", header)
	}
	if !strings.Contains(header, "GOLD II") || !strings.Contains(header, "21:40:13") {
		t.Errorf("status strip missing rank or clock: %q", header)
	}

	// esc pops back
	key("esc")
	key("esc")
	if len(app.stack) != 0 {
		t.Error("esc should pop detail screens")
	}

	// toasts slide in, then expire
	app.Update(bus.Log{Text: "Game ended — Jinx victory 11/2/7"})
	app.Update(bus.Log{Text: "Synced 3 games"})
	start := *clock
	for _, ms := range []int{60, 150, 1000, 3700} {
		*clock = start.Add(time.Duration(ms) * time.Millisecond)
		plain = checkFrame(t, fmt.Sprintf("toast_%04d", ms), app.View(), wd, h)
		if ms == 1000 && (!strings.Contains(plain, "Synced 3 games") || !strings.Contains(plain, "MATCH")) {
			t.Error("toasts should be visible after 1s")
		}
	}
	*clock = start.Add(toastLife + time.Millisecond)
	app.Update(frameMsg{})
	if len(app.toasts) != 0 {
		t.Error("toasts should expire")
	}

	// help documents the new keys
	app.showHelp = true
	app.Update(tea.WindowSizeMsg{Width: 90, Height: 26})
	plain = checkFrame(t, "help_shell", app.View(), 90, 26)
	if !strings.Contains(plain, "ctrl+k") {
		t.Error("help should document ctrl+k")
	}
}

func TestFuzzy(t *testing.T) {
	s1, _, ok1 := fuzzy("thr", "Thresh")
	s2, _, ok2 := fuzzy("thr", "Go to Trends hr")
	if !ok1 || !ok2 || s1 <= s2 {
		t.Errorf("prefix should outrank scattered: %d vs %d", s1, s2)
	}
	if _, _, ok := fuzzy("xyz", "Thresh"); ok {
		t.Error("xyz should not match Thresh")
	}
	_, pos, _ := fuzzy("ks", "Kai'Sa")
	if len(pos) != 2 || pos[0] != 0 || pos[1] != 4 {
		t.Errorf("positions = %v", pos)
	}
}

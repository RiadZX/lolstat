package ui

import (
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

// TestRenderPlayers draws the Players tab and a player dossier with demo data,
// searches, sorts and drills down, checking every frame is exactly the
// terminal size. Frames go to $LOLSTAT_RENDER_DIR when set.
func TestRenderPlayers(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	ctx := &pages.Context{Store: st, Theme: theme.Default(), Demo: true}
	players := pages.NewPlayers()
	app := New(ctx, []pages.Page{pages.NewOverview(), players}, nil)
	app.active = 1
	feed := func(msg tea.Msg) {
		_, cmd := app.Update(msg)
		drainPlayers(app, cmd, 0)
	}
	key := func(s string) {
		var k tea.KeyMsg
		switch s {
		case "enter":
			k = tea.KeyMsg{Type: tea.KeyEnter}
		case "esc":
			k = tea.KeyMsg{Type: tea.KeyEsc}
		case "down":
			k = tea.KeyMsg{Type: tea.KeyDown}
		case "right":
			k = tea.KeyMsg{Type: tea.KeyRight}
		case "backspace":
			k = tea.KeyMsg{Type: tea.KeyBackspace}
		default:
			k = tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)}
		}
		feed(k)
	}

	outDir := os.Getenv("LOLSTAT_RENDER_DIR")
	render := func(name string, want string) {
		t.Helper()
		for _, sz := range [][2]int{{160, 45}, {100, 30}, {90, 26}} {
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
			if want != "" && !strings.Contains(ansi.Strip(frame), want) {
				t.Errorf("%s at %dx%d: frame lacks %q", name, sz[0], sz[1], want)
			}
			if outDir != "" {
				base := filepath.Join(outDir, name+"_"+itoa(sz[0])+"x"+itoa(sz[1]))
				_ = os.WriteFile(base+".ans", []byte(frame), 0o644)
				_ = os.WriteFile(base+".txt", []byte(ansi.Strip(frame)), 0o644)
			}
		}
	}

	// empty database first
	feed(load(st)())
	render("players_empty", "NO CONTACTS ON FILE")

	if err := demo.Seed(st); err != nil {
		t.Fatal(err)
	}
	feed(load(st)())
	feed(bus.Client{Connected: true, Summoner: model.Summoner{GameName: "You", TagLine: "DEMO"}})
	render("players", "CONTACT REGISTRY")

	idx, err := st.PlayerIndex(nil)
	if err != nil || len(idx.Players) == 0 {
		t.Fatal(err)
	}

	// cycle sort, search
	key("s")
	key("s")
	render("players_sort_threat", "THREAT")
	key("/")
	if c, ok := app.top().(pages.Capturer); !ok || !c.Capturing() {
		t.Fatal("search box does not capture keys")
	}
	name := idx.Players[0].Name
	q := strings.ToLower(name[:4])
	for _, r := range q {
		key(string(r))
	}
	render("players_search", strings.SplitN(name, "#", 2)[0])
	key("enter")
	if app.capturing() {
		t.Fatal("still capturing after enter")
	}

	// open the dossier of the first result
	key("enter")
	if len(app.stack) != 1 {
		t.Fatalf("enter did not open a dossier (stack %d)", len(app.stack))
	}
	render("dossier", "SHARED MATCHES")
	key("down")
	key("right")
	render("dossier_links", "LINK ANALYSIS")

	// pivot to a co-player, then open a match
	key("enter")
	if len(app.stack) != 2 {
		t.Fatalf("pivot did not open a second dossier (stack %d)", len(app.stack))
	}
	render("dossier_pivot", "DOSSIER")
	key("enter")
	if len(app.stack) != 3 {
		t.Fatalf("enter on a match did not open it (stack %d)", len(app.stack))
	}
	key("esc")
	key("esc")
	key("esc")
	if len(app.stack) != 0 {
		t.Fatalf("esc did not close screens (stack %d)", len(app.stack))
	}

	// a player with no shared matches
	feed(pages.OpenPlayer{PUUID: "nobody-at-all"})
	render("dossier_unknown", "NOT ON FILE")
	key("esc")

	// a one-off contact has a sparse dossier: it must still look right
	for _, p := range idx.Players {
		if p.Games == 1 {
			feed(pages.OpenPlayer{PUUID: p.PUUID})
			render("dossier_single", "SHARED MATCHES")
			key("esc")
			break
		}
	}
}

// drainPlayers runs commands synchronously (skipping timers) so loads complete.
func drainPlayers(a *App, cmd tea.Cmd, depth int) {
	if cmd == nil || depth > 6 {
		return
	}
	done := make(chan tea.Msg, 1)
	go func() { done <- cmd() }()
	var msg tea.Msg
	select {
	case msg = <-done:
	case <-time.After(time.Second):
		return // a timer (tick): skip it
	}
	switch m := msg.(type) {
	case nil:
	case tea.BatchMsg:
		for _, c := range m {
			drainPlayers(a, c, depth+1)
		}
	case tickMsg:
	default:
		_, next := a.Update(m)
		drainPlayers(a, next, depth+1)
	}
}

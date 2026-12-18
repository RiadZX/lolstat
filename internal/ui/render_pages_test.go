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

// pagesHarness drives the app with demo data for the page interaction tests.
type pagesHarness struct {
	t   *testing.T
	st  *store.Store
	ctx *pages.Context
	app *App
	ps  []pages.Page
	out string
}

func newPagesHarness(t *testing.T) *pagesHarness {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if err := demo.Seed(st); err != nil {
		t.Fatal(err)
	}
	ctx := &pages.Context{Store: st, Theme: theme.Default(), Demo: true}
	ps := []pages.Page{pages.NewOverview(), pages.NewLive(), pages.NewChampions(), pages.NewHistory(), pages.NewTrends(), pages.NewNetwork(), pages.NewPlayers()}
	h := &pagesHarness{t: t, st: st, ctx: ctx, app: New(ctx, ps, nil), ps: ps, out: os.Getenv("LOLSTAT_RENDER_DIR")}
	h.feed(load(st)())
	if len(ctx.AllGames) == 0 {
		t.Fatal("no games loaded")
	}
	h.feed(bus.Client{Connected: true, Phase: "None", Summoner: model.Summoner{GameName: "You", TagLine: "DEMO", Level: 312, LevelPct: 64},
		Ranks: []model.RankEntry{{Queue: "RANKED_SOLO_5x5", Tier: "GOLD", Division: "II", LP: 42, Wins: 61, Losses: 55}}})
	return h
}

func (h *pagesHarness) feed(msg tea.Msg) {
	_, cmd := h.app.Update(msg)
	pagesDrain(h.app, cmd, 0)
}

func (h *pagesHarness) key(k string) tea.Cmd {
	var msg tea.KeyMsg
	switch k {
	case "enter":
		msg = tea.KeyMsg{Type: tea.KeyEnter}
	case "esc":
		msg = tea.KeyMsg{Type: tea.KeyEsc}
	case "down":
		msg = tea.KeyMsg{Type: tea.KeyDown}
	case "right":
		msg = tea.KeyMsg{Type: tea.KeyRight}
	default:
		msg = tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)}
	}
	_, cmd := h.app.Update(msg)
	return cmd
}

// press sends a key and runs whatever it triggers.
func (h *pagesHarness) press(k string) { pagesDrain(h.app, h.key(k), 0) }

func (h *pagesHarness) open(title string) {
	for i, p := range h.ps {
		if p.Title() == title {
			h.app.active = i
			h.app.stack = nil
			h.feed(pages.WheelMsg{})
			return
		}
	}
	h.t.Fatalf("no page %q", title)
}

// render draws the app at two sizes, checks every frame is exactly the
// terminal size and returns the stripped text of the large frame.
func (h *pagesHarness) render(name string) string {
	h.t.Helper()
	var big string
	for _, sz := range [][2]int{{160, 45}, {100, 30}} {
		h.app.Update(tea.WindowSizeMsg{Width: sz[0], Height: sz[1]})
		frame := h.app.View()
		lines := strings.Split(frame, "\n")
		if len(lines) != sz[1] {
			h.t.Errorf("%s at %dx%d: %d lines, want %d", name, sz[0], sz[1], len(lines), sz[1])
		}
		for i, l := range lines {
			if wd := ansi.StringWidth(l); wd > sz[0] {
				h.t.Errorf("%s at %dx%d: line %d is %d wide", name, sz[0], sz[1], i, wd)
				break
			}
		}
		if big == "" {
			big = ansi.Strip(frame)
		}
		if h.out != "" {
			base := filepath.Join(h.out, "p_"+name+"_"+itoa(sz[0])+"x"+itoa(sz[1]))
			_ = os.WriteFile(base+".ans", []byte(frame), 0o644)
			_ = os.WriteFile(base+".txt", []byte(ansi.Strip(frame)), 0o644)
		}
	}
	return big
}

func runCmd(cmd tea.Cmd) tea.Msg {
	if cmd == nil {
		return nil
	}
	return cmd()
}

func TestHistoryInteractions(t *testing.T) {
	h := newPagesHarness(t)
	h.open("History")
	frame := h.render("history")
	if !strings.Contains(frame, "Lobby") || !strings.Contains(frame, "full match") {
		t.Error("history side panel should show the lobby and the open hint")
	}

	// search
	h.press("/")
	if !h.app.capturing() {
		t.Fatal("history should capture keys while searching")
	}
	for _, r := range "jinx" {
		h.press(string(r))
	}
	h.press("q") // typed into the box, must not quit
	h.press("q")
	frame = h.render("history_search_typing")
	if !strings.Contains(frame, "/ jinxqq") {
		t.Error("search box should show the query")
	}
	// fix the query with backspace
	h.feed(tea.KeyMsg{Type: tea.KeyBackspace})
	h.feed(tea.KeyMsg{Type: tea.KeyBackspace})
	h.press("enter")
	if h.app.capturing() {
		t.Fatal("enter should leave the search box")
	}
	frame = h.render("history_search")
	for _, l := range strings.Split(frame, "\n") {
		for _, champ := range []string{"Ezreal ", "Caitlyn ", "Thresh "} {
			if strings.Contains(l, "│▍") && strings.Contains(l, champ) {
				t.Errorf("search for jinx shows another champion: %q", l)
			}
		}
	}

	// sort by KDA
	h.press("s")
	frame = h.render("history_sort_kda")
	if !strings.Contains(frame, "KDA▼") {
		t.Error("KDA column should be marked as the sort column")
	}

	// enter opens the match
	msg := runCmd(h.key("enter"))
	om, ok := msg.(pages.OpenMatch)
	if !ok || om.GameID == 0 {
		t.Fatalf("enter produced %#v, want OpenMatch", msg)
	}
	g, found := false, om.GameID
	for _, x := range h.ctx.Games {
		if x.GameID == found && x.Champion == "Jinx" {
			g = true
		}
	}
	if !g {
		t.Errorf("opened game %d is not a Jinx game", found)
	}
	h.feed(om)
	if len(h.app.stack) != 1 {
		t.Fatal("OpenMatch should push the match screen")
	}
	h.render("history_open_match")
	h.press("esc")
	if len(h.app.stack) != 0 {
		t.Fatal("esc should close the match screen")
	}
	h.press("esc") // clears the search
	h.press("S")
	h.render("history_reversed")
}

func TestChampionDetail(t *testing.T) {
	h := newPagesHarness(t)
	h.open("Champions")
	h.render("champions")
	msg := runCmd(h.key("enter"))
	push, ok := msg.(pages.Push)
	if !ok {
		t.Fatalf("enter produced %#v, want Push", msg)
	}
	if !strings.HasPrefix(push.Page.Title(), "Champion") {
		t.Errorf("pushed %q", push.Page.Title())
	}
	h.feed(push)
	frame := h.render("champion_detail")
	for _, want := range []string{"Matchups", "Build", "Recent games", "game length"} {
		if !strings.Contains(strings.ToLower(frame), strings.ToLower(want)) {
			t.Errorf("champion detail lacks %q", want)
		}
	}
	h.press("m")
	h.render("champion_detail_enemies")
	h.press("down")
	msg = runCmd(h.key("enter"))
	if om, ok := msg.(pages.OpenMatch); !ok || om.GameID == 0 {
		t.Fatalf("enter on a recent game produced %#v", msg)
	}
}

func TestOverviewAndNetworkOpen(t *testing.T) {
	h := newPagesHarness(t)
	h.open("Overview")
	frame := h.render("overview")
	if !strings.Contains(strings.ToLower(frame), "encounters") {
		t.Error("overview should show recent encounters")
	}
	msg := runCmd(h.key("enter"))
	if om, ok := msg.(pages.OpenMatch); !ok || om.GameID != h.ctx.Games[0].GameID {
		t.Errorf("enter on overview produced %#v, want the newest game", msg)
	}
	h.press("right")
	h.render("overview_encounters")
	if msg := runCmd(h.key("enter")); msg != nil {
		if _, ok := msg.(pages.OpenPlayer); !ok {
			t.Errorf("enter on an encounter produced %#v", msg)
		}
	}

	h.open("Network")
	h.render("network")
	if msg := runCmd(h.key("enter")); msg != nil {
		if _, ok := msg.(pages.OpenMatch); !ok {
			t.Errorf("enter on network produced %#v", msg)
		}
	}
	h.open("Trends")
	h.render("trends")
}

func TestLiveIntelRender(t *testing.T) {
	h := newPagesHarness(t)
	encs, err := h.st.Encounters(4)
	if err != nil || len(encs) < 2 {
		t.Fatal("need encounters", err)
	}
	d := demo.New().Frame(14 * 60)
	for i := range d.AllPlayers {
		if i == 0 {
			continue
		}
		if i-1 < len(encs) {
			name, tag := store.SplitRiotID(encs[i-1].Name)
			d.AllPlayers[i].RiotID = name + "#" + tag
			d.AllPlayers[i].SummonerName = name
		}
	}
	var snaps []model.Snapshot
	for gt := 5.0; gt <= 14*60; gt += 5 {
		snaps = append(snaps, model.Snapshot{GameTime: gt, CS: int(gt / 60 * 7), Gold: 300 + gt, TeamItemGold: int(gt * 20), EnemyItemGold: int(gt*19 + 300)})
	}
	h.open("Live")
	h.feed(bus.Live{Data: d, SessionID: 999, Snapshots: snaps})
	frame := h.render("live_intel")
	if !strings.Contains(frame, "MET") && !strings.Contains(frame, "◆") {
		t.Error("live scoreboard should mark players met before")
	}
}

// pagesDrain runs commands synchronously (skipping timers) so lazy loads complete.
func pagesDrain(a *App, cmd tea.Cmd, depth int) {
	if cmd == nil || depth > 5 {
		return
	}
	done := make(chan tea.Msg, 1)
	go func() { done <- cmd() }()
	var msg tea.Msg
	select {
	case msg = <-done:
	case <-time.After(2 * time.Second):
		return // a timer (tick): skip it
	}
	switch m := msg.(type) {
	case nil:
	case tea.BatchMsg:
		for _, c := range m {
			pagesDrain(a, c, depth+1)
		}
	case tickMsg:
	default:
		_, next := a.Update(m)
		pagesDrain(a, next, depth+1)
	}
}

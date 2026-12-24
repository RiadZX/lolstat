package ui

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/RiadZX/lolstat/internal/bus"
	"github.com/RiadZX/lolstat/internal/demo"
	"github.com/RiadZX/lolstat/internal/ingest"
	"github.com/RiadZX/lolstat/internal/model"
	"github.com/RiadZX/lolstat/internal/source/opgg"
	"github.com/RiadZX/lolstat/internal/store"
	"github.com/RiadZX/lolstat/internal/ui/pages"
	"github.com/RiadZX/lolstat/internal/ui/theme"
)

// fakeOPGG answers like OP.GG's MCP endpoint with a saved Jinx page.
func fakeOPGG(t *testing.T) *httptest.Server {
	page, err := os.ReadFile("../source/opgg/testdata/jinx_adc.txt")
	if err != nil {
		t.Fatal(err)
	}
	lanes, err := os.ReadFile("../source/opgg/testdata/lane_meta.txt")
	if err != nil {
		t.Fatal(err)
	}
	guides := map[string][]byte{}
	for k, f := range map[string]string{"GWEN|GWEN": "gwen_vs_gwen", "GWEN|DARIUS": "gwen_vs_darius", "DARIUS|DARIUS": "darius_vs_gwen"} {
		b, err := os.ReadFile("../source/opgg/testdata/" + f + ".txt")
		if err != nil {
			t.Fatal(err)
		}
		guides[k] = b
	}
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		var req struct {
			ID     int    `json:"id"`
			Method string `json:"method"`
			Params struct {
				Name      string            `json:"name"`
				Arguments map[string]string `json:"arguments"`
			} `json:"params"`
		}
		_ = json.Unmarshal(b, &req)
		w.Header().Set("Mcp-Session-Id", "s1")
		switch req.Method {
		case "initialize":
			_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":{}}`))
		case "tools/call":
			text := page
			switch req.Params.Name {
			case "lol_list_lane_meta_champions":
				text = lanes
			case "lol_get_lane_matchup_guide":
				text = guides[req.Params.Arguments["my_champion"]+"|"+req.Params.Arguments["opponent_champion"]]
				if text == nil {
					text = guides["GWEN|GWEN"]
				}
			}
			out, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": map[string]any{"content": []map[string]any{{"type": "text", "text": string(text)}}}})
			_, _ = w.Write(out)
		default:
			w.WriteHeader(http.StatusAccepted)
		}
	}))
}

// TestDraftControl plays a champion select from the Draft page: search,
// hover, lock in, runes and spells, all through the simulated client.
func TestDraftControl(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := demo.Seed(st); err != nil {
		t.Fatal(err)
	}
	srv := fakeOPGG(t)
	defer srv.Close()
	svc := opgg.NewService(st)
	svc.Client.URL = srv.URL

	sim := demo.New()
	sim.SetDraftProgress(0.62) // the user's turn to pick
	ctx := &pages.Context{Store: st, Theme: theme.Default(), Demo: true, LCU: sim, Control: sim, OPGG: svc}
	draft := pages.NewDraft()
	app := New(ctx, []pages.Page{pages.NewOverview(), draft}, nil)
	feed := func(msg tea.Msg) {
		_, cmd := app.Update(msg)
		drain(app, cmd, 0)
	}
	session := func() {
		raw, err := sim.GetRaw(nil, "/lol-champ-select/v1/session")
		if err != nil {
			t.Fatal(err)
		}
		cs, err := ingest.ParseChampSelect(raw)
		if err != nil {
			t.Fatal(err)
		}
		feed(bus.ChampSelect{Active: true, State: cs})
	}
	keys := func(s ...string) {
		sim.SetDraftProgress(0.62) // hold the clock: still the user's turn
		for _, k := range s {
			switch k {
			case "enter":
				feed(tea.KeyMsg{Type: tea.KeyEnter})
			default:
				feed(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)})
			}
		}
		session()
	}
	feed(load(st)())
	feed(tea.WindowSizeMsg{Width: 160, Height: 45})
	session()
	frame := func() string { return ansi.Strip(app.View()) }
	if f := frame(); !strings.Contains(f, "YOUR PICK") || !strings.Contains(f, "OP.GG") {
		t.Fatalf("draft page not showing the turn:\n%s", f)
	}
	out := os.Getenv("LOLSTAT_RENDER_DIR")
	save := func(name string) {
		if out != "" {
			_ = os.WriteFile(filepath.Join(out, name+".txt"), []byte(frame()), 0o644)
		}
	}
	save("ctl0_turn")

	// a main of the demo user that this random draft left free
	raw, _ := sim.GetRaw(nil, "/lol-champ-select/v1/session")
	cs0, _ := ingest.ParseChampSelect(raw)
	gone := map[int]bool{}
	for _, m := range cs0.Members {
		if m.ChampionID != 0 && !(m.Team == 1 && m.CellID == cs0.MyCell) {
			gone[m.ChampionID] = true
		}
	}
	b1, b2 := cs0.Bans()
	for _, id := range append(b1, b2...) {
		gone[id] = true
	}
	jinx, query := 0, ""
	for _, c := range []struct {
		id int
		q  string
	}{{101, "jinx"}, {110, "kai"}, {105, "ezr"}, {115, "cait"}, {106, "lux"}} {
		if !gone[c.id] {
			jinx, query = c.id, c.q
			break
		}
	}
	// search it and hover it
	keys("/")
	for _, r := range query {
		keys(string(r))
	}
	save("ctl1_search")
	keys("enter")
	me := func() (int, int) {
		raw, _ := sim.GetRaw(nil, "/lol-champ-select/v1/session")
		cs, _ := ingest.ParseChampSelect(raw)
		m, _ := cs.Me()
		return m.ChampionID, m.Intent
	}
	if _, intent := me(); intent != jinx {
		t.Fatalf("hover did not reach the client: intent %d\n%s", intent, frame())
	}
	// one L only arms; the second locks in
	keys("L")
	if id, _ := me(); id != 0 {
		t.Fatal("locked in on a single L")
	}
	if !strings.Contains(frame(), "press L again") {
		t.Fatalf("no confirmation prompt:\n%s", frame())
	}
	keys("L")
	if id, _ := me(); id != jinx {
		t.Fatalf("not locked in: %d\n%s", id, frame())
	}
	save("ctl2_locked")

	// runes and spells from OP.GG
	keys("R")
	var saved bool
	for _, pg := range sim.RunePages() {
		if strings.HasPrefix(pg.Name, "lolstat ") && pg.Current && len(pg.Perks) == 9 {
			saved = true
		}
		if pg.Name == "My page" && len(pg.Perks) != 0 {
			t.Fatal("the user's own page was changed")
		}
	}
	if !saved {
		t.Fatalf("rune page not saved: %+v\n%s", sim.RunePages(), frame())
	}
	keys("R") // again: replaces its own page, no new one
	n := 0
	for _, pg := range sim.RunePages() {
		if strings.HasPrefix(pg.Name, "lolstat") {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("%d lolstat pages after two imports", n)
	}
	keys("F")
	raw, _ = sim.GetRaw(nil, "/lol-champ-select/v1/session")
	cs, _ := ingest.ParseChampSelect(raw)
	m, _ := cs.Me()
	if m.Spell1 != 4 || m.Spell2 != 21 { // Flash stays on D, Barrier from OP.GG
		t.Fatalf("spells %d %d\n%s", m.Spell1, m.Spell2, frame())
	}
	save("ctl3_spells")
	for _, sz := range [][2]int{{160, 45}, {100, 30}} {
		feed(tea.WindowSizeMsg{Width: sz[0], Height: sz[1]})
		lines := strings.Split(app.View(), "\n")
		if len(lines) != sz[1] {
			t.Errorf("%dx%d: %d lines", sz[0], sz[1], len(lines))
		}
		for i, l := range lines {
			if ansi.StringWidth(l) > sz[0] {
				t.Errorf("%dx%d: line %d is %d wide", sz[0], sz[1], i, ansi.StringWidth(l))
			}
		}
		save("ctl4_" + itoa(sz[0]))
	}
}

// TestLiveOPGGBuild checks the Live page shows OP.GG's build for your
// champion with what you own ticked and the next item named.
func TestLiveOPGGBuild(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := demo.Seed(st); err != nil {
		t.Fatal(err)
	}
	srv := fakeOPGG(t)
	defer srv.Close()
	svc := opgg.NewService(st)
	svc.Client.URL = srv.URL
	ctx := &pages.Context{Store: st, Theme: theme.Default(), Demo: true, OPGG: svc}
	app := New(ctx, []pages.Page{pages.NewLive()}, nil)
	feed := func(msg tea.Msg) {
		_, cmd := app.Update(msg)
		drain(app, cmd, 0)
	}
	feed(load(st)())
	feed(tea.WindowSizeMsg{Width: 160, Height: 45})
	d := demo.New().Frame(20 * 60) // you play Jinx bottom
	feed(bus.Live{Data: d, SessionID: 5})
	feed(bus.Live{Data: d, SessionID: 5})
	f := ansi.Strip(app.View())
	if !strings.Contains(f, "OP.GG") || !strings.Contains(f, "next:") {
		t.Fatalf("no OP.GG build on the Live page:\n%s", f)
	}
	if out := os.Getenv("LOLSTAT_RENDER_DIR"); out != "" {
		_ = os.WriteFile(filepath.Join(out, "live_opgg.txt"), []byte(f), 0o644)
	}
}

// TestDraftBan bans a champion from the Draft page during the user's ban.
func TestDraftBan(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := demo.Seed(st); err != nil {
		t.Fatal(err)
	}
	sim := demo.New()
	ctx := &pages.Context{Store: st, Theme: theme.Default(), Demo: true, LCU: sim, Control: sim}
	app := New(ctx, []pages.Page{pages.NewDraft()}, nil)
	feed := func(msg tea.Msg) {
		_, cmd := app.Update(msg)
		drain(app, cmd, 0)
	}
	state := func() (cs model.ChampSelect) {
		sim.SetDraftProgress(0.10) // the user's ban
		raw, err := sim.GetRaw(nil, "/lol-champ-select/v1/session")
		if err != nil {
			t.Fatal(err)
		}
		cs, _ = ingest.ParseChampSelect(raw)
		feed(bus.ChampSelect{Active: true, State: cs})
		return cs
	}
	feed(load(st)())
	feed(tea.WindowSizeMsg{Width: 160, Height: 45})
	state()
	if f := ansi.Strip(app.View()); !strings.Contains(f, "YOUR BAN") || !strings.Contains(f, "BAN SUGGESTIONS") {
		t.Fatalf("ban turn not shown:\n%s", f)
	}
	// ban Yasuo unless it is gone already, else Garen
	target, q := 107, "yasuo"
	cs := state()
	b1, b2 := cs.Bans()
	for _, id := range append(b1, b2...) {
		if id == target {
			target, q = 112, "garen"
		}
	}
	for _, k := range append([]string{"/"}, strings.Split(q, "")...) {
		feed(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)})
	}
	feed(tea.KeyMsg{Type: tea.KeyEnter})
	state()
	feed(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("L")})
	feed(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("L")})
	cs = state()
	b1, _ = cs.Bans()
	found := false
	for _, id := range b1 {
		found = found || id == target
	}
	if !found {
		t.Fatalf("not banned: bans %v\n%s", b1, ansi.Strip(app.View()))
	}
}

// TestMetaOPGG shows OP.GG's tier list on the Meta page, switches lanes and
// back to the lobby meta.
func TestMetaOPGG(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := demo.Seed(st); err != nil {
		t.Fatal(err)
	}
	srv := fakeOPGG(t)
	defer srv.Close()
	svc := opgg.NewService(st)
	svc.Client.URL = srv.URL
	ctx := &pages.Context{Store: st, Theme: theme.Default(), Demo: true, OPGG: svc}
	app := New(ctx, []pages.Page{pages.NewMeta()}, nil)
	feed := func(msg tea.Msg) {
		_, cmd := app.Update(msg)
		drain(app, cmd, 0)
	}
	key := func(k string) { feed(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)}) }
	feed(load(st)())
	out := os.Getenv("LOLSTAT_RENDER_DIR")
	for _, size := range [][2]int{{160, 45}, {100, 30}} {
		feed(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		key("1")
		f := ansi.Strip(app.View())
		if !strings.Contains(strings.ToUpper(f), "OP.GG TIER LIST") {
			t.Fatalf("no tier list:\n%s", f)
		}
		for _, l := range strings.Split(f, "\n") {
			if ansi.StringWidth(l) > size[0] {
				t.Fatalf("too wide at %v: %q", size, l)
			}
		}
		if out != "" {
			_ = os.WriteFile(filepath.Join(out, "meta_opgg_"+itoa(size[0])+".txt"), []byte(f), 0o644)
		}
	}
	feed(tea.WindowSizeMsg{Width: 160, Height: 45})
	for i := 0; i < 5; i++ { // every lane renders
		key("p")
		if f := ansi.Strip(app.View()); !strings.Contains(strings.ToUpper(f), "OP.GG TIER LIST") {
			t.Fatalf("lane %d:\n%s", i, f)
		}
	}
	key("s")
	if f := ansi.Strip(app.View()); !strings.Contains(strings.ToUpper(f), "LOBBY META") {
		t.Fatalf("s did not switch to the lobby meta:\n%s", f)
	}
}

// TestCounters opens Gwen top's counters: the full list, how to play the
// selected matchup and who to pick into it, at two sizes.
func TestCounters(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := demo.Seed(st); err != nil {
		t.Fatal(err)
	}
	srv := fakeOPGG(t)
	defer srv.Close()
	svc := opgg.NewService(st)
	svc.Client.URL = srv.URL
	ctx := &pages.Context{Store: st, Theme: theme.Default(), Demo: true, OPGG: svc}
	app := New(ctx, []pages.Page{pages.NewMeta()}, nil)
	feed := func(msg tea.Msg) {
		_, cmd := app.Update(msg)
		drain(app, cmd, 0)
	}
	feed(load(st)())
	feed(tea.WindowSizeMsg{Width: 160, Height: 45})
	feed(pages.Push{Page: pages.NewCounters("Gwen", 887, "TOP", "Darius")})
	out := os.Getenv("LOLSTAT_RENDER_DIR")
	for _, size := range [][2]int{{160, 45}, {100, 30}} {
		feed(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		f := ansi.Strip(app.View())
		for _, want := range []string{"Gwen vs Darius", "Darius has the lane advantage", "Defensive", "Conqueror", "Pick into Darius"} {
			if size[0] == 160 && !strings.Contains(strings.ToLower(f), strings.ToLower(want)) {
				t.Fatalf("missing %q:\n%s", want, f)
			}
		}
		for _, l := range strings.Split(f, "\n") {
			if ansi.StringWidth(l) > size[0] {
				t.Fatalf("too wide at %v: %q", size, l)
			}
		}
		if out != "" {
			_ = os.WriteFile(filepath.Join(out, "counters_"+itoa(size[0])+".txt"), []byte(f), 0o644)
		}
	}
	// Darius is a good matchup for Gwen: it opens under Best matchups
	if f := ansi.Strip(app.View()); !strings.Contains(f, "▌ Darius") {
		t.Fatalf("Darius not selected:\n%s", f)
	}
	// into the pick suggestions, open one: its own counters page
	feed(tea.KeyMsg{Type: tea.KeyRight})
	feed(tea.KeyMsg{Type: tea.KeyDown})
	feed(tea.KeyMsg{Type: tea.KeyEnter})
	if f := ansi.Strip(app.View()); !strings.Contains(f, "COUNTERS · ") || strings.Contains(f, "COUNTERS · GWEN") {
		t.Fatalf("enter on a pick did not open its counters:\n%s", f)
	}
}

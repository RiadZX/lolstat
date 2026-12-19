// Package ui is the Bubble Tea root model: tabs, global keys, mouse, header and
// footer. Screens live in ui/pages and are passed in, so the app knows nothing
// about what any page shows.
package ui

import (
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/RiadZX/lolstat/internal/bus"
	"github.com/RiadZX/lolstat/internal/model"
	"github.com/RiadZX/lolstat/internal/scout"
	"github.com/RiadZX/lolstat/internal/store"
	"github.com/RiadZX/lolstat/internal/ui/pages"
	w "github.com/RiadZX/lolstat/internal/ui/widgets"
)

type App struct {
	ctx       *pages.Context
	pages     []pages.Page
	active    int
	width     int
	height    int
	showHelp  bool
	autoLive  bool
	sync      func()
	tabX      [][2]int
	lastBench time.Time
	stack     []pages.Page // detail screens open on top of the active tab

	now       func() time.Time // the clock; tests replace it
	introOn   bool             // play the boot sequence once the size is known
	introAt   time.Time        // when it started; zero until then
	introDone bool
	istats    introStats
	pal       palette
	toasts    []toast
	animating bool // a frame tick is in flight
	lastLogAt time.Time
}

// Option configures the app.
type Option func(*App)

// WithIntro plays the animated boot sequence when the dashboard opens.
func WithIntro() Option { return func(a *App) { a.introOn = true } }

// withClock replaces the clock (tests).
func withClock(now func() time.Time) Option { return func(a *App) { a.now = now } }

// top is the screen that receives keys and is drawn.
func (a *App) top() pages.Page {
	if n := len(a.stack); n > 0 {
		return a.stack[n-1]
	}
	return a.pages[a.active]
}

func (a *App) capturing() bool {
	c, ok := a.top().(pages.Capturer)
	return ok && c.Capturing()
}

func (a *App) push(p pages.Page) tea.Cmd {
	a.stack = append(a.stack, p)
	return p.Update(pages.WheelMsg{}, a.ctx) // lets the screen start its lazy loads
}

// New builds the app. sync is called when the user asks for a match-history sync.
func New(ctx *pages.Context, ps []pages.Page, sync func(), opts ...Option) *App {
	a := &App{ctx: ctx, pages: ps, sync: sync, autoLive: true, now: time.Now}
	for _, o := range opts {
		o(a)
	}
	return a
}

// introActive reports whether the boot sequence is on screen.
func (a *App) introActive() bool {
	return a.introOn && !a.introDone && !a.introAt.IsZero()
}

func (a *App) finishIntro() {
	a.introDone = true
}

// animate starts the frame clock if something on screen is moving.
func (a *App) animate() tea.Cmd {
	if a.animating || !(a.introActive() || len(a.toasts) > 0) {
		return nil
	}
	a.animating = true
	return frame()
}

func (a *App) pageIndex(title string) int {
	for i, p := range a.pages {
		if p.Title() == title {
			return i
		}
	}
	return a.active
}

// switchTab closes detail screens and shows tab i.
func (a *App) switchTab(i int) tea.Cmd {
	if i < 0 || i >= len(a.pages) {
		return nil
	}
	a.stack = nil
	a.active = i
	return a.pages[i].Update(pages.WheelMsg{}, a.ctx)
}

func (a *App) doSync() tea.Cmd {
	if a.sync != nil {
		a.sync()
	}
	a.ctx.Logs = append(a.ctx.Logs, bus.Log{Text: "Sync requested…"})
	a.lastLogAt = a.now()
	return a.toast("Sync requested…", false)
}

func (a *App) cycleFilter() tea.Cmd {
	a.ctx.Filter = a.ctx.Filter.Next()
	a.ctx.ApplyFilter()
	return tea.Batch(a.broadcast(pages.WheelMsg{}), a.toast("Filter: "+a.ctx.Filter.String(), false))
}

type tickMsg struct{}

type dataMsg struct {
	games  []model.Game
	net    []model.NetSession
	rank   map[string][]model.RankEntry
	champs map[int]string
	items  map[int]string
	itemCl map[int]string
	counts store.Counts
}

type benchMsg store.Benchmark

func tick() tea.Cmd {
	return tea.Tick(500*time.Millisecond, func(time.Time) tea.Msg { return tickMsg{} })
}

func load(st *store.Store) tea.Cmd {
	return func() tea.Msg {
		var d dataMsg
		d.games, _ = st.Games()
		d.net, _ = st.NetSessions()
		d.rank = map[string][]model.RankEntry{}
		for _, q := range []string{"RANKED_SOLO_5x5", "RANKED_FLEX_SR"} {
			d.rank[q], _ = st.RankHistory(q)
		}
		d.champs, _ = st.Names("champion")
		d.items, _ = st.Names("item")
		d.itemCl, _ = st.Names("item_class")
		d.counts = st.Counts()
		return d
	}
}

func bench(st *store.Store, gt float64, session int64, champ string) tea.Cmd {
	return func() tea.Msg {
		b, _ := st.BenchmarkAt(gt, session, champ)
		if b.Samples < 3 && champ != "" { // not enough on this champion: use all games
			b, _ = st.BenchmarkAt(gt, session, "")
		}
		return benchMsg(b)
	}
}

func (a *App) Init() tea.Cmd {
	cmds := []tea.Cmd{load(a.ctx.Store), tick(), tea.SetWindowTitle("lolstat")}
	if a.introOn {
		cmds = append(cmds, loadIntroStats(a.ctx.Store))
	}
	return tea.Batch(cmds...)
}

func (a *App) livePage() int {
	for i, p := range a.pages {
		if p.Title() == "Live" {
			return i
		}
	}
	return -1
}

func (a *App) broadcast(msg tea.Msg) tea.Cmd {
	var cmds []tea.Cmd
	for _, p := range a.pages {
		cmds = append(cmds, p.Update(msg, a.ctx))
	}
	for _, p := range a.stack {
		cmds = append(cmds, p.Update(msg, a.ctx))
	}
	return tea.Batch(cmds...)
}

func (a *App) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch m := msg.(type) {
	case tea.WindowSizeMsg:
		a.width, a.height = m.Width, m.Height
		if a.introOn && !a.introDone {
			switch {
			case !introFits(m.Width, m.Height):
				a.finishIntro() // never squeeze the intro into a small window
			case a.introAt.IsZero():
				a.introAt = a.now()
				return a, a.animate()
			}
		}
		return a, nil

	case tickMsg:
		a.ctx.Blink = !a.ctx.Blink
		return a, tick()

	case frameMsg:
		a.animating = false
		if a.introActive() && a.now().Sub(a.introAt) >= introLen {
			a.finishIntro()
		}
		a.pruneToasts()
		return a, a.animate()

	case introStatsMsg:
		a.istats = introStats(m)
		return a, nil

	case paletteIndexMsg:
		a.pal.players, a.pal.matches = m.players, m.matches
		if a.pal.open {
			sel := a.pal.sel
			a.rebuildPalette()
			a.pal.sel = min(sel, max(0, len(a.pal.hits)-1))
		}
		return a, nil

	case dataMsg:
		a.ctx.AllGames = m.games
		a.ctx.NetSessions = m.net
		a.ctx.RankHists = m.rank
		a.ctx.ChampNames = m.champs
		a.ctx.ItemNames = m.items
		a.ctx.ItemClass = m.itemCl
		a.ctx.Counts = m.counts
		a.ctx.ApplyFilter()
		return a, a.broadcast(msg)

	case bus.Live:
		was := a.ctx.Live
		live := m
		a.ctx.Live = &live
		var cmd tea.Cmd
		if was == nil {
			if a.autoLive {
				if i := a.livePage(); i >= 0 {
					a.active = i
				}
			}
			cmd = load(a.ctx.Store)
		}
		if time.Since(a.lastBench) > 5*time.Second && m.Data != nil {
			a.lastBench = time.Now()
			champ := ""
			if me := m.Data.Me(); me != nil {
				champ = me.ChampionName
			}
			cmd = tea.Batch(cmd, bench(a.ctx.Store, m.Data.GameData.GameTime, m.SessionID, champ))
		}
		return a, cmd

	case bus.LiveEnded:
		a.ctx.Live = nil
		a.ctx.Benchmark = store.Benchmark{}
		return a, load(a.ctx.Store)

	case bus.Client:
		a.ctx.Client = m
		return a, nil

	case bus.ChampSelect:
		was := a.ctx.Draft
		if !m.Active {
			a.ctx.Draft, a.ctx.DraftScout = nil, nil
			return a, nil
		}
		cs := m.State
		a.ctx.Draft = &cs
		if was == nil && a.autoLive {
			for i, p := range a.pages {
				if p.Title() == "Draft" {
					a.active, a.stack = i, nil
				}
			}
		}
		return a, a.broadcast(msg)

	case bus.DraftScout:
		if a.ctx.DraftScout == nil {
			a.ctx.DraftScout = map[string]scout.Player{}
		}
		a.ctx.DraftScout[m.Player.PUUID] = m.Player
		return a, nil

	case bus.Scout:
		if a.ctx.ScoutFor != m.SessionID || a.ctx.Scout == nil {
			a.ctx.Scout, a.ctx.ScoutFor = map[string]scout.Player{}, m.SessionID
		}
		a.ctx.Scout[m.Player.RiotID] = m.Player
		return a, a.broadcast(msg)

	case bus.Net:
		n := m
		a.ctx.Net = &n
		return a, a.broadcast(msg)

	case bus.DataChanged:
		return a, load(a.ctx.Store)

	case bus.Log:
		a.ctx.Logs = append(a.ctx.Logs, m)
		if len(a.ctx.Logs) > 50 {
			a.ctx.Logs = a.ctx.Logs[1:]
		}
		a.lastLogAt = a.now()
		return a, a.toast(m.Text, m.Err)

	case benchMsg:
		a.ctx.Benchmark = store.Benchmark(m)
		return a, nil

	case pages.Push:
		return a, a.push(m.Page)
	case pages.Pop:
		if n := len(a.stack); n > 0 {
			a.stack = a.stack[:n-1]
		}
		return a, nil
	case pages.OpenMatch:
		return a, a.push(pages.NewMatch(a.ctx, m.MatchID, m.GameID))
	case pages.OpenPlayer:
		return a, a.push(pages.NewPlayer(a.ctx, m.PUUID))

	case tea.MouseMsg:
		if a.introActive() {
			return a, nil
		}
		if a.pal.open {
			switch m.Button {
			case tea.MouseButtonWheelUp:
				a.pal.sel = max(0, a.pal.sel-1)
			case tea.MouseButtonWheelDown:
				a.pal.sel = min(max(0, len(a.pal.hits)-1), a.pal.sel+1)
			}
			return a, nil
		}
		switch {
		case m.Button == tea.MouseButtonWheelUp:
			return a, a.top().Update(pages.WheelMsg{Delta: -3}, a.ctx)
		case m.Button == tea.MouseButtonWheelDown:
			return a, a.top().Update(pages.WheelMsg{Delta: 3}, a.ctx)
		case m.Action == tea.MouseActionPress && m.Button == tea.MouseButtonLeft && m.Y == 0:
			for i, r := range a.tabX {
				if m.X >= r[0] && m.X < r[1] {
					a.active = i
					a.stack = nil
					return a, a.pages[i].Update(pages.WheelMsg{}, a.ctx)
				}
			}
		}
		return a, nil

	case tea.KeyMsg:
		if a.introActive() { // any key skips the intro
			a.finishIntro()
			return a, nil
		}
		if a.pal.open {
			return a, a.paletteKey(m)
		}
		if m.String() == "ctrl+c" {
			return a, tea.Quit
		}
		if m.String() == "ctrl+k" {
			a.showHelp = false
			return a, a.openPalette()
		}
		if a.showHelp {
			a.showHelp = false
			return a, nil
		}
		if a.capturing() {
			return a, a.top().Update(m, a.ctx)
		}
		if m.String() == ":" {
			return a, a.openPalette()
		}
		if len(a.stack) > 0 && (m.String() == "esc" || m.String() == "backspace") {
			a.stack = a.stack[:len(a.stack)-1]
			return a, nil
		}
		switch m.String() {
		case "ctrl+c", "q":
			return a, tea.Quit
		case "tab":
			a.stack = nil
			a.active = (a.active + 1) % len(a.pages)
			return a, a.pages[a.active].Update(pages.WheelMsg{}, a.ctx)
		case "shift+tab":
			a.stack = nil
			a.active = (a.active - 1 + len(a.pages)) % len(a.pages)
			return a, a.pages[a.active].Update(pages.WheelMsg{}, a.ctx)
		case "f":
			return a, a.cycleFilter()
		case "r":
			return a, a.doSync()
		case "a":
			a.autoLive = !a.autoLive
			return a, a.toast("Auto-switch to Live "+onOff(a.autoLive), false)
		case "?":
			a.showHelp = true
			return a, nil
		}
		if s := m.String(); len(s) == 1 && s[0] >= '1' && s[0] <= '9' {
			if i := int(s[0] - '1'); i < len(a.pages) {
				a.stack = nil
				a.active = i
				return a, a.pages[i].Update(pages.WheelMsg{}, a.ctx)
			}
		}
		return a, a.top().Update(m, a.ctx)
	}
	// anything else (lazy loads etc.) goes to every page
	return a, a.broadcast(msg)
}

func (a *App) help(width, height int) string {
	t := a.ctx.Theme
	iw, _ := w.Inner(width, height)
	colW := iw / 2
	row := func(k, d string) string { return w.Fit(t.Key.Render(k), 17) + t.KeyDesc.Render(d) }
	left := []string{
		t.Big.Render("Navigate"), "",
		row("ctrl+k  or  :", "command palette"),
		row("tab / shift+tab", "next / previous page"),
		row("1 … "+itoa(len(a.pages)), "jump to a page"),
		row("enter", "open the selected row"),
		row("esc / backspace", "back out of details"),
		row("click a tab", "jump to it"),
		row("mouse wheel", "scroll lists"),
	}
	right := []string{
		t.Big.Render("Act"), "",
		row("f", "queue filter: "+a.ctx.Filter.String()),
		row("r", "sync match history now"),
		row("a", "auto-switch to Live: "+onOff(a.autoLive)),
		row("?", "toggle this help"),
		row("q / ctrl+c", "quit"),
	}
	pal := []string{
		t.Big.Render("In the palette"), "",
		row("type", "fuzzy search everything"),
		row("↑↓ / tab", "move the selection"),
		row("enter", "open it"),
		row("esc", "clear, then close"),
	}
	var here []string
	for _, b := range a.top().Help() {
		here = append(here, row(b.Key, b.Desc))
	}
	if len(here) > 0 {
		here = append([]string{t.Big.Render("On this screen"), ""}, here...)
	}
	two := func(l, r []string) []string {
		var out []string
		for i := 0; i < max(len(l), len(r)); i++ {
			var a, b string
			if i < len(l) {
				a = l[i]
			}
			if i < len(r) {
				b = r[i]
			}
			out = append(out, w.Fit(a, colW)+w.Fit(b, iw-colW))
		}
		return out
	}
	lines := two(left, right)
	lines = append(lines, "")
	lines = append(lines, two(pal, here)...)
	c := a.ctx.Counts
	lines = append(lines, "", t.Big.Render("Your data"),
		t.Label.Render("games ")+t.Value.Render(itoa(c.Games))+t.Label.Render(" · live games ")+t.Value.Render(itoa(c.Sessions))+
			t.Label.Render(" · snapshots ")+t.Value.Render(itoa(c.Snapshots))+t.Label.Render(" · events ")+t.Value.Render(itoa(c.Events))+
			t.Label.Render(" · network logs ")+t.Value.Render(itoa(c.NetGames))+t.Label.Render(" · rank changes ")+t.Value.Render(itoa(c.RankPoints)),
		"", t.Faint.Render("press any key to close"))
	return w.Panel(t, "Help", strings.Join(lines, "\n"), width, height, true)
}

func onOff(b bool) string {
	if b {
		return "on"
	}
	return "off"
}

func itoa(n int) string { return strconv.Itoa(n) }

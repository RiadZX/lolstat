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
}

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
func New(ctx *pages.Context, ps []pages.Page, sync func()) *App {
	return &App{ctx: ctx, pages: ps, sync: sync, autoLive: true}
}

type tickMsg struct{}

type dataMsg struct {
	games  []model.Game
	net    []model.NetSession
	rank   []model.RankEntry
	champs map[int]string
	items  map[int]string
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
		d.rank, _ = st.RankHistory("RANKED_SOLO_5x5")
		d.champs, _ = st.Names("champion")
		d.items, _ = st.Names("item")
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
	return tea.Batch(load(a.ctx.Store), tick(), tea.SetWindowTitle("lolstat"))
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
		return a, nil

	case tickMsg:
		a.ctx.Blink = !a.ctx.Blink
		return a, tick()

	case dataMsg:
		a.ctx.AllGames = m.games
		a.ctx.NetSessions = m.net
		a.ctx.RankHist = m.rank
		a.ctx.ChampNames = m.champs
		a.ctx.ItemNames = m.items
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
		return a, nil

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
		if a.showHelp {
			a.showHelp = false
			return a, nil
		}
		if m.String() == "ctrl+c" {
			return a, tea.Quit
		}
		if a.capturing() {
			return a, a.top().Update(m, a.ctx)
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
			a.ctx.Filter = a.ctx.Filter.Next()
			a.ctx.ApplyFilter()
			return a, a.broadcast(pages.WheelMsg{})
		case "r":
			if a.sync != nil {
				a.sync()
			}
			a.ctx.Logs = append(a.ctx.Logs, bus.Log{Text: "Sync requested…"})
			return a, nil
		case "a":
			a.autoLive = !a.autoLive
			return a, nil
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

func (a *App) View() string {
	if a.width == 0 {
		return "starting…"
	}
	t := a.ctx.Theme
	if a.width < 90 || a.height < 26 {
		return w.Center(t.Warn.Render("lolstat needs at least 90×26 — make the window bigger"), a.width)
	}
	header := a.header()
	footer := a.footer()
	bodyH := a.height - 2
	var body string
	if a.showHelp {
		body = a.help(a.width, bodyH)
	} else {
		body = a.top().View(a.ctx, a.width, bodyH)
	}
	body = w.Block(body, a.width, bodyH)
	return header + "\n" + body + "\n" + footer
}

func (a *App) header() string {
	t := a.ctx.Theme
	logo := t.Logo.Render(" ◆ LOLSTAT ")
	x := w.Width(logo)
	a.tabX = a.tabX[:0]
	var tabs strings.Builder
	for i, p := range a.pages {
		label := itoa(i+1) + " " + p.Title()
		if p.Title() == "Live" && a.ctx.Live != nil {
			dot := "●"
			if !a.ctx.Blink {
				dot = "○"
			}
			label += " " + dot
		}
		var s string
		if i == a.active {
			s = t.TabActive.Render(label)
		} else {
			s = t.TabIdle.Render(label)
		}
		a.tabX = append(a.tabX, [2]int{x, x + w.Width(s)})
		x += w.Width(s)
		tabs.WriteString(s)
	}
	var right string
	c := a.ctx.Client
	switch {
	case a.ctx.Demo:
		right = t.Warn.Render("DEMO ") + t.Accent.Render("● "+c.Summoner.RiotID())
	case c.Connected:
		right = t.Win.Render("● ") + t.Value.Render(c.Summoner.RiotID())
	default:
		right = t.Faint.Render("○ client offline")
	}
	right += " "
	left := logo + tabs.String()
	gap := a.width - w.Width(left) - w.Width(right)
	if gap < 1 {
		return w.Fit(left, a.width)
	}
	return left + strings.Repeat(" ", gap) + right
}

func (a *App) footer() string {
	t := a.ctx.Theme
	keys := []pages.Binding{{Key: "tab/1-" + itoa(len(a.pages)), Desc: "switch"}, {Key: "f", Desc: a.ctx.Filter.String()}, {Key: "r", Desc: "sync"}, {Key: "?", Desc: "help"}, {Key: "q", Desc: "quit"}}
	if len(a.stack) > 0 {
		keys = []pages.Binding{{Key: "esc", Desc: "back"}, {Key: "?", Desc: "help"}}
	}
	keys = append(keys, a.top().Help()...)
	var parts []string
	for _, k := range keys {
		parts = append(parts, t.Key.Render(k.Key)+" "+t.KeyDesc.Render(k.Desc))
	}
	left := " " + strings.Join(parts, t.Faint.Render(" · "))
	right := ""
	if n := len(a.ctx.Logs); n > 0 {
		l := a.ctx.Logs[n-1]
		st := t.Faint
		if l.Err {
			st = t.LossS
		}
		right = st.Render(l.Text) + " "
	}
	space := a.width - w.Width(left)
	if space < 10 {
		return w.Fit(left, a.width)
	}
	return left + w.FitRight(w.Fit(right, min(space, w.Width(right))), space)
}

func (a *App) help(width, height int) string {
	t := a.ctx.Theme
	row := func(k, d string) string { return w.Fit(t.Key.Render(k), 14) + t.KeyDesc.Render(d) }
	lines := []string{
		t.Big.Render("Keys"), "",
		row("tab / →", "next page"), row("shift+tab / ←", "previous page"), row("1 … 6", "jump to a page"),
		row("click a tab", "jump to it"), row("mouse wheel", "scroll lists"),
		row("f", "cycle queue filter (all, solo, flex, normal, ARAM, other)"),
		row("r", "sync match history from the League client now"),
		row("a", "auto-switch to Live when a game starts: "+onOff(a.autoLive)),
		row("?", "toggle this help"), row("q / ctrl+c", "quit"), "",
		t.Big.Render("On this page"), "",
	}
	for _, b := range a.top().Help() {
		lines = append(lines, row(b.Key, b.Desc))
	}
	c := a.ctx.Counts
	lines = append(lines, "", t.Big.Render("Your data"), "",
		t.Label.Render("Games ")+t.Value.Render(itoa(c.Games))+t.Label.Render("  ·  live games watched ")+t.Value.Render(itoa(c.Sessions))+
			t.Label.Render("  ·  snapshots ")+t.Value.Render(itoa(c.Snapshots))+t.Label.Render("  ·  events ")+t.Value.Render(itoa(c.Events))+
			t.Label.Render("  ·  network logs ")+t.Value.Render(itoa(c.NetGames))+t.Label.Render("  ·  rank changes ")+t.Value.Render(itoa(c.RankPoints)),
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

package pages

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/RiadZX/lolstat/internal/analytics"
	"github.com/RiadZX/lolstat/internal/model"
	w "github.com/RiadZX/lolstat/internal/ui/widgets"
)

// History lists every recorded game; the detail panel compares the selected
// game with your averages and, when lolstat watched it live, charts it.
type History struct {
	table   w.Table
	page    int
	loaded  map[int64][]model.Snapshot
	pending int64
}

func NewHistory() *History { return &History{loaded: map[int64][]model.Snapshot{}} }

func (p *History) Title() string   { return "History" }
func (p *History) Help() []Binding { return navHelp }

func (p *History) Update(msg tea.Msg, ctx *Context) tea.Cmd {
	switch m := msg.(type) {
	case tea.KeyMsg:
		if d, home, end, ok := listKeys(m, max(1, p.page)); ok {
			switch {
			case home:
				p.table.Home()
			case end:
				p.table.End()
			default:
				p.table.Move(d)
			}
		}
	case WheelMsg:
		p.table.Move(m.Delta)
	case SnapshotsLoaded:
		p.loaded[m.GameID] = m.Snapshots
		if p.pending == m.GameID {
			p.pending = 0
		}
	}
	return p.ensureLoaded(ctx)
}

func (p *History) ensureLoaded(ctx *Context) tea.Cmd {
	i := p.table.SelectedIn(len(ctx.Games))
	if i < 0 {
		return nil
	}
	id := ctx.Games[i].GameID
	if _, ok := p.loaded[id]; ok || p.pending == id {
		return nil
	}
	p.pending = id
	return LoadSnapshots(ctx.Store, id)
}

func (p *History) View(ctx *Context, width, height int) string {
	t := ctx.Theme
	p.table.Cols = []w.Column{{Title: "When", Width: 12}, {Title: "Result", Width: 6}, {Title: "Champion"}, {Title: "Queue", Width: 9},
		{Title: "K/D/A", Width: 8, Right: true}, {Title: "KDA", Width: 5, Right: true}, {Title: "CS", Width: 4, Right: true},
		{Title: "CS/m", Width: 4, Right: true}, {Title: "Dmg", Width: 6, Right: true}, {Title: "Vis", Width: 3, Right: true}, {Title: "Time", Width: 5, Right: true}}
	p.table.Rows = p.table.Rows[:0]
	for _, g := range ctx.Games {
		res, rs := resultCell(t, g.Win)
		p.table.Rows = append(p.table.Rows, []w.Cell{
			w.C(g.CreatedAt.Format("Jan 02 15:04"), t.Faint),
			w.C(res, rs),
			w.C(g.Champion, t.Value),
			w.C(analytics.QueueName(g.QueueID, g.Mode), t.Label),
			w.C(kdaStr(g), t.Value),
			w.C(f1(g.KDA()), lipgloss.NewStyle().Foreground(kdaColor(t, g.KDA()))),
			w.C(itoa(g.CS), t.Label),
			w.C(f1(g.CSPerMin()), lipgloss.NewStyle().Foreground(t.Teal)),
			w.C(kNum(g.Damage), lipgloss.NewStyle().Foreground(t.Red)),
			w.C(itoa(g.Vision), lipgloss.NewStyle().Foreground(t.Purple)),
			w.C(dur(g), t.Label),
		})
	}
	cols := w.Split(width, 13, 7)
	if width < 120 {
		cols = []int{width}
	}
	tw, th := w.Inner(cols[0], height)
	p.page = th - 2
	list := w.Panel(t, "Match history · "+p.table.Position()+" · "+ctx.Filter.String(), p.table.View(t, tw, th, true), cols[0], height, true)
	if len(cols) == 1 {
		return list
	}
	return w.Row(list, p.detail(ctx, cols[1], height))
}

func (p *History) detail(ctx *Context, width, height int) string {
	t := ctx.Theme
	i := p.table.Selected()
	if i < 0 || i >= len(ctx.Games) {
		return w.Panel(t, "Game", t.Faint.Render("No games yet"), width, height, false)
	}
	g := ctx.Games[i]
	avg := analytics.Summarize(ctx.Games, 0)
	iw, ih := w.Inner(width, height)
	res, rs := resultCell(t, g.Win)
	lw := 9
	row := func(label string, v float64, avgV float64, digits int) string {
		return kv(t, label, t.Value.Render(w.Fit(strings.TrimSuffix(fmtD(v, digits), ".0"), 8))+delta(t, v-avgV, digits, false)+t.Faint.Render(" vs avg"), lw)
	}
	lines := []string{
		rs.Render(res) + "  " + t.Big.Render(g.Champion) + t.Label.Render("  lvl "+itoa(g.Level)),
		t.Faint.Render(g.CreatedAt.Format("Mon Jan 2 · 15:04") + " · " + analytics.QueueName(g.QueueID, g.Mode) + " · " + dur(g)),
		"",
		kv(t, "K/D/A", t.Value.Render(w.Fit(kdaStr(g), 8))+lipgloss.NewStyle().Foreground(kdaColor(t, g.KDA())).Render(f2(g.KDA())+" KDA"), lw),
		row("CS/min", g.CSPerMin(), avg.CSPerMin, 1),
		row("Gold/min", g.GoldPerMin(), avg.GoldPerMin, 0),
		row("Dmg/min", g.DmgPerMin(), avg.DmgPerMin, 0),
		row("Vision", float64(g.Vision), avg.Vision, 0),
		kv(t, "Taken", t.Value.Render(kNum(g.DamageTaken)), lw),
	}
	if g.MultiKill >= 3 {
		lines = append(lines, kv(t, "Best", t.Warn.Render([]string{"", "", "", "TRIPLE KILL", "QUADRA KILL", "PENTAKILL"}[min(5, g.MultiKill)]), lw))
	}
	var items []string
	for _, id := range g.Items {
		if id == 0 {
			continue
		}
		n := ctx.ItemNames[id]
		if n == "" {
			n = "#" + itoa(id)
		}
		items = append(items, n)
	}
	if len(items) > 0 {
		lines = append(lines, "", t.Label.Render("Items"))
		lines = append(lines, wrap(lipgloss.NewStyle().Foreground(t.Gold).Render(strings.Join(items, " · ")), iw)...)
	}
	lines = append(lines, "")
	snaps, ok := p.loaded[g.GameID]
	switch {
	case !ok:
		lines = append(lines, t.Faint.Render("loading…"))
	case len(snaps) == 0:
		lines = append(lines, t.Faint.Render("lolstat didn't watch this game live,"), t.Faint.Render("so there is no minute-by-minute chart."))
	default:
		var cs []float64
		for _, s := range snaps {
			cs = append(cs, float64(s.CS))
		}
		lines = append(lines, t.Label.Render("CS over the game (recorded live)"))
		ch := max(3, ih-len(lines)-1)
		lines = append(lines, strings.Split(w.Chart(cs, iw, ch, w.ChartOpts{Min: ptr(0), Color: t.Teal, AxisColor: t.Dim}), "\n")...)
	}
	return w.Panel(t, "Game", strings.Join(lines, "\n"), width, height, false)
}

func fmtD(v float64, digits int) string {
	switch digits {
	case 0:
		return f0(v)
	case 1:
		return f1(v)
	}
	return f2(v)
}

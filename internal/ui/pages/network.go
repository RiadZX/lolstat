package pages

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/RiadZX/lolstat/internal/model"
	"github.com/RiadZX/lolstat/internal/source/netlog"
	w "github.com/RiadZX/lolstat/internal/ui/widgets"
)

// Network shows connection quality per game from League's own netstats logs,
// so lag spikes and packet loss can be traced to specific games.
type Network struct {
	table   w.Table
	page    int
	loaded  map[string][]model.NetSample
	pending string
}

func NewNetwork() *Network { return &Network{loaded: map[string][]model.NetSample{}} }

func (p *Network) Title() string   { return "Network" }
func (p *Network) Help() []Binding { return navHelp }

func (p *Network) Update(msg tea.Msg, ctx *Context) tea.Cmd {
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
	case NetSamplesLoaded:
		p.loaded[m.Folder] = m.Samples
		if p.pending == m.Folder {
			p.pending = ""
		}
	}
	i := p.table.SelectedIn(len(ctx.NetSessions))
	if i >= 0 {
		f := ctx.NetSessions[i].Folder
		if ctx.Net != nil && ctx.Net.Folder == f {
			p.loaded[f] = ctx.Net.Samples // live game: always fresh
		} else if _, ok := p.loaded[f]; !ok && p.pending != f {
			p.pending = f
			return LoadNetSamples(ctx.Store, f)
		}
	}
	return nil
}

func quality(ctx *Context, s model.NetSession) (string, lipgloss.Style) {
	q := netlog.Quality(s)
	switch q {
	case "BAD":
		return q, ctx.Theme.LossS
	case "SHAKY":
		return q, ctx.Theme.Warn
	}
	return q, ctx.Theme.Win
}

func (p *Network) View(ctx *Context, width, height int) string {
	t := ctx.Theme
	p.table.Cols = []w.Column{{Title: "Game started", Width: 12}, {Title: "Quality", Width: 7}, {Title: "Avg ms", Width: 6, Right: true},
		{Title: "Max ms", Width: 7, Right: true}, {Title: "Jitter", Width: 6, Right: true}, {Title: "Spikes", Width: 6, Right: true},
		{Title: "Lost", Width: 4, Right: true}, {Title: "Recon", Width: 5, Right: true}, {Title: "Adapter"}}
	p.table.Rows = p.table.Rows[:0]
	bad, shaky := 0, 0
	for _, s := range ctx.NetSessions {
		q, qs := quality(ctx, s)
		switch q {
		case "BAD":
			bad++
		case "SHAKY":
			shaky++
		}
		maxSt := t.Label
		if s.RTTMax > 150 {
			maxSt = t.LossS
		}
		p.table.Rows = append(p.table.Rows, []w.Cell{
			w.C(s.StartedAt.Format("Jan 02 15:04"), t.Faint),
			w.C(q, qs),
			w.C(f1(s.RTTAvg), t.Value),
			w.C(f0(s.RTTMax), maxSt),
			w.C(f1(s.JitterMax), t.Label),
			w.C(itoa(s.Spikes), countStyle(ctx, s.Spikes, t.LossS)),
			w.C(itoa(s.Lost), countStyle(ctx, s.Lost, t.Warn)),
			w.C(itoa(s.Reconnects), countStyle(ctx, s.Reconnects, t.LossS)),
			w.C(s.Adapter, t.Label),
		})
	}
	sumH := 4
	n := len(ctx.NetSessions)
	sw, _ := w.Inner(width, sumH)
	var summary string
	if n == 0 {
		summary = t.Faint.Render("No network logs found yet. League writes one per game in Logs\\GameLogs.")
	} else {
		summary = t.Label.Render("Games logged ") + t.Value.Render(itoa(n)) +
			t.Label.Render("   good ") + t.Win.Render(itoa(n-bad-shaky)) +
			t.Label.Render("   shaky ") + t.Warn.Render(itoa(shaky)) +
			t.Label.Render("   bad ") + t.LossS.Render(itoa(bad)) + "\n" +
			w.SplitBar(float64(n-bad-shaky), float64(bad+shaky), sw, t.Green, t.Loss)
	}
	sumP := w.Panel(t, "Connection health", summary, width, sumH, false)

	rest := height - sumH
	cols := w.Split(width, 3, 2)
	if width < 110 {
		cols = []int{width}
	}
	tw, th := w.Inner(cols[0], rest)
	p.page = th - 2
	list := w.Panel(t, "Per game · "+p.table.Position(), p.table.View(t, tw, th, true), cols[0], rest, true)
	if len(cols) == 1 {
		return w.Col(sumP, list)
	}
	return w.Col(sumP, w.Row(list, p.detail(ctx, cols[1], rest)))
}

func countStyle(ctx *Context, n int, bad lipgloss.Style) lipgloss.Style {
	if n == 0 {
		return ctx.Theme.Faint
	}
	return bad
}

func (p *Network) detail(ctx *Context, width, height int) string {
	t := ctx.Theme
	i := p.table.Selected()
	if i < 0 || i >= len(ctx.NetSessions) {
		return w.Panel(t, "Ping", t.Faint.Render("Select a game"), width, height, false)
	}
	s := ctx.NetSessions[i]
	iw, ih := w.Inner(width, height)
	samples, ok := p.loaded[s.Folder]
	lines := []string{t.Big.Render(s.StartedAt.Format("Mon Jan 2 · 15:04")) + t.Faint.Render("  "+itoa(s.Samples*10/60)+" min logged")}
	if !ok {
		lines = append(lines, t.Faint.Render("loading…"))
		return w.Panel(t, "Ping", strings.Join(lines, "\n"), width, height, false)
	}
	var rtt []float64
	med := netlog.Median(samples)
	var events []string
	for _, x := range samples {
		rtt = append(rtt, x.RTT)
		if netlog.IsSpike(x.RTT, med) || x.Lost > 0 || x.Reconnects > 0 {
			ev := t.Faint.Render(mmss(x.GameTime)+" ") + lipgloss.NewStyle().Foreground(t.Scale(x.RTT, 150, 40)).Render(f0(x.RTT)+" ms")
			if x.Lost > 0 {
				ev += t.Warn.Render("  " + itoa(x.Lost) + " lost")
			}
			if x.Reconnects > 0 {
				ev += t.LossS.Render("  reconnect")
			}
			events = append(events, ev)
		}
	}
	lines = append(lines, t.Label.Render("median ")+t.Value.Render(f1(med)+" ms")+t.Label.Render("  worst ")+
		lipgloss.NewStyle().Foreground(t.Scale(s.RTTMax, 150, 40)).Bold(true).Render(f0(s.RTTMax)+" ms"), "")
	chartH := max(4, ih/2)
	lines = append(lines, strings.Split(w.Chart(rtt, iw, chartH, w.ChartOpts{Min: ptr(0), Color: t.Teal, AxisColor: t.Dim, Format: func(v float64) string { return f0(v) }}), "\n")...)
	lines = append(lines, "", t.Label.Render("Problems in this game"))
	if len(events) == 0 {
		lines = append(lines, t.Win.Render("none: clean connection"))
	}
	for _, e := range events {
		if len(lines) >= ih {
			break
		}
		lines = append(lines, e)
	}
	return w.Panel(t, "Ping", strings.Join(lines, "\n"), width, height, false)
}

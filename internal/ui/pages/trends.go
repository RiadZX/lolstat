package pages

import (
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/RiadZX/lolstat/internal/analytics"
	"github.com/RiadZX/lolstat/internal/model"
	w "github.com/RiadZX/lolstat/internal/ui/widgets"
)

// Trends charts rolling averages and win rate by time of day, weekday, game length and role.
type Trends struct {
	window int
}

func NewTrends() *Trends { return &Trends{window: 10} }

func (p *Trends) Title() string { return "Trends" }
func (p *Trends) Help() []Binding {
	return []Binding{{"w", "rolling window (" + itoa(p.window) + ")"}}
}

func (p *Trends) Update(msg tea.Msg, ctx *Context) tea.Cmd {
	if k, ok := msg.(tea.KeyMsg); ok && k.String() == "w" {
		switch p.window {
		case 5:
			p.window = 10
		case 10:
			p.window = 20
		default:
			p.window = 5
		}
	}
	return nil
}

func (p *Trends) View(ctx *Context, width, height int) string {
	t := ctx.Theme
	games := ctx.Games
	barsH := 11
	ch := (height - barsH) / 2
	barsH = height - 2*ch

	type spec struct {
		title  string
		metric func(model.Game) float64
		color  lipgloss.Color
		opts   w.ChartOpts
	}
	specs := []spec{
		{"Win rate", analytics.WinValue, t.Green, w.ChartOpts{Min: ptr(0), Max: ptr(100), Ref: ptr(50), NegColor: t.Loss, Format: func(v float64) string { return f0(v) + "%" }}},
		{"KDA", func(g model.Game) float64 { return g.KDA() }, t.Orange, w.ChartOpts{}},
		{"CS per minute", func(g model.Game) float64 { return g.CSPerMin() }, t.Teal, w.ChartOpts{}},
		{"Damage per minute", func(g model.Game) float64 { return g.DmgPerMin() }, t.Red, w.ChartOpts{}},
	}
	cols := w.Split(width, 1, 1)
	var panels []string
	for i, s := range specs {
		cw := cols[i%2]
		iw, ih := w.Inner(cw, ch)
		vals := analytics.Rolling(games, p.window, s.metric)
		o := s.opts
		o.Color, o.AxisColor = s.color, t.Dim
		head := t.Faint.Render("rolling " + itoa(p.window) + " · oldest → newest")
		if n := len(vals); n > 0 {
			head = t.Label.Render("now ") + lipgloss.NewStyle().Foreground(s.color).Bold(true).Render(f1(vals[n-1])) + "  " + head
		}
		panels = append(panels, w.Panel(t, s.title, head+"\n"+w.Chart(vals, iw, max(1, ih-1), o), cw, ch, false))
	}
	charts := w.Col(w.Row(panels[0], panels[1]), w.Row(panels[2], panels[3]))

	bcols := w.Split(width, 1, 1, 1, 1)
	groups := []struct {
		title   string
		buckets []analytics.Bucket
	}{
		{"By time of day", analytics.ByHour(games)},
		{"By weekday", analytics.ByWeekday(games)},
		{"By game length", analytics.ByDuration(games)},
		{"By role", analytics.ByRole(games)},
	}
	var bars []string
	for i, g := range groups {
		iw, _ := w.Inner(bcols[i], barsH)
		var items []w.BarItem
		for _, b := range g.buckets {
			if b.Games == 0 {
				items = append(items, w.BarItem{Label: b.Label, Value: 0, Text: t.Faint.Render("  —      ")})
				continue
			}
			items = append(items, w.BarItem{Label: b.Label, Value: b.WinRate(),
				Text:  lipgloss.NewStyle().Foreground(wrColor(t, b.WinRate(), b.Games)).Render(w.FitRight(pct(b.WinRate()), 4)) + t.Faint.Render(w.FitRight(itoa(b.Games)+"g", 5)),
				Color: wrColor(t, b.WinRate(), b.Games)})
		}
		body := t.Faint.Render("win rate · games") + "\n" + w.BarList(t, items, iw)
		bars = append(bars, w.Panel(t, g.title, body, bcols[i], barsH, false))
	}
	if len(games) == 0 {
		return w.Panel(t, "Trends", t.Faint.Render("Trends appear once a few games are recorded."), width, height, false)
	}
	return w.Col(charts, w.Row(bars...))
}

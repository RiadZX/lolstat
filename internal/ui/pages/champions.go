package pages

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/RiadZX/lolstat/internal/analytics"
	"github.com/RiadZX/lolstat/internal/model"
	w "github.com/RiadZX/lolstat/internal/ui/widgets"
)

// Champions lists per-champion performance with a detail panel for the selection.
type Champions struct {
	table w.Table
	sort  analytics.ChampSort
	stats []analytics.ChampStat
	page  int
}

func NewChampions() *Champions { return &Champions{} }

func (p *Champions) Title() string { return "Champions" }
func (p *Champions) Help() []Binding {
	return append([]Binding{{"⏎", "deep dive"}, {"s", "sort: " + p.sort.Next().String()}}, navHelp...)
}

func (p *Champions) Update(msg tea.Msg, ctx *Context) tea.Cmd {
	switch m := msg.(type) {
	case tea.KeyMsg:
		switch m.String() {
		case "s":
			p.sort = p.sort.Next()
			return nil
		case "enter":
			p.stats = analytics.ByChampion(ctx.Games, p.sort)
			if i := p.table.SelectedIn(len(p.stats)); i >= 0 {
				name := p.stats[i].Champion
				id := 0
				for _, g := range ctx.Games {
					if g.Champion == name {
						id = g.ChampionID
						break
					}
				}
				return Send(Push{Page: NewChampionDetail(name, id)})
			}
			return nil
		}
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
	}
	return nil
}

func (p *Champions) View(ctx *Context, width, height int) string {
	t := ctx.Theme
	p.stats = analytics.ByChampion(ctx.Games, p.sort)
	p.table.Cols = []w.Column{{Title: "Champion"}, {Title: "Games", Width: 5, Right: true}, {Title: "WR", Width: 5, Right: true},
		{Title: "KDA", Width: 5, Right: true}, {Title: "CS/m", Width: 5, Right: true}, {Title: "Dmg/m", Width: 6, Right: true},
		{Title: "Gold/m", Width: 6, Right: true}, {Title: "Last played", Width: 11, Right: true}}
	p.table.Rows = p.table.Rows[:0]
	for _, c := range p.stats {
		p.table.Rows = append(p.table.Rows, []w.Cell{
			w.C(c.Champion, t.Value),
			w.C(itoa(c.Games), t.Label),
			w.C(pct(c.WinRate), lipgloss.NewStyle().Foreground(wrColor(t, c.WinRate, c.Games)).Bold(true)),
			w.C(f2(c.KDA), lipgloss.NewStyle().Foreground(kdaColor(t, c.KDA))),
			w.C(f1(c.CSPerMin), lipgloss.NewStyle().Foreground(t.Teal)),
			w.C(f0(c.DmgPerMin), lipgloss.NewStyle().Foreground(t.Red)),
			w.C(f0(c.GoldPerMin), lipgloss.NewStyle().Foreground(t.Gold)),
			w.C(analytics.Ago(c.LastPlayed), t.Faint),
		})
	}
	cols := w.Split(width, 3, 2)
	if width < 110 {
		cols = []int{width}
	}
	tw, th := w.Inner(cols[0], height)
	p.page = th - 2
	list := w.Panel(t, "Champions · "+p.table.Position()+" · by "+p.sort.String()+" · "+ctx.Filter.String(), p.table.View(t, tw, th, true), cols[0], height, true)
	if len(cols) == 1 {
		return list
	}
	return w.Row(list, p.detail(ctx, cols[1], height))
}

func (p *Champions) detail(ctx *Context, width, height int) string {
	t := ctx.Theme
	i := p.table.Selected()
	if i < 0 || i >= len(p.stats) {
		return w.Panel(t, "Details", t.Faint.Render("Pick a champion"), width, height, false)
	}
	c := p.stats[i]
	var games []model.Game
	for _, g := range ctx.Games {
		if g.Champion == c.Champion {
			games = append(games, g)
		}
	}
	all := analytics.Summarize(ctx.Games, 0)
	iw, ih := w.Inner(width, height)
	lw := 10
	hint := t.Key.Render("⏎") + t.Faint.Render(" deep dive")
	lines := []string{
		w.Fit(t.Big.Render(c.Champion)+t.Label.Render("  "+itoa(c.Games)+" games · ")+t.Win.Render(itoa(c.Wins)+"W ")+t.LossS.Render(itoa(c.Losses)+"L"), iw-w.Width(hint)) + hint,
		t.Label.Render("Form  ") + formDots(t, c.Form),
		"",
		kv(t, "Win rate", lipgloss.NewStyle().Foreground(wrColor(t, c.WinRate, c.Games)).Bold(true).Render(w.Fit(pct(c.WinRate), 7))+delta(t, (c.WinRate-all.WinRate)*100, 0, false)+t.Faint.Render(" vs you"), lw),
		kv(t, "KDA", t.Value.Render(w.Fit(f2(c.KDA), 7))+delta(t, c.KDA-all.KDA, 2, false), lw),
		kv(t, "CS/min", t.Value.Render(w.Fit(f1(c.CSPerMin), 7))+delta(t, c.CSPerMin-all.CSPerMin, 1, false), lw),
		kv(t, "Dmg/min", t.Value.Render(w.Fit(f0(c.DmgPerMin), 7))+delta(t, c.DmgPerMin-all.DmgPerMin, 0, false), lw),
		kv(t, "Gold/min", t.Value.Render(w.Fit(f0(c.GoldPerMin), 7))+delta(t, c.GoldPerMin-all.GoldPerMin, 0, false), lw),
		kv(t, "Vision", t.Value.Render(f1(c.Vision)), lw),
		kv(t, "Avg game", t.Value.Render(mmss(c.AvgDuration.Seconds())), lw),
		"",
	}
	if len(games) >= 3 {
		lines = append(lines, t.Label.Render("Win rate over time (rolling 5)"))
		roll := analytics.Rolling(games, 5, analytics.WinValue)
		lines = append(lines, strings.Split(w.Chart(roll, iw, 5, w.ChartOpts{Min: ptr(0), Max: ptr(100), Ref: ptr(50), Color: t.Green, NegColor: t.Loss, AxisColor: t.Dim,
			Format: func(v float64) string { return f0(v) + "%" }}), "\n")...)
		lines = append(lines, "")
	}
	var best *model.Game
	for k := range games {
		if best == nil || games[k].KDA() > best.KDA() {
			best = &games[k]
		}
	}
	if best != nil {
		lines = append(lines, t.Label.Render("Best game  ")+t.Value.Render(kdaStr(*best))+t.Faint.Render(" · "+best.CreatedAt.Format("Jan 2")+" · "+f1(best.CSPerMin())+" cs/m"))
	}
	lines = append(lines, "", t.Label.Render("Recent"))
	for _, g := range games {
		if len(lines) >= ih {
			break
		}
		res, rs := resultCell(t, g.Win)
		lines = append(lines, rs.Render(w.Fit(res, 5))+w.Fit(kdaStr(g), 9)+t.Label.Render(w.Fit(f1(g.CSPerMin())+" cs/m", 11))+t.Faint.Render(analytics.Ago(g.CreatedAt)))
	}
	return w.Panel(t, "Details", strings.Join(lines, "\n"), width, height, false)
}

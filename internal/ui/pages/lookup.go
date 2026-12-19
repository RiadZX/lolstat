package pages

import (
	"context"
	"sort"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/RiadZX/lolstat/internal/analytics"
	"github.com/RiadZX/lolstat/internal/ingest"
	"github.com/RiadZX/lolstat/internal/scout"
	"github.com/RiadZX/lolstat/internal/store"
	w "github.com/RiadZX/lolstat/internal/ui/widgets"
)

// Lookup shows any player by Riot ID, as the League client knows them: rank,
// recent games and champions, plus the games you shared with them. It is the
// profile page of a stats site, read from the client.
type Lookup struct {
	riotID  string
	loaded  bool
	pending bool
	player  scout.Player
	met     store.Intel
	metOK   bool
}

type lookupLoaded struct {
	riotID string
	player scout.Player
	met    store.Intel
	metOK  bool
}

// NewLookup opens the profile of a player by Riot ID ("Name#TAG").
func NewLookup(riotID string) Page { return &Lookup{riotID: riotID} }

func (p *Lookup) Title() string   { return "Lookup" }
func (p *Lookup) Help() []Binding { return []Binding{{"r", "look up again"}, {"esc", "back"}} }

func (p *Lookup) Update(msg tea.Msg, ctx *Context) tea.Cmd {
	switch m := msg.(type) {
	case lookupLoaded:
		if m.riotID == p.riotID {
			p.player, p.met, p.metOK, p.loaded, p.pending = m.player, m.met, m.metOK, true, false
		}
		return nil
	case tea.KeyMsg:
		if m.String() == "r" && !p.pending {
			p.loaded = false
		}
	}
	if p.loaded || p.pending || ctx.LCU == nil {
		return nil
	}
	p.pending = true
	g, st, id := ctx.LCU, ctx.Store, p.riotID
	return func() tea.Msg {
		c, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		pl := scout.Lookup(c, g, id, 20, func(kind, key string, raw []byte) {
			if st != nil {
				_ = ingest.Raw(st, "lcu.scout."+kind, key, raw, time.Now())
			}
		})
		out := lookupLoaded{riotID: id, player: pl}
		if st != nil {
			if in, err := st.LiveIntel([]string{id}); err == nil {
				out.met, out.metOK = in[id], in[id].Games > 0
			}
		}
		return out
	}
}

func (p *Lookup) View(ctx *Context, width, height int) string {
	t := ctx.Theme
	title := "Player · " + p.riotID
	if ctx.LCU == nil {
		return w.Panel(t, title, t.Faint.Render("Player lookups need the League client."), width, height, true)
	}
	if !p.loaded {
		return w.Panel(t, title, t.Faint.Render("asking the League client…"), width, height, true)
	}
	pl := p.player
	if pl.Err != "" {
		return w.Panel(t, title, t.Warn.Render(pl.Err)+"\n\n"+t.Faint.Render("Is the League client open, and is the Riot ID spelled with its #tag?\nr tries again."), width, height, true)
	}

	// ---- header: ranks, recent form, shared games ----
	var head []string
	head = append(head, t.Big.Render(pl.RiotID))
	var ranks []string
	for _, q := range []struct{ id, label string }{{"RANKED_SOLO_5x5", "Solo"}, {"RANKED_FLEX_SR", "Flex"}} {
		r, ok := pl.Rank(q.id)
		if !ok {
			ranks = append(ranks, t.Label.Render(q.label+" ")+t.Faint.Render("unranked"))
			continue
		}
		lbl := r.Tier
		if r.Tier != "MASTER" && r.Tier != "GRANDMASTER" && r.Tier != "CHALLENGER" {
			lbl += " " + r.Division
		}
		s := t.Label.Render(q.label+" ") + lipgloss.NewStyle().Foreground(t.Tier(r.Tier)).Bold(true).Render(lbl+" "+itoa(r.LP)+" LP")
		if n := r.Wins + r.Losses; n > 0 {
			wr := float64(r.Wins) / float64(n)
			s += t.Label.Render("  "+itoa(r.Wins)+"W "+itoa(r.Losses)+"L ") + lipgloss.NewStyle().Foreground(wrColor(t, wr, n)).Render(pct(wr))
		}
		ranks = append(ranks, s)
	}
	head = append(head, strings.Join(ranks, t.Faint.Render("   │   ")))
	wins, games := pl.Record(0)
	form := t.Label.Render("Last "+itoa(games)+" games ") + lipgloss.NewStyle().Foreground(wrColor(t, float64(wins)/float64(max(1, games)), games)).Render(itoa(wins)+"-"+itoa(games-wins))
	if s := pl.Streak(); s >= 2 {
		form += t.Win.Render("  ▲" + itoa(s) + " streak")
	} else if s <= -2 {
		form += t.LossS.Render("  ▼" + itoa(-s) + " streak")
	}
	if p.metOK {
		form += t.Faint.Render("   │   ") + t.Accent.Render("◆ met in "+itoa(p.met.Games)+" of your games") +
			t.Label.Render(" · with you "+itoa(p.met.WinsWith)+"-"+itoa(p.met.GamesWith-p.met.WinsWith)+
				" · against you "+itoa(p.met.WinsAgainst)+"-"+itoa(p.met.GamesAgainst-p.met.WinsAgainst)+" (your wins)")
	} else {
		form += t.Faint.Render("   │   never in your recorded games")
	}
	head = append(head, form)
	header := w.Panel(t, "Player", strings.Join(head, "\n"), width, 5, true)

	rest := height - 5
	cols := w.Split(width, 2, 3)

	// ---- champions in the recent games ----
	type champ struct {
		id, games, wins, k, d, a int
	}
	acc := map[int]*champ{}
	for _, g := range pl.Games {
		if g.Remake {
			continue
		}
		c := acc[g.ChampionID]
		if c == nil {
			c = &champ{id: g.ChampionID}
			acc[g.ChampionID] = c
		}
		c.games++
		c.k, c.d, c.a = c.k+g.Kills, c.d+g.Deaths, c.a+g.Assists
		if g.Win {
			c.wins++
		}
	}
	var champs []*champ
	for _, c := range acc {
		champs = append(champs, c)
	}
	sort.Slice(champs, func(i, j int) bool {
		if champs[i].games != champs[j].games {
			return champs[i].games > champs[j].games
		}
		return champs[i].id < champs[j].id
	})
	cw, ch := w.Inner(cols[0], rest)
	clines := []string{t.Faint.Render(w.Fit("CHAMPION", cw-20) + w.FitRight("GAMES", 6) + w.FitRight("W-L", 7) + w.FitRight("KDA", 7))}
	for _, c := range champs {
		if len(clines) >= ch {
			break
		}
		kda := float64(c.k+c.a) / float64(max(1, c.d))
		clines = append(clines, t.Value.Render(w.Fit(champName(ctx, c.id), cw-20))+t.Label.Render(w.FitRight(itoa(c.games), 6))+
			lipgloss.NewStyle().Foreground(wrColor(t, float64(c.wins)/float64(c.games), c.games)).Render(w.FitRight(itoa(c.wins)+"-"+itoa(c.games-c.wins), 7))+
			lipgloss.NewStyle().Foreground(kdaColor(t, kda)).Render(w.FitRight(f1(kda), 7)))
	}
	champP := w.Panel(t, "Champions · last "+itoa(games)+" games", strings.Join(clines, "\n"), cols[0], rest, false)

	// ---- recent games ----
	gw, gh := w.Inner(cols[1], rest)
	glines := []string{t.Faint.Render(w.Fit("WHEN", 9) + w.Fit("QUEUE", 10) + w.Fit("CHAMPION", max(8, gw-9-10-7-10-7)) + w.Fit("RESULT", 7) + w.FitRight("K/D/A", 10) + w.FitRight("TIME", 7))}
	for _, g := range pl.Games {
		if len(glines) >= gh {
			break
		}
		res, rs := resultCell(t, g.Win)
		if g.Remake {
			res, rs = "REMAKE", t.Faint
		}
		glines = append(glines, t.Label.Render(w.Fit(analytics.Ago(g.At), 9))+t.Faint.Render(w.Fit(analytics.QueueName(g.QueueID, ""), 10))+
			t.Value.Render(w.Fit(champName(ctx, g.ChampionID), max(8, gw-9-10-7-10-7)))+rs.Render(w.Fit(res, 7))+
			t.Value.Render(w.FitRight(itoa(g.Kills)+"/"+itoa(g.Deaths)+"/"+itoa(g.Assists), 10))+t.Faint.Render(w.FitRight(mmss(float64(g.DurationS)), 7)))
	}
	gamesP := w.Panel(t, "Recent games", strings.Join(glines, "\n"), cols[1], rest, false)
	return w.Col(header, w.Row(champP, gamesP))
}

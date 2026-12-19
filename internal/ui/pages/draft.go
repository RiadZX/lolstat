package pages

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"

	"github.com/RiadZX/lolstat/internal/analytics"
	"github.com/RiadZX/lolstat/internal/model"
	"github.com/RiadZX/lolstat/internal/scout"
	"github.com/RiadZX/lolstat/internal/store"
	"github.com/RiadZX/lolstat/internal/ui/theme"
	w "github.com/RiadZX/lolstat/internal/ui/widgets"
)

// Draft is the champion select screen. It opens on its own when champion
// select starts and answers: how do I do on the champion I'm hovering, how have
// I done against each enemy pick and with each ally pick, and which of my
// champions for this position fit best against what they've shown.
//
// Names the client hides in champion select are never looked up.
type Draft struct {
	key     string // what the loaded intel was asked for
	pending string
	intel   store.DraftIntel
	loaded  bool

	// the champion picker
	cursor    int
	offset    int
	search    []rune
	searching bool
	pickable  map[int]bool // champions the client lets the user pick (or ban)
	pickFor   string       // game and action type pickable belongs to
	spells    map[int]string

	og      opggSlot // OP.GG page of the champion under the cursor
	ogMine  opggSlot // OP.GG page of the user's own champion (for runes and spells)
	posPick int      // OP.GG position override for blind queues: index into metaPositions

	// actions and their outcome
	status    string
	statusBad bool
	statusAt  time.Time
	armed     int // champion waiting for a second L to lock in
	armedAt   time.Time
	busy      bool
	panel     int // middle bottom panel: 0 OP.GG, 1 recent games
}

func NewDraft() *Draft { return &Draft{} }

func (p *Draft) Title() string { return "Draft" }

type draftIntelLoaded struct {
	key   string
	intel store.DraftIntel
}

// draftQuery is what the intel depends on.
func draftQuery(cs *model.ChampSelect) (pos string, mine int, allies, enemies []int, puuids []string, key string) {
	if me, ok := cs.Me(); ok {
		pos = me.Position
		mine, _ = me.Champion()
	}
	for _, m := range cs.Members {
		id, _ := m.Champion()
		if m.Team == 1 && m.CellID != cs.MyCell {
			if id != 0 {
				allies = append(allies, id)
			}
			puuids = append(puuids, m.PUUID)
		}
		if m.Team == 2 && m.ChampionID != 0 { // enemies: locked picks only
			enemies = append(enemies, m.ChampionID)
		}
	}
	key = fmt.Sprint(pos, mine, allies, enemies, puuids)
	return
}

func (p *Draft) header(ctx *Context, cs *model.ChampSelect, width int) string {
	t := ctx.Theme
	phase := map[string]string{"PLANNING": "DECLARING INTENT", "BAN_PICK": "BANS & PICKS", "FINALIZATION": "FINALIZING", "GAME_STARTING": "GAME STARTING"}[cs.Phase]
	if phase == "" {
		phase = strings.ToUpper(cs.Phase)
	}
	left := t.Accent.Render(" ◆ CHAMP SELECT ") + t.Value.Render(phase)
	if cs.TimeLeftMs > 0 {
		left += t.Faint.Render("  ·  ") + t.Warn.Render(mmss(float64(cs.TimeLeftMs)/1000)) + t.Label.Render(" left")
	}
	if cs.QueueID != 0 {
		left += t.Faint.Render("  ·  ") + t.Label.Render(analytics.QueueName(cs.QueueID, ""))
	}
	if me, ok := cs.Me(); ok && me.Position != "" {
		left += t.Faint.Render("  ·  ") + t.Label.Render("you: ") + t.Me.Render(strings.ToUpper(me.Position))
	}
	mine, theirs := cs.Bans()
	right := ""
	if len(mine)+len(theirs) > 0 {
		right = t.Label.Render("BANS ") + t.BlueTeam.Render(p.names(ctx, mine)) + t.Faint.Render(" │ ") + t.RedTeam.Render(p.names(ctx, theirs)) + " "
	}
	gap := width - w.Width(left) - w.Width(right)
	if gap < 1 {
		return w.Fit(left, width)
	}
	return left + strings.Repeat(" ", gap) + right
}

func (p *Draft) names(ctx *Context, ids []int) string {
	var out []string
	for _, id := range ids {
		out = append(out, champName(ctx, id))
	}
	if len(out) == 0 {
		return "—"
	}
	return strings.Join(out, " ")
}

// draftRec renders "3-1 75%" coloured by win rate, or a faint dash.
func draftRec(t *theme.Theme, r store.Record) string {
	if r.Games == 0 {
		return t.Faint.Render("—")
	}
	return t.Value.Render(itoa(r.Wins)+"-"+itoa(r.Games-r.Wins)) + " " +
		lipgloss.NewStyle().Foreground(wrColor(t, r.WinRate(), r.Games)).Bold(true).Render(pct(r.WinRate()))
}

var posShort = map[string]string{"top": "TOP", "jungle": "JGL", "middle": "MID", "bottom": "BOT", "utility": "SUP"}

func (p *Draft) team(ctx *Context, cs *model.ChampSelect, team, width, height int) string {
	t := ctx.Theme
	iw, _ := boxInner(width, height)
	var members []model.ChampSelectMember
	for _, m := range cs.Members {
		if m.Team == team {
			members = append(members, m)
		}
	}
	sort.Slice(members, func(i, j int) bool { return members[i].CellID < members[j].CellID })
	title, note := "Your team", "WITH YOU"
	style := t.BlueTeam
	if team == 2 {
		title, note, style = "Enemy team", "YOU VS · IN LANE", t.RedTeam
		if iw < 40 {
			note = "YOU VS"
		}
	}
	lines := []string{t.Faint.Render(w.Fit("POS", 4) + w.Fit("CHAMPION", iw-4-14) + w.FitRight("RECORD", 14))}
	for _, m := range members {
		id, locked := m.Champion()
		pos := posShort[strings.ToLower(m.Position)]
		name := ""
		switch {
		case id == 0:
			name = t.Faint.Render("picking…")
		case locked:
			name = style.Render(champName(ctx, id))
		default:
			name = t.Label.Italic(true).Render(champName(ctx, id) + " ?")
		}
		if team == 1 && m.CellID == cs.MyCell {
			name = t.Me.Render("▸ ") + name
		}
		if sp, ok := ctx.DraftScout[m.PUUID]; ok && m.PUUID != "" && sp.Err == "" && iw >= 36 {
			name += " " + scoutTag(ctx, sp, id)
		}
		rec := ""
		if p.loaded && id != 0 {
			if team == 1 && m.CellID != cs.MyCell {
				rec = draftRec(t, p.intel.WithAlly[id])
				if r, ok := p.intel.Met[m.PUUID]; ok && m.PUUID != "" {
					name += t.Accent.Render(" MET " + itoa(r.Games) + "×")
				}
			}
			if team == 2 && locked {
				rec = draftRec(t, p.intel.VsAny[id])
				if l := p.intel.VsLane[id]; l.Games > 0 && iw >= 40 {
					rec += t.Faint.Render(" · ") + draftRec(t, l)
				}
			}
		}
		lines = append(lines, t.Faint.Render(w.Fit(pos, 4))+w.Fit(name, iw-4-w.Width(rec)-1)+" "+rec)
	}
	return box(t, title, note, strings.Join(lines, "\n"), width, height)
}

// mine is the panel about the champion the user hovers or has locked.
func (p *Draft) mine(ctx *Context, cs *model.ChampSelect, width, height int) string {
	t := ctx.Theme
	iw, _ := boxInner(width, height)
	me, ok := cs.Me()
	id, locked := 0, false
	if ok {
		id, locked = me.Champion()
	}
	if id == 0 {
		return box(t, "Your pick", "", t.Faint.Render("Hover a champion to see your record on it."), width, height)
	}
	name := champName(ctx, id)
	state := "HOVERING"
	if locked {
		state = "LOCKED IN"
	}
	var games []model.Game
	for _, g := range ctx.Games {
		if g.ChampionID == id {
			games = append(games, g)
		}
	}
	lines := []string{t.Big.Render(strings.ToUpper(name)) + "  " + t.Faint.Render(state)}
	if len(games) == 0 {
		lines = append(lines, "", t.Warn.Render("First time on "+name+" in your recorded games."))
	} else {
		s := analytics.Summarize(games, 5)
		lines = append(lines,
			t.Label.Render("games ")+t.Value.Render(itoa(s.Games))+t.Label.Render("  win rate ")+
				lipgloss.NewStyle().Foreground(wrColor(t, s.WinRate, s.Games)).Bold(true).Render(pct(s.WinRate))+
				t.Label.Render("  KDA ")+lipgloss.NewStyle().Foreground(kdaColor(t, s.KDA)).Render(f2(s.KDA))+
				t.Label.Render("  CS/min ")+t.Value.Render(f1(s.CSPerMin)),
			t.Label.Render("last 5 ")+formDots(t, s.Form)+t.Label.Render("   last played ")+t.Value.Render(analytics.Ago(games[0].CreatedAt)))
	}
	// against the revealed enemies on this champion
	var vs []string
	for _, m := range cs.Members {
		if m.Team == 2 && m.ChampionID != 0 {
			if r := p.intel.VsWithMine[m.ChampionID]; r.Games > 0 {
				vs = append(vs, t.RedTeam.Render(champName(ctx, m.ChampionID))+" "+draftRec(t, r))
			}
		}
	}
	lines = append(lines, "")
	if len(vs) > 0 {
		lines = append(lines, t.Label.Render("as "+name+" vs their picks:"))
		row := ""
		for _, v := range vs {
			if w.Width(row)+w.Width(v)+3 > iw && row != "" {
				lines = append(lines, row)
				row = ""
			}
			if row != "" {
				row += t.Faint.Render("   ")
			}
			row += v
		}
		lines = append(lines, row)
	} else if p.loaded {
		lines = append(lines, t.Faint.Render("No games as "+name+" against their picks yet."))
	}
	return box(t, "Your pick", "", strings.Join(lines, "\n"), width, height)
}

func (p *Draft) intelPanel(ctx *Context, cs *model.ChampSelect, width, height int) string {
	t := ctx.Theme
	iw, ih := boxInner(width, height)
	if !p.loaded {
		return box(t, "Intel", "", t.Faint.Render("loading…"), width, height)
	}
	var lines []string
	add := func(s string) {
		for _, l := range draftWrap(s, iw-2) {
			if len(lines) < ih {
				lines = append(lines, l)
			}
		}
	}
	bullet := t.Accent.Render("› ")
	for _, m := range cs.Members {
		if m.Team != 2 || m.ChampionID == 0 {
			continue
		}
		name := champName(ctx, m.ChampionID)
		if r := p.intel.VsLane[m.ChampionID]; r.Games >= 2 {
			add(bullet + fmt.Sprintf("In lane against %s you're %d-%d.", name, r.Wins, r.Games-r.Wins))
		} else if r := p.intel.VsAny[m.ChampionID]; r.Games >= 3 && r.WinRate() <= 0.34 {
			add(bullet + fmt.Sprintf("Games with %s on their team go badly for you: %d-%d.", name, r.Wins, r.Games-r.Wins))
		}
	}
	gone := map[int]bool{} // already picked or banned: not a ban idea any more
	for _, m := range cs.Members {
		if id, _ := m.Champion(); id != 0 {
			gone[id] = true
		}
	}
	b1, b2 := cs.Bans()
	for _, id := range append(b1, b2...) {
		gone[id] = true
	}
	var ns []string
	for _, n := range p.intel.Nemeses {
		if !gone[n.ChampionID] {
			ns = append(ns, fmt.Sprintf("%s (%d-%d)", champName(ctx, n.ChampionID), n.Wins, n.Games-n.Wins))
		}
	}
	if len(ns) > 0 {
		add(bullet + "Ban ideas, lane opponents you lose to most: " + strings.Join(ns, ", ") + ".")
	}
	for _, m := range cs.Members {
		if m.Team == 1 && m.PUUID != "" {
			if r, ok := p.intel.Met[m.PUUID]; ok {
				add(bullet + fmt.Sprintf("You've played with or against a teammate before (%d games, you won %d).", r.Games, r.Wins))
			}
		}
	}
	if len(lines) == 0 {
		add(t.Faint.Render("Nothing notable yet. Observations appear as picks are revealed."))
	}
	return box(t, "Intel", "", strings.Join(lines, "\n"), width, height)
}

// draftWrap breaks styled text on spaces to the width.
func draftWrap(s string, width int) []string {
	words := strings.Split(s, " ")
	var out []string
	cur := ""
	for _, wd := range words {
		if cur != "" && w.Width(cur)+1+w.Width(wd) > width {
			out = append(out, cur)
			cur = "  " + wd
			continue
		}
		if cur != "" {
			cur += " "
		}
		cur += wd
	}
	if cur != "" {
		out = append(out, cur)
	}
	return out
}

// recent lists the user's latest games on the champion they hover or locked.
func (p *Draft) recent(ctx *Context, cs *model.ChampSelect, width, height int) string {
	t := ctx.Theme
	iw, ih := boxInner(width, height)
	id := 0
	if me, ok := cs.Me(); ok {
		id, _ = me.Champion()
	}
	if id == 0 {
		return box(t, "Recent games", "", t.Faint.Render("Hover a champion."), width, height)
	}
	name := champName(ctx, id)
	lines := []string{t.Faint.Render(w.Fit("WHEN", 9) + w.Fit("RESULT", 7) + w.FitRight("K/D/A", 9) + w.FitRight("CS/M", 6) + w.FitRight("TIME", 7))}
	for _, g := range ctx.Games {
		if g.ChampionID != id {
			continue
		}
		if len(lines) >= ih {
			break
		}
		res, rs := resultCell(t, g.Win)
		csm := 0.0
		if m := g.Duration.Minutes(); m > 0 {
			csm = float64(g.CS) / m
		}
		lines = append(lines, t.Label.Render(w.Fit(analytics.Ago(g.CreatedAt), 9))+rs.Render(w.Fit(res, 7))+
			t.Value.Render(w.FitRight(kdaStr(g), 9))+t.Label.Render(w.FitRight(f1(csm), 6))+t.Faint.Render(w.FitRight(dur(g), 7)))
	}
	if len(lines) == 1 {
		lines = append(lines, t.Faint.Render("No games on "+name+" yet."))
	}
	_ = iw
	return box(t, "Recent games · "+name, "", strings.Join(lines, "\n"), width, height)
}

// scoutTag is a teammate's solo rank and their games on the champion, as
// "G2 4/20" (tier letter and division; games on it of their last 20).
func scoutTag(ctx *Context, sp scout.Player, champ int) string {
	t := ctx.Theme
	tag := t.Faint.Render("unr")
	if r, ok := sp.Rank("RANKED_SOLO_5x5"); ok {
		code := map[string]string{"IRON": "I", "BRONZE": "B", "SILVER": "S", "GOLD": "G", "PLATINUM": "P", "EMERALD": "E",
			"DIAMOND": "D", "MASTER": "M", "GRANDMASTER": "GM", "CHALLENGER": "C"}[r.Tier]
		code += map[string]string{"I": "1", "II": "2", "III": "3", "IV": "4"}[r.Division]
		tag = lipgloss.NewStyle().Foreground(t.Tier(r.Tier)).Bold(true).Render(code)
	}
	if champ != 0 {
		if _, n := sp.Record(0); n > 0 {
			cw, cg := sp.Record(champ)
			if cg == 0 {
				tag += t.Warn.Render(" 0/" + itoa(n))
			} else {
				tag += t.Faint.Render(" "+itoa(cg)+"/"+itoa(n)) + lipgloss.NewStyle().Foreground(wrColor(t, float64(cw)/float64(cg), cg)).Render(" "+itoa(cw)+"-"+itoa(cg-cw))
			}
		}
	}
	return tag
}

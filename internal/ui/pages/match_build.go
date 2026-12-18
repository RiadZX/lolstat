package pages

import (
	"strings"

	"github.com/charmbracelet/lipgloss"

	"github.com/RiadZX/lolstat/internal/ui/theme"
	w "github.com/RiadZX/lolstat/internal/ui/widgets"
)

func (m *Match) buildView(ctx *Context, width, height int) string {
	cols := w.Split(width, 2, 3)
	if width < 120 {
		cols = w.Split(width, 9, 11)
	}
	left := m.purchasePanel(ctx, cols[0], height)

	rw := cols[1]
	skillH := 9
	runeH := height - skillH
	right := m.skillPanel(ctx, rw, skillH)
	if runeH >= 5 {
		halves := w.Split(rw, 1, 1)
		right += "\n" + w.Row(m.runePanel(ctx, halves[0], runeH), m.finalBuildPanel(ctx, halves[1], runeH))
	}
	return w.Row(w.Block(left, cols[0], height), w.Block(right, rw, height))
}

// purchasePanel lists your item events grouped by shop visit.
func (m *Match) purchasePanel(ctx *Context, width, height int) string {
	t := ctx.Theme
	iw, ih := boxInner(width, height)
	type visit struct {
		at    int64
		parts []string
	}
	var visits []visit
	count := 0
	for _, e := range m.v.Events {
		if e.PID != m.d.self {
			continue
		}
		var part string
		switch e.Type {
		case "ITEM_PURCHASED":
			part = theme.Fg(t.Green).Render("+") + theme.Fg(t.Gold).Render(m.item(ctx, e.ItemID))
		case "ITEM_SOLD":
			part = theme.Fg(t.Loss).Render("−") + t.Label.Render(m.item(ctx, e.ItemID))
		case "ITEM_UNDO":
			id := e.BeforeID
			if id == 0 {
				id = e.AfterID
			}
			part = t.Faint.Render("↶" + m.item(ctx, id))
		default:
			continue
		}
		count++
		// one visit = events less than 20s apart
		if n := len(visits); n > 0 && e.TsMs-visits[n-1].at < 20000 {
			visits[n-1].parts = append(visits[n-1].parts, part)
			continue
		}
		visits = append(visits, visit{at: e.TsMs, parts: []string{part}})
	}
	var lines []string
	for i, vi := range visits {
		prefix := t.Faint.Render(tsStr(vi.at)) + " " + t.Faint.Render(w.FitRight(itoa(i+1), 2)) + t.Faint.Render(" │ ")
		pw := w.Width(prefix)
		cur := prefix
		for j, p := range vi.parts {
			add := p
			if j > 0 {
				add = t.Faint.Render(" · ") + p
			}
			if w.Width(cur)+w.Width(add) > iw && w.Width(cur) > pw {
				lines = append(lines, cur)
				cur = strings.Repeat(" ", pw-2) + t.Faint.Render("│ ") + p
				continue
			}
			cur += add
		}
		lines = append(lines, cur)
	}
	if len(lines) == 0 {
		lines = noLiveData(t, "Purchase order", m.v.LiveSession != 0)
	}
	m.buildOff = clampI(m.buildOff, 0, max(0, len(lines)-ih))
	note := itoa(count) + " EVENTS · " + itoa(len(visits)) + " VISITS"
	if m.v.LiveDerived {
		note = "RECORDED LIVE · " + note
	}
	return box(t, "PURCHASE LOG", note, strings.Join(lines[m.buildOff:], "\n"), width, height)
}

// skillPanel is the Q/W/E/R × level grid.
func (m *Match) skillPanel(ctx *Context, width, height int) string {
	t := ctx.Theme
	iw, _ := boxInner(width, height)
	var order []int // skill slot per level
	for _, e := range m.v.Events {
		if e.Type == "SKILL_LEVEL_UP" && e.PID == m.d.self && e.SkillSlot >= 1 && e.SkillSlot <= 4 {
			if e.LevelUp == "EVOLVE" {
				continue
			}
			order = append(order, e.SkillSlot)
		}
	}
	if len(order) == 0 {
		return box(t, "SKILL ORDER", "", strings.Join(noLiveData(t, "Skill order", m.v.LiveSession != 0), "\n"), width, height)
	}
	levels := min(18, len(order))
	cw := 3
	if 4+levels*cw > iw {
		cw = 2
	}
	keys := []string{"Q", "W", "E", "R"}
	colors := []lipgloss.Color{t.Teal, t.Blue, t.Purple, t.Gold}
	var lines []string
	var hb strings.Builder
	hb.WriteString(t.Faint.Render("LVL "))
	for l := 1; l <= levels; l++ {
		hb.WriteString(t.Faint.Render(w.FitRight(itoa(l), cw)))
	}
	lines = append(lines, hb.String())
	points := [5]int{}
	maxedAt := [5]int{}
	for s := 1; s <= 4; s++ {
		var sb strings.Builder
		sb.WriteString(lipgloss.NewStyle().Foreground(colors[s-1]).Bold(true).Render(keys[s-1]) + t.Faint.Render(" │"))
		for l := 0; l < levels; l++ {
			if order[l] == s {
				sb.WriteString(lipgloss.NewStyle().Foreground(lipgloss.Color("#0B0F16")).Background(colors[s-1]).Bold(true).Render(w.FitRight(itoa(l+1), cw-1)) + " ")
			} else {
				sb.WriteString(t.Faint.Render(w.FitRight("·", cw-1) + " "))
			}
		}
		lines = append(lines, sb.String())
	}
	for l, s := range order {
		points[s]++
		if (s < 4 && points[s] == 5) && maxedAt[s] == 0 {
			maxedAt[s] = l + 1
		}
	}
	// max order: basic abilities by the level they were maxed, then by points
	pri := []int{1, 2, 3}
	for i := 0; i < len(pri); i++ {
		for j := i + 1; j < len(pri); j++ {
			a, b := pri[i], pri[j]
			ka, kb := maxedAt[a], maxedAt[b]
			if ka == 0 {
				ka = 99
			}
			if kb == 0 {
				kb = 99
			}
			if kb < ka || (kb == ka && points[b] > points[a]) {
				pri[i], pri[j] = b, a
			}
		}
	}
	var mo []string
	for _, s := range pri {
		mo = append(mo, lipgloss.NewStyle().Foreground(colors[s-1]).Bold(true).Render(keys[s-1]))
	}
	lines = append(lines, "", t.Faint.Render("MAX ORDER ")+strings.Join(mo, t.Faint.Render(" › "))+
		t.Faint.Render("    POINTS ")+t.Value.Render("Q"+itoa(points[1])+" W"+itoa(points[2])+" E"+itoa(points[3])+" R"+itoa(points[4])))
	return box(t, "SKILL ORDER", itoa(len(order))+" LEVEL-UPS", strings.Join(lines, "\n"), width, height)
}

func (m *Match) runePanel(ctx *Context, width, height int) string {
	t := ctx.Theme
	me := m.v.Player(m.d.self)
	if me == nil {
		return box(t, "RUNES", "", "", width, height)
	}
	var lines []string
	lines = append(lines, t.Faint.Render("SPELLS  ")+t.Value.Render(m.spell(ctx, me.Spell1))+t.Faint.Render(" · ")+t.Value.Render(m.spell(ctx, me.Spell2)), "")
	if len(me.Perks) == 0 {
		lines = append(lines, t.Faint.Render("no rune data"))
	} else {
		lines = append(lines, theme.Fg(t.Gold).Bold(true).Render("▌"+strings.ToUpper(m.style(me.PerkPrimary))))
		for i, id := range me.Perks[:min(4, len(me.Perks))] {
			st := t.Label
			pre := "  ├ "
			if i == 0 {
				st = t.Warn
				pre = "  ◆ "
			}
			if i == min(4, len(me.Perks))-1 {
				pre = "  └ "
			}
			lines = append(lines, t.Faint.Render(pre)+st.Render(m.perk(id)))
		}
		if len(me.Perks) > 4 {
			lines = append(lines, theme.Fg(t.Teal).Bold(true).Render("▌"+strings.ToUpper(m.style(me.PerkSub))))
			sec := me.Perks[4:min(6, len(me.Perks))]
			for i, id := range sec {
				pre := "  ├ "
				if i == len(sec)-1 {
					pre = "  └ "
				}
				lines = append(lines, t.Faint.Render(pre)+t.Label.Render(m.perk(id)))
			}
		}
		if len(me.Perks) > 6 {
			var sh []string
			for _, id := range me.Perks[6:] {
				sh = append(sh, m.perk(id))
			}
			lines = append(lines, t.Faint.Render("SHARDS ")+t.Label.Render(strings.Join(sh, " · ")))
		}
	}
	return box(t, "RUNES & SPELLS", "", strings.Join(lines, "\n"), width, height)
}

func (m *Match) finalBuildPanel(ctx *Context, width, height int) string {
	t := ctx.Theme
	me := m.v.Player(m.d.self)
	if me == nil {
		return box(t, "FINAL BUILD", "", "", width, height)
	}
	var lines []string
	for i, id := range me.Items {
		slot := w.Fit(itoa(i+1), 2)
		if i == 6 {
			slot = "T "
		}
		name := t.Faint.Render("empty")
		if id != 0 {
			name = theme.Fg(t.Gold).Render(m.item(ctx, id))
		}
		lines = append(lines, t.Faint.Render(slot+"│ ")+name)
	}
	mins := max(1.0, m.v.Duration.Minutes())
	lines = append(lines, "",
		t.Faint.Render("GOLD   ")+t.Value.Render(kNum(me.GoldEarned))+t.Faint.Render("  ")+t.Label.Render(f0(float64(me.GoldEarned)/mins)+"/min"),
		t.Faint.Render("SPENT  ")+t.Value.Render(kNum(me.GoldSpent))+t.Faint.Render("  ")+t.Label.Render(pct(float64(me.GoldSpent)/float64(max(1, me.GoldEarned)))+" of earned"))
	return box(t, "FINAL BUILD", "", strings.Join(lines, "\n"), width, height)
}

// noLiveData explains why purchase or skill order is missing: League's match
// history doesn't include it, so it only exists for games lolstat watched live.
func noLiveData(t *theme.Theme, what string, watched bool) []string {
	if watched {
		return []string{t.Faint.Render(what + " wasn't captured for this game."),
			t.Faint.Render("(Skill order is recorded from Dec 2026 on.)")}
	}
	return []string{t.Label.Render(what + " not available for this game."),
		t.Faint.Render("League's match history doesn't include it;"),
		t.Faint.Render("lolstat records it live. Keep lolstat open while you play.")}
}

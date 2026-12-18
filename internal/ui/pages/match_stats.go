package pages

import (
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/RiadZX/lolstat/internal/store"
	"github.com/RiadZX/lolstat/internal/ui/theme"
	w "github.com/RiadZX/lolstat/internal/ui/widgets"
)

// statRow is one line of the stats comparison: you on the left, the compared
// player on the right, a split bar between. A row with no label is a section
// heading carried in sec.
type statRow struct {
	label, sec  string
	a, b        float64
	f           func(float64) string
	lowerBetter bool
}

// statsView compares you with the compared player (c cycles them) on every
// stat the match has: core numbers, per-minute rates, shares, then every raw
// numeric field. ↑/↓ scroll.
func (m *Match) statsView(ctx *Context, width, height int) string {
	t := ctx.Theme
	me, them := m.v.Player(m.d.self), m.v.Player(m.compared())
	if me == nil || them == nil {
		return box(t, "STATS", "", t.Label.Render("no one to compare with in this match"), width, height)
	}
	rows := m.statRows(me, them)
	iw, ih := boxInner(width, height)
	if ih < 2 {
		return box(t, "STATS", "", "", width, height)
	}

	nameA := m.champ(ctx, me.ChampionID) + " (you)"
	nameB := m.champ(ctx, them.ChampionID) + " · " + m.playerName(ctx, them)
	lw, vw := 22, 9
	bw := max(4, iw-lw-2*vw-2)
	head := t.Faint.Render(w.Fit("", lw)) + theme.Fg(m.teamColor(t, me.TeamID)).Render(w.FitRight(w.Fit(nameA, vw+bw/2), vw+bw/2)) +
		"  " + theme.Fg(m.teamColor(t, them.TeamID)).Render(w.Fit(nameB, iw-lw-vw-bw/2-2))

	body := ih - 1
	m.statsOff = clampI(m.statsOff, 0, max(0, len(rows)-body))
	lines := []string{head}
	for _, r := range rows[m.statsOff:min(len(rows), m.statsOff+body)] {
		if r.label == "" {
			lines = append(lines, t.PanelTitle.Render(w.Fit("▍"+r.sec, iw)))
			continue
		}
		a, b := r.f(r.a), r.f(r.b)
		sa, sb := t.Value, t.Value
		better := r.a > r.b
		if r.lowerBetter {
			better = r.a < r.b
		}
		if r.a != r.b {
			if better {
				sa = t.Win
			} else {
				sb = t.Win
			}
		}
		bar := w.SplitBar(math.Max(0, r.a), math.Max(0, r.b), bw, m.teamColor(t, me.TeamID), m.teamColor(t, them.TeamID))
		lines = append(lines, t.Label.Render(w.Fit(r.label, lw))+sa.Render(w.FitRight(a, vw))+" "+bar+" "+sb.Render(w.Fit(b, vw)))
	}
	note := "c compare · ↑↓ scroll"
	if len(rows) > body {
		note = strconv.Itoa(m.statsOff+1) + "–" + strconv.Itoa(min(len(rows), m.statsOff+body)) + "/" + strconv.Itoa(len(rows)) + " · " + note
	}
	return box(t, "STATS", note, strings.Join(lines, "\n"), width, height)
}

func (m *Match) statRows(a, b *store.MVPlayer) []statRow {
	mins := math.Max(1, m.v.Duration.Minutes())
	n := func(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }
	k := func(v float64) string { return kNum(int(v)) }
	one := func(v float64) string { return f1(v) }
	share := func(v float64) string { return pct(v) }
	div := func(x, y int) float64 {
		if y == 0 {
			return 0
		}
		return float64(x) / float64(y)
	}
	kda := func(p *store.MVPlayer) float64 { return float64(p.Kills+p.Assists) / math.Max(1, float64(p.Deaths)) }
	sec := func(s string) statRow { return statRow{sec: s} }
	row := func(l string, x, y float64, f func(float64) string) statRow {
		return statRow{label: l, a: x, b: y, f: f}
	}
	low := func(l string, x, y float64, f func(float64) string) statRow {
		return statRow{label: l, a: x, b: y, f: f, lowerBetter: true}
	}
	fi := func(v int) float64 { return float64(v) }

	rows := []statRow{
		sec("COMBAT"),
		row("Kills", fi(a.Kills), fi(b.Kills), n),
		low("Deaths", fi(a.Deaths), fi(b.Deaths), n),
		row("Assists", fi(a.Assists), fi(b.Assists), n),
		row("KDA", kda(a), kda(b), one),
		row("Kill participation", div(a.Kills+a.Assists, a.TeamKills), div(b.Kills+b.Assists, b.TeamKills), share),
		row("Largest spree", fi(a.LargestSpree), fi(b.LargestSpree), n),
		row("Largest multikill", fi(a.LargestMultiKill), fi(b.LargestMultiKill), n),
		sec("DAMAGE"),
		row("To champions", fi(a.DmgChampions), fi(b.DmgChampions), k),
		row("Damage / min", fi(a.DmgChampions)/mins, fi(b.DmgChampions)/mins, k),
		row("Team damage share", div(a.DmgChampions, a.TeamDamage), div(b.DmgChampions, b.TeamDamage), share),
		row("Total dealt", fi(a.DmgTotal), fi(b.DmgTotal), k),
		row("Taken", fi(a.DmgTaken), fi(b.DmgTaken), k),
		row("Mitigated", fi(a.DmgMitigated), fi(b.DmgMitigated), k),
		row("Healing", fi(a.Heal), fi(b.Heal), k),
		row("CC time (s)", fi(a.CCTime), fi(b.CCTime), n),
		sec("ECONOMY"),
		row("Gold earned", fi(a.GoldEarned), fi(b.GoldEarned), k),
		row("Gold / min", fi(a.GoldEarned)/mins, fi(b.GoldEarned)/mins, k),
		row("Team gold share", div(a.GoldEarned, a.TeamGold), div(b.GoldEarned, b.TeamGold), share),
		row("CS", fi(a.CS), fi(b.CS), n),
		row("CS / min", fi(a.CS)/mins, fi(b.CS)/mins, one),
		row("Jungle CS", fi(a.CSJungle), fi(b.CSJungle), n),
		row("Level", fi(a.Level), fi(b.Level), n),
		sec("VISION & OBJECTIVES"),
		row("Vision score", fi(a.Vision), fi(b.Vision), n),
		row("Vision / min", fi(a.Vision)/mins, fi(b.Vision)/mins, one),
		row("Wards placed", fi(a.WardsPlaced), fi(b.WardsPlaced), n),
		row("Wards killed", fi(a.WardsKilled), fi(b.WardsKilled), n),
		row("Control wards", fi(a.ControlWards), fi(b.ControlWards), n),
		row("Turrets", fi(a.TurretKills), fi(b.TurretKills), n),
		row("Inhibitors", fi(a.InhibitorKills), fi(b.InhibitorKills), n),
	}

	// every raw numeric field either player has, for digging
	seen := map[string]bool{}
	var keys []string
	for _, ks := range [][]string{a.ExtraKeys, b.ExtraKeys} {
		for _, key := range ks {
			if !seen[key] {
				seen[key] = true
				keys = append(keys, key)
			}
		}
	}
	sort.Strings(keys)
	if len(keys) > 0 {
		rows = append(rows, sec("ALL RAW STATS"))
		for _, key := range keys {
			rows = append(rows, row(key, a.Extra[key], b.Extra[key], n))
		}
	}
	return rows
}

package ui

// The frame around the pages: a two-line command-console header (tabs, then a
// status strip with breadcrumb, client, rank, filter, today's record and a
// clock), the footer with key hints and the activity feed, and the overlays
// (palette, toasts) composited on top of the body.

import (
	"strings"
	"time"

	"github.com/RiadZX/lolstat/internal/ui/pages"
	w "github.com/RiadZX/lolstat/internal/ui/widgets"
)

const headerH, footerH = 2, 1

func (a *App) View() string {
	if a.width == 0 {
		return "starting…"
	}
	t := a.ctx.Theme
	if a.width < 90 || a.height < 26 {
		return w.Center(t.Warn.Render("lolstat needs at least 90×26 — make the window bigger"), a.width)
	}
	if a.introActive() {
		el := a.now().Sub(a.introAt)
		var dash []string
		if el > introLen-introWipe {
			dash = a.dashboard()
		}
		return renderIntro(min(el, introLen), a.width, a.height, a.istats, dash)
	}
	return strings.Join(a.dashboard(), "\n")
}

// dashboard renders header, body (with overlays) and footer as exactly
// a.height lines of a.width cells.
func (a *App) dashboard() []string {
	bodyH := a.height - headerH - footerH
	var body string
	if a.showHelp {
		body = a.help(a.width, bodyH)
	} else {
		body = a.top().View(a.ctx, a.width, bodyH)
	}
	lines := strings.Split(w.Block(body, a.width, bodyH), "\n")
	if a.pal.open {
		lines = dim(lines, hex("#2A3442"))
		box := a.paletteBox(min(a.width-6, 110), bodyH-2)
		bw := w.Width(box[0])
		y := max(0, (bodyH-len(box))/3)
		overlay(lines, box, (a.width-bw)/2, y, a.width)
	}
	if len(a.toasts) > 0 {
		a.drawToasts(lines, a.width)
	}
	out := make([]string, 0, a.height)
	out = append(out, a.tabBar(), a.statusStrip())
	out = append(out, lines...)
	out = append(out, a.footer())
	return out
}

// tabBar is the first header line: logo and the clickable tabs.
func (a *App) tabBar() string {
	t := a.ctx.Theme
	logo := " " + paintB("⬢", cTeal) + " " + gradient("LOLSTAT", true, cGoldHi, cGold) + " " + paint("┃", cBorder)
	x := w.Width(logo)
	a.tabX = a.tabX[:0]
	compact := false
	full := x
	for i, p := range a.pages {
		full += w.Width(itoa(i+1)+" "+p.Title()) + 3
	}
	if full > a.width-2 {
		compact = true
	}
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
		switch {
		case i == a.active:
			s = t.TabActive.Render(label)
		case compact:
			s = t.TabIdle.Padding(0, 0).Render(" " + label)
		default:
			s = t.TabIdle.Render(label)
		}
		a.tabX = append(a.tabX, [2]int{x, x + w.Width(s)})
		x += w.Width(s)
		tabs.WriteString(s)
		if !compact {
			tabs.WriteString(" ")
			x++
		}
	}
	left := logo + " " + tabs.String()
	for i := range a.tabX {
		a.tabX[i][0]++
		a.tabX[i][1]++
	}
	right := ""
	if a.ctx.Demo {
		right = "\x1b[1m" + cOrange.bgSeq() + hex("#0B0F16").seq() + " DEMO " + reset + " "
	}
	gap := a.width - w.Width(left) - w.Width(right)
	if gap < 1 {
		return w.Fit(left, a.width)
	}
	return left + strings.Repeat(" ", gap) + right
}

// seg is one styled piece of the status strip.
type seg struct {
	s    string
	prio int // lower stays longer when space runs out
}

// statusStrip is the second header line: where you are and what's going on.
func (a *App) statusStrip() string {
	bg := hex("#0D1520")
	on := bg.bgSeq()
	cs := func(s string, c rgb, bold bool) string {
		pre := on + c.seq()
		if bold {
			pre = "\x1b[1m" + pre
		}
		return pre + s + reset
	}
	sep := cs("  │  ", cFaint, false)

	// breadcrumb
	crumbs := []string{a.pages[a.active].Title()}
	for _, p := range a.stack {
		crumbs = append(crumbs, p.Title())
	}
	if a.showHelp {
		crumbs = append(crumbs, "Help")
	}
	if a.pal.open {
		crumbs = append(crumbs, "Command")
	}
	left := cs(" ◢ ", cGold, true)
	for i, c := range crumbs {
		if i > 0 {
			left += cs(" › ", cDim, false)
		}
		if i == len(crumbs)-1 {
			left += cs(strings.ToUpper(c), cGoldHi, true)
		} else {
			left += cs(c, cMuted, false)
		}
	}

	// right-hand telemetry
	var segs []seg
	c := a.ctx.Client
	switch {
	case c.Connected && c.Summoner.RiotID() != "":
		segs = append(segs, seg{cs("● ", cGreen, true) + cs(c.Summoner.RiotID(), hex("#E6E6E6"), true), 1})
	case c.Connected:
		segs = append(segs, seg{cs("● ", cGreen, true) + cs("client online", cMuted, false), 1})
	default:
		segs = append(segs, seg{cs("○ ", cDim, false) + cs("client offline", cDim, false), 1})
	}
	if r, ok := a.ctx.Rank(); ok && r.Tier != "" {
		tc := hex(string(a.ctx.Theme.Tier(r.Tier)))
		label := " " + pages.QueueShort(a.ctx.RankQueue()) + " · " + r.Tier
		if r.Division != "" && r.Tier != "MASTER" && r.Tier != "GRANDMASTER" && r.Tier != "CHALLENGER" {
			label += " " + r.Division
		}
		label += " "
		pill := "\x1b[1m" + tc.bgSeq() + hex("#0B0F16").seq() + label + reset
		segs = append(segs, seg{pill + cs(" "+itoa(r.LP)+" LP", tc, true), 2})
	}
	segs = append(segs, seg{cs("⧩ ", cTeal, false) + cs(a.ctx.Filter.String(), cMuted, false), 4})
	if wins, losses := a.today(); wins+losses > 0 {
		segs = append(segs, seg{cs("TODAY ", cDim, false) + cs(itoa(wins)+"W", cGreen, true) + cs("–", cDim, false) + cs(itoa(losses)+"L", cRed, true), 3})
	} else {
		segs = append(segs, seg{cs("TODAY ", cDim, false) + cs("—", cDim, false), 5})
	}
	clock := cs("◷ ", cGold, false) + cs(a.now().Format("15:04:05"), cGoldHi, true) + cs(" ", cWhite, false)

	// drop the least important segments until everything fits
	for {
		r := joinSegs(segs, sep) + sep + clock
		if w.Width(left)+w.Width(r)+2 <= a.width || len(segs) == 0 {
			gap := a.width - w.Width(left) - w.Width(r)
			if gap < 0 {
				return w.Fit(left, a.width)
			}
			return left + cs(strings.Repeat(" ", gap), cWhite, false) + r
		}
		worst := 0
		for i, s := range segs {
			if s.prio > segs[worst].prio {
				worst = i
			}
		}
		segs = append(segs[:worst], segs[worst+1:]...)
	}
}

func joinSegs(segs []seg, sep string) string {
	parts := make([]string, len(segs))
	for i, s := range segs {
		parts[i] = s.s
	}
	return strings.Join(parts, sep)
}

// today counts wins and losses among games started today (local time).
func (a *App) today() (wins, losses int) {
	now := a.now()
	y, m, d := now.Date()
	for _, g := range a.ctx.AllGames {
		if g.Remake {
			continue
		}
		gy, gm, gd := g.CreatedAt.Local().Date()
		if gy != y || gm != m || gd != d {
			if g.CreatedAt.Before(now.Add(-48 * time.Hour)) {
				break // newest first: nothing older can be today
			}
			continue
		}
		if g.Win {
			wins++
		} else {
			losses++
		}
	}
	return
}

func (a *App) footer() string {
	t := a.ctx.Theme
	keys := []pages.Binding{{Key: "ctrl+k", Desc: "command"}, {Key: "tab/1-" + itoa(len(a.pages)), Desc: "switch"}, {Key: "f", Desc: a.ctx.Filter.String()}, {Key: "r", Desc: "sync"}, {Key: "?", Desc: "help & page guide"}, {Key: "q", Desc: "quit"}}
	if len(a.stack) > 0 {
		keys = []pages.Binding{{Key: "esc", Desc: "back"}, {Key: "ctrl+k", Desc: "command"}, {Key: "?", Desc: "help"}}
	}
	if a.pal.open {
		keys = []pages.Binding{{Key: "↑↓", Desc: "select"}, {Key: "enter", Desc: "open"}, {Key: "esc", Desc: "close"}}
	}
	render := func(keys []pages.Binding) string {
		var parts []string
		for _, k := range keys {
			parts = append(parts, t.Key.Render(k.Key)+" "+t.KeyDesc.Render(k.Desc))
		}
		return " " + strings.Join(parts, t.Faint.Render(" · "))
	}
	left := render(keys)
	if !a.pal.open {
		// the screen's own keys come first when space is short
		if full := render(append(append([]pages.Binding{}, keys...), a.top().Help()...)); w.Width(full) <= a.width-36 {
			left = full
		} else if h := a.top().Help(); len(h) > 0 {
			left = render(append(append([]pages.Binding{keys[0]}, h...), keys[1:]...))
		}
	}

	// activity feed: a spinner while the collector is talking, then the last line
	right := ""
	if n := len(a.ctx.Logs); n > 0 {
		l := a.ctx.Logs[n-1]
		col := cDim
		if l.Err {
			col = cRed
		}
		ind := paint("◇ ", cFaint)
		if since := a.now().Sub(a.lastLogAt); !a.lastLogAt.IsZero() && since < 3*time.Second {
			sp := []rune("⣾⣽⣻⢿⡿⣟⣯⣷")
			ind = paint(string(sp[int(since/(80*time.Millisecond))%len(sp)])+" ", cTeal)
			col = cMuted.lerp(hex("#E6E6E6"), 1-float64(since)/float64(3*time.Second))
			if l.Err {
				col = cRed
			}
		}
		stamp := ""
		if !a.lastLogAt.IsZero() {
			stamp = paint(a.lastLogAt.Format("15:04")+" ", cFaint)
		}
		right = ind + stamp + paint(l.Text, col) + " "
	}
	space := a.width - w.Width(left)
	if space < 12 {
		return w.Fit(left, a.width)
	}
	if w.Width(right) > space-2 {
		right = w.Fit(right, space-2)
	}
	return left + w.FitRight(right, space)
}

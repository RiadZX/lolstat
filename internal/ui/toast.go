package ui

// Toasts: collector and app messages slide in at the top right of the body,
// stay for a few seconds and fade out.

import (
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	w "github.com/RiadZX/lolstat/internal/ui/widgets"
)

const (
	toastLife  = 4 * time.Second
	toastIn    = 260 * time.Millisecond
	toastOut   = 600 * time.Millisecond
	maxToasts  = 3
	toastWidth = 46
)

type toast struct {
	text string
	err  bool
	born time.Time
}

// toast queues a message and starts the animation clock.
func (a *App) toast(text string, isErr bool) tea.Cmd {
	now := a.now()
	if n := len(a.toasts); n > 0 && a.toasts[n-1].text == text && now.Sub(a.toasts[n-1].born) < toastLife {
		a.toasts[n-1].born = now // same message again: keep it up
		return a.animate()
	}
	a.toasts = append(a.toasts, toast{text: text, err: isErr, born: now})
	if len(a.toasts) > maxToasts {
		a.toasts = a.toasts[len(a.toasts)-maxToasts:]
	}
	return a.animate()
}

// pruneToasts drops expired toasts.
func (a *App) pruneToasts() {
	now := a.now()
	keep := a.toasts[:0]
	for _, t := range a.toasts {
		if now.Sub(t.born) < toastLife {
			keep = append(keep, t)
		}
	}
	a.toasts = keep
}

// toastKind picks a label and accent colour from the message.
func toastKind(t toast) (string, rgb, rune) {
	l := strings.ToLower(t.text)
	switch {
	case t.err:
		return "ALERT", cRed, '▲'
	case strings.Contains(l, "game ended") || strings.Contains(l, "victory") || strings.Contains(l, "defeat"):
		return "MATCH", cGold, '◆'
	case strings.Contains(l, "game") && strings.Contains(l, "start"):
		return "LIVE", cGreen, '●'
	case strings.Contains(l, "sync"):
		return "SYNC", cTeal, '⟳'
	case strings.Contains(l, "backup") || strings.Contains(l, "backed up"):
		return "BACKUP", cBlue, '⬡'
	}
	return "EVENT", cTeal, '◆'
}

// drawToasts composites the toasts onto the body lines (top right).
func (a *App) drawToasts(body []string, width int) {
	now := a.now()
	y := 1
	for i := len(a.toasts) - 1; i >= 0; i-- { // newest on top
		t := a.toasts[i]
		age := now.Sub(t.born)
		if age >= toastLife {
			continue
		}
		in := easeOut(float64(age) / float64(toastIn))
		alpha := 1.0
		if rem := toastLife - age; rem < toastOut {
			alpha = smooth(float64(rem) / float64(toastOut))
		}
		box := toastBox(t, min(toastWidth, width-4), alpha, age)
		bw := w.Width(box[0])
		x := width - 2 - bw + int((1-in)*float64(bw+2))
		overlay(body, box, x, y, width)
		y += len(box)
		if y+4 > len(body) {
			break
		}
	}
}

// toastBox renders one toast; alpha fades it towards the background.
func toastBox(t toast, bw int, alpha float64, age time.Duration) []string {
	label, accent, icon := toastKind(t)
	bgc := hex("#0B1119")
	fade := func(c rgb) rgb { return bgc.lerp(c, alpha) }
	inner := bw - 2
	bg := bgc.bgSeq()
	cs := func(s string, c rgb, bold bool) string {
		pre := bg + fade(c).seq()
		if bold {
			pre = "\x1b[1m" + pre
		}
		return pre + s + reset
	}
	border := fade(cBorder)
	// a highlight that runs along the top edge as the toast arrives
	var top strings.Builder
	top.WriteString(cs("╭", cBorder, false))
	glint := float64(age) / float64(700*time.Millisecond) * float64(inner+8)
	for i := 0; i < inner; i++ {
		c := border
		if d := float64(i) - glint + 4; d > -4 && d < 4 {
			c = border.lerp(fade(accent), 1-abs(d)/4)
		}
		top.WriteString(bg + c.seq() + "─" + reset)
	}
	top.WriteString(cs("╮", cBorder, false))

	ts := t.born.Format("15:04:05")
	head := cs("▌", accent, false) + cs(" "+string(icon)+" ", accent, true) + cs(label, accent, true)
	head = w.Fit(head+cs(strings.Repeat(" ", max(0, inner-1-w.Width(head)-len(ts)-1)), cWhite, false)+cs(ts, cDim, false)+cs(" ", cWhite, false), inner)

	text := t.text
	if w.Width(text) > inner-4 {
		text = w.Fit(text, inner-4)
	}
	msg := cs("▌", accent, false) + cs("  "+text+strings.Repeat(" ", max(0, inner-3-w.Width(text))), hex("#E6E6E6"), false)

	// life bar along the bottom edge
	left := 1 - float64(age)/float64(toastLife)
	n := int(left * float64(inner))
	bot := cs("╰", cBorder, false) + cs(strings.Repeat("━", n), accent.lerp(bgc, 0.45), false) +
		cs(strings.Repeat("─", inner-n), cBorder, false) + cs("╯", cBorder, false)

	side := cs("│", cBorder, false)
	return []string{top.String(), side + head + side, side + msg + side, bot}
}

func abs(v float64) float64 {
	if v < 0 {
		return -v
	}
	return v
}

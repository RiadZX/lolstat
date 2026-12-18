package ui

// The boot sequence: a rotating hextech sigil, the LOLSTAT logotype decrypting
// out of random glyphs, a gold scanline sweep, a boot log typing out real
// counts from the database and a progress bar, then a scanline wipe into the
// dashboard. Every frame is a pure function of elapsed time, so it renders the
// same in tests and stays smooth at any frame rate.

import (
	"math"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/RiadZX/lolstat/internal/store"
)

const (
	introLen  = 3200 * time.Millisecond // whole sequence
	introWipe = 550 * time.Millisecond  // the final wipe into the dashboard
	fps       = 40
)

var logoArt = []string{
	"██╗      ██████╗ ██╗     ███████╗████████╗ █████╗ ████████╗",
	"██║     ██╔═══██╗██║     ██╔════╝╚══██╔══╝██╔══██╗╚══██╔══╝",
	"██║     ██║   ██║██║     ███████╗   ██║   ███████║   ██║   ",
	"██║     ██║   ██║██║     ╚════██║   ██║   ██╔══██║   ██║   ",
	"███████╗╚██████╔╝███████╗███████║   ██║   ██║  ██║   ██║   ",
	"╚══════╝ ╚═════╝ ╚══════╝╚══════╝   ╚═╝   ╚═╝  ╚═╝   ╚═╝   ",
}

var (
	cGold    = hex("#C8AA6E")
	cGoldHi  = hex("#F0E6D2")
	cGoldDk  = hex("#785A28")
	cTeal    = hex("#0AC8B9")
	cTealDk  = hex("#0A5F66")
	cBlue    = hex("#4FA3FF")
	cMuted   = hex("#7D8BA1")
	cDim     = hex("#4A5568")
	cFaint   = hex("#26303D")
	cGreen   = hex("#3DDC84")
	cRed     = hex("#FF5C7A")
	cWhite   = hex("#FFFFFF")
	cPanel   = hex("#0E1621")
	cBorder  = hex("#344154")
	cOrange  = hex("#FFA94D")
	cPurple  = hex("#B57BFF")
	scramble = []rune("▓▒░█▚▞▙▟╳╱╲◢◣◤◥01#%&$@ABCDEFXZ")
)

// introStats are the numbers the boot log types out.
type introStats struct {
	ready  bool
	counts store.Counts
	onto   store.OntologyCounts
	schema int
}

type introStatsMsg introStats

func loadIntroStats(st *store.Store) tea.Cmd {
	return func() tea.Msg {
		return introStatsMsg{ready: true, counts: st.Counts(), onto: st.OntologyCounts(), schema: st.SchemaVersion()}
	}
}

type frameMsg struct{}

func frame() tea.Cmd {
	return tea.Tick(time.Second/fps, func(time.Time) tea.Msg { return frameMsg{} })
}

// introFits reports whether the intro can be drawn at this size.
func introFits(wd, h int) bool { return wd >= 90 && h >= 26 }

// bootLine is one line of the boot log.
type bootLine struct {
	text   string
	status string
	ok     rgb
}

func (s introStats) bootLines() []bootLine {
	n := func(v int) string {
		if !s.ready {
			return "…"
		}
		return group(v)
	}
	schema := "v" + strconv.Itoa(s.schema)
	return []bootLine{
		{"▸ mounting ontology · schema " + schema + " · " + n(s.onto.RawDocs) + " raw documents", "OK", cGreen},
		{"▸ indexing " + n(max(s.onto.Matches, s.counts.Games)) + " matches · " + n(s.onto.Participants) + " participant rows", "OK", cGreen},
		{"▸ profiling " + n(s.onto.Players) + " players · " + n(s.onto.Aliases) + " aliases resolved", "OK", cGreen},
		{"▸ streaming " + n(s.onto.Frames) + " timeline frames · " + n(s.onto.Events+s.counts.Events) + " events", "OK", cGreen},
		{"▸ link analysis online · " + n(s.counts.Sessions) + " live sessions · " + n(s.counts.NetGames) + " network traces", "LIVE", cTeal},
	}
}

// group formats n with thousands separators.
func group(n int) string {
	s := strconv.Itoa(n)
	if n < 0 {
		return "-" + group(-n)
	}
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

// renderIntro draws the frame at elapsed time el. dash supplies the dashboard
// lines for the closing wipe (nil draws black).
func renderIntro(el time.Duration, wd, h int, s introStats, dash []string) string {
	t := el.Seconds()
	frameNo := int(t * fps)
	c := newCanvas(wd, h)

	drawEmbers(c, t)
	drawHUD(c, t, el)

	// layout: sigil + logo, tagline, boot log, progress bar
	logoW := len([]rune(logoArt[0]))
	const sigW, sigH, gap = 16, 8, 3
	blockW := sigW + gap + logoW
	bx := (wd - blockW) / 2
	blockH := sigH + 2 + 1 + 5 + 2 + 1
	by := max(2, (h-blockH)/2)
	lx, ly := bx+sigW+gap, by+1
	for y := by - 1; y <= by+blockH; y++ { // keep the content area clear of embers
		for x := bx - 2; x < bx+blockW+2; x++ {
			c.set(x, y, ' ', rgb{}, false)
		}
	}

	drawSigil(c, bx, by, sigW, sigH, t)
	drawLogo(c, lx, ly, t, frameNo)

	// tagline types out under the logo
	tag := spaced("RIFT INTELLIGENCE PLATFORM")
	tx := lx + (logoW-len([]rune(tag)))/2
	typed := int(float64(len([]rune(tag))) * clamp01((t-1.0)/0.55))
	for i, r := range []rune(tag)[:typed] {
		f := float64(i) / float64(len([]rune(tag)))
		c.set(tx+i, ly+7, r, cGoldDk.lerp(cGold, 0.6+0.4*math.Sin(f*math.Pi)), false)
	}
	if typed > 0 && typed < len([]rune(tag)) {
		c.set(tx+typed, ly+7, '▌', cGoldHi, false)
	}

	// boot log
	logY := by + sigH + 2
	for i, bl := range s.bootLines() {
		start := 0.55 + float64(i)*0.3
		drawBootLine(c, bx, logY+i, blockW, bl, t-start, frameNo)
	}

	// progress bar
	drawProgress(c, bx, logY+6, blockW, t)

	lines := c.lines()

	// closing wipe: a bright scanline sweeps down, the dashboard behind it
	if wipeStart := (introLen - introWipe).Seconds(); t > wipeStart {
		p := smooth((t - wipeStart) / introWipe.Seconds())
		edge := int(p * float64(h+2))
		for y := 0; y < h; y++ {
			switch {
			case y < edge-1:
				if dash != nil && y < len(dash) {
					lines[y] = dash[y]
				} else {
					lines[y] = strings.Repeat(" ", wd)
				}
			case y == edge-1:
				lines[y] = scanline(wd, cGoldHi, cWhite)
			case y == edge:
				lines[y] = scanline(wd, cGoldDk, cGold)
			}
		}
	}
	return strings.Join(lines, "\n")
}

// scanline is a full-width glowing bar, brightest in the middle.
func scanline(wd int, edge, mid rgb) string {
	var sb strings.Builder
	for x := 0; x < wd; x++ {
		f := 1 - math.Abs(float64(x)/float64(max(1, wd-1))*2-1)
		sb.WriteString(edge.lerp(mid, f*f).seq())
		sb.WriteRune('▀')
	}
	sb.WriteString(reset)
	return sb.String()
}

// spaced puts a space between letters: "ABC" -> "A B C".
func spaced(s string) string {
	rs := []rune(s)
	out := make([]string, len(rs))
	for i, r := range rs {
		out[i] = string(r)
	}
	return strings.Join(out, " ")
}

// drawEmbers fills the background with faint twinkling dots and rising
// hextech embers.
func drawEmbers(c *canvas, t float64) {
	fade := smooth(t / 0.6)
	for y := 0; y < c.h; y++ {
		for x := 0; x < c.w; x++ {
			n := noise(x, y, 7)
			if n < 0.986 {
				continue
			}
			tw := 0.35 + 0.65*(0.5+0.5*math.Sin(t*2.5+n*40))
			c.set(x, y, '·', cFaint.lerp(cDim, tw).scale(fade), false)
		}
	}
	for k := 0; k < 34; k++ {
		speed := 2.5 + noise(k, 2, 0)*6
		x := int(noise(k, 1, 0)*float64(c.w)) + int(math.Sin(t*1.3+float64(k))*1.5)
		y := float64(c.h) - math.Mod(t*speed+noise(k, 3, 0)*float64(c.h), float64(c.h))
		life := 1 - y/float64(c.h) // fades as it rises
		ch := '·'
		if noise(k, 4, 0) > 0.7 {
			ch = '•'
		}
		col := cGoldDk.lerp(cGold, noise(k, 5, 0)).scale(0.25 + 0.6*(1-life)*fade)
		c.set(x, int(y), ch, col, false)
	}
}

// drawHUD draws corner brackets and telemetry labels around the frame.
func drawHUD(c *canvas, t float64, el time.Duration) {
	p := easeOut(t / 0.45)
	arm := int(p * 10)
	col := cGoldDk.lerp(cGold, 0.35)
	for i := 0; i < arm; i++ {
		c.set(1+i, 0, '━', col, false)
		c.set(c.w-2-i, 0, '━', col, false)
		c.set(1+i, c.h-1, '━', col, false)
		c.set(c.w-2-i, c.h-1, '━', col, false)
	}
	vArm := int(p * 3)
	for i := 0; i < vArm; i++ {
		c.set(0, 1+i, '┃', col, false)
		c.set(c.w-1, 1+i, '┃', col, false)
		c.set(0, c.h-2-i, '┃', col, false)
		c.set(c.w-1, c.h-2-i, '┃', col, false)
	}
	if p > 0.05 {
		c.set(0, 0, '┏', col, false)
		c.set(c.w-1, 0, '┓', col, false)
		c.set(0, c.h-1, '┗', col, false)
		c.set(c.w-1, c.h-1, '┛', col, false)
	}
	if t < 0.25 {
		return
	}
	lab := cMuted.scale(smooth((t - 0.25) / 0.3))
	c.text(13, 0, " LOLSTAT//CORE ", lab, true)
	ms := el.Milliseconds()
	timer := " BOOT " + strconv.FormatInt(ms/1000, 10) + "." + pad3(ms%1000) + "s "
	c.text(c.w-13-len(timer), 0, timer, lab, false)
	c.text(13, c.h-1, " SECTOR · SUMMONER'S RIFT ", lab, false)
	right := " LOCAL APIS · NO KEY NEEDED "
	c.text(c.w-13-len([]rune(right)), c.h-1, right, lab, false)
	// a blinking status pip next to the title
	if int(t*4)%2 == 0 {
		c.set(11, 0, '●', cTeal, false)
	}
}

func pad3(n int64) string {
	s := strconv.FormatInt(n, 10)
	for len(s) < 3 {
		s = "0" + s
	}
	return s
}

// drawSigil draws a rotating hextech sigil in braille: an outer gold hexagon
// turning slowly in the plane, a teal hexagonal prism spinning in 3D inside it,
// and a pulsing core.
func drawSigil(c *canvas, x, y, cw, ch int, t float64) {
	b := newBraille(cw, ch)
	alpha := smooth(t / 0.6)
	cx, cy := float64(cw), float64(ch*2) // centre in dots
	R := math.Min(cx, cy) - 1

	// outer ring, drawn on as it fades in
	rot := t * 0.45
	draw := clamp01(t / 0.7)
	for k := 0; k < 6; k++ {
		if float64(k)/6 > draw {
			break
		}
		a0 := rot + float64(k)*math.Pi/3 + math.Pi/6
		a1 := a0 + math.Pi/3
		b.line(cx+R*math.Cos(a0), cy+R*math.Sin(a0), cx+R*math.Cos(a1), cy+R*math.Sin(a1), 0.9, 0.9, cGold, cGoldHi)
	}
	// tick marks between the ring and the prism
	for k := 0; k < 12; k++ {
		a := -rot*1.7 + float64(k)*math.Pi/6
		r0, r1 := R*0.78, R*0.86
		b.line(cx+r0*math.Cos(a), cy+r0*math.Sin(a), cx+r1*math.Cos(a), cy+r1*math.Sin(a), 0.5, 0.5, cGoldDk, cGoldDk)
	}

	// spinning prism
	ay, ax := t*1.6, 0.55+0.15*math.Sin(t*0.9)
	r, depth := R*0.55, R*0.32
	type v3 struct{ x, y, z float64 }
	proj := func(p v3) (float64, float64, float64) {
		// rotate around y then x
		x1 := p.x*math.Cos(ay) + p.z*math.Sin(ay)
		z1 := -p.x*math.Sin(ay) + p.z*math.Cos(ay)
		y1 := p.y*math.Cos(ax) - z1*math.Sin(ax)
		z2 := p.y*math.Sin(ax) + z1*math.Cos(ax)
		s := 1 / (1 + z2/(R*3))
		return cx + x1*s, cy + y1*s, z2
	}
	var top, bot [6][3]float64
	for k := 0; k < 6; k++ {
		a := float64(k) * math.Pi / 3
		px, py, pz := proj(v3{r * math.Cos(a), -depth, r * math.Sin(a)})
		top[k] = [3]float64{px, py, pz}
		px, py, pz = proj(v3{r * math.Cos(a), depth, r * math.Sin(a)})
		bot[k] = [3]float64{px, py, pz}
	}
	shade := func(z float64) (float64, rgb) {
		f := clamp01(0.5 - z/(R*1.2)) // nearer is brighter
		return f, cTealDk.lerp(cTeal, f).lerp(cWhite, f*f*0.35)
	}
	edge := func(a, b2 [3]float64) {
		i0, c0 := shade(a[2])
		i1, c1 := shade(b2[2])
		b.line(a[0], a[1], b2[0], b2[1], i0, i1, c0, c1)
	}
	for k := 0; k < 6; k++ {
		edge(top[k], top[(k+1)%6])
		edge(bot[k], bot[(k+1)%6])
		edge(top[k], bot[k])
	}
	// core
	pulse := 0.5 + 0.5*math.Sin(t*6)
	for a := 0.0; a < 2*math.Pi; a += 0.5 {
		rr := 1.2 + pulse*1.3
		b.plot(cx+rr*math.Cos(a), cy+rr*math.Sin(a), 1, cGoldHi.lerp(cWhite, pulse))
	}
	b.draw(c, x, y, alpha)
}

// drawLogo decrypts the logotype: each cell appears as a flickering glyph and
// resolves left to right, flashes white, then settles into a gold→teal
// gradient; a bright scanline then sweeps across it.
func drawLogo(c *canvas, x, y int, t float64, frameNo int) {
	logoW := len([]rune(logoArt[0]))
	sweep := (t - 1.45) / 0.55 * float64(logoW+16) // x of the scanline
	for row, line := range logoArt {
		for col, r := range []rune(line) {
			if r == ' ' {
				continue
			}
			fx := float64(col) / float64(logoW)
			appear := 0.12 + fx*0.35 + noise(col, row, 1)*0.12
			resolve := 0.5 + fx*0.6 + noise(col, row, 2)*0.18
			if t < appear {
				continue
			}
			if t < resolve {
				g := scramble[int(noise(col, row, frameNo/2)*float64(len(scramble)))%len(scramble)]
				heat := clamp01((t - appear) / (resolve - appear))
				c.set(x+col, y+row, g, cTealDk.lerp(cTeal, heat).scale(0.5+0.5*heat), false)
				continue
			}
			solid := r == '█'
			base := stopsAt([]rgb{cGold, cGoldHi, cTeal}, fx*0.9+float64(row)*0.02)
			if !solid {
				base = cGoldDk.lerp(cTealDk, fx)
			}
			// white flash just after resolving
			flash := 1 - clamp01((t-resolve)/0.22)
			col2 := base.lerp(cWhite, flash*0.9)
			// scanline sweep
			if d := math.Abs(float64(col) - sweep + float64(row)*0.5); d < 6 {
				col2 = col2.lerp(cWhite, (1-d/6)*0.85)
			}
			c.set(x+col, y+row, r, col2, solid)
		}
	}
}

// drawBootLine types one boot log line; el is the time since it started.
func drawBootLine(c *canvas, x, y, wd int, bl bootLine, el float64, frameNo int) {
	if el < 0 {
		return
	}
	rs := []rune(bl.text)
	n := int(float64(len(rs)) * clamp01(el/0.28))
	for i, r := range rs[:n] {
		col := cMuted
		switch {
		case r == '▸':
			col = cGold
		case (r >= '0' && r <= '9') || r == ',' || r == '…':
			col = cGoldHi
		case r == '·':
			col = cDim
		}
		c.set(x+i, y, r, col, r >= '0' && r <= '9')
	}
	if n < len(rs) {
		c.set(x+n, y, '█', cGold, false)
		return
	}
	// dotted leader and status
	status := "[ " + bl.status + " ]"
	sx := x + wd - len(status)
	for i := x + len(rs) + 1; i < sx-1; i++ {
		c.set(i, y, '·', cFaint, false)
	}
	if el < 0.36 { // a short spinner before the status lands
		sp := []rune("⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏")
		c.set(sx+2, y, sp[frameNo%len(sp)], cTeal, false)
		return
	}
	c.text(sx, y, "[ ", cDim, false)
	c.text(sx+2, y, bl.status, bl.ok, true)
	c.text(sx+2+len(bl.status), y, " ]", cDim, false)
}

// drawProgress draws the system check bar with a glinting head.
func drawProgress(c *canvas, x, y, wd int, t float64) {
	if t < 0.45 {
		return
	}
	p := smooth((t - 0.5) / 1.95)
	label := "SYSTEM CHECK"
	labCol := cMuted
	if p >= 1 {
		label = "ALL SYSTEMS NOMINAL"
		labCol = cGreen
	}
	pct := strconv.Itoa(int(p*100)) + "%"
	c.text(x, y, label, labCol, true)
	barX := x + 21
	barW := wd - 21 - 6
	filled := p * float64(barW)
	for i := 0; i < barW; i++ {
		f := float64(i) / float64(barW)
		switch {
		case float64(i) < filled-1:
			col := stopsAt([]rgb{cGoldDk, cGold, cTeal}, f)
			// moving shimmer
			if d := math.Abs(float64(i) - math.Mod(t*60, float64(barW+20)) + 10); d < 4 {
				col = col.lerp(cWhite, (1-d/4)*0.6)
			}
			c.set(barX+i, y, '█', col, false)
		case float64(i) < filled:
			c.set(barX+i, y, '▓', cGoldHi, false)
		default:
			c.set(barX+i, y, '─', cFaint, false)
		}
	}
	pc := cGoldHi
	if p >= 1 {
		pc = cGreen
	}
	c.text(x+wd-len(pct), y, pct, pc, true)
	if p >= 1 && t < introLen.Seconds()-introWipe.Seconds() {
		hint := "press any key"
		c.text(x+wd-len(hint), y+2, hint, cDim, false)
	}
}

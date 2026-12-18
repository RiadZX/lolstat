package ui

// Low-level drawing for the shell's animated parts (intro, toasts, overlays):
// truecolor cells, colour blending, deterministic noise and compositing styled
// lines on top of each other. Everything works in terminal cells and keeps
// widths exact.

import (
	"math"
	"strconv"
	"strings"

	"github.com/charmbracelet/x/ansi"

	w "github.com/RiadZX/lolstat/internal/ui/widgets"
)

type rgb struct{ r, g, b float64 }

func hex(s string) rgb {
	s = strings.TrimPrefix(s, "#")
	v, _ := strconv.ParseUint(s, 16, 32)
	return rgb{float64(v >> 16 & 0xff), float64(v >> 8 & 0xff), float64(v & 0xff)}
}

func (c rgb) lerp(d rgb, t float64) rgb {
	t = clamp01(t)
	return rgb{c.r + (d.r-c.r)*t, c.g + (d.g-c.g)*t, c.b + (d.b-c.b)*t}
}

func (c rgb) scale(f float64) rgb { return rgb{c.r * f, c.g * f, c.b * f} }

func (c rgb) seq() string {
	b := func(v float64) string { return strconv.Itoa(int(math.Max(0, math.Min(255, v)))) }
	return "\x1b[38;2;" + b(c.r) + ";" + b(c.g) + ";" + b(c.b) + "m"
}

func (c rgb) bgSeq() string {
	b := func(v float64) string { return strconv.Itoa(int(math.Max(0, math.Min(255, v)))) }
	return "\x1b[48;2;" + b(c.r) + ";" + b(c.g) + ";" + b(c.b) + "m"
}

const reset = "\x1b[0m"

// paint colours s with c.
func paint(s string, c rgb) string { return c.seq() + s + reset }

// paintB colours s with c in bold.
func paintB(s string, c rgb) string { return "\x1b[1m" + c.seq() + s + reset }

// gradient colours each rune of s along a multi-stop gradient.
func gradient(s string, bold bool, stops ...rgb) string {
	rs := []rune(s)
	var sb strings.Builder
	if bold {
		sb.WriteString("\x1b[1m")
	}
	for i, r := range rs {
		f := 0.0
		if len(rs) > 1 {
			f = float64(i) / float64(len(rs)-1)
		}
		sb.WriteString(stopsAt(stops, f).seq())
		sb.WriteRune(r)
	}
	sb.WriteString(reset)
	return sb.String()
}

// stopsAt samples a multi-stop gradient at f in 0..1.
func stopsAt(stops []rgb, f float64) rgb {
	if len(stops) == 1 {
		return stops[0]
	}
	f = clamp01(f) * float64(len(stops)-1)
	i := int(f)
	if i >= len(stops)-1 {
		return stops[len(stops)-1]
	}
	return stops[i].lerp(stops[i+1], f-float64(i))
}

func clamp01(v float64) float64 { return math.Max(0, math.Min(1, v)) }

// smooth is the smoothstep easing curve.
func smooth(t float64) float64 {
	t = clamp01(t)
	return t * t * (3 - 2*t)
}

// easeOut decelerates towards 1.
func easeOut(t float64) float64 {
	t = clamp01(t)
	return 1 - (1-t)*(1-t)*(1-t)
}

// noise is a cheap deterministic hash of integers to 0..1, so animations
// render identically for the same time (and in tests).
func noise(a, b, c int) float64 {
	h := uint32(a)*374761393 + uint32(b)*668265263 + uint32(c)*2246822519
	h = (h ^ (h >> 13)) * 1274126177
	h ^= h >> 16
	return float64(h&0xffffff) / float64(0xffffff)
}

// ---- cell canvas ----

type cell struct {
	ch   rune
	fg   rgb
	bg   *rgb
	bold bool
}

// canvas is a w×h grid of coloured cells. Only single-width runes may be set.
type canvas struct {
	w, h  int
	cells []cell
}

func newCanvas(wd, h int) *canvas {
	c := &canvas{w: wd, h: h, cells: make([]cell, wd*h)}
	for i := range c.cells {
		c.cells[i].ch = ' '
	}
	return c
}

func (c *canvas) set(x, y int, ch rune, fg rgb, bold bool) {
	if x < 0 || y < 0 || x >= c.w || y >= c.h {
		return
	}
	cl := &c.cells[y*c.w+x]
	cl.ch, cl.fg, cl.bold = ch, fg, bold
}

func (c *canvas) setBg(x, y int, bg rgb) {
	if x < 0 || y < 0 || x >= c.w || y >= c.h {
		return
	}
	b := bg
	c.cells[y*c.w+x].bg = &b
}

func (c *canvas) get(x, y int) rune {
	if x < 0 || y < 0 || x >= c.w || y >= c.h {
		return 0
	}
	return c.cells[y*c.w+x].ch
}

// text writes s starting at x, one rune per cell.
func (c *canvas) text(x, y int, s string, fg rgb, bold bool) {
	for i, r := range []rune(s) {
		c.set(x+i, y, r, fg, bold)
	}
}

// lines renders the canvas, merging runs of equal style.
func (c *canvas) lines() []string {
	out := make([]string, c.h)
	for y := 0; y < c.h; y++ {
		var sb strings.Builder
		var last string
		for x := 0; x < c.w; x++ {
			cl := c.cells[y*c.w+x]
			var style string
			if cl.ch != ' ' || cl.bg != nil {
				style = cl.fg.seq()
				if cl.bold {
					style = "\x1b[1m" + style
				}
				if cl.bg != nil {
					style += cl.bg.bgSeq()
				}
			}
			if style != last {
				sb.WriteString(reset)
				sb.WriteString(style)
				last = style
			}
			sb.WriteRune(cl.ch)
		}
		sb.WriteString(reset)
		out[y] = sb.String()
	}
	return out
}

// ---- braille plotting ----

// braille is a sub-cell canvas: each terminal cell holds 2×4 dots.
type braille struct {
	w, h int // in cells
	dots []uint8
	ints []float64 // brightest intensity plotted into each cell
	cols []rgb     // colour of that brightest plot
}

func newBraille(wd, h int) *braille {
	return &braille{w: wd, h: h, dots: make([]uint8, wd*h), ints: make([]float64, wd*h), cols: make([]rgb, wd*h)}
}

var brailleBits = [4][2]uint8{{0x01, 0x08}, {0x02, 0x10}, {0x04, 0x20}, {0x40, 0x80}}

func (b *braille) plot(x, y float64, intensity float64, c rgb) {
	ix, iy := int(math.Floor(x)), int(math.Floor(y))
	if ix < 0 || iy < 0 || ix >= b.w*2 || iy >= b.h*4 {
		return
	}
	i := (iy/4)*b.w + ix/2
	b.dots[i] |= brailleBits[iy%4][ix%2]
	if intensity >= b.ints[i] {
		b.ints[i] = intensity
		b.cols[i] = c
	}
}

// line plots a segment whose colour fades from c0 to c1, brighter ends winning.
func (b *braille) line(x0, y0, x1, y1, i0, i1 float64, c0, c1 rgb) {
	n := int(math.Max(math.Abs(x1-x0), math.Abs(y1-y0))*1.5) + 1
	for k := 0; k <= n; k++ {
		t := float64(k) / float64(n)
		b.plot(x0+(x1-x0)*t, y0+(y1-y0)*t, i0+(i1-i0)*t, c0.lerp(c1, t))
	}
}

// draw copies the dots onto a canvas at (x, y), colours scaled by alpha.
func (b *braille) draw(c *canvas, x, y int, alpha float64) {
	for cy := 0; cy < b.h; cy++ {
		for cx := 0; cx < b.w; cx++ {
			i := cy*b.w + cx
			if b.dots[i] == 0 {
				continue
			}
			c.set(x+cx, y+cy, rune(0x2800+int(b.dots[i])), b.cols[i].scale(alpha), false)
		}
	}
}

// ---- compositing ----

// overlay draws box lines over bg lines at column x, row y. bg lines must be
// exactly width cells wide; the result is too. Box lines that stick out on the
// right are clipped.
func overlay(bg []string, box []string, x, y, width int) {
	for i, bl := range box {
		row := y + i
		if row < 0 || row >= len(bg) {
			continue
		}
		bw := w.Width(bl)
		if x+bw > width {
			bl = ansi.Truncate(bl, max(0, width-x), "")
			bw = w.Width(bl)
		}
		if bw == 0 || x >= width {
			continue
		}
		line := bg[row]
		left := w.Fit(ansi.Truncate(line, x, ""), x)
		right := ansi.TruncateLeft(line, x+bw, "")
		bg[row] = left + reset + bl + reset + w.Fit(right, width-x-bw)
	}
}

// dim turns styled lines into flat, dark ones, used behind modal overlays.
func dim(lines []string, c rgb) []string {
	out := make([]string, len(lines))
	for i, l := range lines {
		out[i] = paint(ansi.Strip(l), c)
	}
	return out
}

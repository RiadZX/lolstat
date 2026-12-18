package widgets

import (
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"

	"github.com/RiadZX/lolstat/internal/ui/theme"
)

func init() {
	// exercise the real colour paths so escape codes are part of every width check
	lipgloss.SetColorProfile(termenv.TrueColor)
}

func fp(v float64) *float64 { return &v }

// box asserts s is exactly w×h cells.
func box(t *testing.T, name, s string, w, h int) {
	t.Helper()
	lines := strings.Split(s, "\n")
	if len(lines) != h {
		t.Errorf("%s: %d lines, want %d", name, len(lines), h)
	}
	for i, l := range lines {
		if got := ansi.StringWidth(l); got != w {
			t.Errorf("%s: line %d is %d wide, want %d: %q", name, i, got, w, ansi.Strip(l))
			return
		}
	}
}

func series(n int, f func(i int) float64) []float64 {
	out := make([]float64, n)
	for i := range out {
		out[i] = f(i)
	}
	return out
}

var (
	wave  = series(120, func(i int) float64 { return 50 + 30*math.Sin(float64(i)/9) + 8*math.Sin(float64(i)/2.3) })
	ramp  = series(60, func(i int) float64 { return float64(i) * 1.7 })
	short = []float64{3, 1, 4}
	sizes = []int{8, 9, 12, 20, 33, 60, 101}
)

func TestPanelAndPanelX(t *testing.T) {
	th := theme.Default()
	for _, w := range []int{6, 7, 10, 24, 40, 97} {
		for _, h := range []int{2, 3, 8} {
			for _, f := range []bool{true, false} {
				box(t, "panel", Panel(th, "Match history · 1/97 · All queues", "a\nb\nc\nd\ne\nf\ng\nh\ni", w, h, f), w, h)
				box(t, "panel-empty", Panel(th, "", "", w, h, f), w, h)
				box(t, "panelx", PanelX(th, strings.Repeat("x", 200), w, h, PanelOpts{Title: "Very long title indeed", Subtitle: "sub", Footer: "3/95", Focused: f, Accent: th.Gold}), w, h)
			}
		}
	}
	iw, ih := Inner(30, 10)
	if iw != 26 || ih != 8 {
		t.Errorf("Inner = %d,%d", iw, ih)
	}
}

func TestBars(t *testing.T) {
	th := theme.Default()
	for _, w := range append(sizes, 1, 2, 3) {
		for _, f := range []float64{-1, 0, 0.01, 0.33, 0.5, 0.999, 1, 2} {
			box(t, "bar", Bar(f, w, th.Primary, th.Grid), w, 1)
			box(t, "bargrad", BarGradient(f, w, th.Grid, th.Primary, th.Grid), w, 1)
			box(t, "splitbar", SplitBar(f, 1-f, w, th.TeamBlue, th.TeamRed), w, 1)
			box(t, "segments", Segments(f, w, th.Primary, th.Grid), w, 1)
			box(t, "gauge", Gauge(th, "win rate", f, "", w, ""), w, 1)
		}
	}
	box(t, "barlist", BarList(th, []BarItem{{Label: "Kai'Sa", Value: 0.9, Text: "29  52%"}, {Label: "Ahri", Value: 0.1, Text: "1 100%"}}, 40), 40, 2)
}

func TestSparkline(t *testing.T) {
	for _, w := range sizes {
		for _, v := range [][]float64{wave, ramp, short, {5}} {
			want := min(len(v), w)
			box(t, "spark", Sparkline(v, w, "#38C6FF"), want, 1)
		}
	}
	if Sparkline(nil, 10, "#fff") != "" {
		t.Error("empty sparkline should be empty")
	}
}

func TestCharts(t *testing.T) {
	th := theme.Default()
	opts := []ChartOpts{
		{Color: th.Primary, AxisColor: th.Dim},
		{Min: fp(0), Max: fp(100), Ref: fp(50), Color: th.Positive, NegColor: th.Negative, AxisColor: th.Dim},
		{Color: th.Primary, AxisColor: th.Dim, Line: true, Area: true},
		{Min: fp(0), Ref: fp(40), Color: th.Primary, Line: true, Format: func(v float64) string { return strconv.Itoa(int(v)) + "ms" }},
	}
	for _, w := range []int{8, 12, 30, 80} {
		for _, h := range []int{1, 2, 5, 9} {
			for oi, o := range opts {
				for _, v := range [][]float64{wave, ramp, short, {5}, nil} {
					s := Chart(v, w, h, o)
					if s == "" {
						continue // too narrow for the labels is allowed
					}
					box(t, "chart"+strconv.Itoa(oi), s, w, h)
				}
				s := ChartMulti([]Series{{Name: "you", Vals: wave, Color: th.Primary}, {Name: "bench", Vals: ramp, Color: th.Gold}}, w, h, o)
				if s != "" {
					box(t, "chartmulti", s, w, h)
				}
			}
		}
	}
	box(t, "legend", Legend(th, []Series{{Name: "you", Color: th.Primary}, {Name: "bench", Color: th.Gold}}, 30), 30, 1)
}

func TestCanvas(t *testing.T) {
	for _, w := range []int{1, 5, 20} {
		for _, h := range []int{1, 3} {
			c := NewCanvas(w, h)
			c.Line(0, 0, c.PixelW()-1, c.PixelH()-1, "#38C6FF")
			c.Line(-5, 100, 100, -5, "#FF4D6A") // clipped
			box(t, "canvas", c.String(), w, h)
		}
	}
	c := NewCanvas(1, 1)
	c.Set(0, 0, "#fff")
	c.Set(1, 3, "#fff")
	if ansi.Strip(c.String()) != string(rune(0x2800+0x01+0x80)) {
		t.Errorf("braille bits wrong: %q", ansi.Strip(c.String()))
	}
}

func TestHeatmapKPIAndText(t *testing.T) {
	th := theme.Default()
	days := []string{"Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun"}
	vals := make([][]float64, 7)
	for d := range vals {
		vals[d] = series(24, func(h int) float64 {
			if (d+h)%11 == 0 {
				return math.NaN()
			}
			return math.Sin(float64(h)/4+float64(d)) + 1
		})
	}
	cols := make([]string, 24)
	for i := 0; i < 24; i += 6 {
		cols[i] = strconv.Itoa(i)
	}
	for _, w := range []int{1, 10, 30, 60, 120} {
		for _, h := range []int{1, 4, 9, 12} {
			box(t, "heatmap", Heatmap(th, HeatmapOpts{Vals: vals, Rows: days, Cols: cols, Legend: true}, w, h), w, h)
			box(t, "heatmap-empty", Heatmap(th, HeatmapOpts{}, w, h), w, h)
			box(t, "kpi", KPI(th, KPIOpts{Label: "Win rate", Value: "56%", Delta: 14, DeltaText: "14 last 10", Spark: wave, Note: "54W 43L"}, w, h), w, h)
			box(t, "kpi-bold", KPI(th, KPIOpts{Label: "KDA", Value: "3.36", Bold: true, Delta: -1, DeltaText: "0.4", LowerBetter: true}, w, h), w, h)
		}
		box(t, "divider", Divider(th, "Objectives", w), w, 1)
		box(t, "divider-plain", Divider(th, "", w), w, 1)
	}
	for _, s := range []string{"0123456789", "56%", "3.36", "28:59", "18.7k", "-4", "+12", "1/3", "x?"} {
		box(t, "bignum "+s, BigNum(s, th.Bright), BigNumWidth(s), 3)
		box(t, "bignumbold "+s, BigNumBold(s, th.Bright), BigNumBoldWidth(s), 3)
	}
	for _, w := range []int{1, 9, 14, 30} {
		box(t, "dial", Dial(th, "win rate", 0.62, "", w, ""), max(9, w), 3)
	}
	if Width(Badge("victory", th.Positive)) != 9 || Width(Tag("nemesis", th.Negative)) != 9 {
		t.Error("badge/tag width")
	}
	if Width(GradientText("LOLSTAT", th.Primary, th.Secondary)) != 7 {
		t.Error("gradient width")
	}
	for _, d := range []float64{-3, 0, 14} {
		for _, up := range []bool{true, false} {
			if Width(Delta(th, d, "14", up)) != 4 {
				t.Error("delta width")
			}
		}
	}
}

func TestTable(t *testing.T) {
	th := theme.Default()
	tb := &Table{Cols: []Column{{Title: "When", Width: 12}, {Title: "Result", Width: 6}, {Title: "Champion"}, {Title: "KDA", Width: 5, Right: true}}}
	for i := 0; i < 40; i++ {
		tb.Rows = append(tb.Rows, []Cell{C("Dec 18 15:07", th.Label), C("WIN", th.Win), C("Kai'Sa", th.Value), C("19.0", th.Value)})
	}
	tb.Cursor = 25
	for _, w := range []int{4, 8, 30, 60, 120} {
		for _, h := range []int{1, 2, 3, 10, 50} {
			for _, f := range []bool{true, false} {
				box(t, "table", tb.View(th, w, h, f), w, h)
			}
		}
	}
	empty := &Table{Cols: tb.Cols}
	box(t, "table-empty", empty.View(th, 40, 6, true), 40, 6)
}

// TestGallery writes every widget to $LOLSTAT_RENDER_DIR/gallery.{ans,txt}
// for a visual check. Skipped unless the variable is set.
func TestGallery(t *testing.T) {
	dir := os.Getenv("LOLSTAT_RENDER_DIR")
	if dir == "" {
		t.Skip("LOLSTAT_RENDER_DIR not set")
	}
	th := theme.Default()
	var out []string
	add := func(s ...string) { out = append(out, s...) }
	W := 100

	add(GradientText("◆ LOLSTAT  //  VISUAL SYSTEM", th.Primary, th.Secondary, th.Gold), "")
	add(Divider(th, "Panels", W))
	body := strings.Join([]string{
		Stat(th, "games", "97") + "   " + Stat(th, "win rate", "56%") + "   " + Stat(th, "kda", "3.36"),
		Badge("victory", th.Positive) + " " + Badge("defeat", th.Negative) + " " + Tag("nemesis", th.Negative) + " " + Tag("duo", th.Primary) + " " + Tag("mvp", th.Gold),
		Delta(th, 14, "14 last 10", true) + "   " + Delta(th, -3, "3", true) + "   " + Delta(th, 2, "2.1 deaths", false) + "   " + Delta(th, 0, "0", true),
	}, "\n")
	add(Row(Panel(th, "Stats · All queues", body, 60, 6, true), Panel(th, "Insights", "› idle panel", 40, 6, false)))
	add(PanelX(th, "panel with footer", W, 3, PanelOpts{Title: "Live game", Subtitle: "14:02 · Summoner's Rift", Footer: "c: switch chart", Focused: true, Accent: th.Gold}))
	add("")

	add(Divider(th, "KPI tiles", W))
	k := []string{
		KPI(th, KPIOpts{Label: "Win rate", Value: "56%", Delta: 14, DeltaText: "14", Note: "54W 43L", Spark: wave}, 24, 5),
		KPI(th, KPIOpts{Label: "KDA", Value: "3.36", Delta: -0.4, DeltaText: "0.4", Note: "5.9/3.4/5.6", Spark: ramp, Color: th.Gold}, 24, 5),
		KPI(th, KPIOpts{Label: "Avg game", Value: "28:59", Note: "3 pentas", Spark: short}, 24, 5),
		KPI(th, KPIOpts{Label: "Damage", Value: "18.7k", Bold: true, Delta: 2, DeltaText: "1.2k", Color: th.Positive}, 25, 5),
	}
	add(Row(k[0], "  ", k[1], "  ", k[2], "  ", k[3]), "")

	add(Divider(th, "Big numerals", W))
	add(Row(BigNum("0123456789", th.Bright), "   ", BigNum("-12.5k +3/4 28:59 7%", th.Primary)))
	add(Row(BigNumBold("0123456789", th.Bright), "   ", BigNumBold("56% 3.36", th.Gold)), "")

	add(Divider(th, "Bars and gauges", W))
	add(BarList(th, []BarItem{{Label: "Kai'Sa", Value: 1, Text: "29  52%"}, {Label: "Jinx", Value: 0.74, Text: "21  59%", Color: th.Positive}, {Label: "Ezreal", Value: 0.42, Text: "18  67%", Color: th.Gold}, {Label: "Thresh", Value: 0.07, Text: "6  33%", Color: th.Negative}}, 60))
	add(Bar(0.62, 40, th.Primary, th.Grid) + "  " + SplitBar(54, 46, 40, th.TeamBlue, th.TeamRed))
	add(Gauge(th, "win rate", 0.62, "", 48, "") + "  " + Gauge(th, "vision", 0.31, "31.0", 48, th.Warning))
	add(Row(Dial(th, "win rate", 0.62, "", 14, ""), "  ", Dial(th, "kp", 0.48, "48%", 14, th.Gold), "  ", Dial(th, "ping", 0.9, "11ms", 14, th.Positive)), "")

	add(Divider(th, "Sparklines", W))
	add(Sparkline(wave, 50, th.Primary)+"  "+Sparkline(ramp, 30, th.Positive)+"  "+Sparkline(short, 10, th.Gold), "")

	add(Divider(th, "Charts", W))
	add(Row(
		Panel(th, "Win rate · rolling 10", Chart(wave, 46, 7, ChartOpts{Min: fp(0), Max: fp(100), Ref: fp(50), Color: th.Positive, NegColor: th.Negative, AxisColor: th.Dim}), 50, 9, false),
		Panel(th, "CS per minute", Chart(ramp, 46, 7, ChartOpts{Min: fp(0), Color: th.Primary, AxisColor: th.Dim}), 50, 9, false)))
	ms := []Series{{Name: "you", Vals: wave, Color: th.Primary}, {Name: "benchmark", Vals: series(80, func(i int) float64 { return 40 + float64(i)/3 }), Color: th.Gold}}
	add(Row(
		Panel(th, "Gold lead · braille", Chart(wave, 46, 7, ChartOpts{Color: th.Primary, AxisColor: th.Dim, Line: true, Area: true, Ref: fp(50)}), 50, 9, true),
		Panel(th, "You vs benchmark", Legend(th, ms, 46)+"\n"+ChartMulti(ms, 46, 6, ChartOpts{AxisColor: th.Dim}), 50, 9, false)), "")

	add(Divider(th, "Heatmap", W))
	days := []string{"Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun"}
	vals := make([][]float64, 7)
	for d := range vals {
		vals[d] = series(24, func(h int) float64 {
			if h > 2 && h < 9 {
				return math.NaN()
			}
			return 50 + 25*math.Sin(float64(h)/3.5+float64(d)*0.7)
		})
	}
	cols := make([]string, 24)
	for i := 0; i < 24; i += 3 {
		cols[i] = strconv.Itoa(i)
	}
	add(Row(
		Panel(th, "Win rate by hour", Heatmap(th, HeatmapOpts{Vals: vals, Rows: days, Cols: cols, Legend: true, Format: func(v float64) string { return strconv.Itoa(int(v)) + "%" }}, 76, 9), 80, 11, false),
		Panel(th, "Diverging", Heatmap(th, HeatmapOpts{Vals: vals[:4], Ramp: th.Diverging}, 16, 9), 20, 11, false)), "")

	add(Divider(th, "Table", W))
	tb := &Table{Cols: []Column{{Title: "When", Width: 12}, {Title: "Result", Width: 6}, {Title: "Champion"}, {Title: "K/D/A", Width: 8, Right: true}, {Title: "KDA", Width: 5, Right: true}, {Title: "CS", Width: 4, Right: true}}}
	for i := 0; i < 8; i++ {
		res, st := "WIN", th.Win
		if i%3 == 1 {
			res, st = "LOSS", th.LossS
		}
		tb.Rows = append(tb.Rows, []Cell{C("Dec 1"+strconv.Itoa(i)+" 15:07", th.Label), C(res, st), C([]string{"Kai'Sa", "Jinx", "Ezreal", "Thresh"}[i%4], th.Value), C("9/1/10", th.Value), C("19.0", th.Value), C("138", th.Label)})
	}
	tb.Cursor = 2
	add(Row(Panel(th, "Match history · 3/8", tb.View(th, 56, 10, true), 60, 12, true), Panel(th, "Unfocused", tb.View(th, 36, 10, false), 40, 12, false)))

	add("", Divider(th, "Ramp", W))
	var rs strings.Builder
	for i := 0; i < W; i++ {
		rs.WriteString(theme.Fg(th.Ramp(float64(i) / float64(W-1))).Render("█"))
	}
	add(rs.String())

	frame := strings.Join(out, "\n")
	_ = os.WriteFile(filepath.Join(dir, "gallery.ans"), []byte(frame), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "gallery.txt"), []byte(ansi.Strip(frame)), 0o644)
}

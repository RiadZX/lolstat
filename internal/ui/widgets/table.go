package widgets

import (
	"strconv"
	"strings"

	"github.com/charmbracelet/lipgloss"

	"github.com/RiadZX/lolstat/internal/ui/theme"
)

func fmtF(v float64, p int) string { return strconv.FormatFloat(v, 'f', p, 64) }

// Column describes a table column. Width 0 means "take the remaining space".
type Column struct {
	Title string
	Width int
	Right bool
}

// Cell is a table cell: plain text plus a style, so the selected row can be
// highlighted without fighting embedded colour codes.
type Cell struct {
	Text  string
	Style lipgloss.Style
}

// C makes a cell.
func C(text string, st lipgloss.Style) Cell { return Cell{Text: text, Style: st} }

// Table is a scrollable, selectable table.
type Table struct {
	Cols   []Column
	Rows   [][]Cell
	Cursor int
	offset int
}

func (t *Table) Move(d int) {
	t.Cursor += d
	t.clamp()
}

func (t *Table) Home() { t.Cursor = 0 }
func (t *Table) End()  { t.Cursor = len(t.Rows) - 1; t.clamp() }

func (t *Table) clamp() {
	if t.Cursor >= len(t.Rows) {
		t.Cursor = len(t.Rows) - 1
	}
	if t.Cursor < 0 {
		t.Cursor = 0
	}
}

// Selected returns the cursor row, or -1 when empty.
func (t *Table) Selected() int {
	if len(t.Rows) == 0 {
		return -1
	}
	t.clamp()
	return t.Cursor
}

// Position returns "3/95", or "" when empty.
func (t *Table) Position() string {
	if len(t.Rows) == 0 {
		return ""
	}
	t.clamp()
	return fmtF(float64(t.Cursor+1), 0) + "/" + fmtF(float64(len(t.Rows)), 0)
}

// SelectedIn clamps the cursor to n rows without needing the rows built yet.
func (t *Table) SelectedIn(n int) int {
	if n == 0 {
		return -1
	}
	if t.Cursor >= n {
		t.Cursor = n - 1
	}
	if t.Cursor < 0 {
		t.Cursor = 0
	}
	return t.Cursor
}

// View renders the table into w×h cells, header included.
func (t *Table) View(th *theme.Theme, w, h int, focused bool) string {
	t.clamp()
	widths := make([]int, len(t.Cols))
	fixed, flex := 0, -1
	for i, c := range t.Cols {
		if c.Width == 0 && flex < 0 {
			flex = i
			continue
		}
		widths[i] = c.Width
		fixed += c.Width + 1
	}
	if flex >= 0 {
		widths[flex] = max(3, w-fixed-1)
	}
	head := lipgloss.NewStyle().Foreground(th.Gold).Bold(true)
	var hb strings.Builder
	for i, c := range t.Cols {
		if i > 0 {
			hb.WriteString(" ")
		}
		if c.Right {
			hb.WriteString(head.Render(FitRight(c.Title, widths[i])))
		} else {
			hb.WriteString(head.Render(Fit(c.Title, widths[i])))
		}
	}
	lines := []string{Fit(hb.String(), w), th.Faint.Render(strings.Repeat("─", w))}
	body := h - 2
	if body < 1 {
		return strings.Join(lines[:min(len(lines), h)], "\n")
	}
	if t.Cursor < t.offset {
		t.offset = t.Cursor
	}
	if t.Cursor >= t.offset+body {
		t.offset = t.Cursor - body + 1
	}
	if t.offset > max(0, len(t.Rows)-body) {
		t.offset = max(0, len(t.Rows)-body)
	}
	if len(t.Rows) == 0 {
		lines = append(lines, th.Faint.Render("  nothing here yet"))
	}
	for r := t.offset; r < len(t.Rows) && r < t.offset+body; r++ {
		sel := r == t.Cursor && focused
		var rb strings.Builder
		for i, c := range t.Cols {
			cell := Cell{}
			if i < len(t.Rows[r]) {
				cell = t.Rows[r][i]
			}
			st := cell.Style
			if sel {
				st = st.Background(th.Sel)
			}
			txt := plainFit(cell.Text, widths[i], c.Right)
			if i > 0 {
				sp := " "
				if sel {
					sp = lipgloss.NewStyle().Background(th.Sel).Render(" ")
				}
				rb.WriteString(sp)
			}
			rb.WriteString(st.Render(txt))
		}
		line := rb.String()
		if sel {
			pad := w - Width(line)
			if pad > 0 {
				line += lipgloss.NewStyle().Background(th.Sel).Render(strings.Repeat(" ", pad))
			}
		}
		lines = append(lines, Fit(line, w))
	}
	return Block(strings.Join(lines, "\n"), w, h)
}

func plainFit(s string, w int, right bool) string {
	if right {
		return FitRight(s, w)
	}
	return Fit(s, w)
}

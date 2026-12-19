package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/RiadZX/lolstat/internal/demo"
	"github.com/RiadZX/lolstat/internal/store"
	"github.com/RiadZX/lolstat/internal/ui/pages"
	"github.com/RiadZX/lolstat/internal/ui/theme"
)

// TestRenderLookup types a Riot ID into the palette, opens the lookup and
// checks the profile renders from the (simulated) client.
func TestRenderLookup(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := demo.Seed(st); err != nil {
		t.Fatal(err)
	}
	ctx := &pages.Context{Store: st, Theme: theme.Default(), Demo: true, LCU: demo.New()}
	app := New(ctx, []pages.Page{pages.NewOverview(), pages.NewMeta()}, nil)
	feed := func(msg tea.Msg) {
		_, cmd := app.Update(msg)
		drain(app, cmd, 0)
	}
	feed(load(st)())
	feed(tea.WindowSizeMsg{Width: 160, Height: 45})
	feed(tea.KeyMsg{Type: tea.KeyCtrlK})
	for _, r := range "Rival#EUW" {
		feed(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	}
	if !strings.Contains(ansi.Strip(app.View()), "Look up Rival#EUW") {
		t.Fatal("palette does not offer the lookup")
	}
	feed(tea.KeyMsg{Type: tea.KeyEnter})
	feed(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("")}) // let the page start its lookup
	for _, sz := range [][2]int{{160, 45}, {100, 30}} {
		feed(tea.WindowSizeMsg{Width: sz[0], Height: sz[1]})
		frame := ansi.Strip(app.View())
		lines := strings.Split(frame, "\n")
		if len(lines) != sz[1] {
			t.Errorf("%dx%d: %d lines", sz[0], sz[1], len(lines))
		}
		for i, l := range lines {
			if ansi.StringWidth(l) > sz[0] {
				t.Errorf("%dx%d: line %d too wide", sz[0], sz[1], i)
			}
		}
		if !strings.Contains(frame, "Rival#EUW") || !strings.Contains(frame, "Last 20 games") {
			t.Fatalf("lookup not rendered:\n%s", frame)
		}
		if d := os.Getenv("LOLSTAT_RENDER_DIR"); d != "" {
			_ = os.WriteFile(filepath.Join(d, "lookup_"+itoa(sz[0])+".txt"), []byte(frame), 0o644)
		}
	}
	// the meta page renders on demo data too
	feed(tea.KeyMsg{Type: tea.KeyEsc})
	feed(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("2")})
	feed(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("j")})
	if f := ansi.Strip(app.View()); !strings.Contains(f, "LOBBY META") || !strings.Contains(f, "CORE ITEMS") {
		t.Fatalf("meta not rendered:\n%s", f)
	}
}

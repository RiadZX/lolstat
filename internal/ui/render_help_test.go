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

// TestHelpGuides opens ? on every page: each explains itself and fits.
func TestHelpGuides(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := demo.Seed(st); err != nil {
		t.Fatal(err)
	}
	ctx := &pages.Context{Store: st, Theme: theme.Default(), Demo: true}
	all := []pages.Page{pages.NewOverview(), pages.NewLive(), pages.NewChampions(), pages.NewHistory(), pages.NewTrends(),
		pages.NewNetwork(), pages.NewPlayers(), pages.NewDraft(), pages.NewMeta()}
	app := New(ctx, all, nil)
	feed := func(msg tea.Msg) {
		_, cmd := app.Update(msg)
		drain(app, cmd, 0)
	}
	feed(load(st)())
	for _, size := range [][2]int{{160, 45}, {100, 30}} {
		feed(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		for i, pg := range all {
			if _, ok := pg.(pages.Guider); !ok {
				t.Errorf("%s has no guide", pg.Title())
			}
			feed(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{rune('1' + i)}})
			feed(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("?")})
			f := ansi.Strip(app.View())
			if !strings.Contains(f, "how this page works") {
				t.Fatalf("no guide for %s:\n%s", pg.Title(), f)
			}
			for _, l := range strings.Split(f, "\n") {
				if ansi.StringWidth(l) > size[0] {
					t.Fatalf("%s help too wide at %v", pg.Title(), size)
				}
			}
			if out := os.Getenv("LOLSTAT_RENDER_DIR"); out != "" && size[0] == 160 {
				_ = os.WriteFile(filepath.Join(out, "help_"+pg.Title()+".txt"), []byte(f), 0o644)
			}
			feed(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("x")}) // close
		}
	}
}

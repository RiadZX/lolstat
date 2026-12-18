package pages

import (
	tea "github.com/charmbracelet/bubbletea"

	w "github.com/RiadZX/lolstat/internal/ui/widgets"
)

// NewMatch returns the detail screen for one match. Placeholder: the match
// detail screen replaces this file.
func NewMatch(ctx *Context, matchID string, gameID int64) Page {
	return &matchStub{id: matchID, game: gameID}
}

type matchStub struct {
	id   string
	game int64
}

func (m *matchStub) Title() string                    { return "Match" }
func (m *matchStub) Update(tea.Msg, *Context) tea.Cmd { return nil }
func (m *matchStub) Help() []Binding                  { return []Binding{{"esc", "back"}} }
func (m *matchStub) View(ctx *Context, wd, h int) string {
	return w.Panel(ctx.Theme, "Match "+m.id, "match detail coming soon", wd, h, true)
}

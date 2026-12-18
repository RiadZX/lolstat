package pages

import (
	tea "github.com/charmbracelet/bubbletea"

	w "github.com/RiadZX/lolstat/internal/ui/widgets"
)

// NewPlayers returns the Players tab. Placeholder: replaced by the players screen.
func NewPlayers() Page { return &playersStub{} }

// NewPlayer returns the dossier screen for one player. Placeholder.
func NewPlayer(ctx *Context, puuid string) Page { return &playersStub{puuid: puuid} }

type playersStub struct{ puuid string }

func (p *playersStub) Title() string                    { return "Players" }
func (p *playersStub) Update(tea.Msg, *Context) tea.Cmd { return nil }
func (p *playersStub) Help() []Binding                  { return nil }
func (p *playersStub) View(ctx *Context, wd, h int) string {
	return w.Panel(ctx.Theme, "Players", "coming soon "+p.puuid, wd, h, true)
}

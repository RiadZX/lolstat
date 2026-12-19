package pages

import (
	"context"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/RiadZX/lolstat/internal/source/opgg"
)

// opggLoaded carries an OP.GG champion page to whichever page asked for it.
type opggLoaded struct {
	key string
	a   opgg.Analysis
	at  time.Time
	err error
}

// opggSlot is one page's view of an OP.GG champion page: it asks once per
// champion, position and tier, and keeps the answer.
type opggSlot struct {
	key    string
	a      opgg.Analysis
	at     time.Time
	err    error
	loaded bool
}

// opggTier is the rank filter for OP.GG: the user's own tier.
func opggTier(ctx *Context) string {
	if r, ok := ctx.Rank(); ok {
		return opgg.TierFor(r.Tier)
	}
	return "all"
}

// want asks for a champion's page in a position (TOP, JUNGLE, MIDDLE,
// BOTTOM, UTILITY), unless it is the one already held.
func (s *opggSlot) want(ctx *Context, champion, position string) tea.Cmd {
	if ctx.OPGG == nil || champion == "" || opgg.Positions[position] == "" {
		s.key, s.loaded = "", false
		return nil
	}
	tier := opggTier(ctx)
	key := champion + "|" + position + "|" + tier
	if key == s.key {
		return nil
	}
	s.key, s.loaded, s.err = key, false, nil
	svc := ctx.OPGG
	return func() tea.Msg {
		c, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		defer cancel()
		a, at, err := svc.Champion(c, champion, position, tier)
		return opggLoaded{key: key, a: a, at: at, err: err}
	}
}

func (s *opggSlot) take(m opggLoaded) {
	if m.key == s.key && s.key != "" {
		s.a, s.at, s.err, s.loaded = m.a, m.at, m.err, true
	}
}

func (s *opggSlot) ready() bool { return s.loaded && s.err == nil }

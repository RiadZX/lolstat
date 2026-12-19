// Package pages contains the dashboard's screens. Each screen is a Page: to add
// a new one, write a type that implements Page and add it to the list in
// cmd/lolstat. Pages read shared data from Context and keep their own cursor state.
package pages

import (
	tea "github.com/charmbracelet/bubbletea"

	"github.com/RiadZX/lolstat/internal/analytics"
	"github.com/RiadZX/lolstat/internal/bus"
	"github.com/RiadZX/lolstat/internal/control"
	"github.com/RiadZX/lolstat/internal/model"
	"github.com/RiadZX/lolstat/internal/scout"
	"github.com/RiadZX/lolstat/internal/source/opgg"
	"github.com/RiadZX/lolstat/internal/store"
	"github.com/RiadZX/lolstat/internal/ui/theme"
)

// Binding is one key shown in the help bar.
type Binding struct{ Key, Desc string }

// Page is one tab of the dashboard.
type Page interface {
	Title() string
	// Update receives key messages only while the page is active, and data
	// messages always. It may mutate the page and return a command.
	Update(msg tea.Msg, ctx *Context) tea.Cmd
	View(ctx *Context, w, h int) string
	Help() []Binding
}

// Context is the shared, read-mostly state every page can use.
type Context struct {
	Store *store.Store
	Theme *theme.Theme
	Demo  bool

	Filter   analytics.QueueFilter
	AllGames []model.Game // newest first
	Games    []model.Game // AllGames filtered by Filter

	ChampNames map[int]string
	ItemNames  map[int]string
	ItemClass  map[int]string // lcu.Item* classes: final, boots, component...

	Client      bus.Client
	Live        *bus.Live               // nil when no game is running
	Draft       *model.ChampSelect      // champion select in progress, nil otherwise
	Scout       map[string]scout.Player // other players of the live game by Riot ID, for session ScoutFor
	ScoutFor    int64
	DraftScout  map[string]scout.Player // teammates in champion select, by PUUID
	LCU         scout.Getter            // the League client, for player lookups; nil in tests
	Control     control.Client          // the League client, to act in champion select; nil when not available
	OPGG        *opgg.Service           // OP.GG champion stats; nil when offline
	Net         *bus.Net                // network samples of the game in progress
	Benchmark   store.Benchmark
	NetSessions []model.NetSession
	RankHists   map[string][]model.RankEntry // by queue: RANKED_SOLO_5x5, RANKED_FLEX_SR
	Counts      store.Counts
	Logs        []bus.Log
	Blink       bool // toggles every half second, for live indicators
}

// ApplyFilter recomputes Games from AllGames.
func (c *Context) ApplyFilter() { c.Games = analytics.Filter(c.AllGames, c.Filter) }

// RankQueue is the ranked queue the dashboard shows: the one the queue filter
// selects, otherwise the queue of the most recent ranked game.
func (c *Context) RankQueue() string {
	switch c.Filter {
	case analytics.FilterSolo:
		return "RANKED_SOLO_5x5"
	case analytics.FilterFlex:
		return "RANKED_FLEX_SR"
	}
	for _, g := range c.AllGames {
		switch g.QueueID {
		case 420:
			return "RANKED_SOLO_5x5"
		case 440:
			return "RANKED_FLEX_SR"
		}
	}
	return "RANKED_SOLO_5x5"
}

// RankHistFor returns the recorded rank history of the shown queue.
func (c *Context) RankHistFor() []model.RankEntry { return c.RankHists[c.RankQueue()] }

// Rank returns the current rank in the shown queue, if known.
func (c *Context) Rank() (model.RankEntry, bool) {
	q := c.RankQueue()
	for _, r := range c.Client.Ranks {
		if r.Queue == q && r.Tier != "" && r.Tier != "NONE" {
			return r, true
		}
	}
	if h := c.RankHists[q]; len(h) > 0 {
		return h[len(h)-1], true
	}
	return model.RankEntry{}, false
}

// QueueShort labels a ranked queue: SOLO or FLEX.
func QueueShort(q string) string {
	if q == "RANKED_FLEX_SR" {
		return "FLEX"
	}
	return "SOLO"
}

// Messages pages can use to load extra data lazily.

// SnapshotsLoaded carries the live snapshots stored for a game.
type SnapshotsLoaded struct {
	GameID    int64
	Snapshots []model.Snapshot
}

// NetSamplesLoaded carries the network samples of one game.
type NetSamplesLoaded struct {
	Folder  string
	Samples []model.NetSample
}

// LoadSnapshots finds the live session linked to a game and loads its snapshots.
func LoadSnapshots(st *store.Store, gameID int64) tea.Cmd {
	return func() tea.Msg {
		sessions, _ := st.Sessions()
		for _, s := range sessions {
			if s.GameID == gameID {
				sn, _ := st.Snapshots(s.ID)
				return SnapshotsLoaded{GameID: gameID, Snapshots: sn}
			}
		}
		return SnapshotsLoaded{GameID: gameID}
	}
}

// LoadNetSamples loads one game's network samples.
func LoadNetSamples(st *store.Store, folder string) tea.Cmd {
	return func() tea.Msg {
		s, _ := st.NetSamples(folder)
		return NetSamplesLoaded{Folder: folder, Samples: s}
	}
}

// listKeys maps common navigation keys to a cursor delta. ok is false for other keys.
func listKeys(k tea.KeyMsg, page int) (delta int, home, end, ok bool) {
	switch k.String() {
	case "up", "k":
		return -1, false, false, true
	case "down", "j":
		return 1, false, false, true
	case "pgup", "ctrl+u":
		return -page, false, false, true
	case "pgdown", "ctrl+d":
		return page, false, false, true
	case "home", "g":
		return 0, true, false, true
	case "end", "G":
		return 0, false, true, true
	}
	return 0, false, false, false
}

// WheelMsg is sent to the active page for mouse wheel scrolling.
type WheelMsg struct{ Delta int }

// ---- Navigation between screens ----
//
// Any page can open a detail screen by returning one of these messages from a
// tea.Cmd. The app keeps a stack of detail screens on top of the active tab:
// the top one gets keys and is drawn; esc (or backspace) closes it.

// Push opens p on top of the current screen.
type Push struct{ Page Page }

// Pop closes the top detail screen.
type Pop struct{}

// OpenMatch opens the match detail screen. Either field may be set: MatchID
// ("EUW1_123") or GameID (the numeric id used by the games table).
type OpenMatch struct {
	MatchID string
	GameID  int64
}

// OpenPlayer opens the dossier of one player by PUUID.
type OpenPlayer struct{ PUUID string }

// Send wraps a message in a command, e.g. `return pages.Send(pages.OpenMatch{GameID: id})`.
func Send(msg tea.Msg) tea.Cmd { return func() tea.Msg { return msg } }

// Capturer is implemented by pages that sometimes take raw text input (a search
// box, for example). While Capturing returns true the app sends every key,
// including q, esc, tab and digits, to the page instead of handling it.
type Capturer interface{ Capturing() bool }

var navHelp = []Binding{{"↑↓/jk", "move"}, {"PgUp/PgDn", "page"}}

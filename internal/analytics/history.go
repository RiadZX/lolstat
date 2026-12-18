package analytics

import (
	"sort"
	"strings"
	"time"

	"github.com/RiadZX/lolstat/internal/model"
)

// ---- streaks ----

// Streaks returns, for every game (input newest first), the result streak
// that game was part of when it was played: +3 is the third win in a row,
// -2 the second loss in a row.
func Streaks(games []model.Game) []int {
	out := make([]int, len(games))
	run := 0
	for i := len(games) - 1; i >= 0; i-- {
		switch {
		case games[i].Win && run > 0:
			run++
		case games[i].Win:
			run = 1
		case run < 0:
			run--
		default:
			run = -1
		}
		out[i] = run
	}
	return out
}

// ---- sorting ----

// GameSort is a sort column for the match history.
type GameSort int

const (
	GameByDate GameSort = iota
	GameByKDA
	GameByCS
	GameByDamage
	GameByDuration
	GameByGold
	gameSortCount
)

func (s GameSort) String() string {
	return [...]string{"date", "KDA", "CS/min", "damage", "duration", "gold/min"}[s]
}

func (s GameSort) Next() GameSort { return (s + 1) % gameSortCount }

func (s GameSort) key(g model.Game) float64 {
	switch s {
	case GameByKDA:
		return g.KDA()
	case GameByCS:
		return g.CSPerMin()
	case GameByDamage:
		return float64(g.Damage)
	case GameByDuration:
		return g.Duration.Seconds()
	case GameByGold:
		return g.GoldPerMin()
	}
	return float64(g.CreatedAt.Unix())
}

// OrderGames returns a sorted copy, highest first unless asc. Ties keep the
// input order (newest first).
func OrderGames(games []model.Game, by GameSort, asc bool) []model.Game {
	out := append([]model.Game(nil), games...)
	sort.SliceStable(out, func(i, j int) bool {
		a, b := by.key(out[i]), by.key(out[j])
		if asc {
			return a < b
		}
		return a > b
	})
	return out
}

// ---- search ----

// SearchText is everything a history search can match for one game.
func SearchText(g model.Game) string {
	res := "loss lose defeat l"
	if g.Win {
		res = "win victory w"
	}
	parts := []string{g.Champion, QueueName(g.QueueID, g.Mode), g.Mode, res, RoleOf(g), g.Lane,
		g.CreatedAt.Format("Jan 2 Jan 02 January Mon Monday 2006-01-02 15:04")}
	switch {
	case g.MultiKill >= 5:
		parts = append(parts, "penta pentakill")
	case g.MultiKill == 4:
		parts = append(parts, "quadra")
	case g.MultiKill == 3:
		parts = append(parts, "triple")
	}
	if g.Deaths == 0 {
		parts = append(parts, "deathless perfect")
	}
	return strings.ToLower(strings.Join(parts, " "))
}

// MatchSearch reports whether every word of query appears in the game's
// search text. Single-letter words "w" and "l" match the result only.
func MatchSearch(g model.Game, query string) bool {
	words := strings.Fields(strings.ToLower(query))
	if len(words) == 0 {
		return true
	}
	text := SearchText(g)
	for _, wd := range words {
		switch wd {
		case "w", "win", "wins", "won":
			if !g.Win {
				return false
			}
			continue
		case "l", "loss", "losses", "lost":
			if g.Win {
				return false
			}
			continue
		case "today":
			y, m, d := time.Now().Date()
			if gy, gm, gd := g.CreatedAt.Date(); gy != y || gm != m || gd != d {
				return false
			}
			continue
		}
		if !strings.Contains(text, wd) {
			return false
		}
	}
	return true
}

// ---- sessions ----

// Session returns today's games (newest first). When none were played today it
// returns the most recent session instead: games less than three hours apart.
func Session(games []model.Game, now time.Time) (session []model.Game, today bool) {
	y, m, d := now.Date()
	midnight := time.Date(y, m, d, 0, 0, 0, 0, now.Location())
	for _, g := range games {
		if g.CreatedAt.Before(midnight) {
			break
		}
		session = append(session, g)
	}
	if len(session) > 0 {
		return session, true
	}
	for i, g := range games {
		if i > 0 && games[i-1].CreatedAt.Sub(g.CreatedAt.Add(g.Duration)) > 3*time.Hour {
			break
		}
		session = append(session, g)
	}
	return session, false
}

// PlayTime is the total game time of a set of games.
func PlayTime(games []model.Game) time.Duration {
	var d time.Duration
	for _, g := range games {
		d += g.Duration
	}
	return d
}

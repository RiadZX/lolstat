// Package analytics turns stored games into summaries, per-champion stats and
// trends. Everything here is pure functions over []model.Game, so it is easy
// to test and to add new views on top of.
package analytics

import (
	"sort"
	"time"

	"github.com/RiadZX/lolstat/internal/model"
)

// ---- queue filters ----

type QueueFilter int

const (
	FilterAll QueueFilter = iota
	FilterSolo
	FilterFlex
	FilterNormal
	FilterARAM
	FilterOther
	filterCount
)

func (f QueueFilter) String() string {
	return [...]string{"All queues", "Ranked Solo", "Ranked Flex", "Normal", "ARAM", "Other"}[f]
}

func (f QueueFilter) Next() QueueFilter { return (f + 1) % filterCount }

func (f QueueFilter) Match(g model.Game) bool {
	switch f {
	case FilterAll:
		return true
	case FilterSolo:
		return g.QueueID == 420
	case FilterFlex:
		return g.QueueID == 440
	case FilterNormal:
		return g.QueueID == 400 || g.QueueID == 430 || g.QueueID == 490
	case FilterARAM:
		return g.QueueID == 450
	default:
		switch g.QueueID {
		case 420, 440, 400, 430, 490, 450:
			return false
		}
		return true
	}
}

func Filter(games []model.Game, f QueueFilter) []model.Game {
	var out []model.Game
	for _, g := range games {
		if !g.Remake && f.Match(g) { // remakes never count
			out = append(out, g)
		}
	}
	return out
}

// QueueName gives a short label for a queue id.
func QueueName(id int, mode string) string {
	switch id {
	case 420:
		return "Solo/Duo"
	case 440:
		return "Flex"
	case 400:
		return "Draft"
	case 430:
		return "Blind"
	case 490:
		return "Quickplay"
	case 450:
		return "ARAM"
	case 1700:
		return "Arena"
	case 900, 1900:
		return "URF"
	case 0:
		return "Custom"
	}
	if mode != "" {
		return mode
	}
	return "Other"
}

// ---- summary ----

type Summary struct {
	Games, Wins, Losses    int
	WinRate                float64
	Kills, Deaths, Assists float64 // averages
	KDA                    float64
	CSPerMin, GoldPerMin   float64
	DmgPerMin, Vision      float64
	AvgDuration            time.Duration
	Streak                 int    // positive: win streak, negative: loss streak
	Form                   []bool // newest first
	Pentas, Quadras        int
}

// Summarize expects games newest first.
func Summarize(games []model.Game, formLen int) Summary {
	var s Summary
	s.Games = len(games)
	if s.Games == 0 {
		return s
	}
	var k, d, a, cs, gold, dmg, vis float64
	var mins float64
	var dur time.Duration
	for _, g := range games {
		if g.Win {
			s.Wins++
		}
		k += float64(g.Kills)
		d += float64(g.Deaths)
		a += float64(g.Assists)
		cs += float64(g.CS)
		gold += float64(g.Gold)
		dmg += float64(g.Damage)
		vis += float64(g.Vision)
		mins += g.Minutes()
		dur += g.Duration
		switch {
		case g.MultiKill >= 5:
			s.Pentas++
		case g.MultiKill == 4:
			s.Quadras++
		}
	}
	n := float64(s.Games)
	s.Losses = s.Games - s.Wins
	s.WinRate = float64(s.Wins) / n
	s.Kills, s.Deaths, s.Assists = k/n, d/n, a/n
	if d == 0 {
		d = 1
	}
	s.KDA = (k + a) / d
	s.CSPerMin = cs / mins
	s.GoldPerMin = gold / mins
	s.DmgPerMin = dmg / mins
	s.Vision = vis / n
	s.AvgDuration = dur / time.Duration(s.Games)
	for i, g := range games {
		if i == 0 {
			if g.Win {
				s.Streak = 1
			} else {
				s.Streak = -1
			}
			continue
		}
		if g.Win && s.Streak > 0 {
			s.Streak++
		} else if !g.Win && s.Streak < 0 {
			s.Streak--
		} else {
			break
		}
	}
	for i := 0; i < len(games) && i < formLen; i++ {
		s.Form = append(s.Form, games[i].Win)
	}
	return s
}

// ---- per champion ----

type ChampStat struct {
	Champion string
	Summary
	LastPlayed time.Time
}

type ChampSort int

const (
	SortGames ChampSort = iota
	SortWinRate
	SortKDA
	SortCS
	SortDmg
	SortRecent
	champSortCount
)

func (c ChampSort) String() string {
	return [...]string{"games", "win rate", "KDA", "CS/min", "damage/min", "recent"}[c]
}
func (c ChampSort) Next() ChampSort { return (c + 1) % champSortCount }

func ByChampion(games []model.Game, by ChampSort) []ChampStat {
	groups := map[string][]model.Game{}
	var order []string
	for _, g := range games {
		if _, ok := groups[g.Champion]; !ok {
			order = append(order, g.Champion)
		}
		groups[g.Champion] = append(groups[g.Champion], g)
	}
	out := make([]ChampStat, 0, len(order))
	for _, c := range order {
		gs := groups[c]
		out = append(out, ChampStat{Champion: c, Summary: Summarize(gs, 10), LastPlayed: gs[0].CreatedAt})
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		switch by {
		case SortWinRate:
			if a.WinRate != b.WinRate {
				return a.WinRate > b.WinRate
			}
		case SortKDA:
			return a.KDA > b.KDA
		case SortCS:
			return a.CSPerMin > b.CSPerMin
		case SortDmg:
			return a.DmgPerMin > b.DmgPerMin
		case SortRecent:
			return a.LastPlayed.After(b.LastPlayed)
		}
		return a.Games > b.Games
	})
	return out
}

// ---- trends ----

// Rolling returns, oldest to newest, the average of metric over the previous
// window games. Input is newest first, as stored.
func Rolling(games []model.Game, window int, metric func(model.Game) float64) []float64 {
	n := len(games)
	if n == 0 || window < 1 {
		return nil
	}
	vals := make([]float64, n)
	for i, g := range games {
		vals[n-1-i] = metric(g)
	}
	out := make([]float64, 0, n)
	sum := 0.0
	for i, v := range vals {
		sum += v
		if i >= window {
			sum -= vals[i-window]
		}
		c := i + 1
		if c > window {
			c = window
		}
		out = append(out, sum/float64(c))
	}
	return out
}

func WinValue(g model.Game) float64 {
	if g.Win {
		return 100
	}
	return 0
}

// Bucket is a labelled group of games with a win rate.
type Bucket struct {
	Label string
	Games int
	Wins  int
}

func (b Bucket) WinRate() float64 {
	if b.Games == 0 {
		return 0
	}
	return float64(b.Wins) / float64(b.Games)
}

func ByHour(games []model.Game) []Bucket {
	labels := []string{"00-03", "03-06", "06-09", "09-12", "12-15", "15-18", "18-21", "21-24"}
	out := make([]Bucket, len(labels))
	for i, l := range labels {
		out[i].Label = l
	}
	for _, g := range games {
		b := &out[g.CreatedAt.Hour()/3]
		b.Games++
		if g.Win {
			b.Wins++
		}
	}
	return out
}

func ByWeekday(games []model.Game) []Bucket {
	names := []string{"Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun"}
	out := make([]Bucket, 7)
	for i, n := range names {
		out[i].Label = n
	}
	for _, g := range games {
		d := (int(g.CreatedAt.Weekday()) + 6) % 7
		out[d].Games++
		if g.Win {
			out[d].Wins++
		}
	}
	return out
}

func ByDuration(games []model.Game) []Bucket {
	edges := []int{20, 25, 30, 35}
	labels := []string{"<20m", "20-25m", "25-30m", "30-35m", "35m+"}
	out := make([]Bucket, len(labels))
	for i, l := range labels {
		out[i].Label = l
	}
	for _, g := range games {
		m := int(g.Duration.Minutes())
		i := len(edges)
		for j, e := range edges {
			if m < e {
				i = j
				break
			}
		}
		out[i].Games++
		if g.Win {
			out[i].Wins++
		}
	}
	return out
}

// ByRole groups by the lane the game reports.
func ByRole(games []model.Game) []Bucket {
	order := []string{"TOP", "JUNGLE", "MIDDLE", "BOTTOM", "SUPPORT", "OTHER"}
	idx := map[string]int{}
	out := make([]Bucket, len(order))
	for i, o := range order {
		out[i].Label = o
		idx[o] = i
	}
	for _, g := range games {
		r := RoleOf(g)
		i, ok := idx[r]
		if !ok {
			i = idx["OTHER"]
		}
		out[i].Games++
		if g.Win {
			out[i].Wins++
		}
	}
	return out
}

// RoleOf maps the match-history lane/role pair to one position.
func RoleOf(g model.Game) string {
	switch g.Lane {
	case "TOP":
		return "TOP"
	case "JUNGLE":
		return "JUNGLE"
	case "MIDDLE", "MID":
		return "MIDDLE"
	case "BOTTOM", "BOT":
		if g.Role == "DUO_SUPPORT" || g.Role == "SUPPORT" {
			return "SUPPORT"
		}
		return "BOTTOM"
	}
	return "OTHER"
}

// Insights produces short plain-language observations once there is enough data.
func Insights(games []model.Game) []string {
	var out []string
	if len(games) < 10 {
		return []string{"Play a few more games: insights unlock at 10 games."}
	}
	all := Summarize(games, 0)
	best, worst := bestWorst(ByHour(games), 4)
	if best != nil && worst != nil && best.Label != worst.Label {
		out = append(out, "Best time to play: "+best.Label+" ("+pct(best.WinRate())+" WR) · worst: "+worst.Label+" ("+pct(worst.WinRate())+")")
	}
	durBest, durWorst := bestWorst(ByDuration(games), 3)
	if durBest != nil && durWorst != nil && durBest.Label != durWorst.Label {
		out = append(out, "You win most in "+durBest.Label+" games ("+pct(durBest.WinRate())+") and least in "+durWorst.Label+" ("+pct(durWorst.WinRate())+")")
	}
	champs := ByChampion(games, SortGames)
	for _, c := range champs {
		if c.Games >= 5 && c.WinRate >= all.WinRate+0.10 {
			out = append(out, c.Champion+" is your strongest pick: "+pct(c.WinRate)+" over "+itoa(c.Games)+" games")
			break
		}
	}
	for _, c := range champs {
		if c.Games >= 5 && c.WinRate <= all.WinRate-0.12 {
			out = append(out, c.Champion+" is dragging you down: "+pct(c.WinRate)+" over "+itoa(c.Games)+" games")
			break
		}
	}
	var winD, lossD, wn, ln float64
	for _, g := range games {
		if g.Win {
			winD += float64(g.Deaths)
			wn++
		} else {
			lossD += float64(g.Deaths)
			ln++
		}
	}
	if wn > 0 && ln > 0 {
		out = append(out, "You die "+f1(winD/wn)+" times in wins vs "+f1(lossD/ln)+" in losses")
	}
	recent := Summarize(games[:min(10, len(games))], 0)
	if recent.CSPerMin > all.CSPerMin*1.07 {
		out = append(out, "CS/min is trending up: "+f1(recent.CSPerMin)+" last 10 vs "+f1(all.CSPerMin)+" overall")
	} else if recent.CSPerMin < all.CSPerMin*0.93 {
		out = append(out, "CS/min is slipping: "+f1(recent.CSPerMin)+" last 10 vs "+f1(all.CSPerMin)+" overall")
	}
	return out
}

func bestWorst(bs []Bucket, minGames int) (best, worst *Bucket) {
	for i := range bs {
		b := &bs[i]
		if b.Games < minGames {
			continue
		}
		if best == nil || b.WinRate() > best.WinRate() {
			best = b
		}
		if worst == nil || b.WinRate() < worst.WinRate() {
			worst = b
		}
	}
	return
}

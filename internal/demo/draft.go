package demo

import (
	"encoding/json"
	"math/rand"
	"time"
)

// draftLength is how long the simulated champion select lasts (real time).
const draftLength = 24 * time.Second

// simDraft is a champion select: the user is the bot laner (cell 3) of the
// blue team, picks happen in the usual 1-2-2-2-2-1 order after six bans.
type simDraft struct {
	ally, enemy [5]int // champion ids by cell (ally cells 0-4, enemy cells 5-9)
	bans        [6]int
	hover       int // the user's first hover, swapped for ally[3] before locking
}

// draftProgress returns how far champion select is (0..1), or -1 outside it.
// The draft is created when it starts.
func (s *Sim) draftProgress(now time.Time) float64 {
	if s.game != nil || now.After(s.nextAt) {
		return -1
	}
	left := s.nextAt.Sub(now)
	if left > draftLength {
		return -1
	}
	if s.draft == nil {
		s.draft = newDraft(s.rng)
	}
	return 1 - left.Seconds()/draftLength.Seconds()
}

func newDraft(rng *rand.Rand) *simDraft {
	d := &simDraft{}
	perm := rng.Perm(len(champions))
	used := map[int]bool{}
	take := func() int {
		for _, i := range perm {
			if !used[i] {
				used[i] = true
				return champID(champions[i])
			}
		}
		return 0
	}
	// the user plays one of their mains in bot lane
	mains := []string{"Jinx", "Kai'Sa", "Ezreal", "Caitlyn"}
	m := rng.Perm(len(mains))
	d.hover, d.ally[3] = champID(mains[m[0]]), champID(mains[m[1]])
	used[d.ally[3]-100], used[d.hover-100] = true, true
	for i := range d.bans {
		d.bans[i] = take()
	}
	for i := 0; i < 5; i++ {
		if i != 3 {
			d.ally[i] = take()
		}
		d.enemy[i] = take()
	}
	return d
}

// liveOrder gives the ten champions in the live game's order: the user first,
// then allies, then enemies.
func (d *simDraft) liveOrder() []string {
	name := func(id int) string { return champions[id-100] }
	out := []string{name(d.ally[3])}
	for i, c := range d.ally {
		if i != 3 {
			out = append(out, name(c))
		}
	}
	for _, c := range d.enemy {
		out = append(out, name(c))
	}
	return out
}

// pick order: cells, alternating sides
var pickOrder = []int{0, 5, 6, 1, 2, 7, 8, 3, 4, 9}

// session renders the League client's /lol-champ-select/v1/session at
// progress p (0..1).
func (d *simDraft) session(p float64, gameAt time.Time) []byte {
	const banEnd = 0.25
	type action struct {
		ID           int    `json:"id"`
		ActorCellID  int    `json:"actorCellId"`
		ChampionID   int    `json:"championId"`
		Type         string `json:"type"`
		Completed    bool   `json:"completed"`
		IsAllyAction bool   `json:"isAllyAction"`
		IsInProgress bool   `json:"isInProgress"`
	}
	var groups [][]action
	var bans []action
	for i, b := range d.bans {
		cell := []int{0, 5, 1, 6, 2, 7}[i]
		done := p >= banEnd*float64(i+1)/6
		c := 0
		if done {
			c = b
		}
		bans = append(bans, action{ID: i + 1, ActorCellID: cell, ChampionID: c, Type: "ban", Completed: done, IsAllyAction: cell < 5})
	}
	groups = append(groups, bans)
	lockedAt := map[int]float64{}
	for k, cell := range pickOrder {
		lockedAt[cell] = banEnd + (0.92-banEnd)*float64(k+1)/float64(len(pickOrder))
	}
	champ := func(cell int) int {
		if cell < 5 {
			return d.ally[cell]
		}
		return d.enemy[cell-5]
	}
	for k, cell := range pickOrder {
		done := p >= lockedAt[cell]
		c := 0
		if done {
			c = champ(cell)
		}
		groups = append(groups, []action{{ID: 10 + k, ActorCellID: cell, ChampionID: c, Type: "pick", Completed: done, IsAllyAction: cell < 5}})
	}
	type member struct {
		CellID             int    `json:"cellId"`
		ChampionID         int    `json:"championId"`
		ChampionPickIntent int    `json:"championPickIntent"`
		AssignedPosition   string `json:"assignedPosition"`
		Spell1ID           int    `json:"spell1Id"`
		Spell2ID           int    `json:"spell2Id"`
		PUUID              string `json:"puuid"`
	}
	pos := []string{"top", "jungle", "middle", "bottom", "utility"}
	var mine, theirs []member
	for i := 0; i < 5; i++ {
		m := member{CellID: i, AssignedPosition: pos[i], Spell1ID: 4, Spell2ID: 7,
			PUUID: "demo-" + [...]string{"Player2", "Player3", "Player4", "demo", "Player5"}[i]}
		if i == 3 {
			m.PUUID = "demo-puuid"
		}
		if p >= lockedAt[i] {
			m.ChampionID = d.ally[i]
		} else if p > 0.05 {
			m.ChampionPickIntent = d.ally[i]
			if i == 3 && p < lockedAt[3]-0.25 {
				m.ChampionPickIntent = d.hover // the user changes their mind once
			}
		}
		mine = append(mine, m)
		e := member{CellID: 5 + i}
		if p >= lockedAt[5+i] {
			e.ChampionID = d.enemy[i]
		}
		theirs = append(theirs, e)
	}
	phase, left := "BAN_PICK", time.Until(gameAt).Milliseconds()
	if p >= 0.92 {
		phase = "FINALIZATION"
	}
	b, _ := json.Marshal(map[string]any{"gameId": gameAt.Unix(), "queueId": 420, "localPlayerCellId": 3, "actions": groups,
		"myTeam": mine, "theirTeam": theirs, "timer": map[string]any{"phase": phase, "adjustedTimeLeftInPhase": left}})
	return b
}

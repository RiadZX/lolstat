package demo

import (
	"encoding/json"
	"math/rand"
	"time"
)

// draftLength is how long the simulated champion select lasts (real time).
const draftLength = 45 * time.Second

// simDraft is a champion select: the user is the bot laner (cell 3) of the
// blue team, picks happen in the usual 1-2-2-2-2-1 order after six bans.
type simDraft struct {
	ally, enemy [5]int // champion ids by cell (ally cells 0-4, enemy cells 5-9)
	bans        [6]int
	hover       int // the user's first hover, swapped for ally[3] before locking

	// what the user did through the client (Do): it overrides the script
	userHover, userBan     int
	userLocked, userBanned bool
	spell1, spell2         int
}

// the user's actions: their ban is the third, their pick the eighth
const (
	userBanAction  = 3
	userPickAction = 17
)

var banCells = []int{0, 5, 3, 6, 2, 7}

// lockUser makes the user's hovered champion their pick, swapping it out of
// any other ally slot that had it.
func (d *simDraft) lockUser() {
	if d.userHover == 0 {
		return
	}
	for i := range d.ally {
		if i != 3 && d.ally[i] == d.userHover {
			d.ally[i] = d.ally[3]
		}
	}
	for i := range d.enemy {
		if d.enemy[i] == d.userHover {
			d.enemy[i] = d.ally[3]
		}
	}
	d.ally[3] = d.userHover
	d.userLocked = true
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
		cell := banCells[i]
		from, to := banEnd*float64(i)/6, banEnd*float64(i+1)/6
		done := p >= to
		c := 0
		if done {
			c = b
		}
		if cell == 3 { // the user's ban
			if d.userBan != 0 {
				c, d.bans[i] = d.userBan, d.userBan
			}
			done = done || d.userBanned
		}
		bans = append(bans, action{ID: i + 1, ActorCellID: cell, ChampionID: c, Type: "ban", Completed: done, IsAllyAction: cell < 5,
			IsInProgress: !done && p >= from})
	}
	groups = append(groups, bans)
	lockedAt := map[int]float64{}
	// every pick takes one share of the time; the user's turn takes five, so
	// there is time to try the controls
	shares, total := 0.0, float64(len(pickOrder)+4)
	for _, cell := range pickOrder {
		shares++
		if cell == 3 {
			shares += 4
		}
		lockedAt[cell] = banEnd + (0.92-banEnd)*shares/total
	}
	champ := func(cell int) int {
		if cell < 5 {
			return d.ally[cell]
		}
		return d.enemy[cell-5]
	}
	prev := banEnd
	for k, cell := range pickOrder {
		done := p >= lockedAt[cell]
		if cell == 3 {
			if done && !d.userLocked && d.userHover != 0 {
				d.lockUser() // time ran out: the hover is locked in
			}
			done = done || d.userLocked
		}
		c := 0
		if done {
			c = champ(cell)
		} else if cell == 3 {
			c = d.userHover
		}
		groups = append(groups, []action{{ID: 10 + k, ActorCellID: cell, ChampionID: c, Type: "pick", Completed: done, IsAllyAction: cell < 5,
			IsInProgress: !done && p >= prev && p < lockedAt[cell]}})
		prev = lockedAt[cell]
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
		switch {
		case i == 3 && d.userLocked:
			m.ChampionID = d.ally[3]
		case i == 3 && d.userHover != 0:
			m.ChampionPickIntent = d.userHover
		case p >= lockedAt[i]:
			m.ChampionID = d.ally[i]
		case p > 0.05:
			m.ChampionPickIntent = d.ally[i]
			if i == 3 && p < lockedAt[3]-0.25 {
				m.ChampionPickIntent = d.hover // the user changes their mind once
			}
		}
		if i == 3 && d.spell1 != 0 {
			m.Spell1ID, m.Spell2ID = d.spell1, d.spell2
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

// SetDraftProgress moves the coming champion select to progress p (0..1),
// starting it if needed: for tests, and for trying the Draft page. At 0.62
// it is the user's turn to pick; at 0.10 their ban.
func (s *Sim) SetDraftProgress(p float64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.game != nil {
		return
	}
	s.nextAt = time.Now().Add(time.Duration((1 - p) * float64(draftLength)))
	if s.draft == nil {
		s.draft = newDraft(s.rng)
	}
}

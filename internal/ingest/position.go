package ingest

import (
	"sort"
	"strings"

	"github.com/RiadZX/lolstat/internal/model"
)

// Positions, in the form Riot's match-v5 uses for teamPosition.
const (
	PosTop     = "TOP"
	PosJungle  = "JUNGLE"
	PosMiddle  = "MIDDLE"
	PosBottom  = "BOTTOM"
	PosUtility = "UTILITY"
)

var positions = [5]string{PosTop, PosJungle, PosMiddle, PosBottom, PosUtility}

// Summoner spell ids used as evidence.
const (
	spellSmite    = 11
	spellTeleport = 12
	spellHeal     = 7
	spellExhaust  = 3
	spellBarrier  = 21
)

// roleQueues are queues where every player is assigned a position in
// champion select (draft, ranked solo and flex, quickplay, clash). In these
// the game lists each team's participants in position order: top, jungle,
// middle, bottom, support. Checked on real ranked data: every Smite holder sat
// in the second slot and every support item in the fifth.
var roleQueues = map[int]bool{400: true, 420: true, 440: true, 480: true, 490: true, 700: true, 720: true}

// InferPositions sets Position on every participant of a five-a-side match.
//
// The League client's match history also carries a lane/role guess made from
// where players stood early on, but it is often wrong (about 30% of rows in
// real ranked data: a roaming top laner shows up as a second jungler, bot and
// support swap). It is kept as recorded and never used to decide a position.
//
// In role-select queues the participant order is the assigned position. In
// other queues (blind pick, customs) the order is pick order, so each player
// is scored for every position from evidence (Smite, jungle and lane CS, the
// support item, spells) and the five positions are assigned so that each team
// has exactly one of each, with the best total score. Matches whose teams are
// not five players, and ARAM, get no position.
func InferPositions(m *model.Match) {
	if m.MapID == 12 { // Howling Abyss: there are no positions
		return
	}
	minutes := m.Duration.Minutes()
	if minutes < 1 {
		minutes = 1
	}
	teams := map[int][]int{}
	for i, p := range m.Participants {
		teams[p.TeamID] = append(teams[p.TeamID], i)
	}
	for _, idx := range teams {
		if len(idx) != 5 {
			continue
		}
		sort.Slice(idx, func(a, b int) bool {
			return m.Participants[idx[a]].ParticipantID < m.Participants[idx[b]].ParticipantID
		})
		if roleQueues[m.QueueID] || orderLooksLikeRoles(m, idx) {
			for slot, i := range idx {
				m.Participants[i].Position = positions[slot]
			}
			continue
		}
		var score [5][5]float64 // [player][position]
		for a, i := range idx {
			for b, pos := range positions {
				score[a][b] = positionScore(m.Participants[i], pos, minutes)
			}
		}
		best, bestScore := [5]int{}, -1e18
		perm := [5]int{0, 1, 2, 3, 4}
		permute(&perm, 0, func(p *[5]int) {
			s := 0.0
			for a := 0; a < 5; a++ {
				s += score[a][p[a]]
			}
			if s > bestScore {
				bestScore, best = s, *p
			}
		})
		for a, i := range idx {
			m.Participants[i].Position = positions[best[a]]
		}
	}
}

// orderLooksLikeRoles accepts participant order as positions in a queue not
// known to assign roles when the evidence agrees: exactly one Smite, held by
// the second player, and the support item (if anyone has it) on the fifth.
func orderLooksLikeRoles(m *model.Match, idx []int) bool {
	smites := 0
	for slot, i := range idx {
		p := m.Participants[i]
		if p.Spell1 == spellSmite || p.Spell2 == spellSmite {
			smites++
			if slot != 1 {
				return false
			}
		}
		for _, it := range p.Items {
			if isSupportItem(it) && slot != 4 {
				return false
			}
		}
	}
	return smites == 1
}

func permute(p *[5]int, k int, visit func(*[5]int)) {
	if k == len(p) {
		visit(p)
		return
	}
	for i := k; i < len(p); i++ {
		p[k], p[i] = p[i], p[k]
		permute(p, k+1, visit)
		p[k], p[i] = p[i], p[k]
	}
}

// positionScore says how strongly the evidence puts a player in a position.
func positionScore(p model.Participant, pos string, minutes float64) float64 {
	has := func(spell int) bool { return p.Spell1 == spell || p.Spell2 == spell }
	lane, role := strings.ToUpper(p.Lane), strings.ToUpper(p.Role)
	csm := float64(p.Stats.CSMinions) / minutes
	jungleShare := 0.0
	if total := p.Stats.CSMinions + p.Stats.CSJungle; total > 0 {
		jungleShare = float64(p.Stats.CSJungle) / float64(total)
	}
	supportItem := false
	for _, it := range p.Items {
		if isSupportItem(it) {
			supportItem = true
		}
	}

	s := 0.0
	switch pos {
	case PosJungle:
		if has(spellSmite) {
			s += 100
		}
		if p.Stats.CSJungle > 40 && jungleShare > 0.35 {
			s += 50
		}
		if !has(spellSmite) && p.Stats.CSJungle < 20 {
			s -= 40 // nobody clears the jungle without Smite or jungle CS
		}
	case PosUtility:
		if supportItem {
			s += 80
		}
		if csm < 2.5 {
			s += 35
		}
		if has(spellExhaust) {
			s += 10
		}
		if strings.Contains(role, "SUPPORT") {
			s += 20
		}
	case PosBottom:
		if has(spellHeal) || has(spellBarrier) {
			s += 12
		}
		if strings.Contains(role, "CARRY") {
			s += 20
		}
		if lane == "BOTTOM" || lane == "BOT" {
			s += 12
		}
		if csm >= 4 {
			s += 8
		}
	case PosMiddle:
		if lane == "MIDDLE" || lane == "MID" {
			s += 30
		}
		if csm >= 4 {
			s += 8
		}
	case PosTop:
		if lane == "TOP" {
			s += 30
		}
		if has(spellTeleport) {
			s += 12
		}
		if csm >= 4 {
			s += 8
		}
	}
	if pos != PosJungle && has(spellSmite) {
		s -= 60
	}
	if pos != PosUtility && supportItem {
		s -= 40
	}
	if pos != PosJungle && pos != PosUtility && csm < 2.5 && !has(spellSmite) {
		s -= 15 // laners farm
	}
	if lane == "JUNGLE" && pos == PosJungle {
		s += 6 // the client's guess, as a tie-breaker only
	}
	return s
}

// isSupportItem reports the support quest item line (World Atlas and its
// upgrades, past and present ids).
func isSupportItem(id int) bool {
	switch {
	case id >= 3850 && id <= 3877:
		return true
	case id == 3869 || id == 3870 || id == 3871 || id == 3876 || id == 3877:
		return true
	}
	return false
}

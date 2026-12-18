package demo

import (
	"encoding/json"
	"fmt"
	"math"
	"math/rand"
	"strconv"
	"strings"

	"github.com/RiadZX/lolstat/internal/model"
)

// SelfPUUID is the demo player's account id.
const SelfPUUID = "demo-puuid"

type fakePlayer struct{ puuid, name, tag string }

var pool = func() []fakePlayer {
	names := []string{"Stormveil", "Kitsune", "Pyrelight", "Mossback", "Nightjar", "Halcyon", "Grimtooth", "Velvet", "Brightwing",
		"Ashenmoor", "Quillfire", "Duskrunner", "Tidecaller", "Ironbark", "Lumen", "Rookwood", "Cinderjaw", "Frostpine",
		"Wraithe", "Saffron", "Thistle", "Oakheart", "Moonlit", "Ravenna", "Solace", "Jadeleaf", "Embercoil", "Hollowed",
		"Skyrend", "Bramble", "Nocturne", "Gilded", "Shardwind", "Pebble", "Vesper", "Wildmane", "Cobalt", "Marrow",
		"Zephyrine", "Glint", "Kestrel", "Umbra", "Fennec", "Talon", "Sable", "Driftwood", "Riven Fan", "Copperhead",
		"Lotus", "Hexwright", "Bastion", "Quartz", "Willow", "Spindle", "Torrent", "Paragon", "Mirth", "Cairn", "Nimbus", "Ivory"}
	var out []fakePlayer
	for i, n := range names {
		out = append(out, fakePlayer{puuid: fmt.Sprintf("demo-p-%02d", i), name: n, tag: fmt.Sprintf("%d", 1000+i*37)})
	}
	return out
}()

// pickOthers chooses 9 distinct players. The first few are "regulars" who turn
// up often, so encounter data has repeats to find.
func pickOthers(rng *rand.Rand) []fakePlayer {
	seen := map[int]bool{}
	var out []fakePlayer
	for len(out) < 9 {
		var i int
		if rng.Float64() < 0.25 {
			i = rng.Intn(8) // regulars
		} else {
			i = 8 + rng.Intn(len(pool)-8)
		}
		if !seen[i] {
			seen[i] = true
			out = append(out, pool[i])
		}
	}
	return out
}

// matchDocs builds a match document and a timeline in the League client's
// format for one of the demo player's games.
func matchDocs(g model.Game) (matchRaw, timelineRaw []byte) {
	rng := rand.New(rand.NewSource(g.GameID))
	// participants are listed top, jungle, mid, bot, support in each team,
	// as in the real client, so the slot follows the game's role
	pos := 3 // bottom
	switch {
	case g.Lane == "TOP":
		pos = 0
	case g.Lane == "JUNGLE":
		pos = 1
	case g.Lane == "MIDDLE":
		pos = 2
	case strings.Contains(g.Role, "SUPPORT"):
		pos = 4
	}
	selfSlot := 1 + pos + 5*rng.Intn(2)
	selfTeam := 100
	if selfSlot > 5 {
		selfTeam = 200
	}
	others := pickOthers(rng)
	usedChamps := map[int]bool{g.ChampionID: true}
	mins := g.Duration.Minutes()

	var parts, idents []map[string]any
	oi := 0
	for pid := 1; pid <= 10; pid++ {
		team := 100
		if pid > 5 {
			team = 200
		}
		win := (team == selfTeam) == g.Win
		var champ int
		var pl fakePlayer
		var stats map[string]any
		if pid == selfSlot {
			champ = g.ChampionID
			pl = fakePlayer{SelfPUUID, "You", "DEMO"}
			stats = map[string]any{"kills": g.Kills, "deaths": g.Deaths, "assists": g.Assists, "totalMinionsKilled": g.CS,
				"neutralMinionsKilled": 0, "goldEarned": g.Gold, "totalDamageDealtToChampions": g.Damage, "totalDamageTaken": g.DamageTaken,
				"visionScore": g.Vision, "champLevel": g.Level, "largestMultiKill": g.MultiKill}
			for i, it := range g.Items {
				stats["item"+strconv.Itoa(i)] = it
			}
		} else {
			for {
				champ = 100 + rng.Intn(len(champions))
				if !usedChamps[champ] {
					break
				}
			}
			pl = others[oi]
			oi++
			k, d := rng.Intn(12), 1+rng.Intn(9)
			stats = map[string]any{"kills": k, "deaths": d, "assists": rng.Intn(16), "totalMinionsKilled": int(mins * (1 + rng.Float64()*7)),
				"neutralMinionsKilled": rng.Intn(120), "goldEarned": int(mins * (320 + rng.Float64()*160)),
				"totalDamageDealtToChampions": int(mins * (400 + rng.Float64()*700)), "totalDamageTaken": int(mins * (400 + rng.Float64()*600)),
				"visionScore": int(mins * (0.5 + rng.Float64())), "champLevel": min(18, 9+int(mins/4)), "largestMultiKill": 1 + rng.Intn(2),
				"item0": 3031, "item1": 3006, "item2": 6672, "item6": 3340}
		}
		usedChamps[champ] = true
		stats["win"] = win
		stats["goldSpent"] = int(float64(stats["goldEarned"].(int)) * 0.92)
		stats["wardsPlaced"] = int(mins / 2)
		stats["perkPrimaryStyle"], stats["perkSubStyle"] = 8000, 8100
		stats["perk0"], stats["perk1"], stats["perk2"], stats["perk3"], stats["perk4"], stats["perk5"] = 8005, 9111, 9104, 8014, 8139, 8135
		lane := [...]string{"TOP", "JUNGLE", "MIDDLE", "BOTTOM", "BOTTOM"}[(pid-1)%5]
		role := [...]string{"SOLO", "NONE", "SOLO", "DUO_CARRY", "DUO_SUPPORT"}[(pid-1)%5]
		parts = append(parts, map[string]any{"participantId": pid, "teamId": team, "championId": champ, "spell1Id": 4, "spell2Id": 7,
			"stats": stats, "timeline": map[string]any{"lane": lane, "role": role}})
		idents = append(idents, map[string]any{"participantId": pid, "player": map[string]any{
			"puuid": pl.puuid, "gameName": pl.name, "tagLine": pl.tag, "platformId": "EUW1", "profileIcon": 500 + rng.Intn(100)}})
	}
	teams := []map[string]any{}
	for _, t := range []int{100, 200} {
		win := (t == selfTeam) == g.Win
		res := "Fail"
		if win {
			res = "Win"
		}
		var bans []map[string]any
		for b := 0; b < 5; b++ {
			bans = append(bans, map[string]any{"championId": 100 + rng.Intn(len(champions)), "pickTurn": b + 1 + (t/100-1)*5})
		}
		towers := 2 + rng.Intn(4)
		if win {
			towers += 4
		}
		teams = append(teams, map[string]any{"teamId": t, "win": res, "firstBlood": rng.Intn(2) == 0, "firstTower": win,
			"firstDargon": rng.Intn(2) == 0, "towerKills": towers, "dragonKills": rng.Intn(4), "baronKills": map[bool]int{true: 1}[win],
			"inhibitorKills": map[bool]int{true: 1 + rng.Intn(2)}[win], "riftHeraldKills": rng.Intn(2), "bans": bans})
	}
	mapID := 11
	if g.QueueID == 450 {
		mapID = 12
	}
	match := map[string]any{"gameId": g.GameID, "platformId": "EUW1", "gameCreation": g.CreatedAt.UnixMilli(),
		"gameDuration": int(g.Duration.Seconds()), "queueId": g.QueueID, "mapId": mapID, "seasonId": 15, "gameVersion": "16.24.712.4512",
		"gameMode": g.Mode, "gameType": "MATCHED_GAME", "teams": teams, "participants": parts, "participantIdentities": idents}
	matchRaw, _ = json.Marshal(match)

	// timeline: one frame a minute plus a spread of events
	var frames []map[string]any
	for m := 0; m <= int(mins); m++ {
		pf := map[string]any{}
		pos := map[int][2]int{}
		for pid := 1; pid <= 10; pid++ {
			x, y := riftPos(rng, pid, m)
			pos[pid] = [2]int{x, y}
		}
		for pid := 1; pid <= 10; pid++ {
			fm := float64(m)
			pf[strconv.Itoa(pid)] = map[string]any{"participantId": pid, "level": min(18, 1+m/2), "xp": int(fm * 420),
				"currentGold": rng.Intn(1500), "totalGold": 500 + int(fm*(330+float64(pid)*8)), "minionsKilled": int(fm * (5 + rng.Float64()*2)),
				"jungleMinionsKilled": map[bool]int{true: int(fm * 4.5)}[pid%5 == 2], "position": map[string]any{"x": pos[pid][0], "y": pos[pid][1]}}
		}
		var evs []map[string]any
		ts := m * 60000
		if m > 1 {
			for k := 0; k < rng.Intn(3); k++ {
				killer, victim := 1+rng.Intn(10), 1+rng.Intn(10)
				if (killer > 5) == (victim > 5) {
					continue
				}
				evs = append(evs, map[string]any{"type": "CHAMPION_KILL", "timestamp": ts + rng.Intn(60000), "killerId": killer, "victimId": victim,
					"assistingParticipantIds": []int{1 + rng.Intn(10)}, "position": map[string]any{"x": clampRift(pos[victim][0] + rng.Intn(900) - 450), "y": clampRift(pos[victim][1] + rng.Intn(900) - 450)}})
			}
		}
		// The client's real timelines have only these three event types: no
		// item, skill or ward events. The demo must not have more than reality.
		if m >= 12 && rng.Float64() < 0.35 {
			lanes := []string{"TOP_LANE", "MID_LANE", "BOT_LANE"}
			lost := 100 + 100*rng.Intn(2) // team whose tower fell
			killer := 1 + rng.Intn(5)
			if lost == 100 {
				killer += 5
			}
			lane := rng.Intn(3)
			var x, y float64
			switch lane {
			case 0:
				x, y = along(0.5, [][2]float64{{1500, 3500}, {1600, 13200}, {11300, 13300}})
			case 1:
				x, y = along(0.5, [][2]float64{{3200, 3200}, {11700, 11700}})
			default:
				x, y = along(0.5, [][2]float64{{3500, 1500}, {13300, 1600}, {13400, 11300}})
			}
			evs = append(evs, map[string]any{"type": "BUILDING_KILL", "timestamp": ts + rng.Intn(60000), "killerId": killer, "teamId": lost,
				"buildingType": "TOWER_BUILDING", "towerType": "OUTER_TURRET", "laneType": lanes[lane],
				"assistingParticipantIds": []int{}, "position": map[string]any{"x": int(x), "y": int(y)}})
		}
		if m%7 == 6 {
			evs = append(evs, map[string]any{"type": "ELITE_MONSTER_KILL", "timestamp": ts + rng.Intn(60000), "killerId": 1 + rng.Intn(10),
				"monsterType": "DRAGON", "monsterSubType": strings.ToUpper([]string{"fire", "water", "earth", "air"}[rng.Intn(4)]) + "_DRAGON"})
		}
		frames = append(frames, map[string]any{"timestamp": ts, "participantFrames": pf, "events": evs})
	}
	timelineRaw, _ = json.Marshal(map[string]any{"frameInterval": 60000, "frames": frames})
	return matchRaw, timelineRaw
}

// riftPos places a player on Summoner's Rift (0..14870, origin bottom-left,
// blue base bottom-left) the way games actually play out: in base at minute 0,
// in their own lane or jungle during laning, drifting towards mid and the
// river as the game goes on.
func riftPos(rng *rand.Rand, pid, minute int) (int, int) {
	blue := pid <= 5
	if minute == 0 {
		if blue {
			return 600 + rng.Intn(500), 600 + rng.Intn(500)
		}
		return 13800 + rng.Intn(500), 13800 + rng.Intn(500)
	}
	jitter := func(v, r int) int { return clampRift(v + rng.Intn(2*r+1) - r) }
	// how far along the lane towards the enemy: blue pushes from 0, red from 1
	f := 0.42 + rng.Float64()*0.16
	if minute > 14 {
		f = 0.3 + rng.Float64()*0.4
	}
	if !blue {
		f = 1 - f
	}
	var x, y float64
	switch (pid - 1) % 5 {
	case 0: // top: up the left edge, then along the top edge
		x, y = along(f, [][2]float64{{1500, 3500}, {1600, 13200}, {11300, 13300}})
	case 1: // jungle: own half, top or bottom side, near the river later
		side := rng.Intn(2)
		jx, jy := 3800.0+rng.Float64()*3000, 6500.0+rng.Float64()*2600
		if side == 1 {
			jx, jy = 6500.0+rng.Float64()*2600, 3800.0+rng.Float64()*3000
		}
		if !blue {
			jx, jy = 14870-jx, 14870-jy
		}
		x, y = jx, jy
	case 2: // mid: the diagonal
		x, y = along(f, [][2]float64{{3200, 3200}, {11700, 11700}})
	default: // bot lane, carry and support together
		x, y = along(f, [][2]float64{{3500, 1500}, {13300, 1600}, {13400, 11300}})
	}
	if minute > 14 && rng.Float64() < 0.4 { // mid game: grouping around mid and the river
		x, y = 5500+rng.Float64()*4000, 5500+rng.Float64()*4000
	}
	return jitter(int(x), 450), jitter(int(y), 450)
}

// along returns the point at fraction f (0..1) of the way along a polyline.
func along(f float64, pts [][2]float64) (float64, float64) {
	var total float64
	seg := make([]float64, len(pts)-1)
	for i := range seg {
		dx, dy := pts[i+1][0]-pts[i][0], pts[i+1][1]-pts[i][1]
		seg[i] = math.Hypot(dx, dy)
		total += seg[i]
	}
	d := f * total
	for i, l := range seg {
		if d <= l || i == len(seg)-1 {
			t := d / l
			return pts[i][0] + (pts[i+1][0]-pts[i][0])*t, pts[i][1] + (pts[i+1][1]-pts[i][1])*t
		}
		d -= l
	}
	return pts[0][0], pts[0][1]
}

func clampRift(v int) int { return max(200, min(14670, v)) }

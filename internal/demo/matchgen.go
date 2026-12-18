package demo

import (
	"encoding/json"
	"fmt"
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
	selfSlot := 1 + rng.Intn(10)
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
		for pid := 1; pid <= 10; pid++ {
			fm := float64(m)
			pf[strconv.Itoa(pid)] = map[string]any{"participantId": pid, "level": min(18, 1+m/2), "xp": int(fm * 420),
				"currentGold": rng.Intn(1500), "totalGold": 500 + int(fm*(330+float64(pid)*8)), "minionsKilled": int(fm * (5 + rng.Float64()*2)),
				"jungleMinionsKilled": map[bool]int{true: int(fm * 4.5)}[pid%5 == 2], "position": map[string]any{"x": rng.Intn(14800), "y": rng.Intn(14800)}}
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
					"assistingParticipantIds": []int{1 + rng.Intn(10)}, "position": map[string]any{"x": rng.Intn(14800), "y": rng.Intn(14800)}})
			}
			evs = append(evs, map[string]any{"type": "ITEM_PURCHASED", "timestamp": ts + rng.Intn(60000), "participantId": 1 + rng.Intn(10), "itemId": 1036 + rng.Intn(5)})
			evs = append(evs, map[string]any{"type": "WARD_PLACED", "timestamp": ts + rng.Intn(60000), "creatorId": 1 + rng.Intn(10), "wardType": "YELLOW_TRINKET"})
		}
		if m <= 18 && m > 0 {
			evs = append(evs, map[string]any{"type": "SKILL_LEVEL_UP", "timestamp": ts + 500, "participantId": selfSlot, "skillSlot": 1 + rng.Intn(4), "levelUpType": "NORMAL"})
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

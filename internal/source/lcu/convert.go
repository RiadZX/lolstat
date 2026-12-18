package lcu

import (
	"strconv"
	"time"

	"github.com/RiadZX/lolstat/internal/model"
)

// ToGame converts a match-history entry into the player's own game record.
// The current-summoner endpoint usually lists only the player, but identities
// are checked by PUUID in case a full roster is returned.
func (m Match) ToGame(puuid string, champs map[int]string) (model.Game, bool) {
	if len(m.Participants) == 0 {
		return model.Game{}, false
	}
	pid := 0
	for _, id := range m.ParticipantIdentities {
		if puuid != "" && id.Player.PUUID == puuid {
			pid = id.ParticipantID
		}
	}
	p := m.Participants[0]
	if pid != 0 {
		for _, x := range m.Participants {
			if x.ParticipantID == pid {
				p = x
			}
		}
	}
	dur := m.GameDuration
	if dur > 20000 { // some older entries are in milliseconds
		dur /= 1000
	}
	name := champs[p.ChampionID]
	if name == "" {
		name = "Champion " + strconv.Itoa(p.ChampionID)
	}
	st := p.Stats
	return model.Game{
		GameID:      m.GameID,
		CreatedAt:   time.UnixMilli(m.GameCreation),
		Duration:    time.Duration(dur) * time.Second,
		QueueID:     m.QueueID,
		Mode:        m.GameMode,
		ChampionID:  p.ChampionID,
		Champion:    name,
		Win:         st.Win,
		Kills:       st.Kills,
		Deaths:      st.Deaths,
		Assists:     st.Assists,
		CS:          st.TotalMinionsKilled + st.NeutralMinionsKilled,
		Gold:        st.GoldEarned,
		Damage:      st.TotalDamageDealtToChampions,
		DamageTaken: st.TotalDamageTaken,
		Vision:      st.VisionScore,
		Level:       st.ChampLevel,
		Lane:        p.Timeline.Lane,
		Role:        p.Timeline.Role,
		Items:       []int{st.Item0, st.Item1, st.Item2, st.Item3, st.Item4, st.Item5, st.Item6},
		MultiKill:   st.LargestMultiKill,
		Spell1:      p.Spell1ID,
		Spell2:      p.Spell2ID,
	}, true
}

// ToRank converts a ranked queue entry.
func (q RankedQueue) ToRank(at time.Time) model.RankEntry {
	return model.RankEntry{At: at, Queue: q.QueueType, Tier: q.Tier, Division: q.Division,
		LP: q.LeaguePoints, Wins: q.Wins, Losses: q.Losses}
}

// ToSummoner converts the client summoner.
func (s Summoner) ToSummoner() model.Summoner {
	return model.Summoner{PUUID: s.PUUID, GameName: s.GameName, TagLine: s.TagLine,
		Level: s.SummonerLevel, LevelPct: s.PercentCompleteForNextLevel, ProfileIcon: s.ProfileIconID}
}

// Package liveclient reads Riot's Live Client Data API, which the game serves on
// https://127.0.0.1:2999 while a match is running. It only exposes what the player
// can already see in game, and it is read-only.
package liveclient

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
)

// ErrNotInGame means the game is not running or still on the loading screen.
var ErrNotInGame = errors.New("not in game")

// Source is anything that can produce live game data: the real API or the demo.
type Source interface {
	AllGameData(ctx context.Context) (*AllGameData, error)
}

type Client struct {
	http *http.Client
	base string

	mu   sync.Mutex
	last []byte
}

// RawSource is implemented by sources that can return the last payload untouched.
type RawSource interface {
	LastRaw() []byte
}

// LastRaw returns the body of the last successful AllGameData call.
func (c *Client) LastRaw() []byte {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.last
}

func New() *Client {
	// The game uses a certificate signed by Riot's own root. The connection never
	// leaves this machine (127.0.0.1), so verification is skipped.
	tr := &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}} //nolint:gosec
	return &Client{
		http: &http.Client{Transport: tr, Timeout: 2 * time.Second},
		base: "https://127.0.0.1:2999/liveclientdata",
	}
}

func (c *Client) AllGameData(ctx context.Context) (*AllGameData, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+"/allgamedata", nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, ErrNotInGame
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, ErrNotInGame
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, ErrNotInGame
	}
	var d AllGameData
	if err := json.Unmarshal(body, &d); err != nil {
		return nil, fmt.Errorf("decode live data: %w", err)
	}
	if len(d.AllPlayers) == 0 {
		return nil, ErrNotInGame
	}
	c.mu.Lock()
	c.last = body
	c.mu.Unlock()
	return &d, nil
}

type AllGameData struct {
	ActivePlayer ActivePlayer `json:"activePlayer"`
	AllPlayers   []Player     `json:"allPlayers"`
	Events       struct {
		Events []Event `json:"Events"`
	} `json:"events"`
	GameData GameData `json:"gameData"`
}

type ActivePlayer struct {
	SummonerName   string        `json:"summonerName"`
	RiotID         string        `json:"riotId"`
	RiotIDGameName string        `json:"riotIdGameName"`
	Level          int           `json:"level"`
	CurrentGold    float64       `json:"currentGold"`
	ChampionStats  ChampionStats `json:"championStats"`
	Abilities      map[string]struct {
		AbilityLevel int `json:"abilityLevel"`
	} `json:"abilities"` // keys Q, W, E, R, Passive
}

// SkillLevels returns the active player's Q, W, E and R levels.
func (a ActivePlayer) SkillLevels() [4]int {
	var out [4]int
	for i, k := range []string{"Q", "W", "E", "R"} {
		out[i] = a.Abilities[k].AbilityLevel
	}
	return out
}

type ChampionStats struct {
	AbilityHaste  float64 `json:"abilityHaste"`
	AbilityPower  float64 `json:"abilityPower"`
	Armor         float64 `json:"armor"`
	AttackDamage  float64 `json:"attackDamage"`
	AttackRange   float64 `json:"attackRange"`
	AttackSpeed   float64 `json:"attackSpeed"`
	CritChance    float64 `json:"critChance"`
	CurrentHealth float64 `json:"currentHealth"`
	MaxHealth     float64 `json:"maxHealth"`
	LifeSteal     float64 `json:"lifeSteal"`
	MagicResist   float64 `json:"magicResist"`
	MoveSpeed     float64 `json:"moveSpeed"`
	ResourceType  string  `json:"resourceType"`
	ResourceValue float64 `json:"resourceValue"`
	ResourceMax   float64 `json:"resourceMax"`
}

type Player struct {
	ChampionName string  `json:"championName"`
	RiotID       string  `json:"riotId"`
	SummonerName string  `json:"summonerName"`
	Team         string  `json:"team"` // ORDER (blue) or CHAOS (red)
	Level        int     `json:"level"`
	IsDead       bool    `json:"isDead"`
	RespawnTimer float64 `json:"respawnTimer"`
	Position     string  `json:"position"`
	Scores       Scores  `json:"scores"`
	Items        []Item  `json:"items"`

	RawChampionName string `json:"rawChampionName"`
	SkinID          int    `json:"skinID"`
	IsBot           bool   `json:"isBot"`
	SummonerSpells  struct {
		One struct {
			DisplayName string `json:"displayName"`
		} `json:"summonerSpellOne"`
		Two struct {
			DisplayName string `json:"displayName"`
		} `json:"summonerSpellTwo"`
	} `json:"summonerSpells"`
	Runes struct {
		Keystone          RuneRef `json:"keystone"`
		PrimaryRuneTree   RuneRef `json:"primaryRuneTree"`
		SecondaryRuneTree RuneRef `json:"secondaryRuneTree"`
	} `json:"runes"`
}

type RuneRef struct {
	ID          int    `json:"id"`
	DisplayName string `json:"displayName"`
}

type Scores struct {
	Kills      int     `json:"kills"`
	Deaths     int     `json:"deaths"`
	Assists    int     `json:"assists"`
	CreepScore int     `json:"creepScore"`
	WardScore  float64 `json:"wardScore"`
}

type Item struct {
	DisplayName string `json:"displayName"`
	ItemID      int    `json:"itemID"`
	Price       int    `json:"price"`
	Count       int    `json:"count"`
	Slot        int    `json:"slot"`
}

type Event struct {
	EventID    int      `json:"EventID"`
	EventName  string   `json:"EventName"`
	EventTime  float64  `json:"EventTime"`
	KillerName string   `json:"KillerName"`
	VictimName string   `json:"VictimName"`
	Assisters  []string `json:"Assisters"`
	DragonType string   `json:"DragonType"`
	KillStreak int      `json:"KillStreak"`
	Acer       string   `json:"Acer"`
	AcingTeam  string   `json:"AcingTeam"`
}

type GameData struct {
	GameMode   string  `json:"gameMode"`
	GameTime   float64 `json:"gameTime"`
	MapName    string  `json:"mapName"`
	MapNumber  int     `json:"mapNumber"`
	MapTerrain string  `json:"mapTerrain"`
}

// Me finds the active player in the player list.
func (d *AllGameData) Me() *Player {
	ap := d.ActivePlayer
	for i := range d.AllPlayers {
		p := &d.AllPlayers[i]
		if ap.RiotID != "" && p.RiotID == ap.RiotID {
			return p
		}
	}
	for i := range d.AllPlayers {
		p := &d.AllPlayers[i]
		if ap.SummonerName != "" && p.SummonerName == ap.SummonerName {
			return p
		}
		if ap.RiotIDGameName != "" && strings.HasPrefix(p.RiotID, ap.RiotIDGameName+"#") {
			return p
		}
	}
	return nil
}

// Team returns the players of one side.
func (d *AllGameData) Team(team string) []Player {
	var out []Player
	for _, p := range d.AllPlayers {
		if p.Team == team {
			out = append(out, p)
		}
	}
	return out
}

// ItemGold estimates a player's item value from the listed item prices.
// Riot does not expose other players' gold, so this is the usual stand-in.
func (p Player) ItemGold() int {
	total := 0
	for _, it := range p.Items {
		n := it.Count
		if n < 1 {
			n = 1
		}
		total += it.Price * n
	}
	return total
}

// Name is the best display name for a player.
func (p Player) Name() string {
	if p.RiotID != "" {
		if i := strings.Index(p.RiotID, "#"); i > 0 {
			return p.RiotID[:i]
		}
		return p.RiotID
	}
	return p.SummonerName
}

// TeamItemGold sums ItemGold over a team.
func (d *AllGameData) TeamItemGold(team string) int {
	t := 0
	for _, p := range d.Team(team) {
		t += p.ItemGold()
	}
	return t
}

// Kills counts a team's kills.
func (d *AllGameData) TeamKills(team string) int {
	k := 0
	for _, p := range d.Team(team) {
		k += p.Scores.Kills
	}
	return k
}

// EnemyTeam returns the opposite team name.
func EnemyTeam(team string) string {
	if team == "ORDER" {
		return "CHAOS"
	}
	return "ORDER"
}

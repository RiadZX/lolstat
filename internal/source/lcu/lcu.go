// Package lcu talks to the League client's local API. The client writes its port
// and a password to a "lockfile" in the install folder while it is open.
// This API is not officially supported by Riot and may change with any patch,
// so every call here is read-only and failures are treated as "client closed".
package lcu

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
)

var ErrClientClosed = errors.New("league client not running")

type credentials struct {
	port     string
	password string
}

func readLockfile(path string) (credentials, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return credentials{}, ErrClientClosed
	}
	// Format: name:pid:port:password:protocol
	parts := strings.Split(strings.TrimSpace(string(b)), ":")
	if len(parts) < 5 {
		return credentials{}, fmt.Errorf("unexpected lockfile format")
	}
	return credentials{port: parts[2], password: parts[3]}, nil
}

type Client struct {
	lockfile string
	http     *http.Client

	mu    sync.Mutex
	creds *credentials
}

func New(lockfile string) *Client {
	tr := &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}} //nolint:gosec // localhost only
	return &Client{lockfile: lockfile, http: &http.Client{Transport: tr, Timeout: 5 * time.Second}}
}

func (c *Client) get(ctx context.Context, path string, out any) error {
	b, err := c.GetRaw(ctx, path)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, out)
}

// GetRaw fetches any client endpoint and returns the body untouched.
func (c *Client) GetRaw(ctx context.Context, path string) ([]byte, error) {
	c.mu.Lock()
	if c.creds == nil {
		cr, err := readLockfile(c.lockfile)
		if err != nil {
			c.mu.Unlock()
			return nil, err
		}
		c.creds = &cr
	}
	cr := *c.creds
	c.mu.Unlock()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://127.0.0.1:"+cr.port+path, nil)
	if err != nil {
		return nil, err
	}
	req.SetBasicAuth("riot", cr.password)
	req.Header.Set("Accept", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		// The client may have restarted on a new port: re-read the lockfile next time.
		c.mu.Lock()
		c.creds = nil
		c.mu.Unlock()
		return nil, ErrClientClosed
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: HTTP %d", path, resp.StatusCode)
	}
	return io.ReadAll(resp.Body)
}

// Do sends a request that changes something in the client (hover or lock a
// champion, save a rune page...) and returns the response body. body is sent
// as JSON when not nil.
func (c *Client) Do(ctx context.Context, method, path string, body any) ([]byte, error) {
	c.mu.Lock()
	if c.creds == nil {
		cr, err := readLockfile(c.lockfile)
		if err != nil {
			c.mu.Unlock()
			return nil, err
		}
		c.creds = &cr
	}
	cr := *c.creds
	c.mu.Unlock()
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, "https://127.0.0.1:"+cr.port+path, rd)
	if err != nil {
		return nil, err
	}
	req.SetBasicAuth("riot", cr.password)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		c.mu.Lock()
		c.creds = nil
		c.mu.Unlock()
		return nil, ErrClientClosed
	}
	defer resp.Body.Close()
	out, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode/100 != 2 {
		var e struct {
			Message string `json:"message"`
		}
		if json.Unmarshal(out, &e) == nil && e.Message != "" {
			return nil, fmt.Errorf("client: %s", e.Message)
		}
		return nil, fmt.Errorf("%s %s: HTTP %d", method, path, resp.StatusCode)
	}
	return out, nil
}

// Running reports whether the client's lockfile exists.
func (c *Client) Running() bool {
	_, err := os.Stat(c.lockfile)
	return err == nil
}

type Summoner struct {
	PUUID                       string `json:"puuid"`
	GameName                    string `json:"gameName"`
	TagLine                     string `json:"tagLine"`
	DisplayName                 string `json:"displayName"`
	SummonerLevel               int    `json:"summonerLevel"`
	ProfileIconID               int    `json:"profileIconId"`
	PercentCompleteForNextLevel int    `json:"percentCompleteForNextLevel"`
}

func (c *Client) CurrentSummoner(ctx context.Context) (Summoner, error) {
	var s Summoner
	err := c.get(ctx, "/lol-summoner/v1/current-summoner", &s)
	if s.GameName == "" {
		s.GameName = s.DisplayName
	}
	return s, err
}

// GameflowPhase is None, Lobby, Matchmaking, ReadyCheck, ChampSelect, InProgress,
// WaitingForStats, PreEndOfGame, EndOfGame and a few others.
func (c *Client) GameflowPhase(ctx context.Context) (string, error) {
	var p string
	err := c.get(ctx, "/lol-gameflow/v1/gameflow-phase", &p)
	return p, err
}

type RankedQueue struct {
	QueueType    string `json:"queueType"`
	Tier         string `json:"tier"`
	Division     string `json:"division"`
	LeaguePoints int    `json:"leaguePoints"`
	Wins         int    `json:"wins"`
	Losses       int    `json:"losses"`
}

func (c *Client) RankedStats(ctx context.Context) ([]RankedQueue, error) {
	var r struct {
		Queues []RankedQueue `json:"queues"`
	}
	err := c.get(ctx, "/lol-ranked/v1/current-ranked-stats", &r)
	return r.Queues, err
}

type MatchStats struct {
	Win                         bool `json:"win"`
	Kills                       int  `json:"kills"`
	Deaths                      int  `json:"deaths"`
	Assists                     int  `json:"assists"`
	TotalMinionsKilled          int  `json:"totalMinionsKilled"`
	NeutralMinionsKilled        int  `json:"neutralMinionsKilled"`
	GoldEarned                  int  `json:"goldEarned"`
	TotalDamageDealtToChampions int  `json:"totalDamageDealtToChampions"`
	TotalDamageTaken            int  `json:"totalDamageTaken"`
	VisionScore                 int  `json:"visionScore"`
	ChampLevel                  int  `json:"champLevel"`
	LargestMultiKill            int  `json:"largestMultiKill"`
	Item0                       int  `json:"item0"`
	Item1                       int  `json:"item1"`
	Item2                       int  `json:"item2"`
	Item3                       int  `json:"item3"`
	Item4                       int  `json:"item4"`
	Item5                       int  `json:"item5"`
	Item6                       int  `json:"item6"`
}

type MatchParticipant struct {
	ParticipantID int        `json:"participantId"`
	ChampionID    int        `json:"championId"`
	TeamID        int        `json:"teamId"`
	Spell1ID      int        `json:"spell1Id"`
	Spell2ID      int        `json:"spell2Id"`
	Stats         MatchStats `json:"stats"`
	Timeline      struct {
		Lane string `json:"lane"`
		Role string `json:"role"`
	} `json:"timeline"`
}

type MatchIdentity struct {
	ParticipantID int `json:"participantId"`
	Player        struct {
		PUUID        string `json:"puuid"`
		GameName     string `json:"gameName"`
		TagLine      string `json:"tagLine"`
		SummonerName string `json:"summonerName"`
	} `json:"player"`
}

type Match struct {
	GameID                int64              `json:"gameId"`
	GameCreation          int64              `json:"gameCreation"`
	GameDuration          int64              `json:"gameDuration"`
	QueueID               int                `json:"queueId"`
	GameMode              string             `json:"gameMode"`
	GameType              string             `json:"gameType"`
	Participants          []MatchParticipant `json:"participants"`
	ParticipantIdentities []MatchIdentity    `json:"participantIdentities"`
}

// MatchHistory returns the player's recent games, newest first, up to max.
func (c *Client) MatchHistory(ctx context.Context, max int) ([]Match, error) {
	var all []Match
	seen := map[int64]bool{}
	const page = 20
	for beg := 0; beg < max; beg += page {
		var r struct {
			Games struct {
				Games []Match `json:"games"`
			} `json:"games"`
		}
		path := fmt.Sprintf("/lol-match-history/v1/products/lol/current-summoner/matches?begIndex=%d&endIndex=%d", beg, beg+page)
		if err := c.get(ctx, path, &r); err != nil {
			if len(all) > 0 {
				return all, nil
			}
			return nil, err
		}
		added := 0
		for _, m := range r.Games.Games {
			if !seen[m.GameID] {
				seen[m.GameID] = true
				all = append(all, m)
				added++
			}
		}
		if added == 0 {
			break
		}
	}
	return all, nil
}

type NamedAsset struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

// ItemAsset is an entry of the client's items.json, with what is needed to
// tell finished items from components, consumables and trinkets.
type ItemAsset struct {
	ID         int      `json:"id"`
	Name       string   `json:"name"`
	PriceTotal int      `json:"priceTotal"`
	To         []int    `json:"to"`
	Categories []string `json:"categories"`
}

// Item classes, stored as the "item_class" names.
const (
	ItemFinal      = "final"
	ItemBoots      = "boots"
	ItemComponent  = "component" // builds into something else
	ItemStarter    = "starter"   // cheap end item: Doran's, Dark Seal...
	ItemConsumable = "consumable"
	ItemTrinket    = "trinket"
)

// Class sorts the item into one of the Item* classes.
func (a ItemAsset) Class() string {
	has := func(c string) bool {
		for _, x := range a.Categories {
			if strings.EqualFold(x, c) {
				return true
			}
		}
		return false
	}
	switch {
	case has("Trinket") || a.ID == 3340 || a.ID == 3363 || a.ID == 3364:
		return ItemTrinket
	case has("Consumable") || has("Vision") && a.PriceTotal <= 100:
		return ItemConsumable
	case len(a.To) > 0:
		return ItemComponent
	case has("Boots"):
		return ItemBoots
	case a.PriceTotal >= 1500:
		return ItemFinal
	}
	return ItemStarter
}

func (c *Client) Champions(ctx context.Context) ([]NamedAsset, error) {
	var out []NamedAsset
	err := c.get(ctx, "/lol-game-data/assets/v1/champion-summary.json", &out)
	return out, err
}

func (c *Client) Items(ctx context.Context) ([]NamedAsset, error) {
	var out []NamedAsset
	err := c.get(ctx, "/lol-game-data/assets/v1/items.json", &out)
	return out, err
}

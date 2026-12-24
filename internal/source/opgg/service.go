package opgg

import (
	"context"
	"errors"
	"sync"
	"time"
)

// Cache keeps answers between runs; the store implements it.
type Cache interface {
	CacheGet(key string) (string, time.Time, bool)
	CachePut(key, value string) error
	SaveRaw(source, key string, body []byte, at time.Time) (int64, bool, error)
}

// Service fetches champion pages through a cache: a page is fetched at most
// once per TTL, and an old page is still served when OP.GG can't be reached.
type Service struct {
	Client *Client
	Cache  Cache
	TTL    time.Duration

	mu       sync.Mutex
	inflight map[string]*call
}

type call struct {
	done chan struct{}
	text string
	at   time.Time
	err  error
}

// NewService returns a service on the public endpoint.
func NewService(cache Cache) *Service {
	return &Service{Client: New(), Cache: cache, TTL: 24 * time.Hour, inflight: map[string]*call{}}
}

// cached returns the answer stored under key when younger than the TTL,
// else fetches it (once, however many callers ask at the same time), keeps
// it, and falls back to an older answer when OP.GG can't be reached. ok
// tells whether a text parses; a text that doesn't is never kept.
func (s *Service) cached(ctx context.Context, key, source string, fetch func(context.Context) (string, error), ok func(string) bool) (string, time.Time, error) {
	if text, at, hit := s.Cache.CacheGet(key); hit && time.Since(at) < s.TTL && ok(text) {
		return text, at, nil
	}
	s.mu.Lock()
	if c, busy := s.inflight[key]; busy {
		s.mu.Unlock()
		select {
		case <-c.done:
			return c.text, c.at, c.err
		case <-ctx.Done():
			return "", time.Time{}, ctx.Err()
		}
	}
	c := &call{done: make(chan struct{})}
	s.inflight[key] = c
	s.mu.Unlock()
	defer func() {
		close(c.done)
		s.mu.Lock()
		delete(s.inflight, key)
		s.mu.Unlock()
	}()

	text, err := fetch(ctx)
	if err == nil && ok(text) {
		now := time.Now()
		_ = s.Cache.CachePut(key, text)
		if source != "" { // a history copy; matchup guides are too big to keep each version
			_, _, _ = s.Cache.SaveRaw(source, key, []byte(text), now)
		}
		c.text, c.at = text, now
		return text, now, nil
	}
	if err == nil {
		err = ErrNotFound
	}
	// offline or failing: an old answer beats none
	if old, at, hit := s.Cache.CacheGet(key); hit && ok(old) {
		c.text, c.at = old, at
		return old, at, nil
	}
	c.err = err
	return "", time.Time{}, err
}

// Champion returns OP.GG's page for a champion in a position (lolstat form:
// TOP, JUNGLE, MIDDLE, BOTTOM, UTILITY) at a rank tier, and when it was
// fetched.
func (s *Service) Champion(ctx context.Context, champion, position, tier string) (Analysis, time.Time, error) {
	pos := Positions[position]
	if pos == "" {
		return Analysis{}, time.Time{}, errors.New("opgg: no position")
	}
	key := "opgg:champ:" + ChampionKey(champion) + ":" + pos + ":" + tier
	var a Analysis
	parse := func(text string) bool {
		var err error
		a, err = ParseAnalysis(text)
		return err == nil
	}
	fetch := func(ctx context.Context) (string, error) { return s.Client.ChampionAnalysis(ctx, champion, pos, tier) }
	text, at, err := s.cached(ctx, key, "opgg.champion", fetch, parse)
	if err != nil {
		return Analysis{}, time.Time{}, err
	}
	if !parse(text) {
		return Analysis{}, time.Time{}, ErrNotFound
	}
	a.Champion, a.Position, a.Tier = champion, pos, tier
	return a, at, nil
}

// LaneMeta returns OP.GG's tier list for every lane and when it was fetched.
func (s *Service) LaneMeta(ctx context.Context) (LaneMeta, time.Time, error) {
	parse := func(text string) bool {
		m, err := ParseLaneMeta(text)
		return err == nil && len(m) > 0
	}
	text, at, err := s.cached(ctx, "opgg:lanemeta", "opgg.lanemeta", s.Client.LaneMetaText, parse)
	if err != nil {
		return nil, time.Time{}, err
	}
	m, err := ParseLaneMeta(text)
	return m, at, err
}

// Matchup returns OP.GG's guide for champion against opponent in a
// position (lolstat form). Its Lane list is the champion's record against
// every lane opponent; with the champion as its own opponent only that list
// comes back, which is how the full counter list is read.
func (s *Service) Matchup(ctx context.Context, champion, opponent, position string) (Matchup, time.Time, error) {
	pos := Positions[position]
	if pos == "" {
		return Matchup{}, time.Time{}, errors.New("opgg: no position")
	}
	key := "opgg:matchup:" + ChampionKey(champion) + ":" + ChampionKey(opponent) + ":" + pos
	parse := func(text string) bool {
		m, err := ParseMatchup(text)
		return err == nil && len(m.Lane) > 0
	}
	fetch := func(ctx context.Context) (string, error) { return s.Client.MatchupText(ctx, champion, opponent, pos) }
	text, at, err := s.cached(ctx, key, "", fetch, parse)
	if err != nil {
		return Matchup{}, time.Time{}, err
	}
	m, err := ParseMatchup(text)
	return m, at, err
}

// TierFor turns the user's rank tier into OP.GG's rank filter: their own
// tier, master and above together, "all" when unranked.
func TierFor(tier string) string {
	switch tier {
	case "IRON", "BRONZE", "SILVER", "GOLD", "PLATINUM", "EMERALD", "DIAMOND":
		return lower(tier)
	case "MASTER", "GRANDMASTER", "CHALLENGER":
		return "master_plus"
	}
	return "all"
}

func lower(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + 32
		}
	}
	return string(b)
}

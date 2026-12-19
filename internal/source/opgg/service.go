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
	a    Analysis
	at   time.Time
	err  error
}

// NewService returns a service on the public endpoint.
func NewService(cache Cache) *Service {
	return &Service{Client: New(), Cache: cache, TTL: 12 * time.Hour, inflight: map[string]*call{}}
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
	if text, at, ok := s.Cache.CacheGet(key); ok && time.Since(at) < s.TTL {
		if a, err := ParseAnalysis(text); err == nil {
			a.Champion, a.Position, a.Tier = champion, pos, tier
			return a, at, nil
		}
	}
	// one fetch per key at a time, however many pages ask
	s.mu.Lock()
	if c, ok := s.inflight[key]; ok {
		s.mu.Unlock()
		select {
		case <-c.done:
			return c.a, c.at, c.err
		case <-ctx.Done():
			return Analysis{}, time.Time{}, ctx.Err()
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

	text, err := s.Client.ChampionAnalysis(ctx, champion, pos, tier)
	if err == nil {
		var a Analysis
		if a, err = ParseAnalysis(text); err == nil {
			now := time.Now()
			_ = s.Cache.CachePut(key, text)
			_, _, _ = s.Cache.SaveRaw("opgg.champion", key, []byte(text), now)
			a.Champion, a.Position, a.Tier = champion, pos, tier
			c.a, c.at = a, now
			return a, now, nil
		}
	}
	c.err = err
	// offline or failing: an old page beats none
	if text, at, ok := s.Cache.CacheGet(key); ok {
		if a, perr := ParseAnalysis(text); perr == nil {
			a.Champion, a.Position, a.Tier = champion, pos, tier
			c.a, c.at, c.err = a, at, nil
			return a, at, nil
		}
	}
	return Analysis{}, time.Time{}, err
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

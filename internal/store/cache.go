package store

import (
	"encoding/json"
	"time"
)

// A small key/value cache on the kv table, for answers from online sources
// that are worth keeping between runs (and usable when offline).

// CacheGet returns a cached value and when it was stored, however old.
func (s *Store) CacheGet(key string) (string, time.Time, bool) {
	var raw string
	if s.db.QueryRow(`SELECT v FROM kv WHERE k = ?`, "cache:"+key).Scan(&raw) != nil {
		return "", time.Time{}, false
	}
	var c struct {
		At int64  `json:"at"`
		V  string `json:"v"`
	}
	if json.Unmarshal([]byte(raw), &c) != nil {
		return "", time.Time{}, false
	}
	return c.V, time.Unix(c.At, 0), true
}

// CachePut stores a value under key, stamped now.
func (s *Store) CachePut(key, value string) error {
	b, _ := json.Marshal(map[string]any{"at": time.Now().Unix(), "v": value})
	_, err := s.db.Exec(`INSERT OR REPLACE INTO kv(k, v) VALUES(?, ?)`, "cache:"+key, string(b))
	return err
}

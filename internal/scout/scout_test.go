package scout

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

type fake map[string]string

func (f fake) GetRaw(_ context.Context, path string) ([]byte, error) {
	for prefix, body := range f {
		if strings.HasPrefix(path, prefix) {
			return []byte(body), nil
		}
	}
	return nil, fmt.Errorf("%s: HTTP 404", path)
}

func TestLookup(t *testing.T) {
	g := fake{
		"/lol-summoner/v1/alias/lookup": `{"puuid":"p1","gameName":"Foe","tagLine":"EUW"}`,
		"/lol-ranked/v1/ranked-stats/p1": `{"queues":[{"queueType":"RANKED_SOLO_5x5","tier":"GOLD","division":"II","leaguePoints":45,"wins":30,"losses":25},
			{"queueType":"RANKED_FLEX_SR","tier":"NONE","division":"NA"}]}`,
		"/lol-match-history/v1/products/lol/p1/matches": `{"games":{"games":[
			{"gameId":1,"gameCreation":1000,"gameDuration":1800,"queueId":420,"participants":[{"participantId":1,"championId":24,"stats":{"win":true,"kills":5,"deaths":2,"assists":3}}],"participantIdentities":[{"participantId":1,"player":{"puuid":"p1"}}]},
			{"gameId":2,"gameCreation":3000,"gameDuration":1700,"queueId":420,"participants":[{"participantId":1,"championId":24,"stats":{"win":true}}],"participantIdentities":[{"participantId":1,"player":{"puuid":"p1"}}]},
			{"gameId":3,"gameCreation":2000,"gameDuration":200,"queueId":420,"participants":[{"participantId":1,"championId":24,"stats":{"win":false,"gameEndedInEarlySurrender":true}}],"participantIdentities":[{"participantId":1,"player":{"puuid":"p1"}}]},
			{"gameId":4,"gameCreation":500,"gameDuration":1500,"queueId":440,"participants":[{"participantId":1,"championId":122,"stats":{"win":false}}],"participantIdentities":[{"participantId":1,"player":{"puuid":"p1"}}]}]}}`,
	}
	var kinds []string
	p := Lookup(context.Background(), g, "Foe#EUW", 20, func(kind, key string, raw []byte) { kinds = append(kinds, kind) })
	if p.Err != "" || p.PUUID != "p1" {
		t.Fatalf("lookup: %+v", p)
	}
	if r, ok := p.Rank("RANKED_SOLO_5x5"); !ok || r.Tier != "GOLD" || r.LP != 45 {
		t.Fatalf("solo rank: %+v %v", r, ok)
	}
	if _, ok := p.Rank("RANKED_FLEX_SR"); ok {
		t.Fatal("unranked flex reported as ranked")
	}
	if len(p.Games) != 4 || p.Games[0].GameID != 2 {
		t.Fatalf("games not newest first: %+v", p.Games)
	}
	if w, n := p.Record(24); w != 2 || n != 2 { // the remake is left out
		t.Fatalf("Jax record %d/%d", w, n)
	}
	if w, n := p.Record(0); w != 2 || n != 3 {
		t.Fatalf("overall record %d/%d", w, n)
	}
	if s := p.Streak(); s != 2 {
		t.Fatalf("streak %d", s)
	}
	if strings.Join(kinds, ",") != "summoner,ranked,history" {
		t.Fatalf("raw kept: %v", kinds)
	}
}

func TestLookupNotFound(t *testing.T) {
	p := Lookup(context.Background(), fake{}, "Ghost#1", 20, func(string, string, []byte) {})
	if p.Err == "" {
		t.Fatal("want an error")
	}
	if p := Lookup(context.Background(), fake{}, "noTag", 20, func(string, string, []byte) {}); p.Err == "" {
		t.Fatal("want an error for a missing tag")
	}
}

package opgg

import (
	"context"
	"strings"
	"unicode"
)

// Build is one item set (core items, boots, starter...) and how it does.
type Build struct {
	IDs      []int
	Names    []string
	Games    int
	Wins     int
	PickRate float64
}

// WinRate is wins over games.
func (b Build) WinRate() float64 {
	if b.Games == 0 {
		return 0
	}
	return float64(b.Wins) / float64(b.Games)
}

// Runes is the most played rune page.
type Runes struct {
	PrimaryID, SecondaryID int   // rune tree ids
	PerkIDs                []int // keystone, 3 primary, 2 secondary, 3 shards: what a rune page needs
	Primary, Secondary     string
	PrimaryRunes           []string // keystone first
	SecondaryRunes         []string
	Shards                 []string
	Games, Wins            int
	PickRate               float64
}

// Skills is the most played skill order.
type Skills struct {
	Order       []string // "Q", "E", "W", ... one per level
	Games, Wins int
	PickRate    float64
}

// Counter is the champion's record against one opponent.
type Counter struct {
	ChampionID int
	Name       string
	Games      int
	MyWinRate  float64 // the analysed champion's win rate in this matchup
}

// Analysis is OP.GG's page for a champion in a position.
type Analysis struct {
	Champion string
	Position string // top, jungle, mid, adc, support
	Tier     string // rank filter used
	Games    int
	WinRate  float64
	PickRate float64
	BanRate  float64
	KDA      float64
	OPTier   int // 1 = OP .. 5 = weak
	Rank     int // rank among the position's champions

	Starter, Core, Boots Build
	Spells               Build
	Fourth, Fifth, Sixth []Build // options for later items
	Runes                Runes
	Skills               Skills
	Beats                []Counter // champions it does well against
	BeatenBy             []Counter // champions that counter it
}

// Positions maps lolstat's positions to OP.GG's.
var Positions = map[string]string{"TOP": "top", "JUNGLE": "jungle", "MIDDLE": "mid", "BOTTOM": "adc", "UTILITY": "support"}

// ChampionKey turns a champion name into the form OP.GG's tools take.
func ChampionKey(name string) string {
	switch name {
	case "Wukong":
		return "MONKEYKING"
	case "Nunu & Willump":
		return "NUNU"
	case "Renata Glasc":
		return "RENATA"
	}
	var b strings.Builder
	for _, r := range name {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(unicode.ToUpper(r))
		}
	}
	return b.String()
}

var analysisFields = []string{
	"data.summary.average_stats.{ban_rate,kda,pick_rate,play,rank,tier,win_rate}",
	"data.starter_items.{ids[],ids_names[],pick_rate,play,win}",
	"data.core_items.{ids[],ids_names[],pick_rate,play,win}",
	"data.boots.{ids[],ids_names[],pick_rate,play,win}",
	"data.fourth_items[].{ids[],ids_names[],pick_rate,play,win}",
	"data.fifth_items[].{ids[],ids_names[],pick_rate,play,win}",
	"data.sixth_items[].{ids[],ids_names[],pick_rate,play,win}",
	"data.summoner_spells.{ids[],ids_names[],pick_rate,play,win}",
	"data.runes.{primary_page_id,primary_page_name,primary_rune_ids[],primary_rune_names[],secondary_page_id,secondary_page_name,secondary_rune_ids[],secondary_rune_names[],stat_mod_ids[],stat_mod_names[],pick_rate,play,win}",
	"data.skills.{order[],pick_rate,play,win}",
	"data.strong_counters[].{champion_id,champion_name,my_win_rate,play}",
	"data.weak_counters[].{champion_id,champion_name,my_win_rate,play}",
}

// AnalysisArgs are the tool arguments for a champion page; they are also the
// cache key.
func AnalysisArgs(champion, position, tier string) map[string]any {
	a := map[string]any{"game_mode": "ranked", "champion": ChampionKey(champion), "position": position,
		"desired_output_fields": analysisFields}
	if tier != "" {
		a["tier"] = tier
	}
	return a
}

// ChampionAnalysis fetches a champion page. tier is OP.GG's rank filter
// ("bronze", "emerald_plus", "all"...); empty means OP.GG's default.
func (c *Client) ChampionAnalysis(ctx context.Context, champion, position, tier string) (string, error) {
	return c.Call(ctx, "lol_get_champion_analysis", AnalysisArgs(champion, position, tier))
}

// ParseAnalysis reads a champion page answer.
func ParseAnalysis(text string) (Analysis, error) {
	v, err := Parse(text)
	if err != nil {
		return Analysis{}, err
	}
	d := get(v, "data")
	if d == nil {
		return Analysis{}, ErrNotFound
	}
	st := get(d, "summary", "average_stats")
	a := Analysis{Games: int(num(get(st, "play"))), WinRate: num(get(st, "win_rate")), PickRate: num(get(st, "pick_rate")),
		BanRate: num(get(st, "ban_rate")), KDA: num(get(st, "kda")), OPTier: int(num(get(st, "tier"))), Rank: int(num(get(st, "rank")))}
	build := func(x any) Build {
		return Build{IDs: ints(get(x, "ids")), Names: strs(get(x, "ids_names")), Games: int(num(get(x, "play"))),
			Wins: int(num(get(x, "win"))), PickRate: num(get(x, "pick_rate"))}
	}
	builds := func(x any) []Build {
		var out []Build
		for _, b := range list(x) {
			out = append(out, build(b))
		}
		return out
	}
	a.Starter, a.Core, a.Boots, a.Spells = build(get(d, "starter_items")), build(get(d, "core_items")), build(get(d, "boots")), build(get(d, "summoner_spells"))
	a.Fourth, a.Fifth, a.Sixth = builds(get(d, "fourth_items")), builds(get(d, "fifth_items")), builds(get(d, "sixth_items"))
	r := get(d, "runes")
	a.Runes = Runes{Primary: str(get(r, "primary_page_name")), Secondary: str(get(r, "secondary_page_name")),
		PrimaryRunes: strs(get(r, "primary_rune_names")), SecondaryRunes: strs(get(r, "secondary_rune_names")), Shards: strs(get(r, "stat_mod_names")),
		Games: int(num(get(r, "play"))), Wins: int(num(get(r, "win"))), PickRate: num(get(r, "pick_rate")),
		PrimaryID: int(num(get(r, "primary_page_id"))), SecondaryID: int(num(get(r, "secondary_page_id")))}
	a.Runes.PerkIDs = append(append(append(a.Runes.PerkIDs, ints(get(r, "primary_rune_ids"))...), ints(get(r, "secondary_rune_ids"))...), ints(get(r, "stat_mod_ids"))...)
	s := get(d, "skills")
	a.Skills = Skills{Order: strs(get(s, "order")), Games: int(num(get(s, "play"))), Wins: int(num(get(s, "win"))), PickRate: num(get(s, "pick_rate"))}
	counters := func(x any) []Counter {
		var out []Counter
		for _, c := range list(x) {
			out = append(out, Counter{ChampionID: int(num(get(c, "champion_id"))), Name: str(get(c, "champion_name")),
				Games: int(num(get(c, "play"))), MyWinRate: num(get(c, "my_win_rate"))})
		}
		return out
	}
	a.Beats, a.BeatenBy = counters(get(d, "strong_counters")), counters(get(d, "weak_counters"))
	if a.Games == 0 && len(a.Core.Names) == 0 {
		return a, ErrNotFound
	}
	return a, nil
}

// SkillMaxOrder sums up a skill order as the order skills are maxed, as
// "Q > E > W", from the level-by-level order.
func SkillMaxOrder(order []string) string {
	count := map[string]int{}
	var done []string
	for _, s := range order {
		if s == "R" {
			continue
		}
		count[s]++
		if count[s] == 5 {
			done = append(done, s)
		}
	}
	for _, s := range []string{"Q", "W", "E"} {
		if count[s] < 5 && count[s] > 0 {
			done = append(done, s)
		}
	}
	return strings.Join(done, " > ")
}

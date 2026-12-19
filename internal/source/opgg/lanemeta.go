package opgg

import "context"

// LaneChamp is one row of OP.GG's tier list: a champion in a lane.
type LaneChamp struct {
	Name     string
	Position string // top, jungle, mid, adc, support
	Games    int
	WinRate  float64
	PickRate float64
	BanRate  float64
	RoleRate float64 // share of the champion's games played in this lane
	KDA      float64
	Tier     int // 1 OP … 5 weak
	Rank     int // place in the lane's list, 1 = best
	RankPrev int // place before the last update
	RIP      bool
}

// LaneMeta is the tier list by OP.GG lane name, best first.
type LaneMeta map[string][]LaneChamp

// LaneNames are OP.GG's lanes in map order.
var LaneNames = []string{"top", "jungle", "mid", "adc", "support"}

var laneFields = []string{"ban_rate", "champion", "is_rip", "kda", "pick_rate", "play", "rank", "rank_prev", "role_rate", "tier", "win_rate"}

// LaneMetaArgs asks for every lane with the fields lolstat reads.
func LaneMetaArgs() map[string]any {
	var f []string
	for _, p := range LaneNames {
		for _, k := range laneFields {
			f = append(f, "data.positions."+p+"[]."+k)
		}
	}
	return map[string]any{"position": "all", "desired_output_fields": f, "lang": "en_US"}
}

// LaneMetaText fetches the tier list as OP.GG sends it.
func (c *Client) LaneMetaText(ctx context.Context) (string, error) {
	return c.Call(ctx, "lol_list_lane_meta_champions", LaneMetaArgs())
}

// ParseLaneMeta reads the tier list.
func ParseLaneMeta(text string) (LaneMeta, error) {
	v, err := Parse(text)
	if err != nil {
		return nil, err
	}
	ps := get(v, "data", "positions")
	if ps == nil {
		return nil, ErrNotFound
	}
	out := LaneMeta{}
	for _, lane := range LaneNames {
		for _, r := range list(get(ps, lane)) {
			rip, _ := get(r, "is_rip").(bool)
			out[lane] = append(out[lane], LaneChamp{
				Name: str(get(r, "champion")), Position: lane, Games: int(num(get(r, "play"))),
				WinRate: num(get(r, "win_rate")), PickRate: num(get(r, "pick_rate")), BanRate: num(get(r, "ban_rate")),
				RoleRate: num(get(r, "role_rate")), KDA: num(get(r, "kda")), Tier: int(num(get(r, "tier"))),
				Rank: int(num(get(r, "rank"))), RankPrev: int(num(get(r, "rank_prev"))), RIP: rip,
			})
		}
	}
	return out, nil
}

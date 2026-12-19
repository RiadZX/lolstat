// Package control changes things in the League client during champion
// select: hover, lock in or ban a champion, set summoner spells, and save a
// rune page. Everything here only runs on an explicit key press.
package control

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/RiadZX/lolstat/internal/model"
)

// Client is the League client's local API: lcu.Client and the demo sim.
type Client interface {
	GetRaw(ctx context.Context, path string) ([]byte, error)
	Do(ctx context.Context, method, path string, body any) ([]byte, error)
}

// MyAction is the user's ban or pick whose turn it is now, or, outside their
// turn, their next pick that isn't done yet (picks can be hovered early).
func MyAction(cs *model.ChampSelect) (a model.ChampSelectAction, now bool, ok bool) {
	for _, x := range cs.Actions {
		if x.ActorCell == cs.MyCell && x.InProgress && !x.Completed && (x.Type == "pick" || x.Type == "ban") {
			return x, true, true
		}
	}
	for _, x := range cs.Actions {
		if x.ActorCell == cs.MyCell && !x.Completed && x.Type == "pick" {
			return x, false, true
		}
	}
	return model.ChampSelectAction{}, false, false
}

// Hover shows a champion as the user's choice for the action without
// locking it in.
func Hover(ctx context.Context, c Client, actionID, champion int) error {
	_, err := c.Do(ctx, "PATCH", fmt.Sprintf("/lol-champ-select/v1/session/actions/%d", actionID), map[string]any{"championId": champion})
	return err
}

// Lock locks the champion in (or bans it, for a ban action).
func Lock(ctx context.Context, c Client, actionID, champion int) error {
	if err := Hover(ctx, c, actionID, champion); err != nil {
		return err
	}
	_, err := c.Do(ctx, "POST", fmt.Sprintf("/lol-champ-select/v1/session/actions/%d/complete", actionID), nil)
	return err
}

// Pickable returns the champions the user may pick (owned or free), or for
// bans every bannable champion.
func Pickable(ctx context.Context, c Client, ban bool) (map[int]bool, error) {
	path := "/lol-champ-select/v1/pickable-champion-ids"
	if ban {
		path = "/lol-champ-select/v1/bannable-champion-ids"
	}
	raw, err := c.GetRaw(ctx, path)
	if err != nil {
		return nil, err
	}
	var ids []int
	if err := json.Unmarshal(raw, &ids); err != nil {
		return nil, err
	}
	out := map[int]bool{}
	for _, id := range ids {
		out[id] = true
	}
	return out, nil
}

// Flash is the summoner spell kept on the key the user already has it on.
const Flash = 4

// SetSpells sets the summoner spells. Flash stays on the key it is on now
// (players are particular about D or F), the other spell takes the other key.
func SetSpells(ctx context.Context, c Client, cs *model.ChampSelect, s1, s2 int) (int, int, error) {
	if me, ok := cs.Me(); ok {
		has := func(x int) bool { return s1 == x || s2 == x }
		other := s1
		if other == Flash {
			other = s2
		}
		switch {
		case has(Flash) && me.Spell1 == Flash:
			s1, s2 = Flash, other
		case has(Flash) && me.Spell2 == Flash:
			s1, s2 = other, Flash
		}
	}
	_, err := c.Do(ctx, "PATCH", "/lol-champ-select/v1/session/my-selection", map[string]any{"spell1Id": s1, "spell2Id": s2})
	return s1, s2, err
}

// RunePage is a full page: trees and the nine selected perks.
type RunePage struct {
	Name        string
	PrimaryID   int
	SecondaryID int
	PerkIDs     []int
}

// PagePrefix marks the rune pages lolstat made: only those are ever
// replaced or deleted.
const PagePrefix = "lolstat"

// ErrNoFreePage means every rune page slot holds one of the user's own pages.
var ErrNoFreePage = errors.New("no free rune page: delete one in the client, or rename one to start with \"lolstat\" so it can be reused")

// SaveRunes saves the page and makes it the current one. It replaces a page
// lolstat made before; it never touches the user's own pages. With no free
// slot it fails with ErrNoFreePage.
func SaveRunes(ctx context.Context, c Client, page RunePage) error {
	if page.PrimaryID == 0 || page.SecondaryID == 0 || len(page.PerkIDs) != 9 {
		return errors.New("incomplete rune page")
	}
	raw, err := c.GetRaw(ctx, "/lol-perks/v1/pages")
	if err != nil {
		return err
	}
	var pages []struct {
		ID          int    `json:"id"`
		Name        string `json:"name"`
		IsEditable  bool   `json:"isEditable"`
		IsDeletable bool   `json:"isDeletable"`
	}
	if err := json.Unmarshal(raw, &pages); err != nil {
		return err
	}
	body := map[string]any{"name": page.Name, "primaryStyleId": page.PrimaryID, "subStyleId": page.SecondaryID,
		"selectedPerkIds": page.PerkIDs, "current": true}
	// reuse lolstat's own page when there is one
	for _, pg := range pages {
		if pg.IsEditable && strings.HasPrefix(strings.ToLower(pg.Name), PagePrefix) {
			if _, err := c.Do(ctx, "DELETE", fmt.Sprintf("/lol-perks/v1/pages/%d", pg.ID), nil); err != nil {
				return err
			}
			_, err := c.Do(ctx, "POST", "/lol-perks/v1/pages", body)
			return err
		}
	}
	// otherwise a free slot
	editable := 0
	for _, pg := range pages {
		if pg.IsEditable {
			editable++
		}
	}
	owned := -1
	if raw, err := c.GetRaw(ctx, "/lol-perks/v1/inventory"); err == nil {
		var inv struct {
			OwnedPageCount int `json:"ownedPageCount"`
		}
		if json.Unmarshal(raw, &inv) == nil {
			owned = inv.OwnedPageCount
		}
	}
	if owned >= 0 && editable >= owned {
		return ErrNoFreePage
	}
	if _, err := c.Do(ctx, "POST", "/lol-perks/v1/pages", body); err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "max") || strings.Contains(err.Error(), "HTTP 400") {
			return ErrNoFreePage
		}
		return err
	}
	return nil
}

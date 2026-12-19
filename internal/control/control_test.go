package control

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/RiadZX/lolstat/internal/model"
)

type fake struct {
	get   map[string]string
	calls []string
	fail  map[string]error
}

func (f *fake) GetRaw(_ context.Context, path string) ([]byte, error) {
	if b, ok := f.get[path]; ok {
		return []byte(b), nil
	}
	return nil, fmt.Errorf("%s: HTTP 404", path)
}

func (f *fake) Do(_ context.Context, method, path string, body any) ([]byte, error) {
	b, _ := json.Marshal(body)
	f.calls = append(f.calls, method+" "+path+" "+string(b))
	if err := f.fail[method+" "+path]; err != nil {
		return nil, err
	}
	return nil, nil
}

func TestMyAction(t *testing.T) {
	cs := &model.ChampSelect{MyCell: 3, Actions: []model.ChampSelectAction{
		{ActionID: 1, ActorCell: 3, Type: "ban", Completed: true},
		{ActionID: 7, ActorCell: 2, Type: "pick", InProgress: true},
		{ActionID: 9, ActorCell: 3, Type: "pick"},
	}}
	a, now, ok := MyAction(cs)
	if !ok || now || a.ActionID != 9 {
		t.Fatalf("before my turn: %+v %v %v", a, now, ok)
	}
	cs.Actions[2].InProgress = true
	if a, now, _ := MyAction(cs); !now || a.ActionID != 9 {
		t.Fatal("my turn not seen")
	}
}

func TestLockHoversThenCompletes(t *testing.T) {
	f := &fake{}
	if err := Lock(context.Background(), f, 9, 887); err != nil {
		t.Fatal(err)
	}
	want := []string{`PATCH /lol-champ-select/v1/session/actions/9 {"championId":887}`, `POST /lol-champ-select/v1/session/actions/9/complete null`}
	if strings.Join(f.calls, "|") != strings.Join(want, "|") {
		t.Fatalf("calls %v", f.calls)
	}
}

func TestSetSpellsKeepsFlashKey(t *testing.T) {
	cs := &model.ChampSelect{MyCell: 0, Members: []model.ChampSelectMember{{CellID: 0, Team: 1, Spell1: 4, Spell2: 7}}}
	f := &fake{}
	s1, s2, err := SetSpells(context.Background(), f, cs, 14, 4) // OP.GG lists Ignite, Flash
	if err != nil || s1 != 4 || s2 != 14 {
		t.Fatalf("flash moved: %d %d %v", s1, s2, err)
	}
	cs.Members[0].Spell1, cs.Members[0].Spell2 = 12, 4
	if s1, s2, _ := SetSpells(context.Background(), f, cs, 4, 14); s1 != 14 || s2 != 4 {
		t.Fatalf("flash on F moved: %d %d", s1, s2)
	}
}

var page = RunePage{Name: "lolstat Gwen TOP", PrimaryID: 8000, SecondaryID: 8400, PerkIDs: []int{8010, 8009, 9104, 8299, 8473, 8444, 5008, 5008, 5001}}

func TestSaveRunesReplacesOnlyOwnPage(t *testing.T) {
	f := &fake{get: map[string]string{"/lol-perks/v1/pages": `[{"id":1,"name":"My page","isEditable":true},{"id":2,"name":"lolstat Ahri MID","isEditable":true},{"id":50,"name":"Recommended","isEditable":false}]`}}
	if err := SaveRunes(context.Background(), f, page); err != nil {
		t.Fatal(err)
	}
	if len(f.calls) != 2 || !strings.HasPrefix(f.calls[0], "DELETE /lol-perks/v1/pages/2 ") || !strings.HasPrefix(f.calls[1], "POST /lol-perks/v1/pages ") {
		t.Fatalf("calls %v", f.calls)
	}
	for _, c := range f.calls {
		if strings.Contains(c, "/pages/1 ") {
			t.Fatal("touched the user's own page")
		}
	}
}

func TestSaveRunesNoFreeSlot(t *testing.T) {
	f := &fake{get: map[string]string{
		"/lol-perks/v1/pages":     `[{"id":1,"name":"A","isEditable":true},{"id":3,"name":"B","isEditable":true}]`,
		"/lol-perks/v1/inventory": `{"ownedPageCount":2}`}}
	if err := SaveRunes(context.Background(), f, page); err != ErrNoFreePage {
		t.Fatalf("want ErrNoFreePage, got %v", err)
	}
	if len(f.calls) != 0 {
		t.Fatalf("changed something: %v", f.calls)
	}
	f.get["/lol-perks/v1/inventory"] = `{"ownedPageCount":3}`
	if err := SaveRunes(context.Background(), f, page); err != nil || len(f.calls) != 1 {
		t.Fatalf("free slot not used: %v %v", err, f.calls)
	}
}

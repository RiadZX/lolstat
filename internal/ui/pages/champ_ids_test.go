package pages

import "testing"

// The client names mode-only copies of champions too (60017 Teemo): name
// lookups must always give the real champion.
func TestChampIDsPreferRealChampion(t *testing.T) {
	ctx := &Context{ChampNames: map[int]string{17: "Teemo", 60017: "Teemo", 62: "Wukong", 60062: "Wukong", 20: "Nunu & Willump"}}
	for i := 0; i < 50; i++ { // map order is random: ask many times
		if id := champID(ctx, "Teemo"); id != 17 {
			t.Fatalf("champID(Teemo) = %d", id)
		}
		if id := champIDByName(ctx, "MonkeyKing"); id != 62 {
			t.Fatalf("champIDByName(MonkeyKing) = %d", id)
		}
		if id := champIDByName(ctx, "Nunu"); id != 20 {
			t.Fatalf("champIDByName(Nunu) = %d", id)
		}
	}
}

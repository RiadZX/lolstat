package ingest

import (
	"testing"
	"time"

	"github.com/RiadZX/lolstat/internal/model"
)

func part(pid, team, s1, s2, cs, jcs int, lane, role string, items ...int) model.Participant {
	return model.Participant{ParticipantID: pid, TeamID: team, Spell1: s1, Spell2: s2, Lane: lane, Role: role, Items: items,
		Stats: model.ParticipantStats{CSMinions: cs, CSJungle: jcs}}
}

// A real ranked game: the client called the enemy top laner Jax a second
// jungler. Participant order is the assigned position in ranked queues.
func TestPositionsFromOrderInRankedQueues(t *testing.T) {
	m := model.Match{QueueID: 440, MapID: 11, Duration: 27 * time.Minute, Participants: []model.Participant{
		part(1, 100, 4, 14, 119, 0, "TOP", "SOLO"), part(2, 100, 11, 4, 80, 151, "JUNGLE", "NONE"),
		part(3, 100, 4, 14, 135, 0, "MIDDLE", "SOLO"), part(4, 100, 4, 12, 124, 5, "BOTTOM", "CARRY"),
		part(5, 100, 4, 14, 26, 0, "BOTTOM", "SUPPORT", 3877),
		part(6, 200, 14, 4, 111, 0, "JUNGLE", "NONE"), part(7, 200, 4, 11, 19, 167, "JUNGLE", "NONE"),
		part(8, 200, 14, 4, 93, 4, "MIDDLE", "SOLO"), part(9, 200, 4, 21, 179, 4, "BOTTOM", "CARRY"),
		part(10, 200, 4, 7, 45, 0, "BOTTOM", "SUPPORT"),
	}}
	InferPositions(&m)
	want := []string{"TOP", "JUNGLE", "MIDDLE", "BOTTOM", "UTILITY", "TOP", "JUNGLE", "MIDDLE", "BOTTOM", "UTILITY"}
	for i, p := range m.Participants {
		if p.Position != want[i] {
			t.Errorf("participant %d: %q, want %q", p.ParticipantID, p.Position, want[i])
		}
	}
}

// Blind pick lists players in pick order, so positions come from evidence.
func TestPositionsFromEvidenceInBlindPick(t *testing.T) {
	m := model.Match{QueueID: 430, MapID: 11, Duration: 30 * time.Minute, Participants: []model.Participant{
		part(1, 100, 4, 7, 230, 4, "BOTTOM", "CARRY"),        // ADC picked first
		part(2, 100, 4, 3, 30, 0, "BOTTOM", "SUPPORT", 3865), // support
		part(3, 100, 4, 12, 200, 2, "JUNGLE", "NONE"),        // top laner the client called a jungler
		part(4, 100, 11, 4, 40, 160, "JUNGLE", "NONE"),       // the real jungler
		part(5, 100, 4, 14, 210, 8, "MIDDLE", "SOLO"),
	}}
	InferPositions(&m)
	want := []string{"BOTTOM", "UTILITY", "TOP", "JUNGLE", "MIDDLE"}
	for i, p := range m.Participants {
		if p.Position != want[i] {
			t.Errorf("participant %d: %q, want %q", p.ParticipantID, p.Position, want[i])
		}
	}
}

func TestNoPositionsOnARAM(t *testing.T) {
	m := model.Match{QueueID: 450, MapID: 12, Participants: []model.Participant{part(1, 100, 4, 32, 50, 0, "MIDDLE", "DUO")}}
	InferPositions(&m)
	if m.Participants[0].Position != "" {
		t.Fatal("ARAM got a position")
	}
}

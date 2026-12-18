package netlog

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

const sample = `game.time,network.adapter,network.packets_lost,network.reconnects,network.rtt_average,network.rtt_jitter,network.soft_reconnects,network.disconnects,
0.01,Ethernet,1,0,0.0108,0.0005,0,0,
10.0,Ethernet,0,0,0.0104,0.0004,0,0,
20.0,Ethernet,0,0,1.3662,0.0322,0,0,
30.0,Ethernet,2,1,0.0149,0.0004,0,0,
40.0,Ethernet,0,0,0.0105,0.0004,0,1,
`

func TestReadAndSummarize(t *testing.T) {
	dir := t.TempDir()
	folder := filepath.Join(dir, "2026-12-17T23-25-42")
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(folder, "2026-12-17T23-25-42_netstats.csv"), []byte(sample), 0o644); err != nil {
		t.Fatal(err)
	}
	sessions, err := List(dir)
	if err != nil || len(sessions) != 1 {
		t.Fatalf("List: %v %v", sessions, err)
	}
	if want := time.Date(2026, 12, 17, 23, 25, 42, 0, time.Local); !sessions[0].Start.Equal(want) {
		t.Fatalf("start %v want %v", sessions[0].Start, want)
	}
	s, err := Read(sessions[0].Path)
	if err != nil || len(s) != 5 {
		t.Fatalf("Read: %d samples, %v", len(s), err)
	}
	if s[2].RTT < 1366 || s[2].RTT > 1367 {
		t.Fatalf("rtt in ms: %v", s[2].RTT)
	}
	sum := Summarize(sessions[0], s)
	if sum.Spikes != 1 || sum.Lost != 3 || sum.Reconnects != 1 || sum.Adapter != "Ethernet" {
		t.Fatalf("summary %+v", sum)
	}
}

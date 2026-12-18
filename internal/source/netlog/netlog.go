// Package netlog reads the network statistics League writes for every match:
// Logs/GameLogs/<start time>/<start time>_netstats.csv, one row every ~10 seconds.
package netlog

import (
	"encoding/csv"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/RiadZX/lolstat/internal/model"
)

const folderLayout = "2006-01-02T15-04-05"

// Session is one game's network log.
type Session struct {
	Folder  string
	Path    string
	Start   time.Time
	ModTime time.Time
}

// List returns every game folder that has a netstats file, oldest first.
func List(gameLogsDir string) ([]Session, error) {
	entries, err := os.ReadDir(gameLogsDir)
	if err != nil {
		return nil, err
	}
	var out []Session
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		start, err := time.ParseInLocation(folderLayout, e.Name(), time.Local)
		if err != nil {
			continue
		}
		matches, _ := filepath.Glob(filepath.Join(gameLogsDir, e.Name(), "*_netstats.csv"))
		if len(matches) == 0 {
			continue
		}
		fi, err := os.Stat(matches[0])
		if err != nil {
			continue
		}
		out = append(out, Session{Folder: e.Name(), Path: matches[0], Start: start, ModTime: fi.ModTime()})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Start.Before(out[j].Start) })
	return out, nil
}

// Read parses one netstats file.
func Read(path string) ([]model.NetSample, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	r := csv.NewReader(f)
	r.FieldsPerRecord = -1
	header, err := r.Read()
	if err != nil {
		return nil, err
	}
	col := map[string]int{}
	for i, h := range header {
		col[strings.TrimSpace(h)] = i
	}
	need := []string{"game.time", "network.rtt_average"}
	for _, n := range need {
		if _, ok := col[n]; !ok {
			return nil, errors.New("netstats: missing column " + n)
		}
	}
	num := func(rec []string, name string) float64 {
		i, ok := col[name]
		if !ok || i >= len(rec) {
			return 0
		}
		v, _ := strconv.ParseFloat(strings.TrimSpace(rec[i]), 64)
		return v
	}
	str := func(rec []string, name string) string {
		i, ok := col[name]
		if !ok || i >= len(rec) {
			return ""
		}
		return rec[i]
	}
	var out []model.NetSample
	for {
		rec, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			// The game may be writing the file right now: keep what parsed.
			break
		}
		out = append(out, model.NetSample{
			GameTime: num(rec, "game.time"),
			RTT:      num(rec, "network.rtt_average") * 1000,
			Jitter:   num(rec, "network.rtt_jitter") * 1000,
			Lost:     int(num(rec, "network.packets_lost")),
			// "network.disconnects" is left out on purpose: League logs one when every match ends.
			Reconnects: int(num(rec, "network.reconnects") + num(rec, "network.soft_reconnects")),
			Adapter:    str(rec, "network.adapter"),
		})
	}
	return out, nil
}

// Summarize turns samples into a per-game summary. A spike is a sample whose
// round trip is at least double the game's median and 20 ms above it.
func Summarize(s Session, samples []model.NetSample) model.NetSession {
	ns := model.NetSession{Folder: s.Folder, StartedAt: s.Start, Samples: len(samples)}
	if len(samples) == 0 {
		return ns
	}
	med := Median(samples)
	sum := 0.0
	adapters := map[string]bool{}
	for _, x := range samples {
		sum += x.RTT
		if x.RTT > ns.RTTMax {
			ns.RTTMax = x.RTT
		}
		if x.Jitter > ns.JitterMax {
			ns.JitterMax = x.Jitter
		}
		ns.Lost += x.Lost
		ns.Reconnects += x.Reconnects
		if IsSpike(x.RTT, med) {
			ns.Spikes++
		}
		if x.Adapter != "" {
			adapters[x.Adapter] = true
		}
	}
	ns.RTTAvg = sum / float64(len(samples))
	var names []string
	for a := range adapters {
		names = append(names, a)
	}
	sort.Strings(names)
	ns.Adapter = strings.Join(names, "/")
	return ns
}

// Quality grades a game's connection: "BAD" (a reconnect or a freeze over half a
// second), "SHAKY" (several spikes, more than one lost packet a minute, or high
// average ping) or "GOOD".
func Quality(s model.NetSession) string {
	minutes := float64(s.Samples) / 6
	switch {
	case s.Reconnects > 0 || s.RTTMax > 500:
		return "BAD"
	case s.Spikes > 2 || (minutes > 0 && float64(s.Lost)/minutes > 1) || s.RTTAvg > 80:
		return "SHAKY"
	}
	return "GOOD"
}

func IsSpike(rtt, median float64) bool { return rtt >= 2*median && rtt >= median+20 }

func Median(samples []model.NetSample) float64 {
	if len(samples) == 0 {
		return 0
	}
	v := make([]float64, len(samples))
	for i, s := range samples {
		v[i] = s.RTT
	}
	sort.Float64s(v)
	return v[len(v)/2]
}

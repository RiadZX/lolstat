package backup

import (
	"context"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/RiadZX/lolstat/internal/model"
	"github.com/RiadZX/lolstat/internal/store"
)

// TestBackupAndRestore pushes two snapshots to a local bare repository and
// restores the latest one.
func TestBackupAndRestore(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	dir := t.TempDir()
	remote := filepath.Join(dir, "remote.git")
	if out, err := exec.Command("git", "init", "--bare", "--quiet", remote).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	st, err := store.Open(filepath.Join(dir, "data", "lolstat.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	add := func(id int64) {
		if _, err := st.UpsertGames([]model.Game{{GameID: id, CreatedAt: time.Now(), Duration: 30 * time.Minute, Champion: "Jinx"}}); err != nil {
			t.Fatal(err)
		}
	}
	var logs []string
	b := New(st, remote, filepath.Join(dir, "data"), func(s string, _ bool) { logs = append(logs, s) })
	add(1)
	if err := b.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	add(2)
	if err := b.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	// history is replaced, not appended
	out, _ := exec.Command("git", "--git-dir", remote, "rev-list", "--count", "main").CombinedOutput()
	if strings.TrimSpace(string(out)) != "1" {
		t.Fatalf("expected one commit on main, got %s", out)
	}
	m, err := Restore(context.Background(), remote, filepath.Join(dir, "restored", "lolstat.db"), false)
	if err != nil {
		t.Fatal(err)
	}
	if m.Counts["games"] != 2 {
		t.Fatalf("manifest %+v", m)
	}
	rs, err := store.Open(filepath.Join(dir, "restored", "lolstat.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer rs.Close()
	if n := rs.Counts().Games; n != 2 {
		t.Fatalf("restored %d games", n)
	}
	if _, err := Restore(context.Background(), remote, filepath.Join(dir, "restored", "lolstat.db"), false); err == nil {
		t.Fatal("restore overwrote an existing database without --force")
	}
}

func TestPartWriterSplits(t *testing.T) {
	dir := t.TempDir()
	pw := &partWriter{dir: dir}
	big := make([]byte, partSize+10)
	if _, err := pw.Write(big); err != nil {
		t.Fatal(err)
	}
	pw.Close()
	if len(pw.names) != 2 || pw.names[0] != partPrefix+"000" {
		t.Fatalf("parts %v", pw.names)
	}
}

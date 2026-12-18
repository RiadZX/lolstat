// Package backup keeps a copy of the database in a private git repository.
//
// Each run takes a consistent snapshot (SQLite VACUUM INTO, safe while lolstat
// is writing), gzips it, splits it into parts below GitHub's 100 MB file limit,
// and pushes it as a single commit that replaces the previous one. The database
// is cumulative, so older snapshots add nothing, and replacing them keeps the
// repository the size of one snapshot instead of growing with every game.
package backup

import (
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/RiadZX/lolstat/internal/store"
)

const (
	partSize   = 45 << 20 // 45 MiB per part, well under GitHub's 100 MB limit
	partPrefix = "lolstat.db.gz."
)

type Backup struct {
	st   *store.Store
	repo string // remote URL
	dir  string // local clone
	log  func(text string, isErr bool)
}

// New returns nil when repo is empty (backups disabled).
func New(st *store.Store, repo, dataDir string, log func(string, bool)) *Backup {
	if repo == "" {
		return nil
	}
	return &Backup{st: st, repo: repo, dir: filepath.Join(dataDir, "backup-repo"), log: log}
}

// Manifest describes a snapshot; it is committed next to the parts.
type Manifest struct {
	CreatedAt     time.Time      `json:"created_at"`
	SchemaVersion int            `json:"schema_version"`
	DBBytes       int64          `json:"db_bytes"`
	DBSHA256      string         `json:"db_sha256"`
	Parts         []string       `json:"parts"`
	Counts        map[string]int `json:"counts"`
}

// Loop backs up whenever the data changed, at most every interval, never while
// busy() reports a game in progress.
func (b *Backup) Loop(ctx context.Context, interval time.Duration, busy func() bool) {
	if b == nil {
		return
	}
	last := b.st.Get("backup_fingerprint")
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		if busy != nil && busy() {
			continue
		}
		fp := b.st.Fingerprint()
		if fp == last {
			continue
		}
		if err := b.Run(ctx); err != nil {
			b.log("Backup failed: "+err.Error(), true)
			continue
		}
		last = fp
	}
}

// Run makes one snapshot and pushes it.
func (b *Backup) Run(ctx context.Context) error {
	if b == nil {
		return fmt.Errorf("no backup repository configured")
	}
	fp := b.st.Fingerprint()
	if err := b.ensureClone(ctx); err != nil {
		return err
	}
	tmp := filepath.Join(filepath.Dir(b.dir), "snapshot.db")
	_ = os.Remove(tmp)
	defer os.Remove(tmp)
	if err := b.st.VacuumInto(tmp); err != nil {
		return fmt.Errorf("snapshot: %w", err)
	}
	m, err := b.writeParts(tmp)
	if err != nil {
		return err
	}
	mb, _ := json.MarshalIndent(m, "", "  ")
	if err := os.WriteFile(filepath.Join(b.dir, "manifest.json"), mb, 0o644); err != nil {
		return err
	}
	readme := "# lolstat data\n\nPrivate backup of the lolstat database, pushed automatically.\n\n" +
		"Restore with `lolstat restore`, or by hand: concatenate the `" + partPrefix + "*` parts in order and gunzip them into `lolstat.db`.\n" +
		"`manifest.json` lists the parts and the SHA-256 of the database.\n"
	_ = os.WriteFile(filepath.Join(b.dir, "README.md"), []byte(readme), 0o644)

	msg := fmt.Sprintf("Snapshot %s: %d games, %d matches, %d players (%.1f MB)",
		m.CreatedAt.Format("2006-01-02 15:04"), m.Counts["games"], m.Counts["matches"], m.Counts["players"], float64(m.DBBytes)/1e6)
	steps := [][]string{
		{"checkout", "--quiet", "--orphan", fmt.Sprintf("snapshot-%d", time.Now().UnixNano())},
		{"add", "--all"},
		{"commit", "--quiet", "-m", msg},
		{"branch", "-M", "main"},
		{"push", "--quiet", "--force", "origin", "main"},
	}
	for _, s := range steps {
		if out, err := b.git(ctx, s...); err != nil {
			return fmt.Errorf("git %s: %v: %s", s[0], err, strings.TrimSpace(out))
		}
	}
	// drop the replaced snapshots from the local clone too
	_, _ = b.git(ctx, "reflog", "expire", "--expire=now", "--all")
	_, _ = b.git(ctx, "gc", "--quiet", "--prune=now")
	_ = b.st.Set("backup_fingerprint", fp)
	_ = b.st.Set("backup_last", time.Now().Format(time.RFC3339))
	b.log(fmt.Sprintf("Database backed up to GitHub (%.1f MB compressed)", float64(totalSize(b.dir, m.Parts))/1e6), false)
	return nil
}

func (b *Backup) ensureClone(ctx context.Context) error {
	if _, err := os.Stat(filepath.Join(b.dir, ".git")); err == nil {
		_, _ = b.git(ctx, "remote", "set-url", "origin", b.repo)
		return nil
	}
	if err := os.MkdirAll(b.dir, 0o755); err != nil {
		return err
	}
	if out, err := b.git(ctx, "init", "--quiet"); err != nil {
		return fmt.Errorf("git init: %v: %s", err, out)
	}
	if out, err := b.git(ctx, "remote", "add", "origin", b.repo); err != nil {
		return fmt.Errorf("git remote: %v: %s", err, out)
	}
	return nil
}

func (b *Backup) writeParts(dbPath string) (Manifest, error) {
	m := Manifest{CreatedAt: time.Now(), SchemaVersion: b.st.SchemaVersion(), Counts: map[string]int{}}
	c, o := b.st.Counts(), b.st.OntologyCounts()
	m.Counts["games"], m.Counts["matches"], m.Counts["players"] = c.Games, o.Matches, o.Players
	m.Counts["raw_documents"], m.Counts["timeline_events"], m.Counts["network_logs"] = o.RawDocs, o.Events, c.NetGames

	old, _ := filepath.Glob(filepath.Join(b.dir, partPrefix+"*"))
	for _, f := range old {
		_ = os.Remove(f)
	}
	in, err := os.Open(dbPath)
	if err != nil {
		return m, err
	}
	defer in.Close()
	h := sha256.New()
	pw := &partWriter{dir: b.dir}
	gz := gzip.NewWriter(pw)
	n, err := io.Copy(io.MultiWriter(gz, h), in)
	if err != nil {
		return m, err
	}
	if err := gz.Close(); err != nil {
		return m, err
	}
	if err := pw.Close(); err != nil {
		return m, err
	}
	m.DBBytes = n
	m.DBSHA256 = hex.EncodeToString(h.Sum(nil))
	m.Parts = pw.names
	return m, nil
}

// partWriter splits a stream into numbered files of at most partSize bytes.
type partWriter struct {
	dir   string
	f     *os.File
	n     int
	names []string
}

func (p *partWriter) Write(b []byte) (int, error) {
	written := 0
	for len(b) > 0 {
		if p.f == nil || p.n >= partSize {
			if p.f != nil {
				if err := p.f.Close(); err != nil {
					return written, err
				}
			}
			name := fmt.Sprintf("%s%03d", partPrefix, len(p.names))
			f, err := os.Create(filepath.Join(p.dir, name))
			if err != nil {
				return written, err
			}
			p.f, p.n = f, 0
			p.names = append(p.names, name)
		}
		chunk := b
		if room := partSize - p.n; len(chunk) > room {
			chunk = chunk[:room]
		}
		k, err := p.f.Write(chunk)
		written += k
		p.n += k
		if err != nil {
			return written, err
		}
		b = b[k:]
	}
	return written, nil
}

func (p *partWriter) Close() error {
	if p.f != nil {
		return p.f.Close()
	}
	return nil
}

func (b *Backup) git(ctx context.Context, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", b.dir}, args...)...)
	// Fail instead of waiting for a password prompt nobody can see.
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GCM_INTERACTIVE=never")
	hideWindow(cmd)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func totalSize(dir string, parts []string) int64 {
	var n int64
	for _, p := range parts {
		if fi, err := os.Stat(filepath.Join(dir, p)); err == nil {
			n += fi.Size()
		}
	}
	return n
}

// Restore downloads the latest snapshot into dbPath. It refuses to overwrite
// an existing database unless force is set.
func Restore(ctx context.Context, repo, dbPath string, force bool) (Manifest, error) {
	var m Manifest
	if _, err := os.Stat(dbPath); err == nil && !force {
		return m, fmt.Errorf("%s already exists (use --force to replace it)", dbPath)
	}
	tmp, err := os.MkdirTemp("", "lolstat-restore-")
	if err != nil {
		return m, err
	}
	defer os.RemoveAll(tmp)
	cmd := exec.CommandContext(ctx, "git", "clone", "--quiet", "--depth", "1", "--branch", "main", repo, tmp)
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	hideWindow(cmd)
	if out, err := cmd.CombinedOutput(); err != nil {
		return m, fmt.Errorf("git clone: %v: %s", err, out)
	}
	mb, err := os.ReadFile(filepath.Join(tmp, "manifest.json"))
	if err != nil {
		return m, fmt.Errorf("no snapshot in %s", repo)
	}
	if err := json.Unmarshal(mb, &m); err != nil {
		return m, err
	}
	parts := append([]string(nil), m.Parts...)
	sort.Strings(parts)
	var readers []io.Reader
	for _, p := range parts {
		f, err := os.Open(filepath.Join(tmp, p))
		if err != nil {
			return m, err
		}
		defer f.Close()
		readers = append(readers, f)
	}
	gz, err := gzip.NewReader(io.MultiReader(readers...))
	if err != nil {
		return m, err
	}
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
		return m, err
	}
	out, err := os.Create(dbPath + ".restoring")
	if err != nil {
		return m, err
	}
	h := sha256.New()
	if _, err := io.Copy(io.MultiWriter(out, h), gz); err != nil {
		out.Close()
		return m, err
	}
	out.Close()
	if got := hex.EncodeToString(h.Sum(nil)); got != m.DBSHA256 {
		os.Remove(dbPath + ".restoring")
		return m, fmt.Errorf("checksum mismatch: snapshot is damaged")
	}
	for _, ext := range []string{"-wal", "-shm"} {
		_ = os.Remove(dbPath + ext)
	}
	return m, os.Rename(dbPath+".restoring", dbPath)
}

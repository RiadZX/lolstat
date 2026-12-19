// Command lolstat is a terminal dashboard for League of Legends. It records every
// game it sees (live snapshots, match history, rank and network logs) into a
// local SQLite file, and the more you play the more it can show.
//
//	lolstat            open the dashboard
//	lolstat collect    record in the background without the dashboard
//	lolstat stats      print a summary
//	lolstat export     write all games as CSV to stdout
//	lolstat query SQL  run a read-only SQL query against the database
//	lolstat rebuild    re-derive all match tables from the stored raw documents
//	lolstat backup     push a snapshot of the database to the backup repository now
//	lolstat restore    download the latest snapshot from the backup repository
//
// Flags: --demo, --league-dir, --data-dir, --no-intro
package main

import (
	"context"
	"encoding/csv"
	"flag"
	"fmt"
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/RiadZX/lolstat/internal/analytics"
	"github.com/RiadZX/lolstat/internal/backup"
	"github.com/RiadZX/lolstat/internal/bus"
	"github.com/RiadZX/lolstat/internal/collector"
	"github.com/RiadZX/lolstat/internal/config"
	"github.com/RiadZX/lolstat/internal/control"
	"github.com/RiadZX/lolstat/internal/demo"
	"github.com/RiadZX/lolstat/internal/ingest"
	"github.com/RiadZX/lolstat/internal/source/lcu"
	"github.com/RiadZX/lolstat/internal/source/liveclient"
	"github.com/RiadZX/lolstat/internal/source/netlog"
	"github.com/RiadZX/lolstat/internal/source/opgg"
	"github.com/RiadZX/lolstat/internal/store"
	"github.com/RiadZX/lolstat/internal/ui"
	"github.com/RiadZX/lolstat/internal/ui/pages"
	"github.com/RiadZX/lolstat/internal/ui/theme"
)

func main() {
	cfg := config.Default()
	fs := flag.NewFlagSet("lolstat", flag.ExitOnError)
	fs.BoolVar(&cfg.Demo, "demo", false, "use simulated data (no League needed)")
	fs.StringVar(&cfg.LeagueDir, "league-dir", cfg.LeagueDir, "League of Legends install folder")
	fs.StringVar(&cfg.DataDir, "data-dir", cfg.DataDir, "where lolstat keeps its database")
	backupRepo := fs.String("backup-repo", "", "private git repository for automatic database backups (remembered); \"off\" disables")
	force := fs.Bool("force", false, "restore: replace an existing database")
	noIntro := fs.Bool("no-intro", false, "skip the animated intro")
	offline := fs.Bool("offline", false, "never go online: no OP.GG champion stats")
	fs.Usage = func() {
		fmt.Fprintln(os.Stderr, "usage: lolstat [collect|stats|export|query SQL|rebuild|backup|restore] [flags]")
		fs.PrintDefaults()
	}
	args := os.Args[1:]
	cmd := "dashboard"
	if len(args) > 0 && args[0] != "" && args[0][0] != '-' {
		cmd, args = args[0], args[1:]
	}
	_ = fs.Parse(args)

	if cmd == "restore" {
		repo := *backupRepo
		if repo == "" {
			repo = os.Getenv("LOLSTAT_BACKUP_REPO")
		}
		if repo == "" {
			fail(fmt.Errorf("restore needs --backup-repo URL"))
		}
		m, err := backup.Restore(context.Background(), repo, cfg.DBPath(), *force)
		if err != nil {
			fail(err)
		}
		fmt.Printf("Restored snapshot from %s (%d games, %d matches) to %s\n", m.CreatedAt.Format("2006-01-02 15:04"), m.Counts["games"], m.Counts["matches"], cfg.DBPath())
		return
	}

	st, err := store.Open(cfg.DBPath())
	if err != nil {
		fail(err)
	}
	defer st.Close()
	// Matches stored before positions and remakes were derived get them from their raw documents.
	if st.NeedsRederive() {
		if _, _, _, err := ingest.Rebuild(st); err != nil {
			fmt.Fprintln(os.Stderr, "re-deriving positions:", err)
		}
	}

	var live liveclient.Source = liveclient.New()
	var client collector.ClientSource = lcu.New(cfg.LockfilePath())
	if cfg.Demo {
		cfg.LeagueDir = filepath.Join(cfg.DataDir, "demo-league") // never mix real League logs into demo data
		if err := demo.Seed(st); err != nil {
			fail(err)
		}
		sim := demo.New()
		live, client = sim, sim
	}

	// The backup repository is remembered in the database; demo data is never backed up.
	if *backupRepo != "" {
		if *backupRepo == "off" {
			*backupRepo = ""
		}
		_ = st.Set("backup_repo", *backupRepo)
	}
	repo := st.Get("backup_repo")
	if env := os.Getenv("LOLSTAT_BACKUP_REPO"); env != "" {
		repo = env
	}
	if cfg.Demo {
		repo = ""
	}

	switch cmd {
	case "dashboard":
		runDashboard(cfg, st, live, client, repo, !*noIntro, *offline)
	case "collect":
		runCollect(cfg, st, live, client, repo)
	case "backup":
		b := backup.New(st, repo, cfg.DataDir, func(t string, _ bool) { fmt.Println(t) })
		if b == nil {
			fail(fmt.Errorf("no backup repository set: run once with --backup-repo URL"))
		}
		if err := b.Run(context.Background()); err != nil {
			fail(err)
		}
	case "stats":
		runStats(st)
	case "export":
		runExport(st)
	case "query":
		if fs.NArg() < 1 {
			fail(fmt.Errorf(`usage: lolstat query "SELECT ..."`))
		}
		runQuery(st, strings.Join(fs.Args(), " "))
	case "rebuild":
		m, t, c, err := ingest.Rebuild(st)
		if err != nil {
			fail(err)
		}
		fmt.Printf("Rebuilt %d matches, %d timelines and %d champion selects from raw documents\n", m, t, c)
	default:
		fs.Usage()
		os.Exit(2)
	}
}

func runDashboard(cfg config.Config, st *store.Store, live liveclient.Source, client collector.ClientSource, repo string, intro, offline bool) {
	// Some terminals (recorders, ttyd, older consoles) don't announce colour
	// support, and the dashboard would fall back to 16 colours.
	if os.Getenv("LOLSTAT_TRUECOLOR") != "" {
		lipgloss.SetColorProfile(termenv.TrueColor)
	}
	ctx := &pages.Context{Store: st, Theme: theme.Default(), Demo: cfg.Demo, LCU: client}
	if cc, ok := client.(control.Client); ok {
		ctx.Control = cc
	}
	if !offline {
		ctx.OPGG = opgg.NewService(st) // champion names, positions and a rank tier are all it sends
	}
	ps := []pages.Page{
		pages.NewOverview(),
		pages.NewLive(),
		pages.NewChampions(),
		pages.NewHistory(),
		pages.NewTrends(),
		pages.NewNetwork(),
		pages.NewPlayers(),
		pages.NewDraft(),
		pages.NewMeta(),
	}
	var col *collector.Collector
	var opts []ui.Option
	if intro {
		opts = append(opts, ui.WithIntro())
	}
	app := ui.New(ctx, ps, func() {
		if col != nil {
			col.RequestSync()
		}
	}, opts...)
	p := tea.NewProgram(app, tea.WithAltScreen(), tea.WithMouseCellMotion())
	col = collector.New(cfg, st, live, client, func(m any) { p.Send(m) })

	bk := backup.New(st, repo, cfg.DataDir, func(t string, isErr bool) { p.Send(bus.Log{Text: t, Err: isErr}) })

	runCtx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		col.Run(runCtx)
		close(done)
	}()
	go bk.Loop(runCtx, 10*time.Minute, col.InGame)
	_, err := p.Run()
	cancel()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
	}
	finalBackup(st, repo, cfg.DataDir)
	if err != nil {
		fail(err)
	}
}

// finalBackup pushes any data collected since the last backup before exiting.
func finalBackup(st *store.Store, repo, dataDir string) {
	b := backup.New(st, repo, dataDir, func(t string, _ bool) { fmt.Println(t) })
	if b == nil || st.Fingerprint() == st.Get("backup_fingerprint") {
		return
	}
	fmt.Println("Backing up the database to GitHub…")
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	if err := b.Run(ctx); err != nil {
		fmt.Fprintln(os.Stderr, "Backup failed:", err)
	}
}

func runCollect(cfg config.Config, st *store.Store, live liveclient.Source, client collector.ClientSource, repo string) {
	fmt.Println("lolstat collector running. Data:", cfg.DBPath())
	fmt.Println("Press Ctrl+C to stop.")
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	logLine := func(text string, isErr bool) {
		prefix := "  "
		if isErr {
			prefix = "! "
		}
		fmt.Println(time.Now().Format("15:04:05"), prefix+text)
	}
	col := collector.New(cfg, st, live, client, func(m any) {
		if v, ok := m.(bus.Log); ok {
			logLine(v.Text, v.Err)
		}
	})
	if repo != "" {
		fmt.Println("Backing up to", repo)
	}
	go backup.New(st, repo, cfg.DataDir, logLine).Loop(ctx, 10*time.Minute, col.InGame)
	col.Run(ctx)
	finalBackup(st, repo, cfg.DataDir)
}

func runStats(st *store.Store) {
	games, err := st.Games()
	if err != nil {
		fail(err)
	}
	all := len(games)
	games = analytics.Filter(games, analytics.FilterAll) // remakes don't count
	s := analytics.Summarize(games, 20)
	c := st.Counts()
	fmt.Printf("Games %d  (%dW %dL, %s win rate)", s.Games, s.Wins, s.Losses, analytics.Pct(s.WinRate))
	if n := all - len(games); n > 0 {
		fmt.Printf("  · %d remake(s) not counted", n)
	}
	fmt.Println()
	fmt.Printf("KDA %.2f  CS/min %.1f  Gold/min %.0f  Dmg/min %.0f\n", s.KDA, s.CSPerMin, s.GoldPerMin, s.DmgPerMin)
	fmt.Println("\nTop champions:")
	for i, ch := range analytics.ByChampion(games, analytics.SortGames) {
		if i == 8 {
			break
		}
		fmt.Printf("  %-12s %3d games  %4s  KDA %.2f\n", ch.Champion, ch.Games, analytics.Pct(ch.WinRate), ch.KDA)
	}
	fmt.Println("\nInsights:")
	for _, in := range analytics.Insights(games) {
		fmt.Println("  -", in)
	}
	if ns, err := st.NetSessions(); err == nil && len(ns) > 0 {
		counts := map[string]int{}
		fmt.Println("\nNetwork (from League's own logs):")
		for i, s := range ns {
			q := netlog.Quality(s)
			counts[q]++
			if i < 5 {
				fmt.Printf("  %s  %-5s  avg %5.1f ms  worst %5.0f ms  spikes %d  lost %d  reconnects %d  %s\n",
					s.StartedAt.Format("Jan 02 15:04"), q, s.RTTAvg, s.RTTMax, s.Spikes, s.Lost, s.Reconnects, s.Adapter)
			}
		}
		fmt.Printf("  %d games: %d good, %d shaky, %d bad\n", len(ns), counts["GOOD"], counts["SHAKY"], counts["BAD"])
	}
	if enc, err := st.Encounters(10); err == nil && len(enc) > 0 {
		fmt.Println("\nPlayers you've met most:")
		for _, e := range enc {
			name := e.Name
			if name == "" {
				name = e.PUUID
			}
			fmt.Printf("  %-22s with you %2d (%d won)  against you %2d (you won %d)  last %s\n",
				name, e.GamesWith, e.WinsWith, e.GamesAgainst, e.WinsAgainst, e.LastMet.Format("Jan 02"))
		}
	}
	o := st.OntologyCounts()
	fmt.Printf("\nCollected: %d games, %d live games watched, %d snapshots, %d network logs\n", c.Games, c.Sessions, c.Snapshots, c.NetGames)
	fmt.Printf("Ontology:  %d full matches, %d players (%d names), %d participant rows, %d timeline frames, %d events,\n           %d champion selects, %d live player snapshots, %d raw documents (schema v%d)\n",
		o.Matches, o.Players, o.Aliases, o.Participants, o.Frames, o.Events, o.ChampSelects, o.LivePlayerSnaps, o.RawDocs, st.SchemaVersion())
}

func runQuery(st *store.Store, q string) {
	cols, rows, err := st.Query(q)
	if err != nil {
		fail(err)
	}
	tw := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, strings.Join(cols, "\t"))
	for _, r := range rows {
		for i, v := range r {
			if len(v) > 60 {
				r[i] = v[:57] + "..."
			}
		}
		fmt.Fprintln(tw, strings.Join(r, "\t"))
	}
	tw.Flush()
	fmt.Fprintf(os.Stderr, "(%d rows)\n", len(rows))
}

func runExport(st *store.Store) {
	games, err := st.Games()
	if err != nil {
		fail(err)
	}
	cw := csv.NewWriter(os.Stdout)
	_ = cw.Write([]string{"game_id", "date", "queue", "champion", "win", "kills", "deaths", "assists", "cs", "gold", "damage", "vision", "minutes", "remake", "position"})
	for _, g := range games {
		_ = cw.Write([]string{strconv.FormatInt(g.GameID, 10), g.CreatedAt.Format(time.RFC3339), analytics.QueueName(g.QueueID, g.Mode),
			g.Champion, strconv.FormatBool(g.Win), strconv.Itoa(g.Kills), strconv.Itoa(g.Deaths), strconv.Itoa(g.Assists),
			strconv.Itoa(g.CS), strconv.Itoa(g.Gold), strconv.Itoa(g.Damage), strconv.Itoa(g.Vision), strconv.FormatFloat(g.Minutes(), 'f', 1, 64),
			strconv.FormatBool(g.Remake), analytics.RoleOf(g)})
	}
	cw.Flush()
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "lolstat:", err)
	os.Exit(1)
}

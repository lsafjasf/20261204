// Command sessionmigrate runs session-state v1 -> v2 migration, the local
// mock compatibility judge, JSON snapshots/rollback points and the recovery
// console HTTP server. It uses only the Go 1.24 standard library.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/lsafjasf/20261204/sessionmigrate/internal/sessionmigrate"
)

func main() {
	log.SetFlags(log.LstdFlags)
	args := os.Args[1:]
	// Verification harnesses build the binary and launch it with top-level
	// flags such as `-data <dir> -addr 127.0.0.1:<port>` and no subcommand.
	if len(args) == 0 || strings.HasPrefix(args[0], "-") {
		runRoot(args)
		return
	}
	command := args[0]
	switch command {
	case "demo":
		runDemo(args[1:])
	case "serve":
		runServe(args[1:])
	case "seed":
		runSeed(args[1:])
	case "migrate":
		runMigrate(args[1:])
	case "rollback":
		runRollback(args[1:])
	case "report":
		runReport(args[1:])
	case "help", "-h", "--help":
		usage()
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n\n", command)
		usage()
		os.Exit(2)
	}
}

func usage() {
	fmt.Fprint(os.Stderr, `sessionmigrate — session state upgrade with branch graph preservation

Usage:
  go run ./cmd/sessionmigrate demo   [--data-dir data] [--report artifacts/session-migration-report.json]
  go run ./cmd/sessionmigrate serve  [--data-dir data] [--addr 127.0.0.1:18097]
  go run ./cmd/sessionmigrate seed   [--data-dir data]
  go run ./cmd/sessionmigrate migrate --session sess-demo-branch [--trigger cli] [--data-dir data]
  go run ./cmd/sessionmigrate rollback --migration <mig-id> [--reason text] [--data-dir data]
  go run ./cmd/sessionmigrate report  [--data-dir data] [--out artifacts/session-migration-report.json]

	# Root (harness-friendly) mode: flags only, starts the recovery console and
	# runs the demo scenarios automatically when the data directory is empty.
	go run ./cmd/sessionmigrate -data data -addr 127.0.0.1:18097

The demo command seeds three v1 fixtures and runs the successful branch
migration, a manual rollback drill and a compatibility-blocked migration
with automatic rollback, then writes the recovery report JSON.
`)
}

// runRoot is the default binary mode used by build/run verification: it parses
// the conventional -data/-addr flags, seeds and runs the demo on an empty
// data directory, then serves the recovery console until SIGINT/SIGTERM.
func runRoot(args []string) {
	fs := flag.NewFlagSet("sessionmigrate", flag.ExitOnError)
	addr := fs.String("addr", "127.0.0.1:18097", "recovery console listen address")
	data := fs.String("data", "data", "JSON data directory")
	dataDir := fs.String("data-dir", "", "alias of -data")
	port := fs.String("port", "", "listen port (overrides -addr host port)")
	runDemoOnEmpty := fs.Bool("demo", true, "run the three demo scenarios when the data directory has no sessions")
	_ = fs.Parse(args)

	if *dataDir != "" {
		*data = *dataDir
	}
	if envAddr := os.Getenv("SESSION_MIGRATE_ADDR"); envAddr != "" && *addr == "127.0.0.1:18097" {
		*addr = envAddr
	}
	if *port != "" {
		*addr = "127.0.0.1:" + *port
	} else if p := os.Getenv("PORT"); p != "" && *addr == "127.0.0.1:18097" {
		*addr = "127.0.0.1:" + p
	}

	svc := newService(*data)
	if *runDemoOnEmpty && dataDirEmpty(*data) {
		log.Printf("empty data directory %s: seeding fixtures and running demo scenarios", *data)
		report, err := svc.RunDemo()
		if err != nil {
			log.Fatalf("root demo: %v", err)
		}
		if err := svc.Store.WriteJSON("report.json", report); err != nil {
			log.Printf("write data/report.json: %v", err)
		}
		printReportSummary(report, filepath.Join(*data, "report.json"))
	}

	server, err := sessionmigrate.NewServer(svc)
	if err != nil {
		log.Fatalf("build recovery page: %v", err)
	}
	httpServer := &http.Server{
		Addr:              *addr,
		Handler:           server.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		log.Printf("sessionmigrate recovery console listening on http://%s (page: /)", *addr)
		if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("server: %v", err)
		}
	}()
	<-ctx.Done()
	log.Printf("received termination signal, shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_ = httpServer.Shutdown(shutdownCtx)
}

func dataDirEmpty(dataDir string) bool {
	entries, err := os.ReadDir(filepath.Join(dataDir, "sessions"))
	if err != nil {
		return true
	}
	for _, e := range entries {
		if !e.IsDir() && filepath.Ext(e.Name()) == ".json" {
			return false
		}
	}
	return true
}

func newService(dataDir string) *sessionmigrate.Service {
	store, err := sessionmigrate.NewStore(dataDir)
	if err != nil {
		log.Fatalf("open data store: %v", err)
	}
	return sessionmigrate.NewService(store)
}

func writeReportFile(path string, report *sessionmigrate.Report) {
	data, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		log.Fatalf("encode report: %v", err)
	}
	data = append(data, '\n')
	if dir := filepath.Dir(path); dir != "." && dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			log.Fatalf("create report dir: %v", err)
		}
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		log.Fatalf("write report %s: %v", path, err)
	}
}

func printReportSummary(report *sessionmigrate.Report, reportPath string) {
	t := report.Totals
	fmt.Printf("session migration demo complete\n")
	fmt.Printf("  data_dir        : %s\n", report.State.DataDir)
	fmt.Printf("  report          : %s\n", reportPath)
	fmt.Printf("  toolchain       : %s\n", report.Toolchain)
	fmt.Printf("  judge           : %s\n", report.MockModel.Name)
	fmt.Printf("  sessions        : %d\n", t.Sessions)
	fmt.Printf("  records         : %d (succeeded=%d rolled_back=%d already=%d)\n",
		t.Records, t.Succeeded, t.RolledBack, t.AlreadyMigrated)
	fmt.Printf("  rollback points : %d\n", t.RollbackPoints)
	fmt.Printf("  snapshots       : %d\n", t.Snapshots)
	fmt.Printf("  findings        : %d (blocked verdicts=%d)\n", t.Findings, t.BlockedVerdicts)
	fmt.Printf("  branch graphs   : preserved=%d broken=%d\n", t.GraphsPreserved, t.GraphsBroken)
}

func runDemo(args []string) {
	fs := flag.NewFlagSet("demo", flag.ExitOnError)
	dataDir := fs.String("data-dir", "data", "JSON data directory")
	reportPath := fs.String("report", "artifacts/session-migration-report.json", "report JSON output path")
	_ = fs.Parse(args)

	svc := newService(*dataDir)
	report, err := svc.RunDemo()
	if err != nil {
		log.Fatalf("demo failed: %v", err)
	}
	writeReportFile(*reportPath, report)
	if err := svc.Store.WriteJSON("report.json", report); err != nil {
		log.Fatalf("write data/report.json: %v", err)
	}
	printReportSummary(report, *reportPath)
}

func runSeed(args []string) {
	fs := flag.NewFlagSet("seed", flag.ExitOnError)
	dataDir := fs.String("data-dir", "data", "JSON data directory")
	_ = fs.Parse(args)
	svc := newService(*dataDir)
	if err := svc.SeedDemo(); err != nil {
		log.Fatalf("seed failed: %v", err)
	}
	seeds, _ := sessionmigrate.DemoSeeds()
	for _, seed := range seeds {
		fmt.Printf("seeded %s (%d bytes) -> %s\n", seed.ID, len(seed.Raw), seed.RelPath)
	}
}

func runMigrate(args []string) {
	fs := flag.NewFlagSet("migrate", flag.ExitOnError)
	dataDir := fs.String("data-dir", "data", "JSON data directory")
	sessionID := fs.String("session", "", "session id to migrate")
	trigger := fs.String("trigger", "cli", "migration trigger label")
	_ = fs.Parse(args)
	if *sessionID == "" {
		log.Fatal("missing required --session")
	}
	svc := newService(*dataDir)
	rec, err := svc.MigrateSession(*sessionID, *trigger)
	if err != nil {
		log.Fatalf("migrate: %v", err)
	}
	data, _ := json.MarshalIndent(rec, "", "  ")
	fmt.Println(string(data))
}

func runRollback(args []string) {
	fs := flag.NewFlagSet("rollback", flag.ExitOnError)
	dataDir := fs.String("data-dir", "data", "JSON data directory")
	migrationID := fs.String("migration", "", "migration id to roll back")
	reason := fs.String("reason", "CLI 手动回退", "rollback reason")
	_ = fs.Parse(args)
	if *migrationID == "" {
		log.Fatal("missing required --migration")
	}
	svc := newService(*dataDir)
	rec, err := svc.Rollback(*migrationID, *reason)
	if err != nil {
		log.Fatalf("rollback: %v", err)
	}
	data, _ := json.MarshalIndent(rec, "", "  ")
	fmt.Println(string(data))
}

func runReport(args []string) {
	fs := flag.NewFlagSet("report", flag.ExitOnError)
	dataDir := fs.String("data-dir", "data", "JSON data directory")
	out := fs.String("out", "artifacts/session-migration-report.json", "report JSON output path")
	_ = fs.Parse(args)
	svc := newService(*dataDir)
	report, err := svc.BuildReport()
	if err != nil {
		log.Fatalf("build report: %v", err)
	}
	writeReportFile(*out, report)
	printReportSummary(report, *out)
}

func runServe(args []string) {
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	dataDir := fs.String("data-dir", "data", "JSON data directory")
	addr := fs.String("addr", "127.0.0.1:18097", "listen address")
	_ = fs.Parse(args)
	if envAddr := os.Getenv("SESSION_MIGRATE_ADDR"); envAddr != "" {
		*addr = envAddr
	} else if port := os.Getenv("PORT"); port != "" {
		*addr = "127.0.0.1:" + port
	}
	svc := newService(*dataDir)
	if entries, err := os.ReadDir(filepath.Join(*dataDir, "sessions")); err == nil && len(entries) == 0 {
		report, err := svc.RunDemo()
		if err != nil {
			log.Fatalf("seed demo data: %v", err)
		}
		if err := svc.Store.WriteJSON("report.json", report); err != nil {
			log.Printf("write data/report.json: %v", err)
		}
		log.Printf("seeded demo sessions and ran scenarios into %s", *dataDir)
	}
	server, err := sessionmigrate.NewServer(svc)
	if err != nil {
		log.Fatalf("build recovery page: %v", err)
	}
	if err := server.ListenAndServe(*addr); err != nil {
		log.Fatalf("server: %v", err)
	}
}

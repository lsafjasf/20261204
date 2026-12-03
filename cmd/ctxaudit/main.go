// ctxaudit records, snapshots and audits the context blocks sent on
// each model call. It only depends on the Go standard library.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"

	"contextaudit/internal/domain"
	"contextaudit/internal/pipeline"
	"contextaudit/internal/snapshot"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "ctxaudit:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		usage()
		return fmt.Errorf("missing subcommand")
	}
	switch args[0] {
	case "run":
		return cmdRun(args[1:])
	case "verify":
		return cmdVerify(args[1:])
	case "order":
		return cmdOrder(args[1:])
	case "list":
		return cmdList(args[1:])
	case "-h", "--help", "help":
		usage()
		return nil
	default:
		return fmt.Errorf("unknown subcommand %q", args[0])
	}
}

func cmdRun(args []string) error {
	fs := flag.NewFlagSet("run", flag.ContinueOnError)
	outDir := fs.String("out", "artifacts/runs", "directory for JSON artifacts")
	snapDir := fs.String("snapshots", "artifacts/snapshots", "snapshot archive directory")
	extractions := fs.String("extractions", "testdata/mock_extractions.json", "local extraction mock")
	compressions := fs.String("compressions", "testdata/mock_compressions.json", "local compression mock")
	if err := fs.Parse(args); err != nil {
		return err
	}

	store, err := snapshot.NewStore(*snapDir)
	if err != nil {
		return err
	}
	artifacts, err := pipeline.Run(store, *outDir, *extractions, *compressions)
	if err != nil {
		return err
	}

	fmt.Println("pipeline complete, artifacts:")
	fmt.Println("  snapshot log:    ", artifacts.SnapshotLog)
	fmt.Println("  masked sources:  ", artifacts.MaskedSources)
	fmt.Println("  snapshot diff:   ", artifacts.SnapshotDiff)
	fmt.Println("  call result:     ", artifacts.CallResult)
	return nil
}

func cmdVerify(args []string) error {
	fs := flag.NewFlagSet("verify", flag.ContinueOnError)
	snapDir := fs.String("snapshots", "artifacts/snapshots", "snapshot archive directory")
	if err := fs.Parse(args); err != nil {
		return err
	}
	store, err := snapshot.NewStore(*snapDir)
	if err != nil {
		return err
	}
	if err := store.VerifyChain(); err != nil {
		return err
	}
	fmt.Printf("chain OK: %d immutable snapshots verified in %s\n", len(store.All()), *snapDir)
	return nil
}

func cmdOrder(args []string) error {
	fs := flag.NewFlagSet("order", flag.ContinueOnError)
	resultPath := fs.String("result", "", "path to call_result_*.json (required)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *resultPath == "" {
		return fmt.Errorf("-result is required")
	}

	raw, err := os.ReadFile(*resultPath)
	if err != nil {
		return err
	}
	var result domain.CallResult
	if err := json.Unmarshal(raw, &result); err != nil {
		return err
	}

	page := result.SendOrder
	fmt.Printf("call %s  snapshot %s  total tokens %d\n", result.CallID, page.SnapshotID, page.TotalTokens)
	fmt.Println("order  priority  tokens  version  source                    block")
	for _, entry := range page.Ordered {
		label := entry.SourceLabel
		if len(label) > 24 {
			label = label[:21] + "..."
		}
		fmt.Printf("%-5d  %-8d  %-6d  %-7d  %-25s %s\n",
			entry.Order, entry.Priority, entry.Tokens, entry.Version, label, entry.BlockID)
	}
	return nil
}

func cmdList(args []string) error {
	fs := flag.NewFlagSet("list", flag.ContinueOnError)
	snapDir := fs.String("snapshots", "artifacts/snapshots", "snapshot archive directory")
	if err := fs.Parse(args); err != nil {
		return err
	}
	store, err := snapshot.NewStore(*snapDir)
	if err != nil {
		return err
	}
	for _, snap := range store.All() {
		fmt.Printf("#%d  %s  blocks=%d  tokens=%d  reason=%s\n",
			snap.Index, snap.ID[:12], len(snap.Records), snap.TotalTokens, snap.Reason)
	}
	return nil
}

func usage() {
	fmt.Print(`ctxaudit - context block audit for model calls

usage:
  ctxaudit run      [-out DIR] [-snapshots DIR] [-extractions FILE] [-compressions FILE]
  ctxaudit verify   [-snapshots DIR]
  ctxaudit order    -result FILE
  ctxaudit list     [-snapshots DIR]
`)
}

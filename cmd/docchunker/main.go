// docchunker segments documents, verifies sentence/table/code/footnote
// boundaries, mocks cross-block evidence and serves the inspection page.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"net/http"
	"os"

	"docchunker/internal/docchunker"
	"docchunker/internal/evidence"
	"docchunker/internal/httpapi"
	"docchunker/internal/service"
	"docchunker/internal/store"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "docchunker:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		usage()
		return fmt.Errorf("missing subcommand")
	}
	switch args[0] {
	case "chunk":
		return chunkCmd(args[1:])
	case "verify":
		return verifyCmd(args[1:])
	case "serve":
		return serveCmd(args[1:])
	default:
		usage()
		return fmt.Errorf("unknown subcommand %q", args[0])
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, "usage: docchunker <chunk|verify|serve> [flags]")
}

func chunkCmd(args []string) error {
	fs := flag.NewFlagSet("chunk", flag.ContinueOnError)
	input := fs.String("input", "", "source document path")
	dir := fs.String("dir", ".data/project", "JSON project directory")
	if err := fs.Parse(args); err != nil {
		return err
	}
	text, err := os.ReadFile(*input)
	if err != nil {
		return err
	}
	st := store.New(*dir)
	svc := service.New(st, evidence.NewMockProvider())
	state, err := svc.Initialize(*input, string(text))
	if err != nil {
		return err
	}
	fmt.Printf("segmented %d blocks, verification ok=%v, evidence=%d\n",
		len(state.Blocks), state.Report.OK, len(state.Evidence))
	fmt.Printf("JSON artifacts written to %s\n", *dir)
	return nil
}

func verifyCmd(args []string) error {
	fs := flag.NewFlagSet("verify", flag.ContinueOnError)
	input := fs.String("input", "", "source document path")
	if err := fs.Parse(args); err != nil {
		return err
	}
	text, err := os.ReadFile(*input)
	if err != nil {
		return err
	}
	doc := docchunker.NewDocument(*input, string(text))
	blocks := docchunker.Segment(doc)
	report := docchunker.Verify(doc, blocks)
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(report)
}

func serveCmd(args []string) error {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	addr := fs.String("addr", ":8080", "listen address")
	dir := fs.String("dir", ".data/project", "JSON project directory")
	if err := fs.Parse(args); err != nil {
		return err
	}
	st := store.New(*dir)
	svc := service.New(st, evidence.NewMockProvider())
	srv := httpapi.New(svc, st)
	fmt.Printf("inspection page and API listening on %s (project dir %s)\n", *addr, *dir)
	return http.ListenAndServe(*addr, srv.Handler())
}

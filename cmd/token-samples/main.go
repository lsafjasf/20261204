package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"example.com/modelbudget/internal/mockprovider"
	"example.com/modelbudget/internal/model"
	"example.com/modelbudget/internal/state"
)

// SampleDocument is the generated fixture consumed by local tests and demos.
type SampleDocument struct {
	SchemaVersion int                        `json:"schema_version"`
	GeneratedAt   time.Time                  `json:"generated_at"`
	Source        string                     `json:"source"`
	Samples       []mockprovider.TokenSample `json:"samples"`
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "token-samples:", err)
		os.Exit(1)
	}
}

func run() error {
	out := flag.String("out", "data/token-count-samples.json", "output path, or - for stdout")
	flag.Parse()

	registry, err := model.DefaultRegistry()
	if err != nil {
		return err
	}
	provider, err := mockprovider.New(registry)
	if err != nil {
		return err
	}
	samples, err := provider.Samples()
	if err != nil {
		return err
	}
	doc := SampleDocument{
		SchemaVersion: 1,
		GeneratedAt:   time.Now().UTC(),
		Source:        "mockprovider:local",
		Samples:       samples,
	}

	if *out == "-" {
		encoder := json.NewEncoder(os.Stdout)
		encoder.SetIndent("", "  ")
		return encoder.Encode(doc)
	}
	if err := os.MkdirAll(filepath.Dir(*out), 0o700); err != nil {
		return fmt.Errorf("create output directory: %w", err)
	}
	if err := state.WriteJSON(*out, doc); err != nil {
		return err
	}
	fmt.Printf("wrote %d token-count samples from %s to %s\n", len(samples), doc.Source, *out)
	return nil
}

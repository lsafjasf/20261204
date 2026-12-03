package main

import (
	"flag"
	"log"
	"net/http"
	"os"
	"path/filepath"
)

func main() {
	addr := flag.String("addr", ":8080", "listen address")
	dataDir := flag.String("data", "data", "directory for JSON records")
	seed := flag.Bool("seed", false, "seed demo versions and workspace fixtures")
	flag.Parse()

	store, err := OpenStore(*dataDir)
	if err != nil {
		log.Fatalf("open store: %v", err)
	}
	mock := NewMockClient()
	migrator := NewMigrator(store, mock)
	router := NewRouter(store, mock)

	if *seed {
		if err := seedDemo(store, router); err != nil {
			log.Fatalf("seed: %v", err)
		}
	}

	srv := NewServer(store, migrator, router)
	log.Printf("deprecation manager listening on %s (data: %s)", *addr, *dataDir)
	log.Fatal(http.ListenAndServe(*addr, srv.routes()))
}

// seedDemo registers two model versions and writes fixture files that
// the scanner can discover (prompts, schema, tools, callers).
func seedDemo(store *Store, router *Router) error {
	if err := os.MkdirAll(filepath.Join("workspace", "prompt"), 0o755); err != nil {
		return err
	}
	files := map[string]string{
		"workspace/summarize.prompt.md": "model: gpt-a:1\nSummarize the ticket.\n",
		"workspace/classify.prompt.md":  "model: gpt-a:2\nClassify the ticket.\n",
		"workspace/billing.schema.json": `{"model":"gpt-a:1","fields":["total"]}`,
		"workspace/tools.json":          `{"tools":[{"name":"refund","model":"gpt-a:1"}]}`,
		"workspace/callers.json":        `[{"name":"svc-support","uses":["gpt-a:1"]},{"name":"svc-ops","uses":["gpt-a:2"]}]`,
	}
	for path, content := range files {
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			return err
		}
	}
	v1 := VersionConfig{ID: "gpt-a-1", Kind: "model", Name: "gpt-a", Version: "1", Status: "active", ReplacementID: "gpt-a-2"}
	v2 := VersionConfig{ID: "gpt-a-2", Kind: "model", Name: "gpt-a", Version: "2", Status: "active"}
	err := store.Update(func(d *storeData) error {
		if len(d.Versions) == 0 {
			d.Versions = append(d.Versions, v1, v2)
		}
		return nil
	})
	if err != nil {
		return err
	}
	router.Assign("gpt-a", "gpt-a-1")
	return nil
}

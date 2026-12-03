package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"

	"promptdeploy/internal/deploy"
	"promptdeploy/internal/manifest"
	"promptdeploy/internal/store"
	"promptdeploy/internal/web"
)

func requireManifest(opts options) (string, error) {
	if opts.manifest == "" {
		return "", errors.New("--manifest is required")
	}
	return opts.manifest, nil
}

func runValidate(opts options) error {
	path, err := requireManifest(opts)
	if err != nil {
		return err
	}
	m, err := manifest.LoadManifest(path)
	if err != nil {
		return err
	}
	registry, err := manifest.LoadRegistry(opts.registry)
	if err != nil {
		return err
	}
	if err := m.Validate(registry, opts.base); err != nil {
		return err
	}
	id, err := m.ComputeID()
	if err != nil {
		return err
	}
	fmt.Printf("manifest OK  id=%s  name=%s  version=%s  owners=%v\n",
		id, m.Metadata.Name, m.Metadata.Version, m.Metadata.Owners)
	return nil
}

func runDeploy(opts options, action string) error {
	path, err := requireManifest(opts)
	if err != nil {
		return err
	}
	m, err := manifest.LoadManifest(path)
	if err != nil {
		return err
	}
	service, err := deploy.NewService(opts.registry, opts.base, opts.store, opts.tape)
	if err != nil {
		return err
	}

	var result *deploy.Result
	if action == "publish" {
		result, err = service.Publish(m, path, opts.tape, opts.operator)
	} else {
		result, err = service.Rollback(m, path, opts.tape, opts.operator)
	}
	if err != nil {
		return err
	}

	receiptJSON, _ := json.MarshalIndent(result.Receipt, "", "  ")
	fmt.Println(string(receiptJSON))
	if result.Allowed {
		fmt.Printf("\n%s ALLOWED — receipt saved to %s\n", action, result.Record.ReceiptPath)
		return nil
	}
	fmt.Printf("\n%s BLOCKED — inconsistent checklist; receipt saved to %s\n", action, result.Record.ReceiptPath)
	os.Exit(3)
	return nil
}

func runHistory(opts options) error {
	historyStore, err := store.Open(opts.store)
	if err != nil {
		return err
	}
	var records []store.Record
	if opts.manifestID != "" {
		records, err = historyStore.RecordsByManifest(opts.manifestID)
	} else {
		history, loadErr := historyStore.LoadHistory()
		err = loadErr
		if history != nil {
			records = history.Records
		}
	}
	if err != nil {
		return err
	}
	data, err := json.MarshalIndent(records, "", "  ")
	if err != nil {
		return err
	}
	fmt.Println(string(data))
	return nil
}

func runServe(opts options) error {
	registry, err := manifest.LoadRegistry(opts.registry)
	if err != nil {
		return err
	}
	historyStore, err := store.Open(opts.store)
	if err != nil {
		return err
	}
	server := web.NewServer(opts.manifests, opts.base, historyStore, registry)
	fmt.Printf("deployment page listening on http://localhost%s (manifests=%s)\n", opts.addr, opts.manifests)
	return http.ListenAndServe(opts.addr, server)
}

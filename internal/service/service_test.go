package service

import (
	"context"
	"path/filepath"
	"testing"

	"knowledgegate/internal/archive"
	"knowledgegate/internal/catalog"
	"knowledgegate/internal/recall"
	"knowledgegate/internal/router"
	"knowledgegate/internal/seed"
)

func newTestService(t *testing.T) *Service {
	t.Helper()
	cat := catalog.New(seed.Indexes())
	rtr := router.New(cat, seed.Keywords())
	store := recall.NewMockStore(seed.Docs())
	archives, err := archive.NewStore(filepath.Join(t.TempDir(), "archives"))
	if err != nil {
		t.Fatal(err)
	}
	return New(cat, rtr, store, archives)
}

func TestAskReceiptKeepsSourcesAndConflict(t *testing.T) {
	svc := newTestService(t)
	receipt, err := svc.Ask(context.Background(), "账单扣费有问题", "")
	if err != nil {
		t.Fatal(err)
	}
	if receipt.Fuzzy {
		t.Fatal("billing-only question should not be fuzzy")
	}
	if len(receipt.Route.Selections) != 1 || !receipt.Route.Selections[0].Conflicted {
		t.Fatalf("expected billing dual-index conflict, got %+v", receipt.Route.Selections)
	}
	if len(receipt.RawRecall) != 2 {
		t.Fatalf("expected parallel recall from 2 billing indexes, got %d", len(receipt.RawRecall))
	}
	if len(receipt.Compared) == 0 {
		t.Fatal("expected compared candidates")
	}
}

func TestSwitchArchivesOldRoutesAndConflictEvidence(t *testing.T) {
	svc := newTestService(t)
	if _, err := svc.Ask(context.Background(), "账单扣费", ""); err != nil {
		t.Fatal(err)
	}

	result, err := svc.Switch("idx-billing-v1", catalog.StatusOffline, "tester")
	if err != nil {
		t.Fatal(err)
	}
	if result.ArchivedRoutes != 1 {
		t.Fatalf("expected 1 archived route, got %d", result.ArchivedRoutes)
	}
	if len(result.Conflicts) != 1 {
		t.Fatalf("expected 1 conflict evidence, got %d", len(result.Conflicts))
	}
	evidence := result.Conflicts[0]
	if evidence.PrimarySource.RunID == "" || evidence.PrimarySource.Permission == "" {
		t.Fatal("archived primary source must keep run ID and permission")
	}
	if evidence.RivalSource == nil || evidence.RivalSource.RunID == "" {
		t.Fatal("archived rival source must keep run ID and permission")
	}

	names, err := svc.Archives()
	if err != nil || len(names) != 1 {
		t.Fatalf("expected one archive file, got %v (err=%v)", names, err)
	}
	entry, err := svc.ReadArchive(names[0])
	if err != nil {
		t.Fatal(err)
	}
	if entry.IndexID != "idx-billing-v1" || len(entry.OldRoutes) != 1 {
		t.Fatalf("archive content mismatch: %+v", entry)
	}

	updated, _ := svc.catalog.Find("idx-billing-v1")
	if updated.Status != catalog.StatusOffline {
		t.Fatalf("index should be offline, got %s", updated.Status)
	}
}

func TestSwitchRejectsUnknownIndex(t *testing.T) {
	svc := newTestService(t)
	if _, err := svc.Switch("missing", catalog.StatusOffline, "tester"); err == nil {
		t.Fatal("expected error for unknown index")
	}
}

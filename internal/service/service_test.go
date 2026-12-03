package service

import (
	"errors"
	"path/filepath"
	"testing"
	"time"

	"evmat/internal/evidence"
)

func newTestService(t *testing.T) *Service {
	t.Helper()
	svc, err := New(filepath.Join(t.TempDir(), "data"))
	if err != nil {
		t.Fatalf("new service: %v", err)
	}
	base := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	clock := func() time.Time { return base }
	svc.SetNow(clock)
	svc.Rebuild()
	return svc
}

func TestIngestMockRefreshesOnlyTargetCell(t *testing.T) {
	svc := newTestService(t)
	result, err := svc.IngestMock("结论 X", evidence.StanceSupport)
	if err != nil {
		t.Fatalf("ingest: %v", err)
	}
	wantKey := evidence.CellKey("结论 X", evidence.StanceSupport)
	if len(result.Refreshed) != 1 || result.Refreshed[0] != wantKey {
		t.Fatalf("refreshed = %v, want only %s", result.Refreshed, wantKey)
	}
	cell := svc.Matrix.Cells[wantKey]
	if cell.Count != 1 {
		t.Fatalf("cell count = %d, want 1", cell.Count)
	}

	again, err := svc.IngestMock("结论 X", evidence.StanceAgainst)
	if err != nil {
		t.Fatalf("second ingest: %v", err)
	}
	if len(again.Refreshed) != 1 {
		t.Fatalf("against ingest should touch one cell, got %v", again.Refreshed)
	}
}

func TestMarkAndLockPersistMatrixCache(t *testing.T) {
	svc := newTestService(t)
	ingested, err := svc.IngestMock("结论 Y", evidence.StanceSupport)
	if err != nil {
		t.Fatalf("ingest: %v", err)
	}
	id := ingested.Evidence.ID

	if _, err := svc.MarkConfidence(id, evidence.ConfidenceHigh); err != nil {
		t.Fatalf("confidence: %v", err)
	}
	if _, err := svc.MarkScope(id, "仅限内部环境"); err != nil {
		t.Fatalf("scope: %v", err)
	}
	if _, err := svc.SetLocked(id, true); err != nil {
		t.Fatalf("lock: %v", err)
	}

	reloaded, err := ReadMatrixCache(svc.Store.Dir())
	if err != nil {
		t.Fatalf("read matrix cache: %v", err)
	}
	cell := reloaded.Cells[evidence.CellKey("结论 Y", evidence.StanceSupport)]
	if cell.Count != 1 || !cell.Evidence[0].Locked {
		t.Fatalf("cache missing locked evidence: %+v", cell)
	}
	if cell.Evidence[0].Confidence != evidence.ConfidenceHigh || cell.Evidence[0].Scope != "仅限内部环境" {
		t.Fatalf("cache missing credibility/scope: %+v", cell.Evidence[0])
	}

	if _, err := svc.MarkConfidence(id, evidence.ConfidenceLow); !errors.Is(err, evidence.ErrLocked) {
		t.Fatalf("locked mutation err = %v, want ErrLocked", err)
	}
}

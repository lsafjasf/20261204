package audit

import (
	"path/filepath"
	"testing"

	"privacygate/internal/mask"
	"privacygate/internal/model"
	"privacygate/internal/policy"
)

func TestWriteAndReadAll(t *testing.T) {
	logger, err := New(filepath.Join(t.TempDir(), "nested", "audit.jsonl"))
	if err != nil {
		t.Fatalf("new logger: %v", err)
	}
	rec := model.AuditRecord{
		ID: "rec-1", Model: "m", Purpose: "p", Stage: "request",
		PolicySnapshot: policy.Snapshot{PolicyID: "general-chat", Version: 3},
		RequestReport: mask.Report{
			OK:     false,
			Policy: policy.Snapshot{PolicyID: "general-chat", Version: 3},
			Hits:   []mask.Hit{{Source: "field", Name: "user.phone", Mode: "partial", Count: 1}},
			Errors: []string{"required field missing"},
		},
		CacheVersion: "general-chat#3",
	}
	if err := logger.Write(rec); err != nil {
		t.Fatalf("write: %v", err)
	}
	got, err := logger.ReadAll()
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("expected one record, got %d", len(got))
	}
	if got[0].PolicySnapshot.PolicyID != "general-chat" || len(got[0].RequestReport.Hits) != 1 {
		t.Fatalf("record round-trip mismatch: %+v", got[0])
	}
}

func TestReadAllMissingFileIsEmpty(t *testing.T) {
	logger, _ := New(filepath.Join(t.TempDir(), "audit.jsonl"))
	records, err := logger.ReadAll()
	if err != nil || records != nil {
		t.Fatalf("expected nil records without error, got %v err=%v", records, err)
	}
}

package hedge_test

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"hedge/internal/billing"
	"hedge/internal/hedge"
	"hedge/internal/mockserver"
	"hedge/internal/schema"
)

func TestSchemaViolationRejectedThenBackupServes(t *testing.T) {
	primary := mockserver.New(mockserver.Config{Name: "primary", Latency: 5 * time.Millisecond, BadSchema: true})
	backup := mockserver.New(mockserver.Config{Name: "backup", Latency: 5 * time.Millisecond})
	defer primary.Close()
	defer backup.Close()

	ledger := billing.NewLedger(testPrices())
	client := hedge.New(hedge.Config{
		Primary:    hedge.Endpoint{Role: "primary", URL: primary.URL()},
		Backup:     hedge.Endpoint{Role: "backup", URL: backup.URL()},
		HedgeDelay: 20 * time.Millisecond,
	}, ledger)

	result, err := client.Do(context.Background(), baseRequest("req-bad-schema"))
	if err != nil {
		t.Fatalf("expected backup recovery, got error %v", err)
	}
	if result.WinnerRole != "backup" {
		t.Fatalf("expected backup winner, got %q", result.WinnerRole)
	}
	if !errors.Is(result.Branches["primary"].Err, schema.ErrSchemaMismatch) {
		t.Fatalf("expected schema mismatch on primary, got %v", result.Branches["primary"].Err)
	}
	record := ledger.Snapshot()[0]
	if record.WinnerModel != "backup" || !record.HedgeWinner {
		t.Fatalf("backup must be marked as hedge winner, got %+v", record)
	}
}

func TestPermissionBoundaryRejectedEverywhere(t *testing.T) {
	primary := mockserver.New(mockserver.Config{Name: "primary", Latency: 5 * time.Millisecond, DenyAll: true})
	backup := mockserver.New(mockserver.Config{Name: "backup", Latency: 5 * time.Millisecond, DenyAll: true})
	defer primary.Close()
	defer backup.Close()

	ledger := billing.NewLedger(testPrices())
	client := hedge.New(hedge.Config{
		Primary:    hedge.Endpoint{Role: "primary", URL: primary.URL()},
		Backup:     hedge.Endpoint{Role: "backup", URL: backup.URL()},
		HedgeDelay: 20 * time.Millisecond,
	}, ledger)

	req := baseRequest("req-permission-denied")

	if _, err := client.Do(context.Background(), req); err == nil {
		t.Fatal("expected error when both endpoints reject the permission boundary")
	}
	if len(ledger.Snapshot()) != 1 {
		t.Fatalf("expected one audit record, got %d", len(ledger.Snapshot()))
	}
	record := ledger.Snapshot()[0]
	if record.WinnerModel != "" || record.BillableCost != 0 || len(record.Branches) != 0 {
		t.Fatalf("rejected request must have no winner and no charge, got %+v", record)
	}
}

func TestBillingJSONPersistsWinnerAndDuplicateAudit(t *testing.T) {
	primary := mockserver.New(mockserver.Config{Name: "primary", Latency: 200 * time.Millisecond})
	backup := mockserver.New(mockserver.Config{Name: "backup", Latency: 10 * time.Millisecond})
	defer primary.Close()
	defer backup.Close()

	ledger := billing.NewLedger(testPrices())
	client := hedge.New(hedge.Config{
		Primary:    hedge.Endpoint{Role: "primary", URL: primary.URL()},
		Backup:     hedge.Endpoint{Role: "backup", URL: backup.URL()},
		HedgeDelay: 40 * time.Millisecond,
	}, ledger)

	if _, err := client.Do(context.Background(), baseRequest("req-json")); err != nil {
		t.Fatalf("Do returned error: %v", err)
	}

	path := filepath.Join(t.TempDir(), "hedge-billing.json")
	if err := billing.WriteJSON(path, "2026-12-04T00:00:00Z", ledger.Snapshot()); err != nil {
		t.Fatalf("WriteJSON: %v", err)
	}
	envelope, err := billing.ReadJSON(path)
	if err != nil {
		t.Fatalf("ReadJSON: %v", err)
	}
	if envelope.RecordCount != 1 {
		t.Fatalf("expected 1 record, got %d", envelope.RecordCount)
	}
	record := envelope.Records[0]
	if !record.HedgeWinner || record.WinnerModel != "backup" {
		t.Fatalf("winner not persisted: %+v", record)
	}
	if len(record.DuplicateCharges) != 1 || !record.DuplicateCharges[0].Blocked {
		t.Fatalf("duplicate charge audit missing: %+v", record.DuplicateCharges)
	}
	if len(record.Branches) != 2 {
		t.Fatalf("expected both branches recorded, got %d", len(record.Branches))
	}
}

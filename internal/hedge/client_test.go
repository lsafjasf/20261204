package hedge_test

import (
	"context"
	"testing"
	"time"

	"hedge/internal/billing"
	"hedge/internal/hedge"
	"hedge/internal/mockserver"
	"hedge/internal/schema"
)

func testPrices() map[string]billing.Price {
	return map[string]billing.Price{
		"primary": {PerThousandPrompt: 2.0, PerThousandCompletion: 8.0},
		"backup":  {PerThousandPrompt: 1.5, PerThousandCompletion: 6.0},
	}
}

func baseRequest(id string) schema.Request {
	return schema.Request{
		SchemaVersion: schema.SchemaVersion,
		RequestID:     id,
		Role:          schema.RoleStandard,
		Prompt:        "hello hedge",
	}
}

func TestBackupWinsAndPrimaryIsCanceled(t *testing.T) {
	primary := mockserver.New(mockserver.Config{Name: "primary", Latency: 500 * time.Millisecond})
	backup := mockserver.New(mockserver.Config{Name: "backup", Latency: 20 * time.Millisecond})
	defer primary.Close()
	defer backup.Close()

	ledger := billing.NewLedger(testPrices())
	client := hedge.New(hedge.Config{
		Primary:    hedge.Endpoint{Role: "primary", URL: primary.URL()},
		Backup:     hedge.Endpoint{Role: "backup", URL: backup.URL()},
		HedgeDelay: 80 * time.Millisecond,
	}, ledger)

	result, err := client.Do(context.Background(), baseRequest("req-backup-wins"))
	if err != nil {
		t.Fatalf("Do returned error: %v", err)
	}
	if result.WinnerRole != "backup" || result.Winner.Model != "backup" {
		t.Fatalf("expected backup to win, got role=%q model=%q", result.WinnerRole, result.Winner.Model)
	}
	if !result.HedgeLaunched {
		t.Fatal("expected hedge to be launched")
	}
	primaryOutcome := result.Branches["primary"]
	if !primaryOutcome.Canceled || primaryOutcome.Usage == nil {
		t.Fatalf("expected primary canceled with usage, got %+v", primaryOutcome)
	}

	records := ledger.Snapshot()
	if len(records) != 1 {
		t.Fatalf("expected 1 record, got %d", len(records))
	}
	record := records[0]
	if !record.HedgeWinner || record.WinnerModel != "backup" {
		t.Fatalf("hedge winner not marked correctly: %+v", record)
	}
	if record.BillableCost <= 0 {
		t.Fatal("expected positive billable cost for winner")
	}
	if len(record.DuplicateCharges) != 1 || !record.DuplicateCharges[0].Blocked {
		t.Fatalf("expected one blocked duplicate charge, got %+v", record.DuplicateCharges)
	}
	for _, branch := range record.Branches {
		if branch.Model == "primary" && branch.Billed {
			t.Fatal("canceled primary must not be billed")
		}
		if branch.Model == "backup" && !branch.Billed {
			t.Fatal("winning backup must be billed once")
		}
	}

	primaryPage := primary.Snapshot()
	if len(primaryPage) != 1 || !primaryPage[0].Canceled {
		t.Fatalf("expected one canceled resource record on primary, got %+v", primaryPage)
	}
}

func TestPrimaryFastPathSkipsHedge(t *testing.T) {
	primary := mockserver.New(mockserver.Config{Name: "primary", Latency: 10 * time.Millisecond})
	backup := mockserver.New(mockserver.Config{Name: "backup", Latency: 10 * time.Millisecond})
	defer primary.Close()
	defer backup.Close()

	ledger := billing.NewLedger(testPrices())
	client := hedge.New(hedge.Config{
		Primary:    hedge.Endpoint{Role: "primary", URL: primary.URL()},
		Backup:     hedge.Endpoint{Role: "backup", URL: backup.URL()},
		HedgeDelay: 200 * time.Millisecond,
	}, ledger)

	result, err := client.Do(context.Background(), baseRequest("req-primary-fast"))
	if err != nil {
		t.Fatalf("Do returned error: %v", err)
	}
	if result.WinnerRole != "primary" {
		t.Fatalf("expected primary winner, got %q", result.WinnerRole)
	}
	if result.HedgeLaunched {
		t.Fatal("hedge must not launch when primary returns before threshold")
	}
	if len(backup.Snapshot()) != 0 {
		t.Fatalf("backup must never be called, got %+v", backup.Snapshot())
	}
	record := ledger.Snapshot()[0]
	if record.HedgeWinner {
		t.Fatal("primary fast path must not be flagged as hedge winner")
	}
	if len(record.DuplicateCharges) != 0 {
		t.Fatalf("no duplicate charge expected, got %+v", record.DuplicateCharges)
	}
}

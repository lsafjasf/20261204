package store

import (
	"testing"
	"time"
)

func TestHistoryAppendQueryAndReceipts(t *testing.T) {
	historyStore, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	records := []Record{
		{ManifestID: "man-a", Action: "publish", Status: "blocked", CreatedAt: now},
		{ManifestID: "man-a", Action: "publish", Status: "success", CreatedAt: now.Add(time.Second)},
		{ManifestID: "man-b", Action: "rollback", Status: "success", CreatedAt: now.Add(2 * time.Second)},
	}
	for _, record := range records {
		if _, err := historyStore.AppendRecord(record); err != nil {
			t.Fatal(err)
		}
	}

	history, err := historyStore.LoadHistory()
	if err != nil {
		t.Fatal(err)
	}
	if len(history.Records) != 3 {
		t.Fatalf("expected 3 records, got %d", len(history.Records))
	}

	last, err := historyStore.LastSuccess()
	if err != nil || last.ManifestID != "man-b" {
		t.Fatalf("expected last success to be man-b, got %+v err=%v", last, err)
	}

	matched, err := historyStore.RecordsByManifest("man-a")
	if err != nil || len(matched) != 2 {
		t.Fatalf("expected 2 man-a records, got %d err=%v", len(matched), err)
	}
	if matched[0].Status != "success" {
		t.Fatal("records should be newest first")
	}

	path, err := historyStore.SaveReceipt("rcp-test", map[string]string{"status": "success"})
	if err != nil {
		t.Fatal(err)
	}
	if path != historyStore.ReceiptPath("rcp-test") {
		t.Fatalf("unexpected receipt path %q", path)
	}
}

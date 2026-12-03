package store

import (
	"encoding/json"
	"sync"
	"testing"

	"normgate/internal/normalize"
)

func TestAppendAndReadAll(t *testing.T) {
	auditStore, err := New(t.TempDir())
	if err != nil {
		t.Fatalf("new store: %v", err)
	}

	first, err := auditStore.Append(&Record{
		Provider: "openai",
		Status:   StatusAnomalous,
		Blocked:  true,
		Raw:      []byte(`{"broken":[`),
		Anomalies: []normalize.FieldAnomaly{{
			Field:    "tool_calls[0].function.arguments",
			Reason:   "not valid JSON",
			OldValue: json.RawMessage(`"{bad"`),
		}},
	})
	if err != nil {
		t.Fatalf("append: %v", err)
	}
	if first.ID == "" {
		t.Fatal("record ID must be assigned")
	}

	records, err := auditStore.All()
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if len(records) != 1 {
		t.Fatalf("records = %d", len(records))
	}
	if string(records[0].Raw) != `{"broken":[` {
		t.Fatal("malformed raw bytes must be retained verbatim")
	}
	if len(records[0].Anomalies) != 1 || string(records[0].Anomalies[0].OldValue) != `"{bad"` {
		t.Fatalf("anomaly old value lost: %+v", records[0].Anomalies)
	}
}

func TestConcurrentAppends(t *testing.T) {
	auditStore, err := New(t.TempDir())
	if err != nil {
		t.Fatalf("new store: %v", err)
	}

	var group sync.WaitGroup
	for index := 0; index < 20; index++ {
		group.Add(1)
		go func() {
			defer group.Done()
			if _, err := auditStore.Append(&Record{Provider: "gemini", Status: StatusOK, Raw: json.RawMessage(`{}`)}); err != nil {
				t.Errorf("append: %v", err)
			}
		}()
	}
	group.Wait()

	records, err := auditStore.All()
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if len(records) != 20 {
		t.Fatalf("records = %d, want 20", len(records))
	}
}

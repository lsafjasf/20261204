package pipeline

import (
	"encoding/json"
	"testing"

	"normgate/internal/store"
)

const cleanOpenAI = `{
	"id": "c-1",
	"model": "gpt-x",
	"choices": [{"finish_reason": "stop", "message": {"role": "assistant", "content": "hello"}}]
}`

const anomalousOpenAI = `{
	"id": "c-2",
	"model": "gpt-x",
	"choices": [
		{
			"finish_reason": "tool_calls",
			"message": {
				"role": "assistant",
				"tool_calls": [
					{
						"id": "call-1",
						"function": {"name": "fn", "arguments": "{bad"}
					}
				]
			}
		}
	]
}`

func TestCleanPayloadReachesBusinessLayerAndIsAudited(t *testing.T) {
	pipe := newTestPipeline(t)

	outcome := pipe.Ingest("openai", json.RawMessage(cleanOpenAI))
	if outcome.Blocked {
		t.Fatalf("clean payload blocked: %s", outcome.BlockReason)
	}
	if outcome.Decision == nil || !outcome.Decision.Accepted {
		t.Fatalf("business decision missing: %+v", outcome.Decision)
	}

	records, err := pipe.Store().All()
	if err != nil {
		t.Fatalf("read audit: %v", err)
	}
	if len(records) != 1 || records[0].Status != store.StatusOK {
		t.Fatalf("audit record wrong: %+v", records)
	}
	var retained map[string]any
	if err := json.Unmarshal(records[0].Raw, &retained); err != nil {
		t.Fatalf("retained raw is not valid JSON: %v", err)
	}
	if retained["id"] != "c-1" {
		t.Fatal("raw response content must be retained for audit")
	}
}

func TestAnomalousPayloadIsBlockedAndOldValuePersisted(t *testing.T) {
	pipe := newTestPipeline(t)

	outcome := pipe.Ingest("openai", json.RawMessage(anomalousOpenAI))
	if !outcome.Blocked {
		t.Fatal("anomalous payload must not reach the business layer")
	}
	if outcome.Decision != nil {
		t.Fatal("business decision must be absent for blocked payload")
	}

	records, err := pipe.Store().All()
	if err != nil {
		t.Fatalf("read audit: %v", err)
	}
	if len(records) != 1 || records[0].Status != store.StatusAnomalous {
		t.Fatalf("expected anomalous audit record, got %+v", records)
	}
	if len(records[0].Anomalies) != 1 {
		t.Fatalf("anomaly record missing: %+v", records[0].Anomalies)
	}
	var oldText string
	if err := json.Unmarshal(records[0].Anomalies[0].OldValue, &oldText); err != nil || oldText != "{bad" {
		t.Fatalf("anomaly old value wrong: %s", records[0].Anomalies[0].OldValue)
	}
}

func TestFatalFailureIsBlockedAndAudited(t *testing.T) {
	pipe := newTestPipeline(t)

	outcome := pipe.Ingest("openai", json.RawMessage(`{"id":"x","model":"gpt-x"}`))
	if !outcome.Blocked {
		t.Fatal("fatal normalization failure must block the payload")
	}
	records, err := pipe.Store().All()
	if err != nil {
		t.Fatalf("read audit: %v", err)
	}
	if len(records) != 1 || records[0].Status != store.StatusFailed || records[0].Error == "" {
		t.Fatalf("expected failed audit record, got %+v", records)
	}
}

func TestUnknownProviderIsBlockedAndAudited(t *testing.T) {
	pipe := newTestPipeline(t)

	outcome := pipe.Ingest("acme", json.RawMessage(`{}`))
	if !outcome.Blocked {
		t.Fatal("unknown provider must be blocked")
	}
	records, _ := pipe.Store().All()
	if len(records) != 1 || records[0].Status != store.StatusFailed {
		t.Fatalf("expected failed record, got %+v", records)
	}
}

func newTestPipeline(t *testing.T) *Pipeline {
	t.Helper()
	dir := t.TempDir()
	pipe, err := New(dir)
	if err != nil {
		t.Fatalf("pipeline: %v", err)
	}
	return pipe
}

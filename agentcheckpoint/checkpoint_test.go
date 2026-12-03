package checkpoint

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func sampleCheckpoint() Checkpoint {
	created := time.Date(2026, 12, 4, 8, 0, 0, 0, time.UTC)
	return Checkpoint{
		ID:            "cp-1",
		SchemaVersion: CurrentSchemaVersion,
		CreatedAt:     created,
		Steps: []Step{
			{ID: "s1", Kind: "read", Tool: "fs.read", ReadOnly: true, Input: "a.txt"},
			{ID: "s2", Kind: "write", Tool: "fs.write", ReadOnly: false, Input: "b.txt"},
		},
		ToolResults: []ToolResult{
			{StepID: "s1", Output: "hello"},
			{StepID: "s2", Output: "ok"},
		},
		Todos: []Todo{
			{ID: "t1", Title: "first", Done: true},
			{ID: "t2", Title: "second", Done: false},
		},
	}
}

func TestCompressRoundTrip(t *testing.T) {
	cp := sampleCheckpoint()
	payload, err := Compress(cp)
	if err != nil {
		t.Fatalf("Compress: %v", err)
	}

	reader, err := gzip.NewReader(bytes.NewReader(payload))
	if err != nil {
		t.Fatalf("payload is not gzip: %v", err)
	}
	reader.Close()

	steps, results, todos, err := Decompress(payload)
	if err != nil {
		t.Fatalf("Decompress: %v", err)
	}
	if len(steps) != len(cp.Steps) || len(results) != len(cp.ToolResults) || len(todos) != len(cp.Todos) {
		t.Fatalf("round trip counts mismatch: %d/%d/%d", len(steps), len(results), len(todos))
	}
	if steps[0].Input != "a.txt" || results[0].Output != "hello" || todos[1].Title != "second" {
		t.Fatal("round trip content mismatch")
	}
}

func TestCheckVersion(t *testing.T) {
	if err := CheckVersion(CurrentSchemaVersion); err != nil {
		t.Fatalf("current version rejected: %v", err)
	}
	err := CheckVersion(99)
	var incompatible ErrIncompatibleVersion
	if !asIncompatible(err, &incompatible) {
		t.Fatalf("expected ErrIncompatibleVersion, got %v", err)
	}
	if incompatible.Got != 99 || incompatible.Expected != CurrentSchemaVersion {
		t.Fatalf("unexpected version fields: %+v", incompatible)
	}
}

func asIncompatible(err error, target *ErrIncompatibleVersion) bool {
	typed, ok := err.(ErrIncompatibleVersion)
	if !ok {
		return false
	}
	*target = typed
	return true
}

func TestLocalMockEvidenceKeepsReadOnlyStep(t *testing.T) {
	mock := LocalMock{}
	evidence, err := mock.NextStepEvidence(sampleCheckpoint())
	if err != nil {
		t.Fatalf("NextStepEvidence: %v", err)
	}
	if len(evidence) != 2 {
		t.Fatalf("expected step + tool result evidence, got %d", len(evidence))
	}
	for _, item := range evidence {
		if item.StepID != "s1" {
			t.Fatalf("evidence must reference read-only step s1, got %q", item.StepID)
		}
	}
}

func TestLocalMockFailures(t *testing.T) {
	cp := sampleCheckpoint()
	if _, err := (LocalMock{FailEvidence: true}).NextStepEvidence(cp); err != ErrMockFailure {
		t.Fatalf("evidence failure: got %v", err)
	}
	if _, err := (LocalMock{FailSummary: true}).Summarize(cp, nil); err != ErrMockFailure {
		t.Fatalf("summary failure: got %v", err)
	}
}

func TestManagerCompressesAndArchives(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 12, 4, 9, 0, 0, 0, time.UTC)
	manager := Manager{
		Provider:   LocalMock{Now: func() time.Time { return now }},
		Summarizer: LocalMock{Now: func() time.Time { return now }},
		Archive:    Archive{Dir: dir, Now: func() time.Time { return now }},
		Now:        func() time.Time { return now },
	}

	outcome := manager.Process(sampleCheckpoint())
	if outcome.Status != "compressed" {
		t.Fatalf("status = %q, error = %q", outcome.Status, outcome.Error)
	}
	assertFileExists(t, outcome.SummaryPath)
	assertFileExists(t, outcome.CompressedPath)

	summaryData, err := os.ReadFile(outcome.SummaryPath)
	if err != nil {
		t.Fatalf("read summary: %v", err)
	}
	var summary Summary
	if err := json.Unmarshal(summaryData, &summary); err != nil {
		t.Fatalf("summary json: %v", err)
	}
	if summary.StepCount != 2 || summary.ReadOnlyCount != 1 || summary.EvidenceCount != 2 {
		t.Fatalf("unexpected summary: %+v", summary)
	}
}

func TestManagerRetainsOriginalOnMockFailure(t *testing.T) {
	dir := t.TempDir()
	manager := Manager{
		Provider:   LocalMock{FailEvidence: true},
		Summarizer: LocalMock{},
		Archive:    Archive{Dir: dir},
	}

	outcome := manager.Process(sampleCheckpoint())
	if outcome.Status != "retained_original" {
		t.Fatalf("status = %q", outcome.Status)
	}
	assertFileExists(t, outcome.OriginalPath)

	data, err := os.ReadFile(outcome.OriginalPath)
	if err != nil {
		t.Fatalf("read archive: %v", err)
	}
	var record map[string]any
	if err := json.Unmarshal(data, &record); err != nil {
		t.Fatalf("archive json: %v", err)
	}
	if record["reason"] != "evidence_provider_failure" {
		t.Fatalf("unexpected archive reason: %v", record["reason"])
	}
	if _, err := os.Stat(filepath.Join(dir, "nonexistent")); !os.IsNotExist(err) {
		t.Fatal("sanity check on temp dir failed")
	}
}

func TestManagerIncompatibleVersionArchived(t *testing.T) {
	dir := t.TempDir()
	manager := Manager{
		Provider:   LocalMock{},
		Summarizer: LocalMock{},
		Archive:    Archive{Dir: dir},
	}
	cp := sampleCheckpoint()
	cp.SchemaVersion = 42

	outcome := manager.Process(cp)
	if outcome.Status != "incompatible" {
		t.Fatalf("status = %q", outcome.Status)
	}
	assertFileExists(t, outcome.IncompatiblePath)

	data, err := os.ReadFile(outcome.IncompatiblePath)
	if err != nil {
		t.Fatalf("read incompatible archive: %v", err)
	}
	var record map[string]any
	if err := json.Unmarshal(data, &record); err != nil {
		t.Fatalf("archive json: %v", err)
	}
	if record["reason"] != "incompatible_version" {
		t.Fatalf("unexpected reason: %v", record["reason"])
	}
}

func TestRestoreReplaysReadOnlyOnly(t *testing.T) {
	cp := sampleCheckpoint()
	payload, err := Compress(cp)
	if err != nil {
		t.Fatalf("Compress: %v", err)
	}
	evidence, _ := LocalMock{}.NextStepEvidence(cp)
	cc := CompressedCheckpoint{
		ID:            cp.ID,
		SchemaVersion: cp.SchemaVersion,
		Payload:       payload,
		Evidence:      evidence,
	}

	replayer := &DryRunReplayer{}
	page, err := Restore(cc, replayer)
	if err != nil {
		t.Fatalf("Restore: %v", err)
	}
	if len(page.Replayed) != 1 || page.Replayed[0].StepID != "s1" {
		t.Fatalf("unexpected replayed: %+v", page.Replayed)
	}
	if len(page.Skipped) != 1 || page.Skipped[0].StepID != "s2" {
		t.Fatalf("unexpected skipped: %+v", page.Skipped)
	}
	if len(replayer.Calls) != 1 || replayer.Calls[0] != "s1" {
		t.Fatalf("replayer calls: %v", replayer.Calls)
	}
	if len(page.Evidence) != 2 || len(page.RecoveredTodos) != 2 {
		t.Fatalf("recovery page missing evidence/todos: %+v", page)
	}
}

func TestRestoreRejectsIncompatibleVersion(t *testing.T) {
	cc := CompressedCheckpoint{SchemaVersion: 7}
	if _, err := Restore(cc, &DryRunReplayer{}); err == nil {
		t.Fatal("expected version error on restore")
	}
}

func assertFileExists(t *testing.T, path string) {
	t.Helper()
	if path == "" {
		t.Fatal("expected non-empty file path")
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("file %s missing: %v", path, err)
	}
}

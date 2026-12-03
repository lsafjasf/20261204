package service

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"docparse/internal/detection"
	"docparse/internal/mock"
	"docparse/internal/model"
	"docparse/internal/parser"
	"docparse/internal/store"
)

func TestIngestFallsBackPersistsAndRollsBack(t *testing.T) {
	svc, stateStore := newTestService(t)
	view, err := svc.Ingest(context.Background(), "broken.txt", []byte("alpha\nbeta\n\xffgamma\ndelta\n"))
	if err != nil {
		t.Fatal(err)
	}
	run := view.CurrentRun
	if run.Status != model.RunCompatibilitySuccess {
		t.Fatalf("status = %q", run.Status)
	}
	if run.Primary.Failure == nil || run.Primary.Failure.Location.Line != 3 {
		t.Fatalf("primary failure = %+v", run.Primary.Failure)
	}
	if run.Compatibility == nil || run.Compatibility.Parser.ID != "text-compat" {
		t.Fatalf("compatibility = %+v", run.Compatibility)
	}
	if run.Selection.Compatibility.Version != "1.3.0" {
		t.Fatalf("selection = %+v", run.Selection)
	}
	if len(run.Selection.Rationale) < 4 || run.DiffSummary.Total == 0 {
		t.Fatalf("run = %+v", run)
	}

	stateBytes, err := os.ReadFile(stateStore.Path())
	if err != nil {
		t.Fatal(err)
	}
	var state model.State
	if err := json.Unmarshal(stateBytes, &state); err != nil {
		t.Fatal(err)
	}
	stored := state.Runs[run.ID]
	if stored == nil || stored.Primary.Failure.Location.Line != 3 || stored.Selection.Compatibility.Version != "1.3.0" {
		t.Fatalf("stored run = %+v", stored)
	}

	reparsed, err := svc.Reparse(context.Background(), view.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(reparsed.RunIDs) != 2 || reparsed.CurrentRun.Revision != 2 {
		t.Fatalf("reparsed = %+v", reparsed)
	}
	rolledBack, rollback, err := svc.Rollback(view.ID, "", "keep prior extraction")
	if err != nil {
		t.Fatal(err)
	}
	if rolledBack.CurrentRun.ID != run.ID || rollback.ToRunID != run.ID {
		t.Fatalf("rollback = %+v current = %s", rollback, rolledBack.CurrentRun.ID)
	}
	if len(rolledBack.Rollbacks) != 1 {
		t.Fatalf("rollbacks = %+v", rolledBack.Rollbacks)
	}
	review, err := svc.Review(view.ID)
	if err != nil {
		t.Fatal(err)
	}
	if review.Selection.Compatibility.ID != "text-compat" || review.DiffSummary.Total != run.DiffSummary.Total {
		t.Fatalf("review = %+v", review)
	}
}

func TestPrimarySuccessDoesNotUseCompatibility(t *testing.T) {
	svc, _ := newTestService(t)
	view, err := svc.Ingest(context.Background(), "ok.txt", []byte("alpha\nbeta\n"))
	if err != nil {
		t.Fatal(err)
	}
	run := view.CurrentRun
	if run.Status != model.RunPrimarySuccess {
		t.Fatalf("status = %q", run.Status)
	}
	if run.Compatibility != nil || run.Selection.Compatibility.ID != "" {
		t.Fatalf("unexpected compatibility use: %+v", run)
	}
	if run.DiffSummary.Total != 0 {
		t.Fatalf("diff = %+v", run.DiffSummary)
	}
}

type badAdvisor struct{}

func (badAdvisor) RecommendCompatibility(context.Context, mock.CompatibilityRequest) (mock.CompatibilityResponse, error) {
	return mock.CompatibilityResponse{
		Path: "compatibility",
		Parser: model.ParserRef{
			ID:      "pdf-primary",
			Version: "2.1.0",
			Kind:    model.ParserKindPrimary,
		},
		Source: "local-mock",
	}, nil
}

func TestInvalidCompatibilityRecommendationIsRejected(t *testing.T) {
	svc, _ := newTestService(t)
	svc.Advisor = badAdvisor{}
	view, err := svc.Ingest(context.Background(), "truncated.pdf", []byte("%PDF-1.4\n1 0 obj\n(hello)\n"))
	if err != nil {
		t.Fatal(err)
	}
	run := view.CurrentRun
	if run.Status != model.RunFailed {
		t.Fatalf("status = %q", run.Status)
	}
	if run.Compatibility != nil {
		t.Fatalf("invalid fallback was executed: %+v", run.Compatibility)
	}
	if run.Selection.Compatibility.ID != "" {
		t.Fatalf("invalid fallback was selected: %+v", run.Selection)
	}
}

func newTestService(t *testing.T) (*Service, *store.Store) {
	t.Helper()
	mockServer := httptest.NewServer(mock.Handler())
	t.Cleanup(mockServer.Close)
	stateStore, err := store.Open(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	client := mock.NewClient(mockServer.URL)
	detector := &detection.Detector{Recognizer: client, MockSource: mock.Source}
	svc := New(stateStore, detector, parser.NewRegistry(), client)
	return svc, stateStore
}

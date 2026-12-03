package store

import (
	"errors"
	"path/filepath"
	"testing"
	"time"

	"docparse/internal/model"
)

func TestStorePersistsRunsAndRollsBackPerDocument(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	stateStore, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	doc := model.Document{
		ID:       "doc_test",
		FileName: "sample.txt",
		Detection: model.Detection{
			Format: model.FormatText,
		},
	}
	first := testRun("run_first", 1)
	if _, err := stateStore.CreateDocument(doc, first); err != nil {
		t.Fatal(err)
	}
	second := testRun("run_second", 2)
	if _, err := stateStore.AppendRun("doc_test", second); err != nil {
		t.Fatal(err)
	}
	view, rollback, err := stateStore.Rollback("doc_test", "", "restore first revision")
	if err != nil {
		t.Fatal(err)
	}
	if rollback.FromRunID != "run_second" || rollback.ToRunID != "run_first" {
		t.Fatalf("rollback = %+v", rollback)
	}
	if view.CurrentRun.ID != "run_first" {
		t.Fatalf("current run = %s", view.CurrentRun.ID)
	}
	if len(view.Runs) != 2 || len(view.Rollbacks) != 1 {
		t.Fatalf("view = %+v", view)
	}

	reopened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	reopenedView, err := reopened.GetView("doc_test")
	if err != nil {
		t.Fatal(err)
	}
	if reopenedView.CurrentRun.ID != "run_first" || len(reopenedView.Rollbacks) != 1 {
		t.Fatalf("reopened view = %+v", reopenedView)
	}
}

func TestStoreRejectsRollbackWithoutPreviousRun(t *testing.T) {
	stateStore, err := Open(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := stateStore.CreateDocument(model.Document{ID: "doc_one"}, testRun("run_only", 1)); err != nil {
		t.Fatal(err)
	}
	_, _, err = stateStore.Rollback("doc_one", "", "")
	if !errors.Is(err, ErrNoPreviousRevision) {
		t.Fatalf("err = %v", err)
	}
}

func testRun(id string, revision int) model.Run {
	at := time.Now().UTC()
	return model.Run{
		ID:       id,
		Revision: revision,
		Status:   model.RunPrimarySuccess,
		Selection: model.ParserSelection{
			Primary: model.ParserRef{ID: "text-primary", Version: "2.2.0", Kind: model.ParserKindPrimary},
		},
		StartedAt:   at,
		CompletedAt: at,
	}
}

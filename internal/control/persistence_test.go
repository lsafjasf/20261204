package control

import (
	"os"
	"path/filepath"
	"testing"

	"takeover/internal/domain"
)

func TestJSONFilesPersistedAndReloaded(t *testing.T) {
	dir := t.TempDir()

	svc, err := NewService(dir)
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	session := createSession(t, svc)
	if _, err := svc.RecordAction(modelActor, session.ID, RecordActionInput{
		Name: "build", Status: domain.ActionCompleted,
	}); err != nil {
		t.Fatalf("RecordAction: %v", err)
	}
	if _, _, err := svc.Takeover(humanActor, session.ID, "hold"); err != nil {
		t.Fatalf("Takeover: %v", err)
	}

	// Each required collection must have its own JSON file.
	wantFiles := []string{
		"sessions.json",
		"completed_actions.json",
		"failure_reasons.json",
		"pending_approvals.json",
		"handover_records.json",
	}
	for _, name := range wantFiles {
		path := filepath.Join(dir, name)
		info, err := os.Stat(path)
		if err != nil {
			t.Fatalf("expected file %s: %v", name, err)
		}
		if info.Size() == 0 {
			t.Fatalf("file %s is empty", name)
		}
	}

	// A fresh service over the same directory must reload the state.
	reloaded, err := NewService(dir)
	if err != nil {
		t.Fatalf("reload NewService: %v", err)
	}
	got, err := reloaded.GetSession(session.ID)
	if err != nil {
		t.Fatalf("reloaded GetSession: %v", err)
	}
	if got.Control != domain.ControlHuman {
		t.Fatalf("reloaded control = %q, want human", got.Control)
	}
	if len(reloaded.Actions()) != 1 {
		t.Fatalf("reloaded actions = %d, want 1", len(reloaded.Actions()))
	}
	if len(reloaded.Approvals()) != 2 {
		t.Fatalf("reloaded approvals = %d, want 2", len(reloaded.Approvals()))
	}
	records, err := reloaded.SearchHandovers(humanActor, HandoverQuery{SessionID: session.ID})
	if err != nil {
		t.Fatalf("reloaded SearchHandovers: %v", err)
	}
	if len(records) != 1 {
		t.Fatalf("reloaded handover records = %d, want 1", len(records))
	}
}

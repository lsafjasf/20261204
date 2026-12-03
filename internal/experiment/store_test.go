package experiment

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestAssignmentIsDeterministicAndSessionStable(t *testing.T) {
	store := openTestStore(t)

	first, err := store.GetOrCreateSession("", "user-stable-001")
	if err != nil {
		t.Fatalf("create first session: %v", err)
	}
	if first.AssignmentBucket != assignmentBucket("user-stable-001") {
		t.Fatalf("unexpected assignment bucket: %d", first.AssignmentBucket)
	}

	again, err := store.GetOrCreateSession(first.ID, "user-stable-001")
	if err != nil {
		t.Fatalf("reload session: %v", err)
	}
	if again.Variant != first.Variant {
		t.Fatalf("session variant changed from %s to %s", first.Variant, again.Variant)
	}

	otherSession, err := store.GetOrCreateSession("", "user-stable-001")
	if err != nil {
		t.Fatalf("create another session for same user: %v", err)
	}
	if otherSession.Variant != first.Variant {
		t.Fatalf("same user received variant %s then %s", first.Variant, otherSession.Variant)
	}
}

func TestAssignmentUsesConfiguredTrafficProportion(t *testing.T) {
	const users = 2000
	var aCount int
	for i := 0; i < users; i++ {
		userID := "user-" + string(rune('A'+i%26)) + "-" + itoa(i)
		if assignedVariant(assignmentBucket(userID), 35) == VariantA {
			aCount++
		}
	}
	ratio := float64(aCount) / users
	if ratio < 0.30 || ratio > 0.40 {
		t.Fatalf("expected about 35%% in A, got %.2f%%", ratio*100)
	}
}

func TestVersionSwitchKeepsOldResultsAndPersistsJSON(t *testing.T) {
	store := openTestStore(t)
	session, err := store.GetOrCreateSession("", "user-version-switch")
	if err != nil {
		t.Fatalf("create session: %v", err)
	}

	first, firstReport, firstVersion, err := store.Ask(session.ID, "如何保证实验分流稳定？")
	if err != nil {
		t.Fatalf("ask first version: %v", err)
	}
	if firstVersion.ID != "v1" {
		t.Fatalf("expected v1, got %s", firstVersion.ID)
	}
	if first.Evidence.Coverage <= 0 {
		t.Fatal("evidence coverage was not recorded")
	}
	if firstReport.Decision != "insufficient_samples" {
		t.Fatalf("expected insufficient sample decision, got %s", firstReport.Decision)
	}

	newVersion, err := store.CreateVersion(
		"提高混合检索 TopK",
		RetrievalConfig{Strategy: "hybrid", TopK: 9},
		RetrievalConfig{Strategy: "lexical", TopK: 4},
		50,
	)
	if err != nil {
		t.Fatalf("switch version: %v", err)
	}
	if newVersion.ID != "v2" {
		t.Fatalf("expected v2, got %s", newVersion.ID)
	}

	second, _, secondVersion, err := store.Ask(session.ID, "样本不足时能判定优劣吗？")
	if err != nil {
		t.Fatalf("ask second version: %v", err)
	}
	if second.Variant != first.Variant {
		t.Fatal("version switch changed the session's experiment group")
	}
	if secondVersion.ID != newVersion.ID {
		t.Fatalf("expected result in %s, got %s", newVersion.ID, secondVersion.ID)
	}

	oldReadback, err := store.Readback("v1", 10)
	if err != nil {
		t.Fatalf("read v1: %v", err)
	}
	if len(oldReadback.Results) != 1 || oldReadback.Results[0].ID != first.ID {
		t.Fatal("old version result was not preserved")
	}
	newReadback, err := store.Readback("v2", 10)
	if err != nil {
		t.Fatalf("read v2: %v", err)
	}
	if len(newReadback.Results) != 1 || newReadback.Results[0].ID != second.ID {
		t.Fatal("new version result was not recorded")
	}

	assertPersistedResults(t, store.DataPath(), 2)
	reopened, err := Open(store.DataPath())
	if err != nil {
		t.Fatalf("reopen store: %v", err)
	}
	reopenedOld, err := reopened.Readback("v1", 10)
	if err != nil {
		t.Fatalf("read old version after reopen: %v", err)
	}
	if len(reopenedOld.Results) != 1 || reopenedOld.Results[0].Evidence.Coverage == 0 {
		t.Fatal("evidence coverage or old results were lost after restart")
	}
}

func TestSessionGroupSurvivesStoreRestart(t *testing.T) {
	store := openTestStore(t)
	session, err := store.GetOrCreateSession("", "user-restart")
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	reopened, err := Open(store.DataPath())
	if err != nil {
		t.Fatalf("reopen store: %v", err)
	}
	restored, err := reopened.GetOrCreateSession(session.ID, session.UserID)
	if err != nil {
		t.Fatalf("restore session: %v", err)
	}
	if restored.Variant != session.Variant {
		t.Fatalf("variant changed after restart from %s to %s", session.Variant, restored.Variant)
	}
}

func openTestStore(t *testing.T) *Store {
	t.Helper()
	path := filepath.Join(t.TempDir(), "experiments.json")
	store, err := Open(path)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	return store
}

func assertPersistedResults(t *testing.T, path string, expected int) {
	t.Helper()
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read persisted file: %v", err)
	}
	var state State
	if err := json.Unmarshal(content, &state); err != nil {
		t.Fatalf("decode persisted file: %v", err)
	}
	if len(state.Results) != expected {
		t.Fatalf("expected %d persisted results, got %d", expected, len(state.Results))
	}
	for _, result := range state.Results {
		if result.Evidence.Coverage <= 0 {
			t.Fatalf("result %s has no persisted evidence coverage", result.ID)
		}
	}
}

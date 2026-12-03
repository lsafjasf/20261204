package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"impacttrace/internal/model"
	"impacttrace/internal/store"
)

func TestCleanupProtectsRunningQueryAndResumesAfterFinish(t *testing.T) {
	svc, dir := newTestService(t, sampleState())

	outcome, err := svc.StartCleanup(1)
	if err != nil {
		t.Fatalf("StartCleanup: %v", err)
	}
	if outcome.Protected != 1 || outcome.Removed != 1 || outcome.Remaining != 2 {
		t.Fatalf("unexpected first batch: %+v", outcome)
	}
	if contains(outcome.Job.RemovedIDs, "cache-1") {
		t.Fatal("cache-1 is used by a running query and must not be removed")
	}
	if !contains(outcome.Job.ProtectedKeys, "k1") {
		t.Fatalf("protected key missing: %+v", outcome.Job.ProtectedKeys)
	}
	if outcome.Job.Status != model.CleanupRunning {
		t.Fatalf("job should remain resumable: %+v", outcome.Job)
	}

	if err := svc.FinishQuery("query-1"); err != nil {
		t.Fatalf("FinishQuery: %v", err)
	}
	outcome, err = svc.ResumeCleanup(outcome.Job.ID, 1)
	if err != nil {
		t.Fatalf("ResumeCleanup: %v", err)
	}
	if outcome.Remaining != 1 {
		t.Fatalf("expected one item after second batch: %+v", outcome)
	}
	outcome, err = svc.ResumeCleanup(outcome.Job.ID, 1)
	if err != nil {
		t.Fatalf("ResumeCleanup final: %v", err)
	}
	if outcome.Job.Status != model.CleanupCompleted || outcome.Remaining != 0 {
		t.Fatalf("cleanup should complete after query finishes: %+v", outcome)
	}
	if len(svc.Snapshot().Caches) != 0 {
		t.Fatal("all stale caches should be removed")
	}

	reopened, err := New(dir, Options{})
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	jobs := reopened.Snapshot().CleanupJobs
	if len(jobs) != 1 || jobs[0].Status != model.CleanupCompleted {
		t.Fatalf("cleanup snapshot was not persisted: %+v", jobs)
	}
}

func TestCleanupRestoresInBatches(t *testing.T) {
	svc, dir := newTestService(t, sampleState())
	if err := svc.FinishQuery("query-1"); err != nil {
		t.Fatalf("FinishQuery: %v", err)
	}
	cleanup, err := svc.StartCleanup(10)
	if err != nil {
		t.Fatalf("StartCleanup: %v", err)
	}
	if cleanup.Job.Status != model.CleanupCompleted || len(svc.Snapshot().Caches) != 0 {
		t.Fatalf("prepare cleanup failed: %+v", cleanup)
	}

	restore, err := svc.RestoreCleanup(cleanup.Job.ID, 1)
	if err != nil {
		t.Fatalf("RestoreCleanup first batch: %v", err)
	}
	if restore.Job.Status != model.CleanupRestoring || restore.Restored != 1 || restore.Remaining != 2 {
		t.Fatalf("unexpected first restore batch: %+v", restore)
	}
	restore, err = svc.RestoreCleanup(cleanup.Job.ID, 2)
	if err != nil {
		t.Fatalf("RestoreCleanup second batch: %v", err)
	}
	if restore.Job.Status != model.CleanupRestored || restore.Restored != 3 || restore.Remaining != 0 {
		t.Fatalf("unexpected final restore batch: %+v", restore)
	}
	if len(svc.Snapshot().Caches) != 3 {
		t.Fatal("all snapshot entries should be restored")
	}

	reopened, err := New(dir, Options{})
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	jobs := reopened.Snapshot().CleanupJobs
	if len(jobs) != 1 || jobs[0].Status != model.CleanupRestored {
		t.Fatalf("restore state was not persisted: %+v", jobs)
	}
}

func TestRunningQueriesPersistToJSON(t *testing.T) {
	svc, dir := newTestService(t, model.State{})
	query, err := svc.StartQuery("long query", []string{"cache-key"}, nil, nil)
	if err != nil {
		t.Fatalf("StartQuery: %v", err)
	}
	assertQueryFileHas(t, dir, query.ID, true)

	reopened, err := New(dir, Options{})
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	if len(reopened.Snapshot().RunningQueries) != 1 {
		t.Fatal("running query should survive restart")
	}
	if err := reopened.FinishQuery(query.ID); err != nil {
		t.Fatalf("FinishQuery: %v", err)
	}
	assertQueryFileHas(t, dir, query.ID, false)
}

func assertQueryFileHas(t *testing.T, dir, id string, want bool) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, store.QueriesFile))
	if err != nil {
		t.Fatalf("read query file: %v", err)
	}
	var queries []model.RunningQuery
	if err := json.Unmarshal(data, &queries); err != nil {
		t.Fatalf("decode query file: %v", err)
	}
	got := false
	for _, query := range queries {
		if query.ID == id {
			got = true
		}
	}
	if got != want {
		t.Fatalf("query %s present=%v, want %v; file=%s", id, got, want, data)
	}
}

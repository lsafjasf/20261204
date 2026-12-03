package task

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"longtask/internal/lease"
	"longtask/internal/store"
)

type harness struct {
	store  *store.Store
	leases *lease.Manager
	tasks  *Service
	now    time.Time
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	s, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	h := &harness{store: s, now: time.Unix(1_700_000_000, 0)}
	h.leases = lease.NewManager(s).WithClock(func() time.Time { return h.now })
	h.tasks = NewService(s, h.leases).WithClock(func() time.Time { return h.now })
	return h
}

func TestCancelCleansLeaseAndPendingSteps(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t)
		if _, err := h.tasks.Create("job", []string{"a", "b", "c"}); err != nil {
			t.Fatal(err)
		}
		g, err := h.leases.Acquire("job", "A", time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := h.tasks.StartStep("job", "A", g.FencingToken, 0); err != nil {
			t.Fatal(err)
		}
		if _, err := h.tasks.FinishStep("job", "A", g.FencingToken, 0, nil); err != nil {
			t.Fatal(err)
		}

		doc, err := h.tasks.Cancel("job", "user cancel")
		if err != nil {
			t.Fatal(err)
		}
		if doc.Status != StatusCanceled {
			t.Fatalf("status=%s", doc.Status)
		}
		want := []StepState{StepSucceeded, StepCanceled, StepCanceled}
		for i, st := range want {
			if doc.Steps[i].State != st {
				t.Fatalf("step %d state=%s want %s", i, doc.Steps[i].State, st)
			}
		}
		canceled, err := h.leases.IsCanceled("job")
		if err != nil || !canceled {
			t.Fatalf("lease canceled=%v err=%v", canceled, err)
		}
		if len(doc.PendingSteps()) != 0 {
			t.Fatalf("pending steps remain: %v", doc.PendingSteps())
		}
	})
}

func TestFencedWriteRejectedAfterTakeover(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t)
		if _, err := h.tasks.Create("job", []string{"a", "b"}); err != nil {
			t.Fatal(err)
		}
		a, err := h.leases.Acquire("job", "A", 10*time.Millisecond)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := h.tasks.MarkRunning("job", "A", a.FencingToken); err != nil {
			t.Fatal(err)
		}

		h.now = h.now.Add(11 * time.Millisecond)
		b, err := h.leases.Acquire("job", "B", 10*time.Millisecond)
		if err != nil {
			t.Fatal(err)
		}

		// Stale executor A with its old token cannot mutate task state.
		if _, err := h.tasks.StartStep("job", "A", a.FencingToken, 0); !errors.Is(err, lease.ErrFencingViolation) {
			t.Fatalf("stale write err=%v, want fencing violation", err)
		}
		// Current holder B writes cleanly.
		if _, err := h.tasks.StartStep("job", "B", b.FencingToken, 0); err != nil {
			t.Fatalf("current write: %v", err)
		}
	})
}

func TestMockRenewerInjectsFailureAndStopsHeartbeat(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t)
		if _, err := h.tasks.Create("job", []string{"a", "b", "c"}); err != nil {
			t.Fatal(err)
		}
		mock := NewMockRenewer(h.leases.AsRenewer()).FailNTimes(1)
		exec := &Executor{
			ID: "A", Leases: h.leases, Tasks: h.tasks,
			TTL: 30 * time.Millisecond, RenewEvery: 5 * time.Millisecond,
			Renewer: mock,
			Work: func(ctx context.Context, index int, name string) error {
				time.Sleep(3 * time.Millisecond) // bubble time, lets a tick fire
				return nil
			},
		}
		doc, err := exec.Run(context.Background(), "job")
		if err != nil {
			t.Fatalf("run: %v", err)
		}
		if mock.Calls() < 1 {
			t.Fatal("expected at least one renewal attempt")
		}
		if !errors.Is(mock.LastError(), ErrMockRenewal) {
			t.Fatalf("last error=%v, want mock renewal failure", mock.LastError())
		}
		if exec.Healthy() {
			t.Fatal("executor should report unhealthy after renewal failure")
		}
		if doc.Status != StatusSucceeded {
			t.Fatalf("status=%s, want succeeded", doc.Status)
		}
	})
}

func TestExecutorResumesIncompleteStepsAfterTakeover(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t)
		if _, err := h.tasks.Create("job", []string{"a", "b", "c"}); err != nil {
			t.Fatal(err)
		}

		// A acquires a short lease and completes only step 0 before the lease
		// is allowed to expire and B takes over.
		grantA, err := h.leases.Acquire("job", "A", 10*time.Millisecond)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := h.tasks.MarkRunning("job", "A", grantA.FencingToken); err != nil {
			t.Fatal(err)
		}
		if _, err := h.tasks.StartStep("job", "A", grantA.FencingToken, 0); err != nil {
			t.Fatal(err)
		}
		if _, err := h.tasks.FinishStep("job", "A", grantA.FencingToken, 0, nil); err != nil {
			t.Fatal(err)
		}

		// The lease expires and a new executor takes over the remaining steps.
		h.now = h.now.Add(40 * time.Millisecond)
		second := &Executor{
			ID: "B", Leases: h.leases, Tasks: h.tasks,
			TTL: time.Hour, RenewEvery: 10 * time.Millisecond,
			Work: func(ctx context.Context, index int, name string) error { return nil },
		}
		doc, err := second.Run(context.Background(), "job")
		if err != nil {
			t.Fatalf("takeover run: %v", err)
		}
		if doc.ExecutorID != "B" || doc.Status != StatusSucceeded {
			t.Fatalf("unexpected doc executor=%s status=%s", doc.ExecutorID, doc.Status)
		}
		for i, st := range doc.Steps {
			if st.State != StepSucceeded {
				t.Fatalf("step %d state=%s", i, st.State)
			}
		}
		records, _ := h.leases.Takeovers("job")
		if len(records) == 0 {
			t.Fatal("expected a takeover record")
		}
	})
}

package lease

import (
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"longtask/internal/store"
)

func TestAcquireThenExpiryTakeoverBumpsFencing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, err := store.Open(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = s.Close() })

		current := time.Unix(1_700_000_000, 0)
		m := NewManager(s).WithClock(func() time.Time { return current })

		a, err := m.Acquire("job", "A", 10*time.Millisecond)
		if err != nil {
			t.Fatal(err)
		}
		if a.FencingToken != 1 || a.TookOver {
			t.Fatalf("unexpected first grant %+v", a)
		}

		// A second executor cannot steal a still-valid lease.
		if _, err := m.Acquire("job", "B", 10*time.Millisecond); !errors.Is(err, ErrLeaseHeld) {
			t.Fatalf("err=%v, want ErrLeaseHeld", err)
		}

		// Time travels past the TTL inside the bubble.
		current = current.Add(11 * time.Millisecond)
		b, err := m.Acquire("job", "B", 10*time.Millisecond)
		if err != nil {
			t.Fatal(err)
		}
		if !b.TookOver || b.FencingToken != 2 {
			t.Fatalf("takeover grant=%+v", b)
		}

		// Old instance A's writes with token 1 must be rejected.
		err = m.CheckWritable("job", "A", a.FencingToken)
		if !errors.Is(err, ErrFencingViolation) {
			t.Fatalf("A write err=%v, want ErrFencingViolation", err)
		}

		// New holder B with token 2 is writable.
		if err := m.CheckWritable("job", "B", b.FencingToken); err != nil {
			t.Fatalf("B write err=%v", err)
		}

		records, err := m.Takeovers("job")
		if err != nil || len(records) != 1 {
			t.Fatalf("takeovers=%v err=%v", records, err)
		}
		if records[0].FromExecutor != "A" || records[0].ToExecutor != "B" ||
			records[0].FromToken != 1 || records[0].ToToken != 2 ||
			records[0].Reason != "expired" {
			t.Fatalf("unexpected takeover record %+v", records[0])
		}
	})
}

func TestRenewKeepsLeaseAndCancelBlocksAcquire(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, err := store.Open(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		current := time.Unix(1_700_000_000, 0)
		m := NewManager(s).WithClock(func() time.Time { return current })

		g, err := m.Acquire("job", "A", 10*time.Millisecond)
		if err != nil {
			t.Fatal(err)
		}
		current = current.Add(5 * time.Millisecond)
		if _, err := m.Renew("job", "A", g.FencingToken); err != nil {
			t.Fatal(err)
		}
		// Original expiry would have been reached now, but renewal extended it.
		current = current.Add(7 * time.Millisecond)
		if err := m.CheckWritable("job", "A", g.FencingToken); err != nil {
			t.Fatalf("renewed lease rejected: %v", err)
		}

		if err := m.Cancel("job"); err != nil {
			t.Fatal(err)
		}
		canceled, err := m.IsCanceled("job")
		if err != nil || !canceled {
			t.Fatalf("IsCanceled=%v err=%v", canceled, err)
		}
		if _, err := m.Acquire("job", "B", time.Millisecond); !errors.Is(err, ErrLeaseCanceled) {
			t.Fatalf("acquire after cancel err=%v, want ErrLeaseCanceled", err)
		}
		if _, err := m.Renew("job", "A", g.FencingToken); !errors.Is(err, ErrNotLeaseHolder) {
			t.Fatalf("renew after cancel err=%v, want ErrNotLeaseHolder", err)
		}
	})
}

func TestReleaseAllowsReacquireWithoutTakeoverRecord(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, err := store.Open(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		current := time.Unix(1_700_000_000, 0)
		m := NewManager(s).WithClock(func() time.Time { return current })

		g, err := m.Acquire("job", "A", 10*time.Millisecond)
		if err != nil {
			t.Fatal(err)
		}
		if err := m.Release("job", "A", g.FencingToken); err != nil {
			t.Fatal(err)
		}
		current = current.Add(time.Millisecond)
		g2, err := m.Acquire("job", "A", 10*time.Millisecond)
		if err != nil {
			t.Fatal(err)
		}
		if g2.TookOver || g2.FencingToken != 2 {
			t.Fatalf("reacquire grant=%+v", g2)
		}
		records, _ := m.Takeovers("job")
		if len(records) != 0 {
			t.Fatalf("clean release must not log a takeover, got %v", records)
		}
	})
}

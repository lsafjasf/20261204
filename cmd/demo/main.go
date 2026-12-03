// Command demo runs an end-to-end scenario against the local JSON backend:
// lease expiry takeover, fencing rejection, user cancellation and a mocked
// lease-renewal failure. No network or third-party dependencies are used.
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"longtask/internal/lease"
	"longtask/internal/store"
	"longtask/internal/task"
)

func main() {
	dir, err := os.MkdirTemp("", "longtask-demo-")
	must(err)
	st, err := store.Open(dir)
	must(err)
	defer st.Close()

	now := time.Now()
	clock := func() time.Time { return now }
	leases := lease.NewManager(st).WithClock(clock)
	tasks := task.NewService(st, leases).WithClock(clock)

	fmt.Println("== 1. create task with 4 steps ==")
	_, err = tasks.Create("job-1", []string{"fetch", "validate", "transform", "publish"})
	must(err)

	fmt.Println("== 2. executor A acquires lease (token 1) ==")
	grantA, err := leases.Acquire("job-1", "executor-A", 50*time.Millisecond)
	must(err)
	fmt.Printf("   A token=%d expires=%s\n", grantA.FencingToken, grantA.ExpiresAt.Format("15:04:05.000"))

	fmt.Println("== 3. A starts step 0 with its fencing token ==")
	_, err = tasks.StartStep("job-1", "executor-A", grantA.FencingToken, 0)
	must(err)
	_, err = tasks.FinishStep("job-1", "executor-A", grantA.FencingToken, 0, nil)
	must(err)

	fmt.Println("== 4. lease expires; executor B takes over ==")
	now = now.Add(60 * time.Millisecond)
	grantB, err := leases.Acquire("job-1", "executor-B", 50*time.Millisecond)
	must(err)
	fmt.Printf("   B token=%d tookOver=%v\n", grantB.FencingToken, grantB.TookOver)

	fmt.Println("== 5. stale write from A must be rejected by fencing ==")
	_, err = tasks.StartStep("job-1", "executor-A", grantA.FencingToken, 1)
	fmt.Printf("   A write err = %v (fencing violation: %v)\n", err, errors.Is(err, lease.ErrFencingViolation))

	fmt.Println("== 6. B continues from the next pending step ==")
	_, err = tasks.StartStep("job-1", "executor-B", grantB.FencingToken, 1)
	must(err)
	_, err = tasks.FinishStep("job-1", "executor-B", grantB.FencingToken, 1, nil)
	must(err)

	fmt.Println("== 7. user cancels: lease dropped, pending steps cleaned ==")
	canceled, err := tasks.Cancel("job-1", "user clicked cancel")
	must(err)
	for _, step := range canceled.Steps {
		fmt.Printf("   step %-9s -> %s\n", step.Name, step.State)
	}
	_, err = leases.Acquire("job-1", "executor-C", 50*time.Millisecond)
	fmt.Printf("   reacquire after cancel err = %v\n", err)

	fmt.Println("== 8. takeover record retained as JSON ==")
	records, err := leases.Takeovers("job-1")
	must(err)
	for _, rec := range records {
		fmt.Printf("   %s -> %s token %d->%d reason=%s\n",
			rec.FromExecutor, rec.ToExecutor, rec.FromToken, rec.ToToken, rec.Reason)
	}

	fmt.Println("== 9. mocked renewal failure on a fresh task ==")
	_, err = tasks.Create("job-2", []string{"a", "b"})
	must(err)
	mock := task.NewMockRenewer(leases.AsRenewer()).FailNTimes(1)
	exec := &task.Executor{
		ID: "executor-mock", Leases: leases, Tasks: tasks,
		TTL: 100 * time.Millisecond, RenewEvery: time.Millisecond,
		Renewer: mock,
		Work: func(ctx context.Context, index int, name string) error {
			time.Sleep(3 * time.Millisecond)
			return nil
		},
	}
	_, _ = exec.Run(context.Background(), "job-2")
	fmt.Printf("   renewal attempts=%d healthy=%v lastErr=%v\n",
		mock.Calls(), exec.Healthy(), mock.LastError())

	fmt.Printf("\nJSON backend directory: %s\n", dir)
	fmt.Println("inspect: find", dir, "-name '*.json' | sort")
}

func must(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, "fatal:", err)
		os.Exit(1)
	}
}

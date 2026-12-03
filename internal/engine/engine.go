package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"sync"
	"time"
)

// sharedCall is one real tool execution. Tasks issuing the same
// tool+args attach to it, so duplicate-parameter calls run only once.
type sharedCall struct {
	owner  string
	tool   string
	args   map[string]any
	ctx    context.Context
	cancel context.CancelFunc
	done   chan struct{}
	refs   int
	result any
	err    error
}

type task struct {
	spec   TaskSpec
	state  TaskState
	ctx    context.Context
	cancel context.CancelFunc
	call   *sharedCall
}

// Engine schedules a dependency plan: independent tasks run in parallel
// under a concurrency limit, dependents start only after their
// dependencies succeed, and cancellation propagates from the root
// context to every subtask (or to a single subtask independently).
type Engine struct {
	exec  Executor
	store *StateStore
	sem   chan struct{}

	mu         sync.Mutex
	cond       *sync.Cond
	tasks      map[string]*task
	order      []string
	calls      map[string]*sharedCall
	active     int
	rootCtx    context.Context
	rootCancel context.CancelFunc
	wg         sync.WaitGroup
}

func New(exec Executor, store *StateStore, concurrency int) *Engine {
	if concurrency < 1 {
		concurrency = 1
	}
	e := &Engine{
		exec:  exec,
		store: store,
		sem:   make(chan struct{}, concurrency),
		tasks: map[string]*task{},
		calls: map[string]*sharedCall{},
	}
	e.cond = sync.NewCond(&e.mu)
	return e
}

// dedupKey identifies a tool call by tool name plus canonical args
// (encoding/json sorts map keys, so argument order does not matter).
func dedupKey(tool string, args map[string]any) string {
	raw, _ := json.Marshal(args)
	return tool + "|" + string(raw)
}

// Run executes the plan to completion and returns the merged summary.
// It must be called exactly once per Engine.
func (e *Engine) Run(ctx context.Context, plan Plan) (Summary, error) {
	e.rootCtx, e.rootCancel = context.WithCancel(ctx)
	defer e.rootCancel()
	started := time.Now()

	e.mu.Lock()
	for _, spec := range plan.Tasks {
		if spec.ID == "" {
			e.mu.Unlock()
			return Summary{}, fmt.Errorf("plan %q: task with empty id", plan.Name)
		}
		if _, dup := e.tasks[spec.ID]; dup {
			e.mu.Unlock()
			return Summary{}, fmt.Errorf("plan %q: duplicate task id %q", plan.Name, spec.ID)
		}
		t := &task{spec: spec}
		t.state = TaskState{ID: spec.ID, Tool: spec.Tool, Args: spec.Args, Deps: spec.Deps, Status: StatusPending}
		t.ctx, t.cancel = context.WithCancel(e.rootCtx)
		e.tasks[spec.ID] = t
		e.order = append(e.order, spec.ID)
		e.persistLocked(t)
	}
	for _, id := range e.order {
		for _, dep := range e.tasks[id].spec.Deps {
			if _, ok := e.tasks[dep]; !ok {
				e.mu.Unlock()
				return Summary{}, fmt.Errorf("plan %q: task %q depends on unknown task %q", plan.Name, id, dep)
			}
		}
	}
	e.scheduleLocked()
	e.mu.Unlock()

	e.wg.Wait()
	sum := e.buildSummary(plan.Name, started)
	if err := e.store.SaveSummary(sum); err != nil {
		log.Printf("engine: save summary: %v", err)
	}
	return sum, nil
}

// CancelAll propagates a user cancel to every subtask.
func (e *Engine) CancelAll() {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.rootCancel != nil {
		e.rootCancel()
	}
	e.cond.Broadcast()
}

// CancelTask independently cancels one subtask. Siblings keep running;
// its dependents are marked skipped. Returns false if the task is
// unknown or already in a terminal state.
func (e *Engine) CancelTask(id string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	t, ok := e.tasks[id]
	if !ok {
		return false
	}
	switch t.state.Status {
	case StatusPending:
		e.transitionLocked(t, StatusCanceled, "independent cancel before start")
		return true
	case StatusRunning, StatusDeduped:
		t.cancel()
		return true
	}
	return false
}

package saga

import (
	"fmt"
	"sync"
	"time"
)

// ToolFunc is a locally mocked tool implementation.
type ToolFunc func(args map[string]any) error

// Effect is one journaled side effect produced by a mock tool.
type Effect struct {
	Seq       int            `json:"seq"`
	Tool      string         `json:"tool"`
	Key       string         `json:"key"`
	Args      map[string]any `json:"args"`
	At        time.Time      `json:"at"`
	Duplicate bool           `json:"duplicate"`
}

type seenEntry struct {
	tool string
	at   time.Time
}

// MockRuntime is a local stand-in for an external tool platform.
// It enforces idempotency keys: a repeated key never produces a second
// side effect, and failures can be injected deterministically.
type MockRuntime struct {
	mu       sync.Mutex
	tools    map[string]ToolFunc
	seen     map[string]seenEntry
	effects  []Effect
	failNext map[string]string // tool -> error message for its next invocation
}

func NewMockRuntime() *MockRuntime {
	return &MockRuntime{
		tools:    make(map[string]ToolFunc),
		seen:     make(map[string]seenEntry),
		failNext: make(map[string]string),
	}
}

// Register adds a mocked tool.
func (r *MockRuntime) Register(tool string, fn ToolFunc) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.tools[tool] = fn
}

// FailNext makes the next invocation of tool fail with msg.
func (r *MockRuntime) FailNext(tool, msg string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.failNext[tool] = msg
}

// Invoke calls a tool under the given idempotency key.
// A key that was already processed is a no-op (duplicate-skipped),
// proving no duplicate side effects are created on retries.
func (r *MockRuntime) Invoke(tool, key string, args map[string]any) (duplicate bool, err error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if _, ok := r.seen[key]; ok {
		r.effects = append(r.effects, Effect{
			Seq: len(r.effects) + 1, Tool: tool, Key: key,
			Args: cloneArgs(args), At: time.Now(), Duplicate: true,
		})
		return true, nil
	}

	fn, ok := r.tools[tool]
	if !ok {
		return false, fmt.Errorf("tool %q is not registered in mock runtime", tool)
	}
	if msg, fail := r.failNext[tool]; fail {
		delete(r.failNext, tool)
		return false, fmt.Errorf("%s", msg)
	}

	if err := fn(cloneArgs(args)); err != nil {
		return false, err
	}

	r.seen[key] = seenEntry{tool: tool, at: time.Now()}
	r.effects = append(r.effects, Effect{
		Seq: len(r.effects) + 1, Tool: tool, Key: key,
		Args: cloneArgs(args), At: time.Now(),
	})
	return false, nil
}

// Effects returns a snapshot of the side-effect journal.
func (r *MockRuntime) Effects() []Effect {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]Effect, len(r.effects))
	copy(out, r.effects)
	return out
}

// SeenKeys reports every idempotency key already processed.
func (r *MockRuntime) SeenKeys() map[string]bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make(map[string]bool, len(r.seen))
	for k := range r.seen {
		out[k] = true
	}
	return out
}

func cloneArgs(in map[string]any) map[string]any {
	out := make(map[string]any, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

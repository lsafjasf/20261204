// Package mock provides the local stand-in for the agent backend:
// it hands out the dependency action plan and serves tool responses.
package mock

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"toolengine/internal/engine"
)

// Plan returns the dependency action plan used by the demo run.
//
//	fetch_user ─┐
//	            ├─> build_profile ─> render_page
//	orders_a ───┤        (fetch_recs fails -> partial failure demo)
//	orders_b ───┘  (duplicate of orders_a: same tool+args, runs once)
//	fetch_recs ──> recommendations (skipped when fetch_recs fails)
func Plan() engine.Plan {
	return engine.Plan{
		Name: "user-dashboard",
		Tasks: []engine.TaskSpec{
			{ID: "fetch_user", Tool: "fetch_user", Args: map[string]any{"uid": "u-0049"}},
			{ID: "orders_a", Tool: "fetch_orders", Args: map[string]any{"uid": "u-0049", "limit": 5}},
			{ID: "orders_b", Tool: "fetch_orders", Args: map[string]any{"limit": 5, "uid": "u-0049"}},
			{ID: "fetch_recs", Tool: "fetch_recommendations", Args: map[string]any{"uid": "u-0049"}},
			{ID: "build_profile", Tool: "build_profile", Deps: []string{"fetch_user", "orders_a", "orders_b"}},
			{ID: "recommendations", Tool: "rank_recommendations", Deps: []string{"fetch_recs"}},
			{ID: "render_page", Tool: "render_page", Deps: []string{"build_profile"}},
		},
	}
}

// Executor simulates tool backends with deterministic latency and one
// configured failure. It counts real executions so dedup is verifiable.
type Executor struct {
	mu       sync.Mutex
	execNums map[string]int
	// FailTools lists tool names that always return an error.
	FailTools map[string]bool
	// Latency per tool; missing entries default to 120ms.
	Latency map[string]time.Duration
}

func NewExecutor() *Executor {
	return &Executor{
		execNums:  map[string]int{},
		FailTools: map[string]bool{"fetch_recommendations": true},
		Latency: map[string]time.Duration{
			"fetch_user":            150 * time.Millisecond,
			"fetch_orders":          250 * time.Millisecond,
			"fetch_recommendations": 100 * time.Millisecond,
			"build_profile":         80 * time.Millisecond,
			"rank_recommendations":  80 * time.Millisecond,
			"render_page":           80 * time.Millisecond,
		},
	}
}

func (e *Executor) ExecCount() map[string]int {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := make(map[string]int, len(e.execNums))
	for k, v := range e.execNums {
		out[k] = v
	}
	return out
}

func (e *Executor) Call(ctx context.Context, tool string, args map[string]any) (any, error) {
	e.mu.Lock()
	e.execNums[tool]++
	lat := e.Latency[tool]
	if lat == 0 {
		lat = 120 * time.Millisecond
	}
	fail := e.FailTools[tool]
	e.mu.Unlock()

	timer := time.NewTimer(lat)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-timer.C:
	}

	if fail {
		return nil, fmt.Errorf("mock: tool %q upstream returned 503", tool)
	}
	switch tool {
	case "fetch_user":
		return map[string]any{"uid": args["uid"], "name": "Ada Lovelace", "tier": "gold"}, nil
	case "fetch_orders":
		return map[string]any{"uid": args["uid"], "orders": []string{"o-1", "o-2", "o-3"}}, nil
	case "fetch_recommendations":
		return map[string]any{"items": []string{"r-7", "r-9"}}, nil
	case "build_profile":
		return map[string]any{"profile": "gold:Ada Lovelace", "orderCount": 3}, nil
	case "rank_recommendations":
		return map[string]any{"ranked": []string{"r-9", "r-7"}}, nil
	case "render_page":
		return map[string]any{"html": "<page>profile+orders</page>"}, nil
	}
	return nil, errors.New("mock: unknown tool " + tool)
}

package main

import (
	"fmt"
	"sync"
	"time"
)

// Router pins every request to a config snapshot (request isolation),
// executes it against the mock backend, and on failure rolls the model
// back to the previous config while preserving the unfinished request.
type Router struct {
	store *Store
	mock  *MockClient

	mu         sync.Mutex
	assignment map[string]string // model name -> active version ID
	previous   map[string]string // model name -> last replaced version ID
}

func NewRouter(s *Store, m *MockClient) *Router {
	return &Router{
		store:      s,
		mock:       m,
		assignment: map[string]string{},
		previous:   map[string]string{},
	}
}

// Assign shifts new traffic for a model to a version. In-flight
// requests keep their own snapshot, so isolation is preserved.
func (r *Router) Assign(model, versionID string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if cur, ok := r.assignment[model]; ok && cur != versionID {
		r.previous[model] = cur
	}
	r.assignment[model] = versionID
}

func (r *Router) snapshot(model string) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.assignment[model]
}

// Handle executes one isolated request. On failure it rolls the model
// back to the previous config, retries nothing, and preserves the
// unfinished request payload in the rollback record.
func (r *Router) Handle(requestID, model, prompt string) (*IsolationRecord, error) {
	versionID := r.snapshot(model)
	if versionID == "" {
		return nil, fmt.Errorf("no version assigned for model %q", model)
	}
	rec := IsolationRecord{
		ID:        fmt.Sprintf("iso-%d", time.Now().UnixNano()),
		RequestID: requestID,
		Model:     model,
		VersionID: versionID,
		Prompt:    prompt,
		Outcome:   "pending",
		StartedAt: time.Now(),
	}
	resp, err := r.mock.Execute(versionID, prompt)
	rec.FinishedAt = time.Now()
	if err == nil {
		rec.Outcome = "success"
		rec.Response = resp
		if uerr := r.store.Update(func(d *storeData) error {
			d.Isolations = append(d.Isolations, rec)
			return nil
		}); uerr != nil {
			return nil, uerr
		}
		return &rec, nil
	}

	// Failure path: roll back to the old config, keep the request.
	rec.Outcome = "rolled_back"
	r.mu.Lock()
	old := r.previous[model]
	if old != "" {
		r.assignment[model] = old
	}
	r.mu.Unlock()
	if old == "" {
		rec.Outcome = "failed"
	}
	rb := RollbackRecord{
		ID:               fmt.Sprintf("rb-%d", time.Now().UnixNano()),
		RequestID:        requestID,
		Model:            model,
		FromVersionID:    versionID,
		ToVersionID:      old,
		Reason:           err.Error(),
		PreservedRequest: prompt,
		At:               time.Now(),
	}
	if uerr := r.store.Update(func(d *storeData) error {
		d.Isolations = append(d.Isolations, rec)
		d.Rollbacks = append(d.Rollbacks, rb)
		return nil
	}); uerr != nil {
		return nil, uerr
	}
	return &rec, fmt.Errorf("request failed, rolled back to %s: %w", old, err)
}

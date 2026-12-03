package store

import (
	"fmt"

	"promptgate/internal/mock"
)

func (s *Store) Simulate(id, scenario string) (mock.Result, error) {
	s.mu.RLock()
	t, ok := s.drafts[id]
	renamed := s.renamedLocked(id)
	s.mu.RUnlock()
	if !ok {
		return mock.Result{}, fmt.Errorf("template %q does not exist", id)
	}
	if len(t.Examples) == 0 && (scenario == "stale_example" || scenario == "type_mismatch") {
		return mock.Result{}, fmt.Errorf("template %q has no examples to simulate", id)
	}
	return mock.Simulate(t, scenario, renamed)
}

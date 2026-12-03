package store

import (
	"sort"

	"wfupgrade/internal/types"
)

// PutManualTask inserts or updates a manual-queue task.
func (s *Store) PutManualTask(task types.ManualTask) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tasks[task.ID] = task
	return s.writeJSON("manual_tasks.json", s.tasks)
}

// GetManualTask returns one task.
func (s *Store) GetManualTask(id string) (types.ManualTask, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	task, ok := s.tasks[id]
	return task, ok
}

// ListManualTasks returns all tasks, pending first then by creation time.
func (s *Store) ListManualTasks() []types.ManualTask {
	s.mu.RLock()
	defer s.mu.RUnlock()
	result := make([]types.ManualTask, 0, len(s.tasks))
	for _, task := range s.tasks {
		result = append(result, task)
	}
	sort.Slice(result, func(i, j int) bool {
		if (result[i].Status == types.ManualPending) != (result[j].Status == types.ManualPending) {
			return result[i].Status == types.ManualPending
		}
		return result[i].CreatedAt.Before(result[j].CreatedAt)
	})
	return result
}

// PutSimulation stores a migration simulation report as JSON.
func (s *Store) PutSimulation(simulation types.MigrationSimulation) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.simulations[simulation.ID] = simulation
	return s.writeJSON("simulations.json", s.simulations)
}

// GetSimulation returns one stored simulation.
func (s *Store) GetSimulation(id string) (types.MigrationSimulation, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	simulation, ok := s.simulations[id]
	return simulation, ok
}

// ListSimulations returns all simulations, newest first.
func (s *Store) ListSimulations() []types.MigrationSimulation {
	s.mu.RLock()
	defer s.mu.RUnlock()
	result := make([]types.MigrationSimulation, 0, len(s.simulations))
	for _, simulation := range s.simulations {
		result = append(result, simulation)
	}
	sort.Slice(result, func(i, j int) bool {
		return result[i].CreatedAt.After(result[j].CreatedAt)
	})
	return result
}

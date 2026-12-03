package store

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"

	"wfupgrade/internal/types"
)

// PutInstance inserts or replaces the current view of an instance.
func (s *Store) PutInstance(instance *types.Instance) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	stored := deepCopyInstance(instance)
	s.instances[instance.ID] = &stored
	return s.writeJSON("instances.json", s.instances)
}

// GetInstance returns a copy of one instance.
func (s *Store) GetInstance(id string) (types.Instance, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	instance, ok := s.instances[id]
	if !ok {
		return types.Instance{}, false
	}
	return deepCopyInstance(instance), true
}

func deepCopyInstance(source *types.Instance) types.Instance {
	clone := *source
	clone.NodeStates = make(map[string]types.NodeState, len(source.NodeStates))
	for key, state := range source.NodeStates {
		stateCopy := state
		if state.StartedAt != nil {
			started := *state.StartedAt
			stateCopy.StartedAt = &started
		}
		if state.FinishedAt != nil {
			finished := *state.FinishedAt
			stateCopy.FinishedAt = &finished
		}
		if state.Output != nil {
			stateCopy.Output = deepCopyMap(state.Output)
		}
		clone.NodeStates[key] = stateCopy
	}
	if source.Input != nil {
		clone.Input = deepCopyMap(source.Input)
	}
	if source.FinishedAt != nil {
		finished := *source.FinishedAt
		clone.FinishedAt = &finished
	}
	return clone
}

func deepCopyMap(source map[string]any) map[string]any {
	clone := make(map[string]any, len(source))
	for key, value := range source {
		if nested, ok := value.(map[string]any); ok {
			clone[key] = deepCopyMap(nested)
			continue
		}
		clone[key] = value
	}
	return clone
}

// ListInstances returns instances ordered by start time.
func (s *Store) ListInstances() []types.Instance {
	s.mu.RLock()
	defer s.mu.RUnlock()
	result := make([]types.Instance, 0, len(s.instances))
	for _, instance := range s.instances {
		result = append(result, deepCopyInstance(instance))
	}
	sort.Slice(result, func(i, j int) bool {
		return result[i].StartedAt.Before(result[j].StartedAt)
	})
	return result
}

// AppendHistory appends one event to the JSONL log. The log is opened in
// append-only mode; no code path ever truncates or rewrites it.
func (s *Store) AppendHistory(event types.HistoryEvent) (types.HistoryEvent, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.historySeq++
	event.Seq = s.historySeq
	if event.At.IsZero() {
		event.At = nowUTC()
	}
	data, err := json.Marshal(event)
	if err != nil {
		s.historySeq--
		return types.HistoryEvent{}, err
	}

	file, err := os.OpenFile(
		filepath.Join(s.dir, "history.jsonl"),
		os.O_APPEND|os.O_CREATE|os.O_WRONLY,
		0o600,
	)
	if err != nil {
		s.historySeq--
		return types.HistoryEvent{}, err
	}
	defer file.Close()

	if _, err := file.Write(append(data, '\n')); err != nil {
		s.historySeq--
		return types.HistoryEvent{}, err
	}
	return event, nil
}

// ReadHistory replays the full append-only history log.
func (s *Store) ReadHistory() ([]types.HistoryEvent, error) {
	s.mu.RLock()
	path := filepath.Join(s.dir, "history.jsonl")
	s.mu.RUnlock()

	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var events []types.HistoryEvent
	for _, line := range splitLines(data) {
		if len(line) == 0 {
			continue
		}
		var event types.HistoryEvent
		if err := json.Unmarshal(line, &event); err != nil {
			return nil, err
		}
		events = append(events, event)
	}
	return events, nil
}

func splitLines(data []byte) [][]byte {
	var lines [][]byte
	start := 0
	for index, b := range data {
		if b == '\n' {
			lines = append(lines, data[start:index])
			start = index + 1
		}
	}
	if start < len(data) {
		lines = append(lines, data[start:])
	}
	return lines
}

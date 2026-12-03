package store

import (
	"fmt"
	"path/filepath"
	"sort"

	"wfupgrade/internal/types"
)

// SaveDefinition writes a new immutable version snapshot. Re-saving the same
// workflow/version is rejected so old workflow snapshots can never be
// overwritten or rewritten.
func (s *Store) SaveDefinition(definition types.Definition) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if versions, ok := s.definitions[definition.ID]; ok {
		if _, exists := versions[definition.Version]; exists {
			return fmt.Errorf("%w: %s v%d", ErrSnapshotExists, definition.ID, definition.Version)
		}
	}

	name := fmt.Sprintf("%s-v%d.json", definition.ID, definition.Version)
	if err := s.writeJSON(filepath.Join("definitions", name), definition); err != nil {
		return err
	}
	if s.definitions[definition.ID] == nil {
		s.definitions[definition.ID] = map[int]types.Definition{}
	}
	s.definitions[definition.ID][definition.Version] = definition

	if current, ok := s.latest[definition.ID]; !ok || definition.Version > current {
		s.latest[definition.ID] = definition.Version
	}
	return s.writeJSON("meta.json", meta{LatestVersions: s.latest})
}

// GetDefinition returns one version snapshot.
func (s *Store) GetDefinition(workflowID string, version int) (types.Definition, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	versions, ok := s.definitions[workflowID]
	if !ok {
		return types.Definition{}, false
	}
	definition, ok := versions[version]
	return definition, ok
}

// LatestVersion returns the newest stored version of a workflow.
func (s *Store) LatestVersion(workflowID string) (int, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	version, ok := s.latest[workflowID]
	return version, ok
}

// ListDefinitions returns all snapshots of one workflow, newest first.
func (s *Store) ListDefinitions(workflowID string) []types.Definition {
	s.mu.RLock()
	defer s.mu.RUnlock()
	versions, ok := s.definitions[workflowID]
	if !ok {
		return nil
	}
	result := make([]types.Definition, 0, len(versions))
	for _, definition := range versions {
		result = append(result, definition)
	}
	sort.Slice(result, func(i, j int) bool {
		return result[i].Version > result[j].Version
	})
	return result
}

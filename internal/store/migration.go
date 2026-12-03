package store

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"promptgate/internal/model"
	"promptgate/internal/template"
)

func (s *Store) migrationsDir(id string) string {
	return filepath.Join(s.templateDir(id), "migrations")
}

func (s *Store) Rename(id, oldName, newName, version string) (model.Template, model.Migration, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.drafts[id]
	if !ok {
		return model.Template{}, model.Migration{}, fmt.Errorf("template %q does not exist", id)
	}
	if version == "" {
		version = t.Version
	}
	if !ValidName(version) {
		return model.Template{}, model.Migration{}, fmt.Errorf("invalid version %q", version)
	}
	result, err := template.Rename(t, oldName, newName, version)
	if err != nil {
		return model.Template{}, model.Migration{}, err
	}
	if result.Migration.FromVersion == "" {
		result.Migration.FromVersion = s.latestVersionLocked(id)
	}
	upd := result.Template
	upd.UpdatedAt = model.Now()
	if err := os.MkdirAll(s.migrationsDir(id), 0o755); err != nil {
		return model.Template{}, model.Migration{}, err
	}
	if err := s.writeJSON(filepath.Join(s.templateDir(id), "draft.json"), upd); err != nil {
		return model.Template{}, model.Migration{}, err
	}
	list, err := s.migrationsForVersionLocked(id, version)
	if err != nil {
		return model.Template{}, model.Migration{}, err
	}
	list = append(list, result.Migration)
	if err := s.writeJSON(filepath.Join(s.migrationsDir(id), version+".json"), list); err != nil {
		return model.Template{}, model.Migration{}, err
	}
	s.drafts[id] = upd
	return upd, result.Migration, nil
}

func (s *Store) migrationsForVersionLocked(id, version string) ([]model.Migration, error) {
	var list []model.Migration
	err := s.readJSON(filepath.Join(s.migrationsDir(id), version+".json"), &list)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	return list, err
}

func (s *Store) Migrations(id string) ([]model.Migration, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if _, ok := s.drafts[id]; !ok {
		return nil, fmt.Errorf("template %q does not exist", id)
	}
	return s.migrationsLocked(id)
}

func (s *Store) migrationsLocked(id string) ([]model.Migration, error) {
	entries, err := os.ReadDir(s.migrationsDir(id))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []model.Migration
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		var list []model.Migration
		if err := s.readJSON(filepath.Join(s.migrationsDir(id), entry.Name()), &list); err != nil {
			return nil, err
		}
		out = append(out, list...)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].RenamedAt > out[j].RenamedAt })
	return out, nil
}

func (s *Store) renamedLocked(id string) map[string]string {
	mig, err := s.migrationsLocked(id)
	if err != nil {
		return nil
	}
	renamed := map[string]string{}
	for _, m := range mig {
		for old, next := range m.Mapping {
			renamed[old] = next
		}
	}
	if len(renamed) == 0 {
		return nil
	}
	return renamed
}

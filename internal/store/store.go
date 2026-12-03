package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"sync"

	"promptgate/internal/model"
	"promptgate/internal/template"
)

var safeNameRe = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)

type Store struct {
	dir    string
	mu     sync.RWMutex
	drafts map[string]model.Template
}

func New(dir string) (*Store, error) {
	if dir == "" {
		dir = "data"
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Join(abs, "templates"), 0o755); err != nil {
		return nil, err
	}
	return &Store{dir: abs, drafts: map[string]model.Template{}}, nil
}

func (s *Store) Dir() string { return s.dir }

func ValidName(s string) bool { return safeNameRe.MatchString(s) }

func (s *Store) templateDir(id string) string {
	return filepath.Join(s.dir, "templates", id)
}

func (s *Store) LoadOrSeed(seeds []model.Template) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, seed := range seeds {
		if !ValidName(seed.ID) {
			return fmt.Errorf("invalid template id %q", seed.ID)
		}
		path := filepath.Join(s.templateDir(seed.ID), "draft.json")
		raw, err := os.ReadFile(path)
		if err == nil {
			var t model.Template
			if err := json.Unmarshal(raw, &t); err != nil {
				return fmt.Errorf("read draft %s: %w", path, err)
			}
			s.drafts[seed.ID] = t
			continue
		}
		if !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if err := os.MkdirAll(s.templateDir(seed.ID), 0o755); err != nil {
			return err
		}
		if err := s.writeJSON(path, seed); err != nil {
			return err
		}
		s.drafts[seed.ID] = seed
	}
	return nil
}

func (s *Store) List() []model.Template {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]model.Template, 0, len(s.drafts))
	for _, t := range s.drafts {
		out = append(out, t)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func (s *Store) Get(id string) (model.Template, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	t, ok := s.drafts[id]
	return t, ok
}

func (s *Store) SaveDraft(t model.Template) (model.Template, error) {
	if !ValidName(t.ID) {
		return model.Template{}, fmt.Errorf("invalid template id %q", t.ID)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	t.UpdatedAt = model.Now()
	if _, ok := s.drafts[t.ID]; !ok {
		return model.Template{}, fmt.Errorf("template %q does not exist", t.ID)
	}
	if err := os.MkdirAll(s.templateDir(t.ID), 0o755); err != nil {
		return model.Template{}, err
	}
	if err := s.writeJSON(filepath.Join(s.templateDir(t.ID), "draft.json"), t); err != nil {
		return model.Template{}, err
	}
	s.drafts[t.ID] = t
	return t, nil
}

func (s *Store) Analyze(t model.Template) model.Analysis {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return template.Analyze(t, template.Options{Renamed: s.renamedLocked(t.ID)})
}

func (s *Store) writeJSON(path string, v any) error {
	raw, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func (s *Store) readJSON(path string, v any) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, v)
}

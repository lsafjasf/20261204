package policy

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"sync"
)

// ErrNoPolicy means no registered strategy matches the model/purpose pair.
var ErrNoPolicy = errors.New("no sensitive-field policy matched model and purpose")

// ErrInvalidPolicy reports a strategy that cannot be applied safely.
var ErrInvalidPolicy = errors.New("invalid sensitive-field policy")

// Store holds the current strategy set. All access is concurrency-safe.
type Store struct {
	mu       sync.RWMutex
	path     string
	policies []Policy
}

// NewStore loads policies from path. The file contains a JSON array of Policy.
func NewStore(path string) (*Store, error) {
	s := &Store{path: path}
	if err := s.Load(); err != nil {
		return nil, err
	}
	return s, nil
}

// Load (re)reads the policy file and validates every entry.
func (s *Store) Load() error {
	raw, err := os.ReadFile(s.path)
	if err != nil {
		return fmt.Errorf("read policy file: %w", err)
	}
	var list []Policy
	if err := decodeJSON(raw, &list); err != nil {
		return fmt.Errorf("parse policy file: %w", err)
	}
	for i := range list {
		if err := list[i].validate(); err != nil {
			return fmt.Errorf("%s: %w", list[i].ID, err)
		}
	}
	sort.SliceStable(list, func(i, j int) bool {
		if list[i].Priority != list[j].Priority {
			return list[i].Priority > list[j].Priority
		}
		return list[i].ID < list[j].ID
	})

	s.mu.Lock()
	s.policies = list
	s.mu.Unlock()
	return nil
}

// Reload re-reads the file for strategy upgrades and reports every policy whose
// version changed compared with the previously loaded set.
func (s *Store) Reload() (changed []Snapshot, err error) {
	s.mu.RLock()
	before := make(map[string]int, len(s.policies))
	for _, p := range s.policies {
		before[p.ID] = p.Version
	}
	s.mu.RUnlock()

	if err := s.Load(); err != nil {
		return nil, err
	}

	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, p := range s.policies {
		if old, ok := before[p.ID]; !ok || old != p.Version {
			changed = append(changed, p.SnapshotOf())
		}
	}
	return changed, nil
}

// Match returns the highest-priority policy applicable to model and purpose.
func (s *Store) Match(model, purpose string) (Policy, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, p := range s.policies {
		if p.appliesTo(model, purpose) {
			return p, nil
		}
	}
	return Policy{}, fmt.Errorf("%w: model=%q purpose=%q", ErrNoPolicy, model, purpose)
}

// List returns copies of all active policies.
func (s *Store) List() []Policy {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]Policy, len(s.policies))
	copy(out, s.policies)
	return out
}

func (s *Store) Path() string {
	return filepath.Clean(s.path)
}

func (p Policy) appliesTo(model, purpose string) bool {
	modelMatch := slices.Contains(p.Models, "*") || slices.Contains(p.Models, model)
	purposeMatch := slices.Contains(p.Purposes, "*") || slices.Contains(p.Purposes, purpose)
	return modelMatch && purposeMatch
}

func (p Policy) validate() error {
	switch {
	case p.ID == "":
		return fmt.Errorf("%w: empty id", ErrInvalidPolicy)
	case p.Version <= 0:
		return fmt.Errorf("%w: version must be positive", ErrInvalidPolicy)
	case len(p.Models) == 0 || len(p.Purposes) == 0:
		return fmt.Errorf("%w: models and purposes are required", ErrInvalidPolicy)
	}
	seenFields := map[string]bool{}
	for _, f := range p.Fields {
		if f.FieldPath == "" {
			return fmt.Errorf("%w: empty field path", ErrInvalidPolicy)
		}
		if seenFields[f.FieldPath] {
			return fmt.Errorf("%w: duplicate field %q", ErrInvalidPolicy, f.FieldPath)
		}
		seenFields[f.FieldPath] = true
		if !validMode(f.Mode) {
			return fmt.Errorf("%w: field %q has unknown mode %q", ErrInvalidPolicy, f.FieldPath, f.Mode)
		}
	}
	seenPatterns := map[string]bool{}
	for _, c := range p.Patterns {
		if c.Name == "" || c.Regex == "" {
			return fmt.Errorf("%w: pattern needs name and regex", ErrInvalidPolicy)
		}
		if seenPatterns[c.Name] {
			return fmt.Errorf("%w: duplicate pattern %q", ErrInvalidPolicy, c.Name)
		}
		seenPatterns[c.Name] = true
		if !validMode(c.Mode) {
			return fmt.Errorf("%w: pattern %q has unknown mode %q", ErrInvalidPolicy, c.Name, c.Mode)
		}
		if _, err := compile(c.Regex); err != nil {
			return fmt.Errorf("%w: pattern %q regex: %v", ErrInvalidPolicy, c.Name, err)
		}
	}
	return nil
}

func validMode(m MaskMode) bool {
	switch m {
	case MaskRedact, MaskPartial, MaskHash, MaskBlock:
		return true
	default:
		return false
	}
}

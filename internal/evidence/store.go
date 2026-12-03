package evidence

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"time"
)

const (
	// StoreName is the JSON file holding every evidence version.
	StoreName = "evidence.json"
	// AuditName is the JSON file holding credibility, scope and lock history.
	AuditName = "audit.json"
)

var (
	ErrNotFound   = errors.New("evidence not found")
	ErrLocked     = errors.New("evidence is locked")
	ErrBadStance  = errors.New("stance must be support, against or unknown")
	ErrBadConf    = errors.New("confidence must be high, medium or low")
	ErrEmptyField = errors.New("conclusion, source and title are required")
)

// Store keeps evidence versions and their audit trail, persisted as JSON.
type Store struct {
	dir   string
	now   func() time.Time
	items map[string]*Evidence
	order []string
	audit []AuditEntry
}

// Open loads the store from dir, creating an empty one when it is absent.
func Open(dir string) (*Store, error) {
	s := &Store{dir: dir, now: time.Now, items: map[string]*Evidence{}}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	data, err := os.ReadFile(filepath.Join(dir, StoreName))
	switch {
	case err == nil:
		var f StoreFile
		if err := json.Unmarshal(data, &f); err != nil {
			return nil, fmt.Errorf("parse %s: %w", StoreName, err)
		}
		for i := range f.Evidence {
			e := f.Evidence[i]
			s.items[e.ID] = &e
			s.order = append(s.order, e.ID)
		}
		s.audit = f.Audit
	case os.IsNotExist(err):
	default:
		return nil, err
	}
	auditData, err := os.ReadFile(filepath.Join(dir, AuditName))
	if err == nil && len(auditData) > 0 {
		if err := json.Unmarshal(auditData, &s.audit); err != nil {
			return nil, fmt.Errorf("parse %s: %w", AuditName, err)
		}
	} else if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	return s, nil
}

// Dir returns the directory the store writes to.
func (s *Store) Dir() string { return s.dir }

// SetNow overrides the clock. It is intended for tests.
func (s *Store) SetNow(fn func() time.Time) {
	if fn != nil {
		s.now = fn
	}
}

// All returns evidence in stable insertion order.
func (s *Store) All() []Evidence {
	out := make([]Evidence, 0, len(s.order))
	for _, id := range s.order {
		out = append(out, *s.items[id])
	}
	return out
}

// Audit returns the recorded credibility, scope and lock changes.
func (s *Store) Audit() []AuditEntry {
	out := make([]AuditEntry, len(s.audit))
	copy(out, s.audit)
	return out
}

// Get returns one evidence version.
func (s *Store) Get(id string) (Evidence, error) {
	e, ok := s.items[id]
	if !ok {
		return Evidence{}, ErrNotFound
	}
	return *e, nil
}

// AddInput carries the fields of a new evidence version.
type AddInput struct {
	Conclusion string
	Stance     Stance
	Source     string
	Title      string
	Content    string
	Supersedes string
	Confidence Confidence
	Scope      string
	ExpiresAt  *time.Time
}

// Add stores a new evidence version. When Supersedes references existing
// evidence of the same conclusion, the new version continues its lineage;
// previous versions stay on record side by side.
func (s *Store) Add(in AddInput) (Evidence, error) {
	if in.Conclusion == "" || in.Source == "" || in.Title == "" {
		return Evidence{}, ErrEmptyField
	}
	if in.Stance != StanceSupport && in.Stance != StanceAgainst && in.Stance != StanceUnknown {
		return Evidence{}, ErrBadStance
	}
	if in.Confidence == "" {
		in.Confidence = ConfidenceMedium
	}
	if !validConfidence(in.Confidence) {
		return Evidence{}, ErrBadConf
	}
	version := 1
	if in.Supersedes != "" {
		prev, ok := s.items[in.Supersedes]
		if !ok {
			return Evidence{}, fmt.Errorf("%w: %s", ErrNotFound, in.Supersedes)
		}
		if prev.Conclusion != in.Conclusion {
			return Evidence{}, errors.New("superseded evidence belongs to another conclusion")
		}
		if prev.Locked {
			return Evidence{}, fmt.Errorf("%w: %s", ErrLocked, prev.ID)
		}
		version = prev.Version + 1
	}
	now := s.now()
	e := Evidence{
		ID:         newID(),
		Conclusion: in.Conclusion,
		Stance:     in.Stance,
		Source:     in.Source,
		Title:      in.Title,
		Content:    in.Content,
		Version:    version,
		Supersedes: in.Supersedes,
		Confidence: in.Confidence,
		Scope:      in.Scope,
		CreatedAt:  now,
		UpdatedAt:  now,
		ExpiresAt:  in.ExpiresAt,
	}
	s.items[e.ID] = &e
	s.order = append(s.order, e.ID)
	s.appendAudit(AuditEntry{
		Time: now, Action: AuditAdd, EvidenceID: e.ID,
		Note: fmt.Sprintf("v%d %s/%s", e.Version, e.Stance, e.Source),
	})
	if err := s.Save(); err != nil {
		return Evidence{}, err
	}
	return e, nil
}

// SetConfidence marks the credibility of an evidence version and records it.
func (s *Store) SetConfidence(id string, c Confidence) (Evidence, error) {
	if !validConfidence(c) {
		return Evidence{}, ErrBadConf
	}
	e, err := s.mutable(id)
	if err != nil {
		return Evidence{}, err
	}
	if e.Locked {
		return Evidence{}, fmt.Errorf("%w: %s", ErrLocked, id)
	}
	now := s.now()
	from := string(e.Confidence)
	e.Confidence = c
	e.UpdatedAt = now
	s.appendAudit(AuditEntry{
		Time: now, Action: AuditConfidence, EvidenceID: id,
		Field: "confidence", From: from, To: string(c),
	})
	return *e, s.Save()
}

// SetScope marks the applicability range of an evidence version and records it.
func (s *Store) SetScope(id, scope string) (Evidence, error) {
	e, err := s.mutable(id)
	if err != nil {
		return Evidence{}, err
	}
	if e.Locked {
		return Evidence{}, fmt.Errorf("%w: %s", ErrLocked, id)
	}
	now := s.now()
	from := e.Scope
	e.Scope = scope
	e.UpdatedAt = now
	s.appendAudit(AuditEntry{
		Time: now, Action: AuditScope, EvidenceID: id,
		Field: "scope", From: from, To: scope,
	})
	return *e, s.Save()
}

// SetLocked locks or unlocks key evidence. Locked evidence cannot be modified
// or superseded; the change itself is always recorded for the record.
func (s *Store) SetLocked(id string, locked bool) (Evidence, error) {
	e, err := s.mutable(id)
	if err != nil {
		return Evidence{}, err
	}
	now := s.now()
	action := AuditLock
	if !locked {
		action = AuditUnlock
	}
	e.Locked = locked
	e.UpdatedAt = now
	s.appendAudit(AuditEntry{
		Time: now, Action: action, EvidenceID: id,
		Field: "locked", From: fmt.Sprintf("%v", !locked), To: fmt.Sprintf("%v", locked),
	})
	return *e, s.Save()
}

func (s *Store) mutable(id string) (*Evidence, error) {
	e, ok := s.items[id]
	if !ok {
		return nil, ErrNotFound
	}
	return e, nil
}

func (s *Store) appendAudit(a AuditEntry) {
	s.audit = append(s.audit, a)
}

// Save writes evidence and the audit trail to indented JSON files.
func (s *Store) Save() error {
	if err := os.MkdirAll(s.dir, 0o755); err != nil {
		return err
	}
	file := StoreFile{UpdatedAt: s.now(), Evidence: s.All(), Audit: s.audit}
	if err := writeJSON(filepath.Join(s.dir, StoreName), file); err != nil {
		return err
	}
	return writeJSON(filepath.Join(s.dir, AuditName), s.audit)
}

func writeJSON(path string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func newID() string {
	var b [12]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("ev-%d", time.Now().UnixNano())
	}
	return "ev-" + hex.EncodeToString(b[:])
}

// SortedConclusions returns conclusions in their first-seen order.
func SortedConclusions(evs []Evidence) []string {
	seen := map[string]bool{}
	var out []string
	for _, e := range evs {
		if !seen[e.Conclusion] {
			seen[e.Conclusion] = true
			out = append(out, e.Conclusion)
		}
	}
	sort.Strings(out)
	return out
}

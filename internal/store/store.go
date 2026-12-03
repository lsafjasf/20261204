package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"capabilityrouter/internal/capability"
)

type Record struct {
	ID                     string                       `json:"id"`
	RequestID              string                       `json:"request_id"`
	RecordedAt             time.Time                    `json:"recorded_at"`
	ModelID                string                       `json:"model_id"`
	ModelName              string                       `json:"model_name"`
	Provider               string                       `json:"provider"`
	RegistryRevision       int64                        `json:"registry_revision"`
	RequestedCapabilities  []capability.Capability      `json:"requested_capabilities"`
	NegotiatedCapabilities []capability.Capability      `json:"negotiated_capabilities"`
	MissingCapabilities    []capability.Capability      `json:"missing_capabilities"`
	DegradationChain       []capability.DegradationStep `json:"degradation_chain"`
	NegotiatedContext      int                          `json:"negotiated_context"`
	RequestedContext       int                          `json:"requested_context"`
	PromptTokens           int                          `json:"prompt_tokens"`
	ContextTruncated       bool                         `json:"context_truncated"`
}

type Document struct {
	SchemaVersion int       `json:"schema_version"`
	UpdatedAt     time.Time `json:"updated_at"`
	Records       []Record  `json:"records"`
}

type Store struct {
	mu      sync.Mutex
	path    string
	records []Record
}

func New(path string) (*Store, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("resolve degradation path: %w", err)
	}
	store := &Store{path: absolute, records: make([]Record, 0)}
	if err := store.load(); err != nil {
		return nil, err
	}
	if err := store.ensureFile(); err != nil {
		return nil, err
	}
	return store, nil
}

func (s *Store) Path() string {
	return s.path
}

func (s *Store) load() error {
	raw, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read degradation file: %w", err)
	}
	if len(raw) == 0 {
		return nil
	}
	var document Document
	if err := json.Unmarshal(raw, &document); err != nil {
		return fmt.Errorf("parse degradation file: %w", err)
	}
	if document.SchemaVersion != 1 {
		return fmt.Errorf("unsupported degradation schema version %d", document.SchemaVersion)
	}
	s.records = append([]Record(nil), document.Records...)
	return nil
}

func (s *Store) ensureFile() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := os.Stat(s.path); err == nil {
		return nil
	}
	return s.writeLocked()
}

func (s *Store) Append(record Record) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.records = append(s.records, record)
	if err := s.writeLocked(); err != nil {
		s.records = s.records[:len(s.records)-1]
		return err
	}
	return nil
}

func (s *Store) Records(limit int) []Record {
	s.mu.Lock()
	defer s.mu.Unlock()
	if limit <= 0 || limit > len(s.records) {
		limit = len(s.records)
	}
	start := len(s.records) - limit
	result := make([]Record, limit)
	copy(result, s.records[start:])
	return result
}

func (s *Store) Document(limit int) Document {
	records := s.Records(limit)
	updated := time.Time{}
	if len(records) > 0 {
		updated = records[len(records)-1].RecordedAt
	}
	return Document{
		SchemaVersion: 1,
		UpdatedAt:     updated,
		Records:       records,
	}
}

func (s *Store) writeLocked() error {
	directory := filepath.Dir(s.path)
	if err := os.MkdirAll(directory, 0o755); err != nil {
		return fmt.Errorf("create degradation directory: %w", err)
	}
	document := Document{
		SchemaVersion: 1,
		UpdatedAt:     time.Now().UTC(),
		Records:       append([]Record(nil), s.records...),
	}
	raw, err := json.MarshalIndent(document, "", "  ")
	if err != nil {
		return fmt.Errorf("encode degradation file: %w", err)
	}
	raw = append(raw, '\n')

	temp, err := os.CreateTemp(directory, ".degradations-*.tmp")
	if err != nil {
		return fmt.Errorf("create temporary degradation file: %w", err)
	}
	tempName := temp.Name()
	defer os.Remove(tempName)
	if _, err := temp.Write(raw); err != nil {
		temp.Close()
		return fmt.Errorf("write degradation file: %w", err)
	}
	if err := temp.Sync(); err != nil {
		temp.Close()
		return fmt.Errorf("sync degradation file: %w", err)
	}
	if err := temp.Close(); err != nil {
		return fmt.Errorf("close degradation file: %w", err)
	}
	if err := os.Rename(tempName, s.path); err != nil {
		return fmt.Errorf("replace degradation file: %w", err)
	}
	return nil
}

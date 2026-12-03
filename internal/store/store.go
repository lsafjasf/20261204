// Package store persists the subscription cursor, the deduplication ledger
// and dead-lettered messages as JSON files. Writes are atomic: data is first
// written to a temporary file and then renamed over the target, so a crash
// can never leave a partially written JSON document behind.
package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"eventsub/internal/event"
)

// CursorRecord is the archived position of the last acknowledged event.
type CursorRecord struct {
	LastSequence int64        `json:"last_sequence"`
	LastEventID  string       `json:"last_event_id"`
	LastSchema   string       `json:"last_schema"`
	LastType     string       `json:"last_type"`
	LastAckedAt  time.Time    `json:"last_acked_at"`
	UpdatedAt    time.Time    `json:"updated_at"`
	LastEvent    *event.Event `json:"last_event,omitempty"`
}

// DedupRecord archives every deduplication decision, including events that
// arrived out of order and were buffered before their sequence was due.
type DedupRecord struct {
	EventID    string    `json:"event_id"`
	Sequence   int64     `json:"sequence"`
	Reason     string    `json:"reason"` // duplicate | reordered-buffered | processed
	ObservedAt time.Time `json:"observed_at"`
}

// RejectedRecord archives a message that no registered handler could consume.
type RejectedRecord struct {
	Event      event.Event `json:"event"`
	Reason     string      `json:"reason"`
	RejectedAt time.Time   `json:"rejected_at"`
}

// Store keeps the three JSON ledgers in a single directory and serializes
// concurrent writes with a mutex.
type Store struct {
	dir        string
	mu         sync.Mutex
	cursorPath string
	dedupPath  string
	rejectPath string
}

func New(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("create data directory: %w", err)
	}
	return &Store{
		dir:        dir,
		cursorPath: filepath.Join(dir, "cursor.json"),
		dedupPath:  filepath.Join(dir, "dedup.json"),
		rejectPath: filepath.Join(dir, "rejected.json"),
	}, nil
}

// LoadCursor returns the archived cursor, or a zero cursor when no archive
// exists yet (fresh subscription starting before the first event).
func (s *Store) LoadCursor() (CursorRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var record CursorRecord
	data, err := os.ReadFile(s.cursorPath)
	if errors.Is(err, os.ErrNotExist) {
		return record, nil
	}
	if err != nil {
		return record, err
	}
	if err := json.Unmarshal(data, &record); err != nil {
		return record, fmt.Errorf("parse cursor.json: %w", err)
	}
	return record, nil
}

// SaveCursor archives the last acknowledged event.
func (s *Store) SaveCursor(record CursorRecord) error {
	record.UpdatedAt = time.Now().UTC()
	return s.writeAtomic(s.cursorPath, record)
}

// LoadDedup returns the archived deduplication ledger.
func (s *Store) LoadDedup() ([]DedupRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return readJSON[[]DedupRecord](s.dedupPath)
}

// AppendDedup appends one deduplication decision to the JSON ledger.
func (s *Store) AppendDedup(record DedupRecord) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	records, err := readJSON[[]DedupRecord](s.dedupPath)
	if err != nil {
		return err
	}
	records = append(records, record)
	return writeJSONAtomic(s.dedupPath, records)
}

// LoadRejected returns archived incompatible messages.
func (s *Store) LoadRejected() ([]RejectedRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return readJSON[[]RejectedRecord](s.rejectPath)
}

// AppendRejected archives an incompatible message.
func (s *Store) AppendRejected(record RejectedRecord) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	records, err := readJSON[[]RejectedRecord](s.rejectPath)
	if err != nil {
		return err
	}
	records = append(records, record)
	return writeJSONAtomic(s.rejectPath, records)
}

func (s *Store) writeAtomic(path string, value any) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return writeJSONAtomic(path, value)
}

func writeJSONAtomic(path string, value any) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		os.Remove(tmpName)
		return err
	}
	return nil
}

func readJSON[T any](path string) (T, error) {
	var zero T
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return zero, nil
	}
	if err != nil {
		return zero, err
	}
	var value T
	if err := json.Unmarshal(data, &value); err != nil {
		return zero, fmt.Errorf("parse %s: %w", filepath.Base(path), err)
	}
	return value, nil
}

// SortedDedup is a small helper for deterministic status output.
func SortedDedup(records []DedupRecord) []DedupRecord {
	sort.SliceStable(records, func(i, j int) bool {
		if records[i].Sequence != records[j].Sequence {
			return records[i].Sequence < records[j].Sequence
		}
		return records[i].EventID < records[j].EventID
	})
	return records
}

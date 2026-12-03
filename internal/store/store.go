package store

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"normgate/internal/canonical"
	"normgate/internal/normalize"
)

// Status values for an audit record.
const (
	StatusOK        = "ok"
	StatusAnomalous = "anomalous"
	StatusFailed    = "failed"
)

// Record is one append-only audit entry on disk.
type Record struct {
	ID        string                   `json:"id"`
	At        string                   `json:"at"`
	Provider  string                   `json:"provider"`
	Status    string                   `json:"status"`
	Blocked   bool                     `json:"blocked"`
	Anomalies []normalize.FieldAnomaly `json:"anomalies,omitempty"`
	Error     string                   `json:"error,omitempty"`
	// Raw keeps the exact provider bytes. It is a plain []byte rather than
	// json.RawMessage so malformed JSON can still be audited.
	Raw        []byte              `json:"raw_response"`
	Normalized *canonical.Response `json:"normalized,omitempty"`
}

// Store is a mutex-guarded JSONL audit log.
type Store struct {
	dir     string
	mu      sync.Mutex
	counter int
}

// New creates the audit directory if needed.
func New(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	return &Store{dir: dir}, nil
}

// Path returns the audit JSONL file location.
func (s *Store) Path() string {
	return filepath.Join(s.dir, "audit.jsonl")
}

// Append writes one audit record and returns it with its assigned ID.
func (s *Store) Append(record *Record) (*Record, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.counter++
	if record.ID == "" {
		record.ID = time.Now().UTC().Format("20060102T150405.000000") + "-" + strconv.Itoa(s.counter)
	}
	if record.At == "" {
		record.At = time.Now().UTC().Format(time.RFC3339Nano)
	}
	payload, err := json.Marshal(record)
	if err != nil {
		return nil, err
	}
	file, err := os.OpenFile(s.Path(), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	if _, err := file.Write(append(payload, '\n')); err != nil {
		return nil, err
	}
	return record, nil
}

// All reads every audit record, oldest first.
func (s *Store) All() ([]Record, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	file, err := os.Open(s.Path())
	if err != nil {
		if os.IsNotExist(err) {
			return []Record{}, nil
		}
		return nil, err
	}
	defer file.Close()

	var records []Record
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 0, 64*1024), 8*1024*1024)
	for scanner.Scan() {
		line := scanner.Bytes()
		if len(line) == 0 {
			continue
		}
		var record Record
		if err := json.Unmarshal(line, &record); err != nil {
			return nil, err
		}
		records = append(records, record)
	}
	return records, scanner.Err()
}

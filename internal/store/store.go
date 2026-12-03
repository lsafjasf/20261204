// Package store persists deployment history and publish receipts in plain
// JSON files so every configuration change is auditable without a database.
package store

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"
)

const historyName = "history.json"

// Record is one entry in the deployment history.
type Record struct {
	ManifestID   string    `json:"manifestId"`
	ManifestPath string    `json:"manifestPath"`
	Name         string    `json:"name"`
	Version      string    `json:"version"`
	Action       string    `json:"action"` // publish | rollback
	Status       string    `json:"status"` // success | blocked
	Operator     string    `json:"operator"`
	Reason       string    `json:"reason,omitempty"`
	ReceiptPath  string    `json:"receiptPath,omitempty"`
	CreatedAt    time.Time `json:"createdAt"`
}

// History is the on-disk JSON document holding all records.
type History struct {
	Records []Record `json:"records"`
}

// Store guards a history file plus a receipts directory.
type Store struct {
	root        string
	historyPath string
	mu          sync.Mutex
}

// Open creates the storage directories if needed and loads no data eagerly.
func Open(root string) (*Store, error) {
	if err := os.MkdirAll(root, 0o755); err != nil {
		return nil, fmt.Errorf("create store root %s: %w", root, err)
	}
	if err := os.MkdirAll(filepath.Join(root, "receipts"), 0o755); err != nil {
		return nil, fmt.Errorf("create receipts dir: %w", err)
	}
	return &Store{root: root, historyPath: filepath.Join(root, historyName)}, nil
}

// LoadHistory reads the history file; an absent file means empty history.
func (s *Store) LoadHistory() (*History, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.loadHistoryLocked()
}

func (s *Store) loadHistoryLocked() (*History, error) {
	data, err := os.ReadFile(s.historyPath)
	if os.IsNotExist(err) {
		return &History{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read history: %w", err)
	}
	var history History
	if err := json.Unmarshal(data, &history); err != nil {
		return nil, fmt.Errorf("parse history: %w", err)
	}
	return &history, nil
}

// AppendRecord persists one record and returns the updated history.
func (s *Store) AppendRecord(record Record) (*History, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	history, err := s.loadHistoryLocked()
	if err != nil {
		return nil, err
	}
	history.Records = append(history.Records, record)
	if err := s.writeHistoryLocked(history); err != nil {
		return nil, err
	}
	return history, nil
}

// LastSuccess returns the most recent successful publish/rollback, if any.
func (s *Store) LastSuccess() (*Record, error) {
	history, err := s.LoadHistory()
	if err != nil {
		return nil, err
	}
	for i := len(history.Records) - 1; i >= 0; i-- {
		if history.Records[i].Status == "success" {
			record := history.Records[i]
			return &record, nil
		}
	}
	return nil, nil
}

// RecordsByManifest returns every record for one manifest ID, newest first.
func (s *Store) RecordsByManifest(manifestID string) ([]Record, error) {
	history, err := s.LoadHistory()
	if err != nil {
		return nil, err
	}
	var matched []Record
	for _, record := range history.Records {
		if record.ManifestID == manifestID {
			matched = append(matched, record)
		}
	}
	sort.SliceStable(matched, func(i, j int) bool {
		return matched[i].CreatedAt.After(matched[j].CreatedAt)
	})
	return matched, nil
}

func (s *Store) writeHistoryLocked(history *History) error {
	data, err := json.MarshalIndent(history, "", "  ")
	if err != nil {
		return fmt.Errorf("encode history: %w", err)
	}
	tmp := s.historyPath + ".tmp"
	if err := os.WriteFile(tmp, append(data, '\n'), 0o644); err != nil {
		return fmt.Errorf("write history: %w", err)
	}
	if err := os.Rename(tmp, s.historyPath); err != nil {
		return fmt.Errorf("commit history: %w", err)
	}
	return nil
}

// ReceiptPath is the canonical location for a receipt file.
func (s *Store) ReceiptPath(receiptID string) string {
	return filepath.Join(s.root, "receipts", receiptID+".json")
}

// SaveReceipt writes a receipt document as indented JSON.
func (s *Store) SaveReceipt(receiptID string, receipt any) (string, error) {
	data, err := json.MarshalIndent(receipt, "", "  ")
	if err != nil {
		return "", fmt.Errorf("encode receipt: %w", err)
	}
	path := s.ReceiptPath(receiptID)
	if err := os.WriteFile(path, append(data, '\n'), 0o644); err != nil {
		return "", fmt.Errorf("write receipt: %w", err)
	}
	return path, nil
}

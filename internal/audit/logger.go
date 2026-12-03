package audit

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"privacygate/internal/model"
)

// Logger appends audit records to a JSON-lines file (one JSON object per line).
// Every line is a standalone JSON document, so the file stays valid for
// streaming readers even while new records are appended.
type Logger struct {
	path string
	mu   sync.Mutex
}

func New(path string) (*Logger, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, fmt.Errorf("create audit dir: %w", err)
	}
	return &Logger{path: path}, nil
}

// Write appends one record containing mask hits and the strategy snapshot.
func (l *Logger) Write(rec model.AuditRecord) error {
	line, err := json.Marshal(rec)
	if err != nil {
		return fmt.Errorf("encode audit record: %w", err)
	}
	line = append(line, '\n')

	l.mu.Lock()
	defer l.mu.Unlock()

	f, err := os.OpenFile(l.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("open audit file: %w", err)
	}
	defer f.Close()
	if _, err := f.Write(line); err != nil {
		return fmt.Errorf("append audit record: %w", err)
	}
	return nil
}

// ReadAll returns every persisted record in write order.
func (l *Logger) ReadAll() ([]model.AuditRecord, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	raw, err := os.ReadFile(l.path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var records []model.AuditRecord
	start := 0
	for i := 0; i <= len(raw); i++ {
		if i == len(raw) || raw[i] == '\n' {
			if i == start {
				start = i + 1
				continue
			}
			var rec model.AuditRecord
			if err := json.Unmarshal(raw[start:i], &rec); err != nil {
				return nil, fmt.Errorf("decode audit line: %w", err)
			}
			records = append(records, rec)
			start = i + 1
		}
	}
	return records, nil
}

func (l *Logger) Path() string {
	return filepath.Clean(l.path)
}

// Package archive persists desensitized source labels and per-call
// results as JSON files. Writes are exclusive: an existing file is
// never overwritten, so archived history cannot be silently changed.
package archive

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"contextaudit/internal/domain"
)

// WriteJSONExclusive marshals value as indented JSON and fails if path
// already exists.
func WriteJSONExclusive(path string, value interface{}) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("create archive dir: %w", err)
	}
	raw, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal %s: %w", path, err)
	}
	raw = append(raw, '\n')

	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return fmt.Errorf("refuse to overwrite %s: %w", path, err)
	}
	defer f.Close()
	if _, err := f.Write(raw); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	return nil
}

// SaveMaskedSources writes the masked source registry for one call.
func SaveMaskedSources(dir, callID string, sources []domain.MaskedSource) (string, error) {
	path := filepath.Join(dir, "masked_sources_"+callID+".json")
	return path, WriteJSONExclusive(path, sources)
}

// SaveCallResult writes the call result, including its send-order page.
func SaveCallResult(dir string, result domain.CallResult) (string, error) {
	path := filepath.Join(dir, "call_result_"+result.CallID+".json")
	return path, WriteJSONExclusive(path, result)
}

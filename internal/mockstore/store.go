// Package mockstore loads block extractions and compression candidates
// from local JSON mock files. No network or external service is used.
package mockstore

import (
	"encoding/json"
	"fmt"
	"os"

	"contextaudit/internal/domain"
)

// LoadExtractions reads the block extraction mock.
func LoadExtractions(path string) (domain.ExtractionFile, error) {
	var out domain.ExtractionFile
	if err := readJSON(path, &out); err != nil {
		return out, fmt.Errorf("load extractions: %w", err)
	}
	return out, nil
}

// LoadCompressions reads the compression/replacement candidate mock.
func LoadCompressions(path string) (domain.CompressionFile, error) {
	var out domain.CompressionFile
	if err := readJSON(path, &out); err != nil {
		return out, fmt.Errorf("load compressions: %w", err)
	}
	return out, nil
}

func readJSON(path string, target interface{}) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, target)
}

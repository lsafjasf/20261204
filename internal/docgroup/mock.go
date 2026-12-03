package docgroup

import (
	"encoding/json"
	"fmt"
	"os"
)

// MockDocumentsFile is the local-mock retrieval file layout.
type MockDocumentsFile struct {
	Indexes   []string   `json:"indexes"`
	Documents []Document `json:"documents"`
}

// LoadMockDocuments reads retrieval hits from a local mock JSON file.
func LoadMockDocuments(path string) ([]Document, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read mock documents %q: %w", path, err)
	}
	var file MockDocumentsFile
	if err := json.Unmarshal(raw, &file); err != nil {
		return nil, fmt.Errorf("parse mock documents %q: %w", path, err)
	}
	if len(file.Documents) == 0 {
		return nil, fmt.Errorf("mock documents %q contains no documents", path)
	}
	return file.Documents, nil
}

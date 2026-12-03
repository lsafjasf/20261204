// Package contract models structured-output contracts, computes schema diffs
// and validates documents using only the Go 1.24 standard library.
package contract

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

// FieldSchema describes one JSON field (possibly nested) in a contract.
type FieldSchema struct {
	Name           string        `json:"name"`
	Type           string        `json:"type"` // string|number|integer|boolean|array|object
	Required       bool          `json:"required,omitempty"`
	RequiredFields []string      `json:"required_fields,omitempty"`
	Enum           []string      `json:"enum,omitempty"`
	Minimum        *float64      `json:"minimum,omitempty"`
	Maximum        *float64      `json:"maximum,omitempty"`
	Format         string        `json:"format,omitempty"`
	Description    string        `json:"description,omitempty"`
	Items          *FieldSchema  `json:"items,omitempty"`
	Properties     []FieldSchema `json:"properties,omitempty"`
}

// Contract is a versioned structured-output contract.
type Contract struct {
	ID          string        `json:"id"`
	Version     string        `json:"version"`
	Name        string        `json:"name"`
	ReleasedAt  string        `json:"released_at,omitempty"`
	Description string        `json:"description"`
	Required    []string      `json:"required"`
	Fields      []FieldSchema `json:"fields"`
}

// FullName returns the stable contract coordinate, e.g. support-triage@2.0.0.
func (c *Contract) FullName() string { return c.ID + "@" + c.Version }

// FieldIndex builds a dot-path index of every field in the tree.
func (c *Contract) FieldIndex() map[string]*FieldSchema {
	idx := make(map[string]*FieldSchema)
	for i := range c.Fields {
		indexField("", &c.Fields[i], idx)
	}
	return idx
}

func indexField(prefix string, f *FieldSchema, idx map[string]*FieldSchema) {
	path := f.Name
	if prefix != "" {
		path = prefix + "." + f.Name
	}
	idx[path] = f
	if f.Type == "object" {
		for i := range f.Properties {
			indexField(path, &f.Properties[i], idx)
		}
	}
	if f.Type == "array" && f.Items != nil {
		indexField(path+"[]", f.Items, idx)
	}
}

// RequiredSet returns the top-level required field set.
func (c *Contract) RequiredSet() map[string]bool {
	set := make(map[string]bool, len(c.Required))
	for _, r := range c.Required {
		set[r] = true
	}
	return set
}

// MappingEntry is one declared v1 -> v2 field mapping.
type MappingEntry struct {
	ID        string            `json:"id"`
	From      string            `json:"from"`
	To        string            `json:"to"`
	Transform string            `json:"transform"`
	Status    string            `json:"status"`
	Breaking  bool              `json:"breaking"`
	EnumMap   map[string]string `json:"enum_map,omitempty"`
	Defaults  map[string]string `json:"defaults,omitempty"`
	Fixed     map[string]string `json:"fixed,omitempty"`
	Note      string            `json:"note,omitempty"`
}

// MappingFile is the root of contracts/migration-mapping.json.
type MappingFile struct {
	ID                 string              `json:"id"`
	FromContract       string              `json:"from_contract"`
	ToContract         string              `json:"to_contract"`
	Adapter            string              `json:"adapter"`
	Entries            []MappingEntry      `json:"entries"`
	UnmappableEnumVals map[string][]string `json:"unmappable_enum_values"`
	Rollback           map[string]string   `json:"rollback"`
}

// LoadContract reads and decodes a contract JSON file with encoding/json.
func LoadContract(path string) (*Contract, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read contract %s: %w", path, err)
	}
	var c Contract
	if err := json.Unmarshal(raw, &c); err != nil {
		return nil, fmt.Errorf("decode contract %s: %w", path, err)
	}
	if c.ID == "" || c.Version == "" {
		return nil, fmt.Errorf("contract %s missing id/version", path)
	}
	return &c, nil
}

// LoadMapping reads the field-mapping declaration.
func LoadMapping(path string) (*MappingFile, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read mapping %s: %w", path, err)
	}
	var m MappingFile
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, fmt.Errorf("decode mapping %s: %w", path, err)
	}
	return &m, nil
}

// DefaultPaths resolves the contract bundle relative to a mock/contract root.
func DefaultPaths(root string) (v1Path, v2Path, mappingPath string) {
	contractDir := filepath.Join(root, "contracts")
	return filepath.Join(contractDir, "triage-v1.json"),
		filepath.Join(contractDir, "triage-v2.json"),
		filepath.Join(contractDir, "migration-mapping.json")
}

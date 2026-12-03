// Package mockdata loads the local mock actors (old prompts, callers, parsers)
// and their representative documents. No network or live model is involved.
package mockdata

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

// Actor is one legacy prompt, caller or parser under compatibility test.
type Actor struct {
	ID             string            `json:"id"`
	Name           string            `json:"name"`
	Version        string            `json:"version"`
	Kind           string            `json:"kind"` // prompt | caller | parser (filled by loader)
	Owner          string            `json:"owner,omitempty"`
	Team           string            `json:"team,omitempty"`
	Language       string            `json:"language,omitempty"`
	Package        string            `json:"package,omitempty"`
	UpdatedAt      string            `json:"updated_at,omitempty"`
	TargetContract string            `json:"target_contract"`
	Template       string            `json:"template,omitempty"`
	DeclaredFields []string          `json:"declared_fields,omitempty"`
	ReadsFields    []string          `json:"reads_fields,omitempty"`
	RequestHeaders map[string]string `json:"request_headers,omitempty"`
	Sample         json.RawMessage   `json:"sample"`
}

// FixtureFile is the root of one mock/*.json index.
type FixtureFile struct {
	Kind        string  `json:"kind"`
	Description string  `json:"description"`
	GeneratedBy string  `json:"generated_by"`
	Items       []Actor `json:"items"`
}

// Bundle holds all loaded mock actors.
type Bundle struct {
	Root    string
	Prompts []Actor
	Callers []Actor
	Parsers []Actor
}

// Load reads mock/prompts.json, mock/callers.json and mock/parsers.json.
func Load(root string) (*Bundle, error) {
	b := &Bundle{Root: root}
	var err error
	if b.Prompts, err = loadKind(filepath.Join(root, "mock", "prompts.json"), "prompt"); err != nil {
		return nil, err
	}
	if b.Callers, err = loadKind(filepath.Join(root, "mock", "callers.json"), "caller"); err != nil {
		return nil, err
	}
	if b.Parsers, err = loadKind(filepath.Join(root, "mock", "parsers.json"), "parser"); err != nil {
		return nil, err
	}
	return b, nil
}

func loadKind(path, kind string) ([]Actor, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read mock %s: %w", path, err)
	}
	var f FixtureFile
	if err := json.Unmarshal(raw, &f); err != nil {
		return nil, fmt.Errorf("decode mock %s: %w", path, err)
	}
	for i := range f.Items {
		f.Items[i].Kind = kind
		if len(f.Items[i].Sample) == 0 {
			return nil, fmt.Errorf("mock actor %s has no sample", f.Items[i].ID)
		}
	}
	return f.Items, nil
}

// All returns every actor in prompt/caller/parser order.
func (b *Bundle) All() []Actor {
	out := make([]Actor, 0, len(b.Prompts)+len(b.Callers)+len(b.Parsers))
	out = append(out, b.Prompts...)
	out = append(out, b.Callers...)
	out = append(out, b.Parsers...)
	return out
}

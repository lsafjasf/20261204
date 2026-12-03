// Package leastprivilege loads the local mock catalog that suggests the
// minimum OAuth scopes for each tool action.
package leastprivilege

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
)

//go:embed policies.json
var defaultPolicies []byte

var actionPattern = regexp.MustCompile(`^[a-z][a-z0-9_.-]{0,63}$`)

// Suggestion is one least-privilege policy entry.
type Suggestion struct {
	Action   string   `json:"action"`
	Provider string   `json:"provider"`
	Scopes   []string `json:"scopes"`
}

// Catalog is the immutable local mock of action policies.
type Catalog struct {
	entries map[string]Suggestion
}

// New loads the embedded local mock.
func New() (*Catalog, error) {
	return NewFromJSON(defaultPolicies)
}

// NewFromJSON parses and validates a policy catalog.
func NewFromJSON(data []byte) (*Catalog, error) {
	var raw map[string]struct {
		Provider string   `json:"provider"`
		Scopes   []string `json:"scopes"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("decode least-privilege mock: %w", err)
	}
	if len(raw) == 0 {
		return nil, fmt.Errorf("least-privilege mock is empty")
	}
	catalog := &Catalog{entries: make(map[string]Suggestion, len(raw))}
	for action, entry := range raw {
		if !actionPattern.MatchString(action) {
			return nil, fmt.Errorf("invalid action %q in least-privilege mock", action)
		}
		if entry.Provider == "" || len(entry.Scopes) == 0 {
			return nil, fmt.Errorf("action %q needs provider and scopes", action)
		}
		scopes := slices.Clone(entry.Scopes)
		slices.Sort(scopes)
		catalog.entries[action] = Suggestion{
			Action:   action,
			Provider: entry.Provider,
			Scopes:   scopes,
		}
	}
	return catalog, nil
}

// Suggest returns the least-privilege suggestion for an action.
func (c *Catalog) Suggest(action string) (Suggestion, bool) {
	if c == nil {
		return Suggestion{}, false
	}
	suggestion, ok := c.entries[action]
	if !ok {
		return Suggestion{}, false
	}
	suggestion.Scopes = slices.Clone(suggestion.Scopes)
	return suggestion, true
}

// Actions lists the actions available in the local mock.
func (c *Catalog) Actions() []string {
	if c == nil {
		return nil
	}
	actions := make([]string, 0, len(c.entries))
	for action := range c.entries {
		actions = append(actions, action)
	}
	slices.Sort(actions)
	return actions
}

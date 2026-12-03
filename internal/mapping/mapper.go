// Package mapping applies the declared v1 -> v2 field mapping to legacy
// documents. It is the compatibility adapter used before re-validating.
package mapping

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/lsafjasf/20261204/contractgate/internal/contract"
)

// ApplyResult reports the adapted document plus per-entry actions and warnings.
type ApplyResult struct {
	Document map[string]any `json:"document"`
	Actions  []Action       `json:"actions"`
	Warnings []string       `json:"warnings"`
}

// Action records one mapping entry execution.
type Action struct {
	EntryID   string `json:"entry_id"`
	From      string `json:"from"`
	To        string `json:"to"`
	Transform string `json:"transform"`
	Applied   bool   `json:"applied"`
	Note      string `json:"note,omitempty"`
}

// Apply marshals raw old-contract JSON into a generic map and applies entries.
func Apply(raw []byte, mf *contract.MappingFile) (*ApplyResult, error) {
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("mapping input json: %w", err)
	}
	res := &ApplyResult{Document: map[string]any{}}
	for _, e := range mf.Entries {
		if err := applyEntry(doc, e, res); err != nil {
			res.Warnings = append(res.Warnings, e.ID+": "+err.Error())
		}
	}
	return res, nil
}

// MustJSON returns the adapted document as compact JSON.
func (r *ApplyResult) MustJSON() []byte {
	b, err := json.Marshal(r.Document)
	if err != nil {
		panic(err)
	}
	return b
}

func applyEntry(src map[string]any, e contract.MappingEntry, res *ApplyResult) error {
	val, present := getPath(src, e.From)
	if !present || val == nil {
		res.Actions = append(res.Actions, Action{EntryID: e.ID, From: e.From, To: e.To, Transform: e.Transform, Applied: false, Note: "source field absent"})
		return nil
	}
	action := Action{EntryID: e.ID, From: e.From, To: e.To, Transform: e.Transform, Applied: true}

	switch e.Transform {
	case "identity", "rename":
		setPath(res.Document, e.To, val)
		deletePath(src, e.From)
		action.Note = "copied as-is"

	case "rename_enum_map", "enum_map":
		mapped := val
		if s, ok := val.(string); ok {
			if mv, ok := e.EnumMap[s]; ok {
				mapped = mv
			} else {
				res.Warnings = append(res.Warnings, fmt.Sprintf("%s: enum value %q has no mapping to %s", e.ID, s, e.To))
			}
		}
		setPath(res.Document, e.To, mapped)
		deletePath(src, e.From)
		action.Note = "enum mapped"

	case "lift":
		setPath(res.Document, e.To, val)
		deletePath(src, e.From)
		action.Note = "nested field lifted to top level"

	case "string_to_owner":
		name, _ := val.(string)
		setPath(res.Document, "owner.display_name", name)
		setPath(res.Document, "owner.id", "legacy:"+name)
		deletePath(src, e.From)
		action.Note = "string wrapped into owner object; owner.id derived as legacy:<name>"

	case "number_to_estimate":
		setPath(res.Document, "estimate.value", val)
		setPath(res.Document, "estimate.unit", "hours")
		deletePath(src, e.From)
		action.Note = "number wrapped into estimate{value,unit=hours}"

	default:
		return fmt.Errorf("unknown transform %q", e.Transform)
	}
	res.Actions = append(res.Actions, action)
	return nil
}

// getPath reads a dot-separated path from a generic JSON tree.
func getPath(doc map[string]any, path string) (any, bool) {
	parts := strings.Split(path, ".")
	var cur any = doc
	for _, p := range parts {
		m, ok := cur.(map[string]any)
		if !ok {
			return nil, false
		}
		v, ok := m[p]
		if !ok {
			return nil, false
		}
		cur = v
	}
	return cur, true
}

// setPath writes a dot-separated path, creating intermediate objects.
func setPath(doc map[string]any, path string, val any) {
	parts := strings.Split(path, ".")
	cur := doc
	for _, p := range parts[:len(parts)-1] {
		next, ok := cur[p].(map[string]any)
		if !ok {
			next = map[string]any{}
			cur[p] = next
		}
		cur = next
	}
	cur[parts[len(parts)-1]] = val
}

// deletePath removes a dot-separated path from the source tree.
func deletePath(doc map[string]any, path string) {
	parts := strings.Split(path, ".")
	var parents []map[string]any
	var keys []string
	var cur any = doc
	for _, p := range parts {
		m, ok := cur.(map[string]any)
		if !ok {
			return
		}
		parents = append(parents, m)
		keys = append(keys, p)
		cur = m[p]
	}
	lastParent := parents[len(parents)-1]
	lastKey := keys[len(keys)-1]
	delete(lastParent, lastKey)
}

// Package diff computes semantic differences between workflow definitions.
package diff

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"time"

	"wfupgrade/internal/types"
)

// Fingerprint hashes the semantically meaningful parts of a node: its type
// and config. Name and description are cosmetic and excluded, so renaming a
// node without changing behavior does not count as a semantic change.
func Fingerprint(node types.Node) string {
	payload := struct {
		Type   string         `json:"type"`
		Config map[string]any `json:"config"`
	}{Type: node.Type, Config: node.Config}
	raw, _ := json.Marshal(canonicalValue(payload))
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// Compare builds a full node-level diff between two definitions.
func Compare(from, to types.Definition) types.DefinitionDiff {
	result := types.DefinitionDiff{
		WorkflowID:  from.ID,
		From:        from.Version,
		To:          to.Version,
		GeneratedAt: time.Now(),
	}

	fromNodes := indexNodes(from.Nodes)
	toNodes := indexNodes(to.Nodes)

	for _, node := range to.Nodes {
		old, ok := fromNodes[node.ID]
		if !ok {
			after := node
			result.Changes = append(result.Changes, types.NodeChange{
				NodeID: node.ID,
				Kind:   types.ChangeAdded,
				After:  &after,
			})
			continue
		}
		result.Changes = append(result.Changes, compareNode(old, node))
	}

	for _, node := range from.Nodes {
		if _, ok := toNodes[node.ID]; !ok {
			before := node
			result.Changes = append(result.Changes, types.NodeChange{
				NodeID: node.ID,
				Kind:   types.ChangeRemoved,
				Before: &before,
			})
		}
	}

	sortChanges(result.Changes)
	return result
}

func compareNode(before, after types.Node) types.NodeChange {
	change := types.NodeChange{
		NodeID: after.ID,
		Before: &before,
		After:  &after,
	}

	configChanges := ConfigDiff(before.Config, after.Config)
	change.ConfigChanges = configChanges

	if before.Type == after.Type && Fingerprint(before) == Fingerprint(after) {
		if before.Name != after.Name || before.Description != after.Description {
			change.Kind = types.ChangeCosmetic
		} else {
			change.Kind = types.ChangeUnchanged
			change.ConfigChanges = nil
		}
		return change
	}

	change.Kind = types.ChangeSemantic
	return change
}

// ConfigDiff returns path-level differences between two config maps.
func ConfigDiff(before, after map[string]any) []types.ConfigChange {
	paths := map[string]struct{}{}
	flattenPaths(before, "", paths)
	flattenPaths(after, "", paths)

	ordered := make([]string, 0, len(paths))
	for path := range paths {
		ordered = append(ordered, path)
	}
	sort.Strings(ordered)

	var changes []types.ConfigChange
	for _, path := range ordered {
		bv, bOK := lookupPath(before, path)
		av, aOK := lookupPath(after, path)
		if bOK == aOK && valuesEqual(bv, av) {
			continue
		}
		change := types.ConfigChange{Path: path}
		if bOK {
			change.Before = bv
		}
		if aOK {
			change.After = av
		}
		changes = append(changes, change)
	}
	return changes
}

func indexNodes(nodes []types.Node) map[string]types.Node {
	indexed := make(map[string]types.Node, len(nodes))
	for _, node := range nodes {
		indexed[node.ID] = node
	}
	return indexed
}

func sortChanges(changes []types.NodeChange) {
	order := map[types.ChangeKind]int{
		types.ChangeAdded:     0,
		types.ChangeRemoved:   1,
		types.ChangeSemantic:  2,
		types.ChangeCosmetic:  3,
		types.ChangeUnchanged: 4,
	}
	sort.Slice(changes, func(i, j int) bool {
		if order[changes[i].Kind] != order[changes[j].Kind] {
			return order[changes[i].Kind] < order[changes[j].Kind]
		}
		return changes[i].NodeID < changes[j].NodeID
	})
}

func flattenPaths(values map[string]any, prefix string, out map[string]struct{}) {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		path := key
		if prefix != "" {
			path = prefix + "." + key
		}
		switch nested := values[key].(type) {
		case map[string]any:
			flattenPaths(nested, path, out)
		default:
			out[path] = struct{}{}
		}
	}
}

func lookupPath(values map[string]any, path string) (any, bool) {
	current := values
	parts := splitPath(path)
	for index, part := range parts {
		value, ok := current[part]
		if !ok {
			return nil, false
		}
		if index == len(parts)-1 {
			return value, true
		}
		nested, ok := value.(map[string]any)
		if !ok {
			return nil, false
		}
		current = nested
	}
	return nil, false
}

func splitPath(path string) []string {
	var parts []string
	current := ""
	for _, char := range path {
		if char == '.' {
			parts = append(parts, current)
			current = ""
			continue
		}
		current += string(char)
	}
	return append(parts, current)
}

func valuesEqual(left, right any) bool {
	return fmt.Sprint(canonicalValue(left)) == fmt.Sprint(canonicalValue(right))
}

// canonicalValue normalizes maps with sorted keys so JSON hashing is stable.
func canonicalValue(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		keys := make([]string, 0, len(typed))
		for key := range typed {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		ordered := make([][2]any, 0, len(keys))
		for _, key := range keys {
			ordered = append(ordered, [2]any{key, canonicalValue(typed[key])})
		}
		return ordered
	case []any:
		items := make([]any, len(typed))
		for index, item := range typed {
			items[index] = canonicalValue(item)
		}
		return items
	default:
		return value
	}
}

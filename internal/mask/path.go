package mask

import "strings"

// lookupPath walks dot-separated keys through nested map[string]any values.
func lookupPath(payload map[string]any, path string) (any, bool) {
	var current any = payload
	for _, key := range strings.Split(path, ".") {
		node, ok := current.(map[string]any)
		if !ok {
			return nil, false
		}
		current, ok = node[key]
		if !ok {
			return nil, false
		}
	}
	return current, true
}

// setPath replaces the value at path, creating intermediate maps as needed.
func setPath(payload map[string]any, path string, value any) bool {
	keys := strings.Split(path, ".")
	var current any = payload
	for _, key := range keys[:len(keys)-1] {
		node, ok := current.(map[string]any)
		if !ok {
			return false
		}
		next, ok := node[key].(map[string]any)
		if !ok {
			next = map[string]any{}
			node[key] = next
		}
		current = next
	}
	node, ok := current.(map[string]any)
	if !ok {
		return false
	}
	node[keys[len(keys)-1]] = value
	return true
}

// messageTexts invokes visit for every message content string and writes the
// (possibly masked) result back into the payload in place.
func messageTexts(payload map[string]any, scan func(*string)) {
	raw, ok := payload["messages"].([]any)
	if !ok {
		return
	}
	for _, item := range raw {
		entry, ok := item.(map[string]any)
		if !ok {
			continue
		}
		if content, ok := entry["content"].(string); ok && content != "" {
			scan(&content)
			entry["content"] = content
		}
	}
}

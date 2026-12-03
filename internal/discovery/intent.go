package discovery

import (
	"strings"
	"unicode"
)

type Intent struct {
	TaskID         string   `json:"taskId"`
	Text           string   `json:"text"`
	Capabilities   []string `json:"capabilities"`
	MaxCostPerCall *int     `json:"maxCostPerCall,omitempty"`
	MaxP95Millis   *int     `json:"maxP95Millis,omitempty"`
	GrantedScopes  []string `json:"grantedScopes,omitempty"`
}

func tokenize(text string) []string {
	normalized := strings.ToLower(strings.TrimSpace(text))
	if normalized == "" {
		return nil
	}
	parts := strings.FieldsFunc(normalized, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	tokens := make([]string, 0, len(parts))
	for _, part := range parts {
		if part != "" {
			tokens = append(tokens, part)
		}
	}
	return tokens
}

func (i Intent) tokens() []string {
	return tokenize(i.Text)
}

func (i Intent) normalizedText() string {
	return strings.ToLower(strings.TrimSpace(i.Text))
}

func (i Intent) scopeAllowed() map[string]bool {
	if i.GrantedScopes == nil {
		return nil
	}
	allowed := make(map[string]bool, len(i.GrantedScopes))
	for _, scope := range i.GrantedScopes {
		allowed[scope] = true
	}
	return allowed
}

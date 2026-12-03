package normalize

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"

	"normgate/internal/canonical"
)

// ErrUnknownProvider is returned when no adapter is registered.
var ErrUnknownProvider = errors.New("normalize: unknown provider")

// FatalError marks a payload that cannot be normalized. Such payloads are
// forbidden from entering the business layer.
type FatalError struct {
	Provider string
	Field    string
	Err      error
}

func (e *FatalError) Error() string {
	return fmt.Sprintf("normalize: provider %q field %q: %v", e.Provider, e.Field, e.Err)
}

func (e *FatalError) Unwrap() error { return e.Err }

// FieldAnomaly records a non-fatal field normalization anomaly together with
// the original provider value, retained for audit.
type FieldAnomaly struct {
	Field    string          `json:"field"`
	Reason   string          `json:"reason"`
	OldValue json.RawMessage `json:"old_value"`
}

// Result is the output of an adapter: a canonical response plus anomaly
// details (the response itself only carries human-readable anomaly summaries).
type Result struct {
	Response  *canonical.Response
	Anomalies []FieldAnomaly
}

// Adapter converts one provider's raw payload into the canonical model.
type Adapter interface {
	Provider() string
	Normalize(raw json.RawMessage) (*Result, error)
}

var registry = map[string]Adapter{}

// Register makes an adapter available through Get.
func Register(adapter Adapter) {
	registry[adapter.Provider()] = adapter
}

// Get returns the adapter registered for provider.
func Get(provider string) (Adapter, error) {
	adapter, ok := registry[provider]
	if !ok {
		return nil, fmt.Errorf("%w: %q", ErrUnknownProvider, provider)
	}
	return adapter, nil
}

// Providers returns the sorted list of registered provider names.
func Providers() []string {
	names := make([]string, 0, len(registry))
	for name := range registry {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func fatal(provider, field string, err error) error {
	return &FatalError{Provider: provider, Field: field, Err: err}
}

func anomaly(out *[]FieldAnomaly, summaries *[]string, field, reason string, old json.RawMessage) {
	*out = append(*out, FieldAnomaly{Field: field, Reason: reason, OldValue: old})
	*summaries = append(*summaries, fmt.Sprintf("%s: %s", field, reason))
}

// Package event defines the envelope delivered by the external event source
// and the helpers used to reason about schema versions.
package event

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Event is the wire envelope used by the local mock source.
type Event struct {
	ID        string          `json:"id"`
	Sequence  int64           `json:"sequence"`
	Schema    string          `json:"schema"`
	Type      string          `json:"type"`
	Payload   json.RawMessage `json:"payload"`
	EmittedAt time.Time       `json:"emitted_at"`
}

// SchemaVersion splits "order.created/v2" into the schema family name and
// the numeric version. Different major versions are treated as incompatible.
func SchemaVersion(schema string) (family string, version int, err error) {
	family, raw, ok := strings.Cut(schema, "/v")
	if !ok || family == "" || raw == "" {
		return "", 0, fmt.Errorf("malformed schema %q", schema)
	}
	version, err = strconv.Atoi(raw)
	if err != nil {
		return "", 0, fmt.Errorf("malformed schema version %q: %w", schema, err)
	}
	return family, version, nil
}

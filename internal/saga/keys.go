package saga

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
)

// NewIdempotencyKey mints a unique key for a fresh attempt.
// Compensation calls always get a new key instead of reusing the
// forward call's key, so re-running a plan cannot replay the old chain.
func NewIdempotencyKey(prefix string) (string, error) {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("mint idempotency key: %w", err)
	}
	if prefix == "" {
		prefix = "idem"
	}
	return prefix + "_" + hex.EncodeToString(buf), nil
}

// Package mask turns sensitive source references into stable,
// non-reversible display labels using only the Go standard library.
package mask

import (
	"crypto/sha256"
	"encoding/hex"

	"contextaudit/internal/domain"
)

// RefHash returns the full hex-encoded SHA-256 digest of a source ref.
func RefHash(ref string) string {
	sum := sha256.Sum256([]byte(ref))
	return hex.EncodeToString(sum[:])
}

// Label produces the display label for a block source.
// Sensitive sources never expose their raw reference: only
// "masked:<kind>:<first 8 hash chars>" is shown.
func Label(source domain.Source, sensitive bool) string {
	if !sensitive {
		return source.Ref
	}
	return "masked:" + source.Kind + ":" + RefHash(source.Ref)[:8]
}

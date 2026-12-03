package domain

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
)

// NewID returns an opaque, collision-resistant identifier with the given
// prefix. It uses crypto/rand from the standard library.
func NewID(prefix string) string {
	var b [12]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic("domain: unable to read random bytes: " + err.Error())
	}
	return prefix + "_" + hex.EncodeToString(b[:])
}

// ContentHash returns the lowercase hex SHA-256 of the canonical JSON
// encoding of v. Map keys are sorted by encoding/json deterministically for
// maps; struct fields keep their declaration order, which is stable for the
// persisted package shapes.
func ContentHash(v any) string {
	data, err := json.Marshal(v)
	if err != nil {
		panic("domain: cannot hash value: " + err.Error())
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// Fingerprint returns a short SHA-256 fingerprint (first 16 hex chars) used
// to detect environment drift between a version check and a confirmation.
func Fingerprint(v any) string {
	return ContentHash(v)[:16]
}

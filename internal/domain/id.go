package domain

import (
	"crypto/rand"
	"encoding/hex"
)

// NewID returns an opaque, collision-resistant identifier with the given
// prefix. It uses crypto/rand from the standard library.
func NewID(prefix string) string {
	var b [12]byte
	if _, err := rand.Read(b[:]); err != nil {
		// crypto/rand failing is not recoverable in this context; the
		// panic surfaces the runtime failure rather than returning a
		// weak/duplicate identifier.
		panic("domain: unable to read random bytes: " + err.Error())
	}
	return prefix + "_" + hex.EncodeToString(b[:])
}

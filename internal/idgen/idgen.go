package idgen

import (
	"crypto/rand"
	"fmt"
)

func New(prefix string) string {
	var b [12]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic("crypto/rand unavailable")
	}
	return fmt.Sprintf("%s_%x", prefix, b)
}

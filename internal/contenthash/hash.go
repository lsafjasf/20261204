// Package contenthash implements all content hashing with the Go 1.24
// standard library (crypto/sha256 + encoding/hex).
package contenthash

import (
	"crypto/sha256"
	"encoding/hex"
	"sort"
	"strings"

	"github.com/lsafjasf/20261204/indexhealth/internal/model"
)

// SHA256Hex returns the lowercase hex SHA-256 digest of data.
func SHA256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// String returns the SHA-256 hex digest of a UTF-8 string.
func String(s string) string {
	return SHA256Hex([]byte(s))
}

// Short returns the first 12 hex characters of a hash for display.
func Short(h string) string {
	if len(h) <= 12 {
		return h
	}
	return h[:12]
}

// SegmentChecksum derives a stable fragment checksum from the ordered
// document id / content-hash pairs carried by the segment.
func SegmentChecksum(docIDs []string, docs map[string]model.IndexDocument) string {
	ids := append([]string(nil), docIDs...)
	sort.Strings(ids)
	var b strings.Builder
	for _, id := range ids {
		hash := ""
		if doc, ok := docs[id]; ok {
			hash = doc.Hash
		}
		b.WriteString(id)
		b.WriteByte('=')
		b.WriteString(hash)
		b.WriteByte('\n')
	}
	return SHA256Hex([]byte(b.String()))
}

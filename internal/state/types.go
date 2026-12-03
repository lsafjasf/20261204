// Package state persists the two pieces of long-lived budget state: tokenizer
// count caches (keyed by tokenizer version) and over-limit fragments.
package state

import (
	"time"

	"example.com/modelbudget/internal/tokenizer"
)

const schemaVersion = 1

// Fragment is an input slice that did not fit in the model window.
type Fragment struct {
	ID        string    `json:"id"`
	RequestID string    `json:"request_id"`
	Model     string    `json:"model"`
	Path      string    `json:"path"`
	Reason    string    `json:"reason"`
	Text      string    `json:"text"`
	Preview   string    `json:"preview"`
	Tokens    int       `json:"tokens"`
	Bytes     int       `json:"bytes"`
	SHA256    string    `json:"sha256"`
	CreatedAt time.Time `json:"created_at"`
}

// OverlimitDocument is the on-disk format for over-limit fragments.
type OverlimitDocument struct {
	SchemaVersion int        `json:"schema_version"`
	UpdatedAt     time.Time  `json:"updated_at"`
	Fragments     []Fragment `json:"fragments"`
}

// CacheEntry stores only the text hash, never the original input text.
type CacheEntry struct {
	Model            string          `json:"model"`
	TokenizerID      string          `json:"tokenizer_id"`
	TokenizerVersion string          `json:"tokenizer_version"`
	Kind             string          `json:"kind"`
	TextSHA256       string          `json:"text_sha256"`
	Count            tokenizer.Count `json:"count"`
	UpdatedAt        time.Time       `json:"updated_at"`
}

// CacheDocument is the on-disk tokenizer cache and version ledger.
type CacheDocument struct {
	SchemaVersion     int                   `json:"schema_version"`
	UpdatedAt         time.Time             `json:"updated_at"`
	TokenizerVersions map[string]string     `json:"tokenizer_versions"`
	Entries           map[string]CacheEntry `json:"entries"`
}

// Stats is a snapshot of store activity.
type Stats struct {
	CacheHits          int64 `json:"cache_hits"`
	CacheMisses        int64 `json:"cache_misses"`
	CacheInvalidations int64 `json:"cache_invalidations"`
	Fragments          int   `json:"fragments"`
}

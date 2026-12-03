package state

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"time"

	"example.com/modelbudget/internal/tokenizer"
)

// Count looks up a token count by model, tokenizer version, kind, and text
// hash. Any tokenizer version change invalidates the entry and recomputes it.
func (s *Store) Count(modelID string, tok *tokenizer.Tokenizer, kind, text string) (tokenizer.Count, bool, error) {
	if tok == nil {
		return tokenizer.Count{}, false, fmt.Errorf("state: tokenizer is required")
	}
	textHash := sha256.Sum256([]byte(text))
	key := sha256.Sum256([]byte(modelID + "\x00" + kind + "\x00" + hex.EncodeToString(textHash[:])))
	keyText := hex.EncodeToString(key[:])
	version := tok.ID() + "@" + tok.Version()

	s.mu.Lock()
	defer s.mu.Unlock()

	if stale := purgeStaleForModel(s.cache.Entries, modelID, tok.ID(), tok.Version()); stale > 0 {
		s.invalidations += int64(stale)
	}
	if entry, ok := s.cache.Entries[keyText]; ok {
		if entry.Model == modelID && entry.TokenizerID == tok.ID() && entry.TokenizerVersion == tok.Version() {
			s.hits++
			return entry.Count, true, nil
		}
		delete(s.cache.Entries, keyText)
	}

	s.misses++
	count := tok.Count(text)
	now := s.touch()
	s.cache.TokenizerVersions[modelID] = version
	s.cache.Entries[keyText] = CacheEntry{
		Model:            modelID,
		TokenizerID:      tok.ID(),
		TokenizerVersion: tok.Version(),
		Kind:             kind,
		TextSHA256:       hex.EncodeToString(textHash[:]),
		Count:            count,
		UpdatedAt:        now,
	}
	s.cache.UpdatedAt = now
	evictOldest(s.cache.Entries, s.maxCacheEntries)

	if err := writeJSON(s.cachePath(), s.cache); err != nil {
		return count, false, err
	}
	return count, false, nil
}

func evictOldest(entries map[string]CacheEntry, limit int) {
	for limit > 0 && len(entries) > limit {
		var oldestKey string
		var oldest time.Time
		first := true
		for key, entry := range entries {
			if first || entry.UpdatedAt.Before(oldest) {
				oldestKey, oldest, first = key, entry.UpdatedAt, false
			}
		}
		delete(entries, oldestKey)
	}
}

// purgeStaleForModel removes every cached count for a model that was produced
// by a different tokenizer ID or version. This makes upgrades invalidate the
// whole model cache, not only the entry for the text being looked up.
func purgeStaleForModel(entries map[string]CacheEntry, modelID, tokenizerID, version string) int {
	removed := 0
	for key, entry := range entries {
		if entry.Model != modelID {
			continue
		}
		if entry.TokenizerID != tokenizerID || entry.TokenizerVersion != version {
			delete(entries, key)
			removed++
		}
	}
	return removed
}

// CacheVersions returns a copy of the model -> tokenizer@version ledger.
func (s *Store) CacheVersions() map[string]string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make(map[string]string, len(s.cache.TokenizerVersions))
	for modelID, version := range s.cache.TokenizerVersions {
		out[modelID] = version
	}
	return out
}

package cache

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"privacygate/internal/model"
)

// ErrMiss means no entry exists or its strategy version is stale.
var ErrMiss = errors.New("cache miss")

// Cache stores sanitized model responses as individual JSON files.
type Cache struct {
	dir string
	mu  sync.Mutex
}

func New(dir string) (*Cache, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("create cache dir: %w", err)
	}
	return &Cache{dir: dir}, nil
}

// Key derives a stable key from the already-sanitized payload.
func Key(modelName, purpose string, sanitizedPayload map[string]any) (string, error) {
	canonical, err := json.Marshal(sanitizedPayload)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte(modelName + "|" + purpose + "|" + string(canonical)))
	return hex.EncodeToString(sum[:]), nil
}

func (c *Cache) path(key string) string {
	return filepath.Join(c.dir, key+".json")
}

// Get returns an entry only when it matches the current strategy version.
func (c *Cache) Get(key, policyVersion string) (model.CacheEntry, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	raw, err := os.ReadFile(c.path(key))
	if err != nil {
		return model.CacheEntry{}, ErrMiss
	}
	var entry model.CacheEntry
	if err := json.Unmarshal(raw, &entry); err != nil {
		return model.CacheEntry{}, ErrMiss
	}
	if entry.PolicyVersion != policyVersion {
		_ = os.Remove(c.path(key))
		return model.CacheEntry{}, ErrMiss
	}
	return entry, nil
}

// Set writes one entry as a JSON file atomically.
func (c *Cache) Set(entry model.CacheEntry) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	raw, err := json.MarshalIndent(entry, "", "  ")
	if err != nil {
		return err
	}
	tmp := c.path(entry.Key) + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, c.path(entry.Key))
}

// InvalidateVersion removes entries whose policy id is missing from
// currentVersions or whose version differs. currentVersions maps policyID to
// its active version string, e.g. {"general":"general#3"}.
func (c *Cache) InvalidateVersion(currentVersions map[string]string) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	entries, err := os.ReadDir(c.dir)
	if err != nil {
		return 0, err
	}
	removed := 0
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		full := filepath.Join(c.dir, entry.Name())
		raw, err := os.ReadFile(full)
		if err != nil {
			continue
		}
		var cached model.CacheEntry
		if err := json.Unmarshal(raw, &cached); err != nil {
			_ = os.Remove(full)
			removed++
			continue
		}
		version, ok := currentVersions[cached.PolicyID]
		if !ok || version != cached.PolicyVersion {
			_ = os.Remove(full)
			removed++
		}
	}
	return removed, nil
}

// Clear removes all cached entries; used by explicit strategy upgrades.
func (c *Cache) Clear() (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	entries, err := os.ReadDir(c.dir)
	if err != nil {
		return 0, err
	}
	removed := 0
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		if err := os.Remove(filepath.Join(c.dir, entry.Name())); err == nil {
			removed++
		}
	}
	return removed, nil
}

package state_test

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"example.com/modelbudget/internal/state"
	"example.com/modelbudget/internal/tokenizer"
)

func newTokenizer(t *testing.T, version string, latin int) *tokenizer.Tokenizer {
	t.Helper()
	tok, err := tokenizer.New(tokenizer.Profile{
		ID: "test-segment", Version: version, LatinChunk: latin, CJKPerToken: 1,
		DigitGroup: 3, WhitespaceChunk: 4, PunctChunk: 1, EmojiTokens: 2,
		MessageOverhead: 4, RoleTokens: 1, RequestOverhead: 3,
	})
	if err != nil {
		t.Fatal(err)
	}
	return tok
}

func readCache(t *testing.T, store *state.Store) state.CacheDocument {
	t.Helper()
	data, err := os.ReadFile(store.CachePath())
	if err != nil {
		t.Fatal(err)
	}
	var doc state.CacheDocument
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	return doc
}

func TestOpenCreatesJSONFiles(t *testing.T) {
	store, err := state.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{store.OverlimitPath(), store.CachePath()} {
		if info, err := os.Stat(path); err != nil || info.Size() == 0 {
			t.Fatalf("expected non-empty %s: %v", path, err)
		}
	}
	if doc := readCache(t, store); doc.SchemaVersion != 1 {
		t.Fatalf("cache schema = %d", doc.SchemaVersion)
	}
}

func TestCacheHitMissAndVersionInvalidation(t *testing.T) {
	store, err := state.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	modelID := "local/mock-tiny"
	text := "hello cache"

	v1 := newTokenizer(t, "v1", 4)
	count, hit, err := store.Count(modelID, v1, "message", text)
	if err != nil {
		t.Fatal(err)
	}
	if hit || count.Tokens == 0 {
		t.Fatalf("first count should miss: hit=%v count=%+v", hit, count)
	}
	_, hit, err = store.Count(modelID, v1, "message", text)
	if err != nil {
		t.Fatal(err)
	}
	if !hit {
		t.Fatal("second count should hit")
	}
	if versions := store.CacheVersions(); versions[modelID] != "test-segment@v1" {
		t.Fatalf("version ledger = %v", versions)
	}
	if _, hit, err := store.Count(modelID, v1, "system", "another cached text"); err != nil || hit {
		t.Fatalf("seed second cache entry: hit=%v err=%v", hit, err)
	}

	before := store.Stats()
	v2 := newTokenizer(t, "v2", 8)
	if _, hit, err := store.Count(modelID, v2, "message", text); err != nil || hit {
		t.Fatalf("upgraded tokenizer should miss: hit=%v err=%v", hit, err)
	}
	after := store.Stats()
	if after.CacheInvalidations <= before.CacheInvalidations {
		t.Fatalf("expected invalidation count to increase: before=%+v after=%+v", before, after)
	}
	if versions := store.CacheVersions(); versions[modelID] != "test-segment@v2" {
		t.Fatalf("version ledger was not upgraded: %v", versions)
	}

	doc := readCache(t, store)
	if len(doc.Entries) != 1 {
		t.Fatalf("expected one recomputed entry, got %d", len(doc.Entries))
	}
	for _, entry := range doc.Entries {
		if entry.TokenizerVersion != "v2" {
			t.Fatalf("stale cache entry survived: %+v", entry)
		}
	}

	if _, hit, err := store.Count(modelID, v2, "message", text); err != nil || !hit {
		t.Fatalf("recomputed entry should hit: hit=%v err=%v", hit, err)
	}
}

func TestFragmentsPersistDedupeAndFilter(t *testing.T) {
	dir := t.TempDir()
	store, err := state.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	text := "this fragment did not fit"
	hash := sha256.Sum256([]byte("messages[0].content\x00" + text))
	fragment := state.Fragment{
		ID:   "frag_" + hex.EncodeToString(hash[:])[:16],
		Path: "messages[0].content", Reason: "context_window_exceeded",
		Text: text, Preview: text, Tokens: 7, Bytes: len(text),
		SHA256: hex.EncodeToString(hash[:]), CreatedAt: time.Now().UTC(),
	}
	added, err := store.AddFragments("req_1", "local/mock-tiny", []state.Fragment{fragment})
	if err != nil || added != 1 {
		t.Fatalf("add fragments: added=%d err=%v", added, err)
	}
	added, err = store.AddFragments("req_1", "local/mock-tiny", []state.Fragment{fragment})
	if err != nil || added != 0 {
		t.Fatalf("duplicate fragments: added=%d err=%v", added, err)
	}

	reopened, err := state.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := reopened.FragmentsForRequest("req_1"); len(got) != 1 || got[0].SHA256 != fragment.SHA256 {
		t.Fatalf("fragment not reloaded: %+v", got)
	}
	_, all := reopened.FragmentHistory()
	if len(all) != 1 {
		t.Fatalf("history has %d fragments", len(all))
	}

	fragment.ID = "frag_second"
	added, err = reopened.AddFragments("req_2", "local/mock-tiny", []state.Fragment{fragment})
	if err != nil || added != 1 {
		t.Fatalf("second request: added=%d err=%v", added, err)
	}
	if stats := reopened.Stats(); stats.Fragments != 2 {
		t.Fatalf("fragment stats = %+v", stats)
	}
}

func TestSchemaMismatchIsRejected(t *testing.T) {
	dir := t.TempDir()
	bad := state.OverlimitDocument{SchemaVersion: 99}
	if err := state.WriteJSON(filepath.Join(dir, state.OverlimitFilename), bad); err != nil {
		t.Fatal(err)
	}
	if _, err := state.Open(dir); err == nil {
		t.Fatal("expected schema mismatch error")
	}
}

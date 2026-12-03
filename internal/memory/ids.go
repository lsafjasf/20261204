package memory

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// nowUTC returns the current UTC time with nanosecond precision, matching
// the RFC3339Nano style used by the archived artifacts.
func nowUTC() time.Time { return time.Now().UTC() }

func timestamp() string { return nowUTC().Format(time.RFC3339Nano) }

// newID builds a prefixed random identifier, e.g. mig_e388ee15cc94.
func newID(prefix string, bytesLen int) string {
	b := make([]byte, bytesLen)
	if _, err := rand.Read(b); err != nil {
		// crypto/rand failure is non-recoverable in practice.
		panic(fmt.Sprintf("memory: random id failed: %v", err))
	}
	return prefix + "_" + hex.EncodeToString(b)
}

func newRunID() string      { return newID("mig", 5) } // 10 hex chars
func newConflictID() string { return newID("cf", 6) }  // 12 hex chars
func newExportID() string   { return newID("exp", 5) } // 10 hex chars
func newImportID() string   { return newID("imp", 5) }

// legacyMemoryID maps a v1 id (LEG-001) to the stable v2 memory id
// (mem_legacy_leg_001) used across migration, state and archives.
func legacyMemoryID(legacyID string) string {
	return "mem_legacy_" + strings.ToLower(strings.ReplaceAll(legacyID, "-", "_"))
}

// parseTime parses RFC3339 timestamps (with or without fractional seconds).
// Empty strings are reported as a zero time with ok=false.
func parseTime(s string) (time.Time, bool) {
	if s == "" {
		return time.Time{}, false
	}
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return t, true
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t, true
	}
	return time.Time{}, false
}

// normalizeUTC converts a timestamp to a canonical UTC RFC3339 (seconds)
// string. Unparseable values are returned unchanged.
func normalizeUTC(s string) string {
	if t, ok := parseTime(s); ok {
		return t.UTC().Format("2006-01-02T15:04:05Z")
	}
	return s
}

// sameInstant reports whether two timestamp strings denote the same instant.
// When either value is unparseable it falls back to textual equality.
func sameInstant(a, b string) bool {
	ta, oka := parseTime(a)
	tb, okb := parseTime(b)
	if oka && okb {
		return ta.Equal(tb)
	}
	return a == b
}

// canonicalJSON renders v as deterministic compact JSON with sorted map
// keys. Struct field order is ignored on purpose so checksum verification is
// independent of the producer's struct layout.
func canonicalJSON(v any) ([]byte, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	var generic any
	if err := json.Unmarshal(b, &generic); err != nil {
		return nil, err
	}
	return json.Marshal(generic)
}

// packageChecksum computes sha256 over the canonical package content with
// the checksum field removed.
func packageChecksum(pkg *ExportPackage) (string, error) {
	cp := *pkg
	cp.Checksum = ""
	raw, err := canonicalJSON(cp)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}

// verifyChecksum reports whether pkg.Checksum matches the canonical content.
// Packages produced by other tooling with a different checksum scheme simply
// report false; import still proceeds for structurally valid packages.
func verifyChecksum(pkg *ExportPackage) bool {
	want := pkg.Checksum
	if want == "" {
		return true
	}
	got, err := packageChecksum(pkg)
	if err != nil {
		return false
	}
	return got == want
}

package policy

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

const policyDoc = `[
  {
    "id": "medical-chat", "version": 1,
    "models": ["medical-model"], "purposes": ["medical"], "priority": 100,
    "updatedAt": "2026-12-01T00:00:00Z",
    "fields": [{"fieldPath": "user.phone", "mode": "partial", "required": true}],
    "patterns": [{"name": "phone", "regex": "1[3-9]\\d{9}", "mode": "partial"}]
  },
  {
    "id": "general-chat", "version": 1,
    "models": ["*"], "purposes": ["*"], "priority": 1,
    "updatedAt": "2026-12-01T00:00:00Z",
    "fields": [{"fieldPath": "user.phone", "mode": "redact", "required": true}],
    "patterns": [{"name": "phone", "regex": "1[3-9]\\d{9}", "mode": "redact"}]
  }
]`

func writePolicies(t *testing.T, doc string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "policies.json")
	if err := os.WriteFile(path, []byte(doc), 0o600); err != nil {
		t.Fatalf("write policies: %v", err)
	}
	return path
}

func TestMatchPrefersSpecificHighPriorityPolicy(t *testing.T) {
	store, err := NewStore(writePolicies(t, policyDoc))
	if err != nil {
		t.Fatalf("new store: %v", err)
	}
	got, err := store.Match("medical-model", "medical")
	if err != nil {
		t.Fatalf("match: %v", err)
	}
	if got.ID != "medical-chat" {
		t.Fatalf("expected medical-chat, got %s", got.ID)
	}

	general, err := store.Match("chat-model", "general")
	if err != nil || general.ID != "general-chat" {
		t.Fatalf("expected wildcard general-chat, got %+v err=%v", general, err)
	}
}

func TestMatchRequiresBothModelAndPurpose(t *testing.T) {
	store, err := NewStore(writePolicies(t, policyDoc))
	if err != nil {
		t.Fatalf("new store: %v", err)
	}
	// Same model family but general purpose must not pick the medical policy.
	got, err := store.Match("medical-model", "general")
	if err != nil {
		t.Fatalf("expected wildcard fallback, got error %v", err)
	}
	if got.ID != "general-chat" {
		t.Fatalf("general purpose must fall back to general-chat, got %s", got.ID)
	}
}

func TestMatchReturnsSentinelWhenNothingApplies(t *testing.T) {
	doc := `[{
	  "id": "only-medical", "version": 1,
	  "models": ["medical-model"], "purposes": ["medical"],
	  "fields": [], "patterns": []
	}]`
	store, _ := NewStore(writePolicies(t, doc))
	if _, err := store.Match("chat-model", "general"); !errors.Is(err, ErrNoPolicy) {
		t.Fatalf("expected ErrNoPolicy, got %v", err)
	}
}

func TestReloadReportsVersionChanges(t *testing.T) {
	path := writePolicies(t, policyDoc)
	store, _ := NewStore(path)

	upgraded := `[
	  {
	    "id": "medical-chat", "version": 2,
	    "models": ["medical-model"], "purposes": ["medical"], "priority": 100,
	    "updatedAt": "2026-12-04T00:00:00Z",
	    "fields": [{"fieldPath": "user.phone", "mode": "block", "required": true}],
	    "patterns": [{"name": "phone", "regex": "1[3-9]\\d{9}", "mode": "block"}]
	  },
	  {
	    "id": "general-chat", "version": 1,
	    "models": ["*"], "purposes": ["*"], "priority": 1,
	    "updatedAt": "2026-12-01T00:00:00Z",
	    "fields": [{"fieldPath": "user.phone", "mode": "redact", "required": true}],
	    "patterns": [{"name": "phone", "regex": "1[3-9]\\d{9}", "mode": "redact"}]
	  }
	]`
	if err := os.WriteFile(path, []byte(upgraded), 0o600); err != nil {
		t.Fatalf("rewrite: %v", err)
	}
	changed, err := store.Reload()
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	if len(changed) != 1 || changed[0].PolicyID != "medical-chat" || changed[0].Version != 2 {
		t.Fatalf("expected one medical-chat v2 change, got %+v", changed)
	}
}

func TestInvalidPolicyRejected(t *testing.T) {
	doc := `[{"id": "bad", "version": 1, "models": ["*"], "purposes": ["*"],
	  "fields": [{"fieldPath": "x", "mode": "nope"}], "patterns": []}]`
	if _, err := NewStore(writePolicies(t, doc)); !errors.Is(err, ErrInvalidPolicy) {
		t.Fatalf("expected ErrInvalidPolicy, got %v", err)
	}
}

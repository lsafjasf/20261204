package mapping

import (
	"testing"

	"github.com/lsafjasf/20261204/contractgate/internal/contract"
)

const v1Rich = `{
  "ticket_id": "T-9", "category": "billing", "priority": "urgent",
  "summary": "s", "sentiment": "negative", "confidence": 0.8,
  "tags": ["a"], "assignee": "Alice", "estimated_hours": 3,
  "metadata": {"language": "zh", "channel": "mobile"}, "created_at": "2026-01-01T00:00:00Z"
}`

func TestApplyMapsAllTransforms(t *testing.T) {
	mf, err := contract.LoadMapping("../../contracts/migration-mapping.json")
	if err != nil {
		t.Fatal(err)
	}
	res, err := Apply([]byte(v1Rich), mf)
	if err != nil {
		t.Fatal(err)
	}
	d := res.Document
	checks := map[string]any{
		"case_id":          "T-9",
		"issue_category":   "billing",
		"severity":         "P0",
		"summary":          "s",
		"sentiment":        "frustrated",
		"confidence_score": float64(0.8),
		"labels":           []any{"a"},
		"locale":           "zh",
		"channel":          "mobile",
		"created_at":       "2026-01-01T00:00:00Z",
	}
	for path, want := range checks {
		got, ok := getPath(d, path)
		if !ok {
			t.Errorf("missing mapped path %s", path)
			continue
		}
		if !equalAny(got, want) {
			t.Errorf("path %s = %v (%T), want %v", path, got, got, want)
		}
	}
	owner, _ := d["owner"].(map[string]any)
	if owner["display_name"] != "Alice" || owner["id"] != "legacy:Alice" {
		t.Fatalf("owner mapping wrong: %+v", owner)
	}
	est, _ := d["estimate"].(map[string]any)
	if est["value"] != float64(3) || est["unit"] != "hours" {
		t.Fatalf("estimate mapping wrong: %+v", est)
	}
	if _, stillOld := d["ticket_id"]; stillOld {
		t.Error("old key ticket_id must not appear in adapted document root")
	}
	if len(res.Actions) < 12 {
		t.Errorf("expected 12+ actions, got %d", len(res.Actions))
	}
}

func TestApplyReportsUnmappedEnum(t *testing.T) {
	mf, err := contract.LoadMapping("../../contracts/migration-mapping.json")
	if err != nil {
		t.Fatal(err)
	}
	doc := `{"ticket_id":"T","category":"other","priority":"critical","summary":"s","metadata":{"language":"en"}}`
	res, err := Apply([]byte(doc), mf)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Warnings) == 0 {
		t.Fatal("expected unmapped enum warning for critical")
	}
	sev, _ := getPath(res.Document, "severity")
	if sev != "critical" {
		t.Fatalf("unmapped enum value should be preserved for validator to flag, got %v", sev)
	}
}

func equalAny(a, b any) bool {
	switch av := a.(type) {
	case float64:
		bv, ok := b.(float64)
		return ok && av == bv
	case []any:
		bv, ok := b.([]any)
		if !ok || len(av) != len(bv) {
			return false
		}
		for i := range av {
			if av[i] != bv[i] {
				return false
			}
		}
		return true
	default:
		return a == b
	}
}

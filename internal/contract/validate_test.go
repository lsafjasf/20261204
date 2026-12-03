package contract

import (
	"strings"
	"testing"
)

const legacyV1Doc = `{
  "ticket_id": "T-1", "category": "billing", "priority": "urgent",
  "summary": "double charge", "sentiment": "negative", "confidence": 0.9,
  "tags": ["a"], "assignee": "Alice", "estimated_hours": 2,
  "metadata": {"language": "en", "channel": "web"}
}`

func TestValidateCollectsAllFieldFailures(t *testing.T) {
	_, v2, _ := loadBundle(t)
	failures, err := ValidateDocument([]byte(legacyV1Doc), v2)
	if err != nil {
		t.Fatal(err)
	}
	paths := map[string]string{}
	for _, f := range failures {
		paths[f.FieldPath] = f.Code
	}
	if paths["ticket_id"] != "unknown_field" {
		t.Errorf("expected ticket_id unknown_field, got %v", paths)
	}
	if paths["priority"] != "unknown_field" {
		t.Errorf("expected priority unknown_field, got %v", paths)
	}
	if paths["case_id"] != "missing_required" {
		t.Errorf("expected case_id missing_required, got %v", paths)
	}
	if paths["severity"] != "missing_required" {
		t.Errorf("expected severity missing_required, got %v", paths)
	}
	if paths["locale"] != "missing_required" {
		t.Errorf("expected locale missing_required, got %v", paths)
	}
	if paths["owner"] != "missing_required" {
		t.Errorf("expected owner missing_required, got %v", paths)
	}
}

func TestStrictDecodeUsesStdlibUnknownFields(t *testing.T) {
	var v2 TriageV2
	err := StrictDecode([]byte(legacyV1Doc), &v2)
	if err == nil {
		t.Fatal("legacy v1 document must fail strict decode into v2")
	}

	minimal := `{"ticket_id":"T-1","summary":"s"}`
	var minimalV2 TriageV2
	if err := StrictDecode([]byte(minimal), &minimalV2); err == nil || !strings.Contains(err.Error(), "ticket_id") {
		t.Fatalf("expected stdlib unknown field ticket_id error, got %v", err)
	}

	goodV2 := `{
	  "case_id": "C-1", "issue_category": "security", "severity": "P0",
	  "summary": "outage", "locale": "en",
	  "owner": {"id": "o-1", "display_name": "Alice"},
	  "sentiment": "frustrated", "confidence_score": 0.9,
	  "labels": ["x"], "estimate": {"value": 2, "unit": "hours"}
	}`
	var ok TriageV2
	if err := StrictDecode([]byte(goodV2), &ok); err != nil {
		t.Fatalf("valid v2 doc must strict-decode: %v", err)
	}
	if ok.Severity != "P0" || ok.Owner.DisplayName != "Alice" || ok.Estimate.Unit != "hours" {
		t.Fatalf("decoded values wrong: %+v", ok)
	}

	badEnum := strings.Replace(goodV2, `"P0"`, `"urgent"`, 1)
	var bad TriageV2
	if err := StrictDecode([]byte(badEnum), &bad); err == nil || !strings.Contains(err.Error(), "severity") {
		t.Fatalf("expected enum rejection via stdlib UnmarshalJSON, got %v", err)
	}
}

func TestValidateEnumAndRange(t *testing.T) {
	_, v2, _ := loadBundle(t)
	doc := `{"case_id":"C","issue_category":"billing","severity":"P1","summary":"s",
	  "locale":"en","owner":{"id":"o","display_name":"A"},"confidence_score": 1.7}`
	failures, err := ValidateDocument([]byte(doc), v2)
	if err != nil {
		t.Fatal(err)
	}
	foundRange := false
	for _, f := range failures {
		if f.FieldPath == "confidence_score" && f.Code == "out_of_range" {
			foundRange = true
		}
	}
	if !foundRange {
		t.Fatalf("expected confidence_score range failure: %+v", failures)
	}
}

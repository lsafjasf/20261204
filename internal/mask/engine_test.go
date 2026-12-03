package mask

import (
	"strings"
	"testing"

	"privacygate/internal/policy"
)

func testPolicy() policy.Policy {
	return policy.Policy{
		ID: "p", Version: 1, Models: []string{"*"}, Purposes: []string{"*"},
		Fields: []policy.FieldRule{
			{FieldPath: "user.phone", Mode: policy.MaskPartial, Required: true},
			{FieldPath: "user.idCard", Mode: policy.MaskBlock},
			{FieldPath: "user.email", Mode: policy.MaskHash},
		},
		Patterns: []policy.ContentPattern{
			{Name: "phone", Regex: `1[3-9]\d{9}`, Mode: policy.MaskPartial},
			{Name: "email", Regex: `[a-zA-Z0-9._%+-]+@[a-zA-Z0-9.-]+\.[a-zA-Z]{2,}`, Mode: policy.MaskRedact},
		},
	}
}

func TestSanitizeRequestMasksFieldsAndContent(t *testing.T) {
	p := testPolicy()
	engine, err := NewEngine(p)
	if err != nil {
		t.Fatalf("engine: %v", err)
	}
	payload := map[string]any{
		"user": map[string]any{
			"phone":  "13812345678",
			"email":  "alice@example.com",
			"idCard": "11010119900307123X",
		},
		"messages": []any{
			map[string]any{"role": "user", "content": "回电 13812345678 或 mail alice@example.com"},
		},
	}

	report := engine.SanitizeRequest(p, payload)
	if report.OK {
		t.Fatalf("expected block failure from idCard field, got ok; errors=%v", report.Errors)
	}

	phone := payload["user"].(map[string]any)["phone"].(string)
	if strings.Contains(phone, "13812345678") {
		t.Fatalf("phone not masked: %s", phone)
	}
	email := payload["user"].(map[string]any)["email"].(string)
	if !strings.HasPrefix(email, "sha256:") {
		t.Fatalf("email not hashed: %s", email)
	}

	msg := payload["messages"].([]any)[0].(map[string]any)["content"].(string)
	if strings.Contains(msg, "alice@example.com") {
		t.Fatalf("content email not redacted: %s", msg)
	}
	if strings.Contains(msg, "13812345678") {
		t.Fatalf("content phone not masked: %s", msg)
	}

	if len(report.Hits) == 0 {
		t.Fatalf("expected at least one hit")
	}
}

func TestSanitizeRequestMissingRequiredFails(t *testing.T) {
	p := testPolicy()
	engine, _ := NewEngine(p)
	report := engine.SanitizeRequest(p, map[string]any{})
	if report.OK {
		t.Fatalf("missing required phone must fail sanitization")
	}
	if len(report.Errors) == 0 {
		t.Fatalf("expected an error message")
	}
}

func TestScanResponseCatchesSensitiveSample(t *testing.T) {
	p := testPolicy()
	engine, _ := NewEngine(p)
	text := "模型回复：联系 13998765432 或 ops@example.com"
	report := engine.ScanResponse(p, &text)
	if !report.OK {
		t.Fatalf("unexpected failure: %v", report.Errors)
	}
	if strings.Contains(text, "13998765432") || strings.Contains(text, "ops@example.com") {
		t.Fatalf("response not sanitized: %s", text)
	}
	if len(report.Hits) != 2 {
		t.Fatalf("expected phone+email hits, got %d", len(report.Hits))
	}
}

func TestBlockPatternStopsResponse(t *testing.T) {
	p := policy.Policy{
		ID: "b", Version: 1, Models: []string{"*"}, Purposes: []string{"*"},
		Patterns: []policy.ContentPattern{
			{Name: "secret", Regex: `TOPSECRET`, Mode: policy.MaskBlock},
		},
	}
	engine, _ := NewEngine(p)
	text := "包含 TOPSECRET 字样"
	report := engine.ScanResponse(p, &text)
	if report.OK {
		t.Fatalf("block pattern must fail the response report")
	}
}

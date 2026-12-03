package mockresp

import (
	"path/filepath"
	"testing"
)

func TestLoadRepositoryMockRegistry(t *testing.T) {
	file, err := Load(filepath.Join("..", "..", "mock", "constraint_responses.json"))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	receipt := file.RetainConstraint("MOCK-CR-HARD-01", "HARD-01")
	if receipt.Decision != "retain_verbatim" || receipt.Source != "local-mock" || receipt.TargetID != "HARD-01" {
		t.Fatalf("unexpected receipt: %+v", receipt)
	}
	completion := file.Complete("ctx-fit-002")
	if completion.ID != "MOCK-COMP-FIT-002" {
		t.Fatalf("completion id = %q", completion.ID)
	}
	if completion.CompletionTokens != 46 {
		t.Fatalf("completion tokens = %d, want 46", completion.CompletionTokens)
	}
	if completion.CompletionPreview == "" {
		t.Fatal("completion preview empty")
	}
}

func TestCompletionIDDerivation(t *testing.T) {
	cases := map[string]string{
		"ctx-fit-002":           "MOCK-COMP-FIT-002",
		"ctx-hard-overflow-001": "MOCK-COMP-HARD-OVERFLOW-001",
		"simple":                "MOCK-COMP-SIMPLE",
	}
	for in, want := range cases {
		if got := CompletionID(in); got != want {
			t.Errorf("CompletionID(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestRetainConstraintFallback(t *testing.T) {
	file := &File{ConstraintResponses: map[string]ConstraintResponse{}}
	receipt := file.RetainConstraint("MOCK-CR-UNKNOWN", "HC-X")
	if receipt.Decision != "retain_verbatim" || receipt.Source != "local-mock" {
		t.Fatalf("fallback receipt wrong: %+v", receipt)
	}
}

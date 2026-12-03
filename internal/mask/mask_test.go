package mask

import (
	"strings"
	"testing"

	"contextaudit/internal/domain"
)

func TestLabelNonSensitive(t *testing.T) {
	src := domain.Source{Kind: "doc", Ref: "docs/a.md"}
	if got := Label(src, false); got != "docs/a.md" {
		t.Fatalf("non-sensitive label = %q, want raw ref", got)
	}
}

func TestLabelSensitiveIsMasked(t *testing.T) {
	src := domain.Source{Kind: "credential_note", Ref: "vault/team-a/key-42"}
	got := Label(src, true)
	if !strings.HasPrefix(got, "masked:credential_note:") {
		t.Fatalf("masked label = %q, wrong prefix", got)
	}
	if strings.Contains(got, "vault") || strings.Contains(got, "key-42") {
		t.Fatalf("masked label %q leaks raw reference", got)
	}
}

func TestLabelStable(t *testing.T) {
	src := domain.Source{Kind: "k", Ref: "secret-ref"}
	if Label(src, true) != Label(src, true) {
		t.Fatal("masked labels are not stable for the same ref")
	}
}

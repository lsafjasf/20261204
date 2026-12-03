package leastprivilege

import "testing"

func TestLocalMockSuggestsMinimumScopes(t *testing.T) {
	catalog, err := New()
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	suggestion, ok := catalog.Suggest("email.send")
	if !ok {
		t.Fatal("email.send missing from local mock")
	}
	if suggestion.Provider != "mail" || len(suggestion.Scopes) != 1 || suggestion.Scopes[0] != "mail.send" {
		t.Fatalf("unexpected suggestion: %+v", suggestion)
	}
	if _, ok := catalog.Suggest("admin.delete_all"); ok {
		t.Fatal("unknown action should not be suggested")
	}
}

func TestCatalogRejectsMalformedEntries(t *testing.T) {
	if _, err := NewFromJSON([]byte(`{"email.send":{"provider":"mail"}}`)); err == nil {
		t.Fatal("missing scopes should be rejected")
	}
	if _, err := NewFromJSON([]byte(`{"Email.Send":{"provider":"mail","scopes":["mail.send"]}}`)); err == nil {
		t.Fatal("invalid action should be rejected")
	}
}

func TestSuggestionCopiesScopes(t *testing.T) {
	catalog, err := New()
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	first, _ := catalog.Suggest("email.send")
	first.Scopes[0] = "mutated"
	second, _ := catalog.Suggest("email.send")
	if second.Scopes[0] != "mail.send" {
		t.Fatal("catalog exposed mutable internal scopes")
	}
}

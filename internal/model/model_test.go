package model_test

import (
	"encoding/json"
	"errors"
	"testing"

	"example.com/modelbudget/internal/model"
	"example.com/modelbudget/internal/tokenizer"
)

func testTokenizer(t *testing.T) *tokenizer.Tokenizer {
	t.Helper()
	tok, err := tokenizer.New(tokenizer.Profile{
		ID: "test", Version: "v1", LatinChunk: 4, CJKPerToken: 1,
		DigitGroup: 3, WhitespaceChunk: 4, PunctChunk: 1, EmojiTokens: 2,
		MessageOverhead: 4, RoleTokens: 1, RequestOverhead: 3,
	})
	if err != nil {
		t.Fatal(err)
	}
	return tok
}

func TestDefaultRegistryResolvesActualModelLimits(t *testing.T) {
	registry, err := model.DefaultRegistry()
	if err != nil {
		t.Fatal(err)
	}
	info, tok, err := registry.Resolve("openai/gpt-4o-mini")
	if err != nil {
		t.Fatal(err)
	}
	if info.ContextWindow != 128000 || info.Provider != "openai" {
		t.Fatalf("unexpected model info: %+v", info)
	}
	if tok.ID() != "openai-o200k-segment" || tok.Version() != "v1" {
		t.Fatalf("unexpected tokenizer: %s@%s", tok.ID(), tok.Version())
	}

	other, otherTok, err := registry.Resolve("anthropic/claude-sonnet-4")
	if err != nil {
		t.Fatal(err)
	}
	if other.ContextWindow != 200000 {
		t.Fatalf("anthropic window = %d", other.ContextWindow)
	}
	if otherTok.ID() == tok.ID() {
		t.Fatalf("providers must not share tokenizer: %s", tok.ID())
	}
}

func TestUnknownModelIsTyped(t *testing.T) {
	registry, err := model.DefaultRegistry()
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = registry.Resolve("missing/model")
	var unknown *model.UnknownModelError
	if !errors.As(err, &unknown) {
		t.Fatalf("expected UnknownModelError, got %T %v", err, err)
	}
	if len(unknown.Available) == 0 {
		t.Fatal("expected available models in error")
	}
}

func TestRegistryRejectsMissingTokenizer(t *testing.T) {
	_, err := model.NewRegistry([]model.Info{{
		ID: "x/y", Provider: "x", TokenizerID: "missing",
		ContextWindow: 100, DefaultOutputTokens: 10, MaxOutputTokens: 20,
	}}, []*tokenizer.Tokenizer{testTokenizer(t)})
	if err == nil {
		t.Fatal("expected missing tokenizer error")
	}
}

func TestChatRequestValidation(t *testing.T) {
	cases := []model.ChatRequest{
		{},
		{Model: "x", MaxOutputTokens: -1},
		{Model: "x", Messages: []model.Message{{Content: "hi"}}},
		{Model: "x", Tools: []json.RawMessage{json.RawMessage(`{`)}},
	}
	for _, req := range cases {
		if err := req.Validate(); err == nil {
			t.Fatalf("expected validation error for %+v", req)
		}
	}
	valid := model.ChatRequest{Model: "x", Messages: []model.Message{{Role: "user", Content: "hi"}}}
	if err := valid.Validate(); err != nil {
		t.Fatalf("valid request rejected: %v", err)
	}
}

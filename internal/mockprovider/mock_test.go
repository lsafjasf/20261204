package mockprovider_test

import (
	"context"
	"strings"
	"testing"

	"example.com/modelbudget/internal/mockprovider"
	"example.com/modelbudget/internal/model"
)

func TestSamplesAreGeneratedByLocalMock(t *testing.T) {
	registry, err := model.DefaultRegistry()
	if err != nil {
		t.Fatal(err)
	}
	provider, err := mockprovider.New(registry)
	if err != nil {
		t.Fatal(err)
	}
	samples, err := provider.Samples()
	if err != nil {
		t.Fatal(err)
	}
	if len(samples) != len(registry.Models())*4 {
		t.Fatalf("samples = %d", len(samples))
	}
	for _, sample := range samples {
		if sample.Source != "mockprovider:local" || sample.TokenizerVersion == "" || sample.Count.Tokens < 1 {
			t.Fatalf("bad sample: %+v", sample)
		}
	}
	if !strings.Contains(samples[0].TokenizerID, "-segment") {
		t.Fatalf("unexpected tokenizer: %s", samples[0].TokenizerID)
	}
}

func TestSendIsDeterministicAndBounded(t *testing.T) {
	registry, err := model.DefaultRegistry()
	if err != nil {
		t.Fatal(err)
	}
	info, tok, err := registry.Resolve("local/mock-tiny")
	if err != nil {
		t.Fatal(err)
	}
	provider, err := mockprovider.New(registry)
	if err != nil {
		t.Fatal(err)
	}
	chat := model.ChatRequest{
		Model:    info.ID,
		System:   "be brief",
		Messages: []model.Message{{Role: "user", Content: "hello"}},
	}
	req := mockprovider.SendRequest{
		Model: info, Tokenizer: tok, Chat: chat, MaxOutputTokens: 20, PromptTokens: 37,
	}
	first, err := provider.Send(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	second, err := provider.Send(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if first.ID != second.ID || first.Content != second.Content {
		t.Fatalf("mock is not deterministic: %+v %+v", first, second)
	}
	if first.Usage.PromptTokens != 37 {
		t.Fatalf("prompt usage = %d", first.Usage.PromptTokens)
	}
	if tok.Count(first.Content).Tokens > req.MaxOutputTokens {
		t.Fatalf("completion exceeds output limit: %q", first.Content)
	}
	if !strings.Contains(first.Usage.Source, "mockprovider:local") ||
		!strings.Contains(first.Usage.Source, tok.Version()) {
		t.Fatalf("usage source = %q", first.Usage.Source)
	}
}

func TestSendRequiresPositiveOutputLimit(t *testing.T) {
	registry, err := model.DefaultRegistry()
	if err != nil {
		t.Fatal(err)
	}
	info, tok, err := registry.Resolve("local/mock-tiny")
	if err != nil {
		t.Fatal(err)
	}
	provider, err := mockprovider.New(registry)
	if err != nil {
		t.Fatal(err)
	}
	_, err = provider.Send(context.Background(), mockprovider.SendRequest{
		Model: info, Tokenizer: tok, MaxOutputTokens: 0,
	})
	if err == nil {
		t.Fatal("expected output limit error")
	}
}

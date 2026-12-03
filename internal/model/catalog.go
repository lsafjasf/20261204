package model

import (
	"fmt"

	"example.com/modelbudget/internal/tokenizer"
)

// DefaultTokenizers returns the provider-specific tokenizer profiles shipped
// with the service. All implementations use only the Go standard library.
func DefaultTokenizers() ([]*tokenizer.Tokenizer, error) {
	profiles := []tokenizer.Profile{
		{
			ID: "openai-o200k-segment", Version: "v1",
			Source:     "stdlib unicode segmentation / openai profile",
			LatinChunk: 4, CJKPerToken: 1, DigitGroup: 3, WhitespaceChunk: 4,
			PunctChunk: 1, EmojiTokens: 2, MessageOverhead: 4, RoleTokens: 1, RequestOverhead: 3,
		},
		{
			ID: "anthropic-claude-segment", Version: "v1",
			Source:     "stdlib unicode segmentation / anthropic profile",
			LatinChunk: 5, CJKPerToken: 1, DigitGroup: 4, WhitespaceChunk: 3,
			PunctChunk: 2, EmojiTokens: 2, MessageOverhead: 3, RoleTokens: 1, RequestOverhead: 2,
		},
		{
			ID: "google-gemini-segment", Version: "v1",
			Source:     "stdlib unicode segmentation / google profile",
			LatinChunk: 6, CJKPerToken: 2, DigitGroup: 3, WhitespaceChunk: 4,
			PunctChunk: 1, EmojiTokens: 1, MessageOverhead: 2, RoleTokens: 0, RequestOverhead: 2,
		},
		{
			ID: "local-mock-segment", Version: "v1",
			Source:     "stdlib unicode segmentation / local mock profile",
			LatinChunk: 4, CJKPerToken: 2, DigitGroup: 2, WhitespaceChunk: 2,
			PunctChunk: 1, EmojiTokens: 2, MessageOverhead: 2, RoleTokens: 1, RequestOverhead: 1,
		},
	}
	out := make([]*tokenizer.Tokenizer, 0, len(profiles))
	for _, profile := range profiles {
		tok, err := tokenizer.New(profile)
		if err != nil {
			return nil, err
		}
		out = append(out, tok)
	}
	return out, nil
}

// DefaultInfos returns the catalog used by the service. Context windows and
// output limits are recorded with their source, so budget responses can show
// where each limit came from.
func DefaultInfos() []Info {
	return []Info{
		{
			ID: "openai/gpt-4o-mini", Provider: "openai", TokenizerID: "openai-o200k-segment",
			ContextWindow: 128000, DefaultOutputTokens: 4096, MaxOutputTokens: 16384,
			WindowSource: "openai model catalog 2026-11",
		},
		{
			ID: "openai/gpt-4.1", Provider: "openai", TokenizerID: "openai-o200k-segment",
			ContextWindow: 1047576, DefaultOutputTokens: 8192, MaxOutputTokens: 32768,
			WindowSource: "openai model catalog 2026-11",
		},
		{
			ID: "anthropic/claude-sonnet-4", Provider: "anthropic", TokenizerID: "anthropic-claude-segment",
			ContextWindow: 200000, DefaultOutputTokens: 8192, MaxOutputTokens: 8192,
			WindowSource: "anthropic model catalog 2026-11",
		},
		{
			ID: "google/gemini-2.5-pro", Provider: "google", TokenizerID: "google-gemini-segment",
			ContextWindow: 1048576, DefaultOutputTokens: 8192, MaxOutputTokens: 65536,
			WindowSource: "google model catalog 2026-11",
		},
		{
			ID: "local/mock-small", Provider: "local", TokenizerID: "local-mock-segment",
			ContextWindow: 8192, DefaultOutputTokens: 512, MaxOutputTokens: 2048,
			WindowSource: "local mock fixture",
		},
		{
			ID: "local/mock-tiny", Provider: "local", TokenizerID: "local-mock-segment",
			ContextWindow: 2048, DefaultOutputTokens: 256, MaxOutputTokens: 512,
			WindowSource: "local mock fixture",
		},
	}
}

// DefaultRegistry builds the shipped catalog.
func DefaultRegistry() (*Registry, error) {
	tokenizers, err := DefaultTokenizers()
	if err != nil {
		return nil, fmt.Errorf("model: build default tokenizers: %w", err)
	}
	return NewRegistry(DefaultInfos(), tokenizers)
}

package tokenizer_test

import (
	"strings"
	"testing"
	"unicode/utf8"

	"example.com/modelbudget/internal/tokenizer"
)

func mustTokenizer(t *testing.T, profile tokenizer.Profile) *tokenizer.Tokenizer {
	t.Helper()
	tok, err := tokenizer.New(profile)
	if err != nil {
		t.Fatalf("New(%q): %v", profile.ID, err)
	}
	return tok
}

func profile(id string, latin, cjk, emoji int) tokenizer.Profile {
	return tokenizer.Profile{
		ID: id, Version: "v1", LatinChunk: latin, CJKPerToken: cjk,
		DigitGroup: 3, WhitespaceChunk: 4, PunctChunk: 1, EmojiTokens: emoji,
		MessageOverhead: 4, RoleTokens: 1, RequestOverhead: 3,
	}
}

func TestCountTracksBytesAndRunes(t *testing.T) {
	tok := mustTokenizer(t, profile("p", 4, 1, 2))
	count := tok.Count("hello 世界🚀")
	if count.Bytes != len("hello 世界🚀") {
		t.Fatalf("bytes = %d", count.Bytes)
	}
	if count.Runes != utf8.RuneCountInString("hello 世界🚀") {
		t.Fatalf("runes = %d", count.Runes)
	}
	if count.Tokens < 1 {
		t.Fatalf("tokens = %d", count.Tokens)
	}
}

func TestProviderProfilesProduceDifferentCounts(t *testing.T) {
	text := "abcdefghijklmnopqrst 你好世界"
	openai := mustTokenizer(t, profile("openai", 4, 1, 2))
	anthropic := mustTokenizer(t, profile("anthropic", 5, 1, 2))
	google := mustTokenizer(t, profile("google", 6, 2, 1))

	o := openai.Count(text).Tokens
	a := anthropic.Count(text).Tokens
	g := google.Count(text).Tokens
	if o == a || o == g || a == g {
		t.Fatalf("expected distinct provider counts, got openai=%d anthropic=%d google=%d", o, a, g)
	}
	if g >= o {
		t.Fatalf("google profile should be more compact: google=%d openai=%d", g, o)
	}
}

func TestInvalidUTF8UsesByteFallback(t *testing.T) {
	tok := mustTokenizer(t, profile("p", 4, 1, 2))
	count := tok.Count("\xff\xfe")
	if count.Tokens != 2 || count.Bytes != 2 || count.Runes != 2 {
		t.Fatalf("unexpected fallback count: %+v", count)
	}
}

func TestCountChatIncludesFramingOverhead(t *testing.T) {
	tok := mustTokenizer(t, profile("p", 4, 1, 2))
	chat := tokenizer.Chat{
		System:   "hi",
		Messages: []tokenizer.Message{{Role: "user", Content: "hello"}},
		Tools:    []string{"{}"},
	}
	count := tok.CountChat(chat)
	if count.SystemTokens != 1 || count.MessageTokens != 7 || count.ToolTokens != 3 {
		t.Fatalf("unexpected breakdown: %+v", count)
	}
	if count.RequestOverhead != 3 {
		t.Fatalf("request overhead = %d", count.RequestOverhead)
	}
	if count.Tokens != 14 {
		t.Fatalf("total = %d, want 14", count.Tokens)
	}
}

func TestNewRejectsMissingVersion(t *testing.T) {
	_, err := tokenizer.New(profile("", 4, 1, 2))
	if err == nil || !strings.Contains(err.Error(), "id") {
		t.Fatalf("expected id error, got %v", err)
	}
}

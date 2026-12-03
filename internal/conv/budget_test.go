package conv_test

import (
	"testing"

	"github.com/lsafjasf/20261204/longconv/internal/conv"
)

func TestEstimateTokensDeterministic(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want int
	}{
		{"empty", "", 0},
		{"latin words", "hello world", 2},
		{"cjk per rune", "你好", 2},
		{"go version line", "Go 1.24", 4},
		{"punctuation splits words", "foo,bar", 3},
		{"mixed cjk and latin", "用 Go 写", 3},
		{"whitespace ignored", "   a\t\n b  ", 2},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := conv.EstimateTokens(tc.in)
			if got != tc.want {
				t.Fatalf("EstimateTokens(%q) = %d, want %d", tc.in, got, tc.want)
			}
			again := conv.EstimateTokens(tc.in)
			if again != got {
				t.Fatalf("EstimateTokens not deterministic: %d vs %d", got, again)
			}
		})
	}
}

func TestBudgetThreshold(t *testing.T) {
	b := conv.NewBudget(100, 0.8, 80)
	if b.Threshold != 80 {
		t.Fatalf("threshold = %d, want 80", b.Threshold)
	}
	if !b.ShouldCompress() {
		t.Fatal("used=80 should reach threshold 80")
	}
	bLow := conv.NewBudget(100, 0.8, 79)
	if bLow.ShouldCompress() {
		t.Fatal("used=79 should not reach threshold 80")
	}

	clamped := conv.NewBudget(0, 2, 0)
	if clamped.Limit != conv.DefaultBudgetLimit || clamped.TriggerRatio != conv.DefaultTriggerRatio {
		t.Fatalf("invalid budget args not clamped: %+v", clamped)
	}
}

func TestConversationTokens(t *testing.T) {
	msgs := []conv.Message{
		{ID: "a", Content: "你好"},
		{ID: "b", Content: "Go"},
	}
	if got := conv.ConversationTokens(msgs); got != 3 {
		t.Fatalf("ConversationTokens = %d, want 3", got)
	}
}

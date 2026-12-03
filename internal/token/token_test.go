package token

import "testing"

func TestEstimateRules(t *testing.T) {
	cases := []struct {
		name string
		text string
		want int
	}{
		{"empty", "", 0},
		{"only whitespace", "  \n\t ", 0},
		{"pure Chinese", "你好世界", 4},
		{"Chinese punctuation", "【硬约束】，。；", 8},
		{"ascii words", "hello world", 2},
		{"ascii digit runs", "HC-001 and SHA-256", 7},
		{"mixed", "预算 Token 123 个", 5},
		{"stable across calls", "中文English123，混合。", Estimate("中文English123，混合。")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := Estimate(tc.text)
			if tc.want != got {
				t.Fatalf("Estimate(%q) = %d, want %d", tc.text, got, tc.want)
			}
			if Estimate(tc.text) != got {
				t.Fatalf("Estimate not deterministic")
			}
		})
	}
}

func TestEstimateDigitAndLetterRuns(t *testing.T) {
	if got := Estimate("MOCK-CR-HC-001"); got != 7 {
		t.Fatalf("got %d, want 7 (MOCK, CR, HC, 001 plus three hyphens)", got)
	}
}

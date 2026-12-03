package token

import "testing"

func TestCount(t *testing.T) {
	cases := []struct {
		name string
		text string
		want int
	}{
		{"empty", "", 0},
		{"spaces only", "   \t\n", 0},
		{"latin words", "hello world", 2},
		{"word and punctuation", "hello, world!", 4}, // hello , world !
		{"digits grouped", "v3 v12", 2},              // v3, v12
		{"cjk runes each one", "你好世界", 4},
		{"mixed", "v3 版本", 3}, // v3, 版, 本
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := Count(tc.text); got != tc.want {
				t.Fatalf("Count(%q) = %d, want %d", tc.text, got, tc.want)
			}
		})
	}
}

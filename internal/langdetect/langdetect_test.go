package langdetect

import "testing"

func TestDetect(t *testing.T) {
	cases := []struct {
		name string
		text string
		want Code
	}{
		{"english stopwords", "How does the container storage work?", English},
		{"chinese", "容器的延迟如何优化", Chinese},
		{"japanese kana", "コンテナのスケジュール", Japanese},
		{"japanese kanji with particle", "設定はどう", Japanese},
		{"korean", "컨테이너는 어떻게 동작합니다", Korean},
		{"french", "comment faire la sauvegarde des données", French},
		{"latin default", "xyzzy quux", English},
		{"empty", "   ", Unknown},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := Detect(tc.text); got != tc.want {
				t.Fatalf("Detect(%q) = %q, want %q", tc.text, got, tc.want)
			}
		})
	}
}

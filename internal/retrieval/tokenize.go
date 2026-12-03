package retrieval

import (
	"strings"
	"unicode"
)

// stopwords 是中英文常见停用词，召回阶段直接忽略。
var stopwords = map[string]struct{}{
	"的": {}, "了": {}, "是": {}, "在": {}, "和": {}, "与": {}, "或": {},
	"如何": {}, "怎么": {}, "为什么": {}, "什么": {}, "吗": {}, "呢": {},
	"一直": {}, "可以": {}, "进行": {}, "通过": {}, "用于": {},
	"the": {}, "a": {}, "an": {}, "is": {}, "are": {}, "of": {}, "to": {},
}

// Tokenize 同时处理 CJK 与拉丁文本：
// 连续的字母/数字作为一个 token，单个 CJK 汉字各成一个 token。
// 这样在没有外部分词依赖的前提下也能支持中文关键词匹配。
func Tokenize(text string) []string {
	tokens := make([]string, 0, len([]rune(text)))
	var latin strings.Builder
	flush := func() {
		if latin.Len() > 0 {
			token := strings.ToLower(latin.String())
			if _, ok := stopwords[token]; !ok {
				tokens = append(tokens, token)
			}
			latin.Reset()
		}
	}
	for _, r := range text {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			if unicode.Is(unicode.Han, r) {
				flush()
				token := string(r)
				if _, ok := stopwords[token]; !ok {
					tokens = append(tokens, token)
				}
			} else {
				latin.WriteRune(unicode.ToLower(r))
			}
		default:
			flush()
		}
	}
	flush()
	return tokens
}

// uniqueTokens 去重并保持首次出现顺序。
func uniqueTokens(tokens []string) []string {
	seen := make(map[string]struct{}, len(tokens))
	out := make([]string, 0, len(tokens))
	for _, token := range tokens {
		if _, ok := seen[token]; ok {
			continue
		}
		seen[token] = struct{}{}
		out = append(out, token)
	}
	return out
}

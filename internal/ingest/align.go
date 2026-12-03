package ingest

import (
	"crypto/sha3"
	"encoding/hex"
	"encoding/json"
	"regexp"
	"sort"
	"strings"
	"unicode"

	"factcheck/internal/model"
)

const (
	minScoreRatio = 0.3 // 命中词占主张词数的最低比例（精度门槛，过滤通用词误对齐）
	maxAlignments = 1   // 每条主张对齐到最相关的单个片段，避免弱相关片段污染判定
)

var latinWord = regexp.MustCompile(`[\p{L}\p{N}]{2,}`)

func unmarshalSnippets(data []byte, v any) error {
	return json.Unmarshal(data, v)
}

// Tokenize 同时处理拉丁/数字词与中文：
// 拉丁字符按 >=2 的词切分，CJK 汉字生成相邻二元组（单字退化为单字）。
func Tokenize(text string) []string {
	tokens := latinWord.FindAllString(strings.ToLower(text), -1)
	runes := []rune(text)
	var han []rune
	flush := func() {
		// 单个汉字通常是功能词，噪声大，不产出单字 token。
		for i := 0; i+1 < len(han); i++ {
			tokens = append(tokens, string(han[i:i+2]))
		}
		han = han[:0]
	}
	for _, r := range runes {
		if unicode.Is(unicode.Han, r) {
			han = append(han, r)
			continue
		}
		if unicode.IsSpace(r) || unicode.IsPunct(r) || unicode.IsSymbol(r) {
			flush()
		}
	}
	flush()
	return tokens
}

// Fingerprint 对主张文本与对齐片段的内容做 SHA3-256 摘要。
// 片段文本变化会改变指纹，引用更新据此判断哪些主张受影响。
func Fingerprint(claimText string, aligned []model.Snippet) string {
	h := sha3.New256()
	h.Write([]byte(claimText))
	h.Write([]byte{0})
	for _, sn := range aligned {
		h.Write([]byte(sn.ID))
		h.Write([]byte{0})
		h.Write([]byte(sn.Text))
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))
}

type scored struct {
	id    string
	score int
}

// Align 基于词项重叠把每条主张对齐到最相关的引用片段。
func Align(claimText string, snippets []model.Snippet) []string {
	claimTokens := Tokenize(claimText)
	if len(claimTokens) == 0 {
		return nil
	}
	want := map[string]struct{}{}
	for _, t := range claimTokens {
		want[t] = struct{}{}
	}
	ranked := make([]scored, 0, len(snippets))
	for _, sn := range snippets {
		hit := map[string]struct{}{}
		for _, t := range Tokenize(sn.Text) {
			if _, ok := want[t]; ok {
				hit[t] = struct{}{}
			}
		}
		if len(hit) == 0 {
			continue
		}
		ranked = append(ranked, scored{id: sn.ID, score: len(hit)})
	}
	sort.SliceStable(ranked, func(i, j int) bool {
		if ranked[i].score != ranked[j].score {
			return ranked[i].score > ranked[j].score
		}
		return ranked[i].id < ranked[j].id
	})
	limit := maxAlignments
	if len(ranked) < limit {
		limit = len(ranked)
	}
	ids := make([]string, 0, limit)
	threshold := float64(len(want)) * minScoreRatio
	for _, r := range ranked[:limit] {
		if float64(r.score) < threshold {
			break
		}
		ids = append(ids, r.id)
	}
	return ids
}

// SnippetByID 建立片段索引。
func SnippetByID(snippets []model.Snippet) map[string]model.Snippet {
	idx := map[string]model.Snippet{}
	for _, sn := range snippets {
		idx[sn.ID] = sn
	}
	return idx
}

package main

import (
	"math"
	"strings"
	"unicode"
)

// ChannelScore 记录单路召回对某片段的得分与解释。
type ChannelScore struct {
	Score       float64 `json:"score"`
	RawScore    float64 `json:"rawScore"`
	Explanation string  `json:"explanation"`
}

// RecalledSnippet 是单路召回的中间结果。
type RecalledSnippet struct {
	Snippet Snippet
	Channel ChannelScore
}

// tokenize 对查询与文本做简单分词：按非字母数字切分，并把连续中文逐字成词。
func tokenize(s string) []string {
	var tokens []string
	var buf strings.Builder
	flush := func() {
		if buf.Len() > 0 {
			tokens = append(tokens, strings.ToLower(buf.String()))
			buf.Reset()
		}
	}
	for _, r := range s {
		switch {
		case unicode.Is(unicode.Han, r):
			flush()
			tokens = append(tokens, string(r))
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			buf.WriteRune(r)
		default:
			flush()
		}
	}
	flush()
	return tokens
}

// keywordRecall 关键词召回：统计查询词项在标题+正文中的命中次数。
func keywordRecall(query string, corpus []Snippet) []RecalledSnippet {
	terms := tokenize(query)
	out := make([]RecalledSnippet, 0, len(corpus))
	for _, sn := range corpus {
		text := strings.ToLower(sn.Title + " " + sn.Content)
		var hits, matched int
		for _, t := range terms {
			c := strings.Count(text, strings.ToLower(t))
			if c > 0 {
				matched++
				hits += c
			}
		}
		if hits == 0 {
			continue
		}
		raw := float64(hits) / float64(len(terms))
		out = append(out, RecalledSnippet{Snippet: sn, Channel: ChannelScore{
			RawScore:    raw,
			Explanation: "关键词命中 " + itoa(hits) + " 次，覆盖 " + itoa(matched) + "/" + itoa(len(terms)) + " 个查询词",
		}})
	}
	return out
}

// vectorRecall 向量召回：本地 mock 嵌入 + 余弦相似度。
func vectorRecall(query string, corpus []Snippet) []RecalledSnippet {
	const dim = 64
	qv := pseudoEmbedding(tokenize(query), dim)
	out := make([]RecalledSnippet, 0, len(corpus))
	for _, sn := range corpus {
		dv := pseudoEmbedding(tokenize(sn.Title+" "+sn.Content+" "+strings.Join(sn.Tags, " ")), dim)
		sim := cosine(qv, dv)
		if sim <= 0 {
			continue
		}
		out = append(out, RecalledSnippet{Snippet: sn, Channel: ChannelScore{
			RawScore:    sim,
			Explanation: "向量余弦相似度 " + ftoa(sim),
		}})
	}
	return out
}

// metadataRecall 元数据召回：按标签 / 分类 / 标题匹配打分。
func metadataRecall(query string, corpus []Snippet) []RecalledSnippet {
	terms := tokenize(query)
	out := make([]RecalledSnippet, 0, len(corpus))
	for _, sn := range corpus {
		var hits int
		var fields []string
		meta := strings.ToLower(strings.Join(sn.Tags, " ") + " " + sn.Category + " " + sn.Title)
		for _, t := range terms {
			if strings.Contains(meta, strings.ToLower(t)) {
				hits++
			}
		}
		if hits == 0 {
			continue
		}
		for _, tag := range sn.Tags {
			fields = append(fields, tag)
		}
		fields = append(fields, sn.Category)
		raw := float64(hits) / float64(len(terms))
		out = append(out, RecalledSnippet{Snippet: sn, Channel: ChannelScore{
			RawScore:    raw,
			Explanation: "元数据（标签/分类/标题）命中 " + itoa(hits) + "/" + itoa(len(terms)) + " 个查询词",
		}})
	}
	return out
}

func cosine(a, b []float64) float64 {
	var dot, na, nb float64
	for i := range a {
		dot += a[i] * b[i]
		na += a[i] * a[i]
		nb += b[i] * b[i]
	}
	if na == 0 || nb == 0 {
		return 0
	}
	return dot / (math.Sqrt(na) * math.Sqrt(nb))
}

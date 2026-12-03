package retrieval

import (
	"math"
	"sort"
	"strings"
)

// synonyms 是本地 mock 的查询扩展词典，模拟高召回级别的查询改写能力。
// 由于 CJK 按单字切分，这里对原始查询做短语级别的包含匹配。
var synonyms = map[string][]string{
	"账单":  {"费用", "计费", "用量"},
	"上涨":  {"增加", "超标", "异常"},
	"退款":  {"工单", "返还", "到账"},
	"内存":  {"oom", "泄漏", "工作集"},
	"超时":  {"timeout", "截止", "取消"},
	"性能":  {"慢", "优化", "调优", "吞吐", "索引"},
	"查询":  {"检索", "索引", "explain"},
	"pod": {"容器", "调度", "k8s"},
	"oom": {"内存", "泄漏", "工作集"},
	"慢查询": {"性能", "优化", "索引", "explain"},
	"日志":  {"采集", "检索", "elast"},
	"计费":  {"账单", "费用", "用量"},
}

// Result 是一条召回结果。
type Result struct {
	DocID string  `json:"docId"`
	Score float64 `json:"score"`
}

// Index 是基于 BM25 的本地倒排索引。
type Index struct {
	docs      []Document
	docTokens map[string][]string
	docLen    map[string]int
	avgLen    float64
	df        map[string]int
	k1        float64
	b         float64
}

// NewIndex 对语料构建 BM25 索引，标题中的 token 权重更高（重复计入）。
func NewIndex(docs []Document) *Index {
	idx := &Index{
		docs:      docs,
		docTokens: make(map[string][]string, len(docs)),
		docLen:    make(map[string]int, len(docs)),
		df:        map[string]int{},
		k1:        1.5,
		b:         0.75,
	}
	totalLen := 0
	for _, doc := range docs {
		tokens := Tokenize(doc.Content)
		// 标题通常更能代表主题，额外计入一次标题 token。
		tokens = append(tokens, Tokenize(doc.Title)...)
		idx.docTokens[doc.ID] = tokens
		idx.docLen[doc.ID] = len(tokens)
		totalLen += len(tokens)
		for _, token := range uniqueTokens(tokens) {
			idx.df[token]++
		}
	}
	if len(docs) > 0 {
		idx.avgLen = float64(totalLen) / float64(len(docs))
	}
	return idx
}

// SearchOptions 控制召回行为，级别越高召回越宽。
type SearchOptions struct {
	TopK        int
	ExpandQuery bool
	RawQuery    string
}

// Search 执行 BM25 召回，按分数降序返回前 TopK 条。
func (idx *Index) Search(query string, opts SearchOptions) []Result {
	tokens := Tokenize(query)
	if opts.ExpandQuery {
		raw := opts.RawQuery
		if raw == "" {
			raw = query
		}
		tokens = idx.expand(tokens, raw)
	}
	tokens = uniqueTokens(tokens)
	n := float64(len(idx.docs))
	scores := make(map[string]float64)
	for _, token := range tokens {
		df := float64(idx.df[token])
		if df == 0 {
			continue
		}
		idf := math.Log(1 + (n-df+0.5)/(df+0.5))
		tfByDoc := idx.termFreq(token)
		for docID, tf := range tfByDoc {
			dl := float64(idx.docLen[docID])
			norm := idx.k1 * (1 - idx.b + idx.b*dl/idx.avgLen)
			scores[docID] += idf * (float64(tf) * (idx.k1 + 1)) / (float64(tf) + norm)
		}
	}
	results := make([]Result, 0, len(scores))
	for docID, score := range scores {
		results = append(results, Result{DocID: docID, Score: score})
	}
	sort.Slice(results, func(i, j int) bool {
		if results[i].Score != results[j].Score {
			return results[i].Score > results[j].Score
		}
		return results[i].DocID < results[j].DocID
	})
	if opts.TopK > 0 && len(results) > opts.TopK {
		results = results[:opts.TopK]
	}
	return results
}

func (idx *Index) termFreq(token string) map[string]int {
	out := map[string]int{}
	for docID, tokens := range idx.docTokens {
		count := 0
		for _, t := range tokens {
			if t == token {
				count++
			}
		}
		if count > 0 {
			out[docID] = count
		}
	}
	return out
}

func (idx *Index) expand(tokens []string, rawQuery string) []string {
	expanded := make([]string, 0, len(tokens)*2)
	expanded = append(expanded, tokens...)
	phraseExtras := []string{}
	for phrase, extras := range synonyms {
		if strings.Contains(rawQuery, phrase) {
			phraseExtras = append(phraseExtras, extras...)
		}
	}
	expanded = append(expanded, phraseExtras...)
	for _, token := range tokens {
		if extras, ok := synonyms[token]; ok {
			expanded = append(expanded, extras...)
		}
	}
	return expanded
}

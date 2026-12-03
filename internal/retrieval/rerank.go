package retrieval

import (
	"math"
	"sort"
)

// RerankResult 是重排后的候选，附带归一化分数与命中信息。
type RerankResult struct {
	DocID        string  `json:"docId"`
	Score        float64 `json:"score"`
	MatchedTerms int     `json:"matchedTerms"`
	TitleHit     bool    `json:"titleHit"`
}

// Reranker 是本地 mock 重排器：用查询 token 覆盖率、词频与标题命中
// 组合出确定性的相关性分数，不依赖任何外部模型服务。
type Reranker struct {
	docs  map[string]Document
	deep  bool
	index *Index
}

// NewReranker 创建重排器；deep=true 时使用更精细的权重（模拟深度重排）。
func NewReranker(index *Index, deep bool) *Reranker {
	return &Reranker{docs: DocByID(), deep: deep, index: index}
}

// Rerank 对召回候选重新打分并排序。
func (r *Reranker) Rerank(query string, candidates []Result) []RerankResult {
	queryTokens := uniqueTokens(Tokenize(query))
	out := make([]RerankResult, 0, len(candidates))
	for _, candidate := range candidates {
		doc := r.docs[candidate.DocID]
		docTokens := r.index.docTokens[candidate.DocID]
		hit := make(map[string]int)
		for _, token := range docTokens {
			hit[token]++
		}
		matched := 0
		titleHit := false
		titleTokens := map[string]struct{}{}
		for _, token := range Tokenize(doc.Title) {
			titleTokens[token] = struct{}{}
		}
		for _, token := range queryTokens {
			if hit[token] > 0 {
				matched++
			}
			if _, ok := titleTokens[token]; ok {
				titleHit = true
			}
		}
		coverage := 0.0
		if len(queryTokens) > 0 {
			coverage = float64(matched) / float64(len(queryTokens))
		}
		freq := 0.0
		for _, token := range queryTokens {
			freq += float64(hit[token])
		}
		freqNorm := freq / (1 + freq)
		// 召回原始 BM25 分数做轻微先验，经 sigmoid 压到 0~1。
		prior := 1 / (1 + math.Exp(-candidate.Score/3))

		coverageW, freqW, priorW := 0.55, 0.25, 0.20
		if r.deep {
			// 深度重排更看重查询覆盖与标题信号。
			coverageW, freqW, priorW = 0.65, 0.20, 0.15
		}
		score := coverageW*coverage + freqW*freqNorm + priorW*prior
		if titleHit {
			score += 0.05
		}
		if score > 1 {
			score = 1
		}
		out = append(out, RerankResult{
			DocID:        candidate.DocID,
			Score:        round4(score),
			MatchedTerms: matched,
			TitleHit:     titleHit,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Score != out[j].Score {
			return out[i].Score > out[j].Score
		}
		return out[i].DocID < out[j].DocID
	})
	return out
}

// Confidence 依据重排结果估算当前证据的整体置信度，取值 0~1。
// 综合 top1 相关性、top 候选均分、查询覆盖率和证据数量。
func Confidence(reranked []RerankResult, queryTokenCount int) float64 {
	if len(reranked) == 0 || queryTokenCount == 0 {
		return 0
	}
	top := reranked[0].Score
	sum := 0.0
	for _, item := range reranked {
		sum += item.Score
	}
	avg := sum / float64(len(reranked))
	coverage := float64(reranked[0].MatchedTerms) / float64(queryTokenCount)
	if coverage > 1 {
		coverage = 1
	}
	// 证据数量因子：1 条时 0.75，3 条以上趋近 1。
	support := 1 - 0.25/math.Max(1, float64(len(reranked)))
	score := 0.55*top + 0.20*avg + 0.15*coverage + 0.10*support
	return round4(math.Min(1, score))
}

func round4(v float64) float64 {
	return math.Round(v*10000) / 10000
}

package main

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
)

// Weights 是可配置的融合权重。
type Weights struct {
	Keyword  float64 `json:"keyword"`
	Vector   float64 `json:"vector"`
	Metadata float64 `json:"metadata"`
}

// Validate 校验融合权重：非负、有限且总和大于 0。
func (w Weights) Validate() error {
	for name, v := range map[string]float64{"keyword": w.Keyword, "vector": w.Vector, "metadata": w.Metadata} {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return fmt.Errorf("权重 %s 非法（非有限值）", name)
		}
		if v < 0 {
			return fmt.Errorf("权重 %s 不能为负", name)
		}
	}
	if w.Keyword+w.Vector+w.Metadata <= 0 {
		return fmt.Errorf("权重总和必须大于 0")
	}
	return nil
}

// FusedResult 是融合排序后的单条结果。
type FusedResult struct {
	Snippet     Snippet       `json:"snippet"`
	Keyword     *ChannelScore `json:"keyword,omitempty"`
	Vector      *ChannelScore `json:"vector,omitempty"`
	Metadata    *ChannelScore `json:"metadata,omitempty"`
	FusedScore  float64       `json:"fusedScore"`
	Explanation string        `json:"explanation"`
}

// normalize 把一路召回的原始得分 min-max 归一化到 [0,1]。
func normalize(items []RecalledSnippet) {
	if len(items) == 0 {
		return
	}
	lo, hi := items[0].Channel.RawScore, items[0].Channel.RawScore
	for _, it := range items {
		lo = math.Min(lo, it.Channel.RawScore)
		hi = math.Max(hi, it.Channel.RawScore)
	}
	span := hi - lo
	for i := range items {
		if span == 0 {
			items[i].Channel.Score = 1.0
		} else {
			items[i].Channel.Score = (items[i].Channel.RawScore - lo) / span
		}
	}
}

// fuse 先按片段 ID 合并重复片段，再按权重融合排序。
func fuse(kw, vec, meta []RecalledSnippet, w Weights) []FusedResult {
	normalize(kw)
	normalize(vec)
	normalize(meta)

	merged := map[string]*FusedResult{}
	order := []string{}
	merge := func(items []RecalledSnippet, assign func(*FusedResult, ChannelScore)) {
		for _, it := range items {
			fr, ok := merged[it.Snippet.ID]
			if !ok {
				fr = &FusedResult{Snippet: it.Snippet}
				merged[it.Snippet.ID] = fr
				order = append(order, it.Snippet.ID)
			}
			sc := it.Channel
			assign(fr, sc)
		}
	}
	merge(kw, func(fr *FusedResult, sc ChannelScore) { fr.Keyword = &sc })
	merge(vec, func(fr *FusedResult, sc ChannelScore) { fr.Vector = &sc })
	merge(meta, func(fr *FusedResult, sc ChannelScore) { fr.Metadata = &sc })

	total := w.Keyword + w.Vector + w.Metadata
	results := make([]FusedResult, 0, len(order))
	for _, id := range order {
		fr := merged[id]
		var parts []string
		var score float64
		if fr.Keyword != nil {
			score += w.Keyword * fr.Keyword.Score
			parts = append(parts, "关键词 "+ftoa(fr.Keyword.Score)+"×"+ftoa(w.Keyword))
		}
		if fr.Vector != nil {
			score += w.Vector * fr.Vector.Score
			parts = append(parts, "向量 "+ftoa(fr.Vector.Score)+"×"+ftoa(w.Vector))
		}
		if fr.Metadata != nil {
			score += w.Metadata * fr.Metadata.Score
			parts = append(parts, "元数据 "+ftoa(fr.Metadata.Score)+"×"+ftoa(w.Metadata))
		}
		fr.FusedScore = score / total
		fr.Explanation = "融合得分 = (" + strings.Join(parts, " + ") + ") / " + ftoa(total) + " = " + ftoa(fr.FusedScore)
		results = append(results, *fr)
	}
	sort.SliceStable(results, func(i, j int) bool {
		if results[i].FusedScore != results[j].FusedScore {
			return results[i].FusedScore > results[j].FusedScore
		}
		return results[i].Snippet.ID < results[j].Snippet.ID
	})
	return results
}

func itoa(n int) string { return strconv.Itoa(n) }

func ftoa(f float64) string { return strconv.FormatFloat(f, 'f', 4, 64) }

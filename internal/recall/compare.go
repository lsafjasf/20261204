package recall

import (
	"slices"
)

// ConfidenceFloor 是候选进入对照的最低置信度，低于该值直接淘汰。
const ConfidenceFloor = 0.35

// Compared 是一个候选在多索引置信度对照后的结果。
// 保留每条来源，避免只取单路最高分。
type Compared struct {
	DocID          string      `json:"docID"`
	Title          string      `json:"title"`
	Sources        []Candidate `json:"sources"`
	Corroborated   bool        `json:"corroborated"`
	MeanConfidence float64     `json:"meanConfidence"`
	BestConfidence float64     `json:"bestConfidence"`
	AdjustedScore  float64     `json:"adjustedScore"`
	Reasons        []string    `json:"reasons"`
}

// Compare 汇总并行召回结果，按文档跨索引对照置信度。
// 选择策略不只取最高分：阈值过滤 + 多来源互证加权 + 置信度均值，
// 最终返回按调整分排序的完整候选清单及全部依据。
func Compare(raw map[string][]Candidate) []Compared {
	grouped := map[string]*Compared{}
	for indexID, candidates := range raw {
		for _, candidate := range candidates {
			if candidate.Confidence < ConfidenceFloor {
				continue
			}
			entry, ok := grouped[candidate.DocID]
			if !ok {
				entry = &Compared{DocID: candidate.DocID, Title: candidate.Title}
				grouped[candidate.DocID] = entry
			}
			entry.Sources = append(entry.Sources, candidate)
			_ = indexID
		}
	}

	compared := make([]Compared, 0, len(grouped))
	for _, entry := range grouped {
		slices.SortFunc(entry.Sources, func(a, b Candidate) int {
			if a.Confidence > b.Confidence {
				return -1
			}
			if a.Confidence < b.Confidence {
				return 1
			}
			return 0
		})
		sum := 0.0
		for _, source := range entry.Sources {
			sum += source.Confidence
			entry.BestConfidence = max(entry.BestConfidence, source.Confidence)
		}
		entry.MeanConfidence = sum / float64(len(entry.Sources))
		entry.Corroborated = len(entry.Sources) > 1

		entry.AdjustedScore = entry.MeanConfidence
		entry.Reasons = []string{
			"mean confidence across retained sources",
			"threshold floor 0.35",
		}
		if entry.Corroborated {
			entry.AdjustedScore += 0.1
			entry.Reasons = append(entry.Reasons, "cross-index corroboration bonus 0.10")
		} else {
			entry.Reasons = append(entry.Reasons, "single-source candidate kept for review, not auto-selected")
		}
		compared = append(compared, *entry)
	}

	slices.SortFunc(compared, func(a, b Compared) int {
		if a.AdjustedScore > b.AdjustedScore {
			return -1
		}
		if a.AdjustedScore < b.AdjustedScore {
			return 1
		}
		return 0
	})
	return compared
}

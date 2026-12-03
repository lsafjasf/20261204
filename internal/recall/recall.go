// Package recall runs the pre-rebuild recall comparison between the old and
// new version indexes on one shared labeled query set. Both indexes are
// scored independently in their own embedding space; results are never
// fused or mixed.
package recall

import (
	"fmt"
	"sort"

	"embedding-migration/internal/corpus"
	"embedding-migration/internal/index"
)

// DefaultKs are the recall cutoffs reported by the migration console.
var DefaultKs = []int{1, 3, 5, 10}

// KScore is the aggregate recall/hit-rate at one cutoff.
type KScore struct {
	K          int     `json:"k"`
	OldRecall  float64 `json:"old_recall"`
	NewRecall  float64 `json:"new_recall"`
	Delta      float64 `json:"delta"`
	OldHitRate float64 `json:"old_hit_rate"`
	NewHitRate float64 `json:"new_hit_rate"`
	OldAvgHits float64 `json:"old_avg_hits"`
	NewAvgHits float64 `json:"new_avg_hits"`
}

// QueryKDetail holds per-query recall at one cutoff.
type QueryKDetail struct {
	K         int     `json:"k"`
	OldRecall float64 `json:"old_recall"`
	NewRecall float64 `json:"new_recall"`
}

// RankedDoc is one top-k result with a relevance flag.
type RankedDoc struct {
	Rank     int     `json:"rank"`
	DocID    string  `json:"doc_id"`
	Title    string  `json:"title"`
	Score    float64 `json:"score"`
	Relevant bool    `json:"relevant"`
}

// QueryDetail is the per-query comparison payload.
type QueryDetail struct {
	QueryID  string         `json:"query_id"`
	Text     string         `json:"text"`
	TopicID  string         `json:"topic_id"`
	GroupID  string         `json:"group_id"`
	Relevant []string       `json:"relevant"`
	KDetails []QueryKDetail `json:"k_details"`
	OldTop   []RankedDoc    `json:"old_top"`
	NewTop   []RankedDoc    `json:"new_top"`
}

// Gate is the rebuild decision rule.
type Gate struct {
	Pass      bool    `json:"pass"`
	PrimaryK  int     `json:"primary_k"`
	OldRecall float64 `json:"old_recall"`
	NewRecall float64 `json:"new_recall"`
	Delta     float64 `json:"delta"`
	Tolerance float64 `json:"tolerance"`
	Criterion string  `json:"criterion"`
	Message   string  `json:"message"`
}

// Report is the full recall comparison result.
type Report struct {
	OldVersion string        `json:"old_version"`
	NewVersion string        `json:"new_version"`
	QueryCount int           `json:"query_count"`
	Ks         []int         `json:"ks"`
	PerK       []KScore      `json:"per_k"`
	Queries    []QueryDetail `json:"queries"`
	Gate       Gate          `json:"gate"`
}

// EmbedQuery encodes one query text. The embedder is injected by the
// orchestration layer so recall stays independent of the mock package.
type EmbedQuery func(text string) ([]float64, error)

// Evaluate runs recall comparison. oldIdx and newIdx must be distinct
// version indexes; query embedding functions must match each index model.
func Evaluate(oldIdx, newIdx *index.VersionIndex, queries []corpus.Query,
	oldEmbed, newEmbed EmbedQuery, ks []int, tolerance float64) (*Report, error) {
	if len(ks) == 0 {
		ks = append([]int(nil), DefaultKs...)
	}
	if tolerance < 0 {
		tolerance = 0
	}
	rep := &Report{
		OldVersion: oldIdx.Meta().VersionID,
		NewVersion: newIdx.Meta().VersionID,
		QueryCount: len(queries),
		Ks:         append([]int(nil), ks...),
	}

	// Accumulators per k.
	type acc struct {
		oldRecallSum, newRecallSum float64
		oldHitCount, newHitCount   int
		oldHitsSum, newHitsSum     int
	}
	accs := make(map[int]*acc, len(ks))
	for _, k := range ks {
		accs[k] = &acc{}
	}
	primaryK := 5
	if !containsInt(ks, primaryK) {
		primaryK = ks[len(ks)-1]
	}

	for _, q := range queries {
		oldVec, err := oldEmbed(q.Text)
		if err != nil {
			return nil, fmt.Errorf("embed old query %s: %w", q.ID, err)
		}
		newVec, err := newEmbed(q.Text)
		if err != nil {
			return nil, fmt.Errorf("embed new query %s: %w", q.ID, err)
		}
		oldHits, err := oldIdx.Search(oldVec, maxInt(ks))
		if err != nil {
			return nil, fmt.Errorf("old search %s: %w", q.ID, err)
		}
		newHits, err := newIdx.Search(newVec, maxInt(ks))
		if err != nil {
			return nil, fmt.Errorf("new search %s: %w", q.ID, err)
		}
		relSet := make(map[string]bool, len(q.Relevant))
		for _, id := range q.Relevant {
			relSet[id] = true
		}

		qd := QueryDetail{
			QueryID: q.ID, Text: q.Text, TopicID: q.TopicID, GroupID: q.GroupID,
			Relevant: append([]string(nil), q.Relevant...),
		}
		for _, k := range ks {
			oldTop := oldHits[:minInt(k, len(oldHits))]
			newTop := newHits[:minInt(k, len(newHits))]
			oldFound := countRelevant(oldTop, relSet)
			newFound := countRelevant(newTop, relSet)
			oldRecall := float64(oldFound) / float64(len(q.Relevant))
			newRecall := float64(newFound) / float64(len(q.Relevant))
			qd.KDetails = append(qd.KDetails, QueryKDetail{
				K: k, OldRecall: round4(oldRecall), NewRecall: round4(newRecall),
			})
			a := accs[k]
			a.oldRecallSum += oldRecall
			a.newRecallSum += newRecall
			a.oldHitsSum += oldFound
			a.newHitsSum += newFound
			if oldFound > 0 {
				a.oldHitCount++
			}
			if newFound > 0 {
				a.newHitCount++
			}
		}
		qd.OldTop = toRanked(oldHits, relSet, primaryK)
		qd.NewTop = toRanked(newHits, relSet, primaryK)
		rep.Queries = append(rep.Queries, qd)
	}

	n := float64(len(queries))
	for _, k := range ks {
		a := accs[k]
		oldR := a.oldRecallSum / n
		newR := a.newRecallSum / n
		rep.PerK = append(rep.PerK, KScore{
			K:          k,
			OldRecall:  round4(oldR),
			NewRecall:  round4(newR),
			Delta:      round4(newR - oldR),
			OldHitRate: round4(float64(a.oldHitCount) / n),
			NewHitRate: round4(float64(a.newHitCount) / n),
			OldAvgHits: round2(float64(a.oldHitsSum) / n),
			NewAvgHits: round2(float64(a.newHitsSum) / n),
		})
	}

	primary := scoreAt(rep.PerK, primaryK)
	criterion := fmt.Sprintf("new recall@%d >= old recall@%d - %.2f tolerance",
		primaryK, primaryK, tolerance)
	pass := primary.NewRecall+tolerance >= primary.OldRecall
	message := fmt.Sprintf("recall@%d old=%.3f new=%.3f delta=%+.3f",
		primaryK, primary.OldRecall, primary.NewRecall, primary.Delta)
	if pass {
		message += "；对照通过，可重建并提升新版本索引"
	} else {
		message += "；对照未通过，禁止重建，请检查模型/语料"
	}
	rep.Gate = Gate{
		Pass: pass, PrimaryK: primaryK,
		OldRecall: primary.OldRecall, NewRecall: primary.NewRecall,
		Delta: primary.Delta, Tolerance: tolerance,
		Criterion: criterion, Message: message,
	}

	// Keep per-k rows ordered by k for stable JSON output.
	sort.SliceStable(rep.PerK, func(i, j int) bool { return rep.PerK[i].K < rep.PerK[j].K })
	return rep, nil
}

func countRelevant(hits []index.Hit, rel map[string]bool) int {
	n := 0
	for _, h := range hits {
		if rel[h.DocID] {
			n++
		}
	}
	return n
}

func toRanked(hits []index.Hit, rel map[string]bool, k int) []RankedDoc {
	if k > len(hits) {
		k = len(hits)
	}
	out := make([]RankedDoc, 0, k)
	for _, h := range hits[:k] {
		out = append(out, RankedDoc{
			Rank: h.Rank, DocID: h.DocID, Title: h.Title, Score: h.Score,
			Relevant: rel[h.DocID],
		})
	}
	return out
}

func scoreAt(rows []KScore, k int) KScore {
	for _, r := range rows {
		if r.K == k {
			return r
		}
	}
	return rows[len(rows)-1]
}

func containsInt(xs []int, v int) bool {
	for _, x := range xs {
		if x == v {
			return true
		}
	}
	return false
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func maxInt(xs []int) int {
	m := xs[0]
	for _, x := range xs[1:] {
		if x > m {
			m = x
		}
	}
	return m
}

func round4(x float64) float64 { return float64(int(x*10000+sign(x)*0.5)) / 10000 }
func round2(x float64) float64 { return float64(int(x*100+sign(x)*0.5)) / 100 }

func sign(x float64) float64 {
	if x < 0 {
		return -1
	}
	return 1
}

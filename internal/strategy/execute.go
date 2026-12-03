package strategy

import (
	"context"
	"fmt"

	"escsearch/internal/retrieval"
)

// executeLevel 执行一个级别并产出决策记录，不修改预算字段（由 Run 统一扣减）。
func (e *Engine) executeLevel(ctx context.Context, session *Session, cfg LevelConfig) Decision {
	_ = ctx
	candidates := e.index.Search(session.Query, retrieval.SearchOptions{
		TopK:        cfg.TopK,
		ExpandQuery: cfg.ExpandQuery,
		RawQuery:    session.Query,
	})

	reranked := make([]retrieval.RerankResult, 0, len(candidates))
	if cfg.Rerank {
		reranker := retrieval.NewReranker(e.index, cfg.DeepRerank)
		reranked = reranker.Rerank(session.Query, candidates)
	} else {
		// 非重排级别也用轻量打分估算置信度，但候选顺序仍按 BM25 召回。
		light := retrieval.NewReranker(e.index, false)
		reranked = light.Rerank(session.Query, candidates)
	}

	queryTokenCount := len(retrieval.Tokenize(session.Query))
	confidence := retrieval.Confidence(reranked, queryTokenCount)

	docs := retrieval.DocByID()
	newEvidence := make([]Evidence, 0, len(reranked))
	for _, item := range reranked {
		if session.SeenDocs[item.DocID] {
			continue
		}
		doc := docs[item.DocID]
		newEvidence = append(newEvidence, Evidence{
			DocID:        item.DocID,
			Title:        doc.Title,
			Category:     doc.Category,
			Score:        item.Score,
			MatchedTerms: item.MatchedTerms,
			TitleHit:     item.TitleHit,
			Content:      doc.Content,
		})
		session.SeenDocs[item.DocID] = true
	}

	reason := e.buildReason(session, cfg, confidence, len(candidates), len(newEvidence))
	action := "recall"
	if cfg.Rerank {
		action = "rerank"
	}
	return Decision{
		Level:          int(cfg.Level),
		LevelName:      cfg.Name,
		Action:         action,
		Confidence:     confidence,
		ConfidenceGate: e.gate,
		Cost:           cfg.Cost,
		Reason:         reason,
		NewEvidence:    newEvidence,
		At:             timeNow(),
	}
}

func (e *Engine) buildReason(session *Session, cfg LevelConfig, confidence float64, hits, newCount int) string {
	if len(session.Decisions) == 0 {
		if confidence >= e.gate {
			return fmt.Sprintf("首次检索采用最低成本的「%s」，命中 %d 条候选；置信度 %.2f 已达到门槛 %.2f，无需升级（新增证据 %d 条）",
				cfg.Name, hits, confidence, e.gate, newCount)
		}
		return fmt.Sprintf("首次检索采用最低成本的「%s」，命中 %d 条候选；置信度 %.2f 低于门槛 %.2f",
			cfg.Name, hits, confidence, e.gate)
	}
	prev := session.Decisions[len(session.Decisions)-1]
	switch {
	case confidence >= e.gate:
		return fmt.Sprintf("「%s」完成后置信度 %.2f 达到门槛 %.2f，证据充分，停止升级（新增证据 %d 条）",
			cfg.Name, confidence, e.gate, newCount)
	case cfg.ExpandQuery && !e.levels[max(0, int(cfg.Level)-1)].ExpandQuery:
		return fmt.Sprintf("上一级「%s」置信度仅 %.2f（门槛 %.2f），证据不足；启用查询扩展扩大召回面，新增证据 %d 条",
			prev.LevelName, prev.Confidence, e.gate, newCount)
	case cfg.Rerank && !e.levels[max(0, int(cfg.Level)-1)].Rerank:
		return fmt.Sprintf("扩大召回后置信度 %.2f 仍低于门槛 %.2f；增加重排预算对候选精排，新增证据 %d 条",
			prev.Confidence, e.gate, newCount)
	case cfg.DeepRerank:
		return fmt.Sprintf("常规重排置信度 %.2f 仍不足；升级到深度重排（成本 %d），新增证据 %d 条",
			prev.Confidence, cfg.Cost, newCount)
	default:
		return fmt.Sprintf("置信度 %.2f 低于门槛 %.2f，继续升级到「%s」，新增证据 %d 条",
			confidence, e.gate, cfg.Name, newCount)
	}
}

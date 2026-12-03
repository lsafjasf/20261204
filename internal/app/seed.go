package app

import (
	"time"

	"impacttrace/internal/model"
)

func seedState() model.State {
	now := time.Now().UTC()
	docs := []model.Document{
		{ID: "doc-pricing", Title: "企业版计费说明", Status: model.DocumentActive, Version: 1, UpdatedAt: now},
		{ID: "doc-onboarding", Title: "新员工入职指南", Status: model.DocumentActive, Version: 1, UpdatedAt: now},
		{ID: "doc-security", Title: "数据安全与合规", Status: model.DocumentActive, Version: 1, UpdatedAt: now},
	}
	chunks := []model.Chunk{
		{ID: "chunk-pricing-1", DocumentID: "doc-pricing", Version: 1, Text: "企业版按启用席位计费，每个席位按年结算。"},
		{ID: "chunk-pricing-2", DocumentID: "doc-pricing", Version: 1, Ordinal: 1, Text: "一次购买 10 个以上席位可以申请年度合同折扣。"},
		{ID: "chunk-onboarding-1", DocumentID: "doc-onboarding", Version: 1, Text: "新员工应在入职首日完成账号开通和安全培训。"},
		{ID: "chunk-security-1", DocumentID: "doc-security", Version: 1, Text: "生产数据只允许在受控环境中访问，导出需要审批。"},
	}
	citations := []model.CitationSnapshot{
		{ID: "cite-pricing-seat", AnswerID: "answer-pricing", ChunkID: "chunk-pricing-1", DocumentID: "doc-pricing", DocumentVersion: 1, Quote: "企业版按启用席位计费", CapturedAt: now},
		{ID: "cite-pricing-discount", AnswerID: "answer-pricing", ChunkID: "chunk-pricing-2", DocumentID: "doc-pricing", DocumentVersion: 1, Quote: "10 个以上席位可申请折扣", CapturedAt: now},
		{ID: "cite-onboarding", AnswerID: "answer-onboarding", ChunkID: "chunk-onboarding-1", DocumentID: "doc-onboarding", DocumentVersion: 1, Quote: "首日完成账号开通和安全培训", CapturedAt: now},
		{ID: "cite-security", AnswerID: "answer-security", ChunkID: "chunk-security-1", DocumentID: "doc-security", DocumentVersion: 1, Quote: "生产数据导出需要审批", CapturedAt: now},
	}
	answers := []model.Answer{
		{
			ID: "answer-pricing", Question: "企业版如何计费？", Conclusion: "企业版按启用席位按年计费，10 席以上可申请年度折扣。",
			Status: model.AnswerPublished, Published: true, CreatedAt: now, UpdatedAt: now, RegeneratePath: answerPath("answer-pricing"),
			Claims: []model.Claim{
				{ID: "claim-pricing-seat", Text: "企业版按启用席位计费", CitationIDs: []string{"cite-pricing-seat"}, Status: model.ClaimValid},
				{ID: "claim-pricing-discount", Text: "10 个以上席位可申请年度折扣", CitationIDs: []string{"cite-pricing-discount"}, Status: model.ClaimValid},
			},
		},
		{
			ID: "answer-onboarding", Question: "新员工入职第一天要做什么？", Conclusion: "首日完成账号开通和安全培训。",
			Status: model.AnswerPublished, Published: true, CreatedAt: now, UpdatedAt: now, RegeneratePath: answerPath("answer-onboarding"),
			Claims: []model.Claim{{ID: "claim-onboarding", Text: "入职首日完成账号开通与安全培训", CitationIDs: []string{"cite-onboarding"}, Status: model.ClaimValid}},
		},
		{
			ID: "answer-security", Question: "生产数据可以导出吗？", Conclusion: "只能从受控环境访问，导出必须经过审批。",
			Status: model.AnswerPublished, Published: true, CreatedAt: now, UpdatedAt: now, RegeneratePath: answerPath("answer-security"),
			Claims: []model.Claim{{ID: "claim-security", Text: "生产数据导出需要审批", CitationIDs: []string{"cite-security"}, Status: model.ClaimValid}},
		},
	}
	caches := []model.CacheEntry{
		{ID: "cache-pricing-seat", Key: "answer:pricing:v1:seat", DocumentID: "doc-pricing", ChunkID: "chunk-pricing-1", SourceVersion: 1, Stale: true, StaleReason: "演示：旧版本缓存", CreatedAt: now},
		{ID: "cache-pricing-discount", Key: "answer:pricing:v1:discount", DocumentID: "doc-pricing", ChunkID: "chunk-pricing-2", SourceVersion: 1, CreatedAt: now},
		{ID: "cache-onboarding", Key: "answer:onboarding:v1", DocumentID: "doc-onboarding", ChunkID: "chunk-onboarding-1", SourceVersion: 1, CreatedAt: now},
		{ID: "cache-pricing-retrieval", Key: "retrieval:pricing:v1:0", DocumentID: "doc-pricing", ChunkID: "chunk-pricing-1", SourceVersion: 1, Stale: true, StaleReason: "演示：过期检索缓存", CreatedAt: now},
	}
	queries := []model.RunningQuery{{
		ID:          "query-demo",
		Text:        "查询企业版折扣",
		CacheKeys:   []string{"answer:pricing:v1:seat"},
		CitationIDs: []string{"cite-pricing-seat"},
		DocumentIDs: []string{"doc-pricing"},
		StartedAt:   now,
	}}
	return model.State{
		Documents:      docs,
		Chunks:         chunks,
		Citations:      citations,
		Answers:        answers,
		Caches:         caches,
		RunningQueries: queries,
		CleanupJobs:    []model.CleanupJob{},
	}
}

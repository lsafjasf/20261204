package seed

import (
	"time"

	"knowledgegate/internal/catalog"
	"knowledgegate/internal/recall"
)

// Indexes 返回初始多路知识索引，覆盖在线、下线与同主题双索引冲突。
func Indexes() []catalog.Index {
	now := time.Now().UTC()
	return []catalog.Index{
		{
			ID:         "idx-billing-v2",
			Name:       "账单知识索引 v2",
			Topic:      "billing",
			Version:    "2.1",
			Status:     catalog.StatusOnline,
			Permission: "role:support",
			RunID:      "run-1002",
			Basis:      "current production billing corpus",
			UpdatedAt:  now,
		},
		{
			ID:         "idx-billing-v1",
			Name:       "账单知识索引 v1",
			Topic:      "billing",
			Version:    "1.4",
			Status:     catalog.StatusOnline,
			Permission: "role:support",
			RunID:      "run-1001",
			Basis:      "legacy billing corpus retained for conflict comparison",
			UpdatedAt:  now,
		},
		{
			ID:         "idx-billing-legacy",
			Name:       "账单归档索引",
			Topic:      "billing",
			Version:    "0.9",
			Status:     catalog.StatusOffline,
			Permission: "role:auditor",
			RunID:      "run-0900",
			Basis:      "retired corpus excluded from selection",
			UpdatedAt:  now,
		},
		{
			ID:         "idx-network-v3",
			Name:       "网络知识索引 v3",
			Topic:      "network",
			Version:    "3.0",
			Status:     catalog.StatusOnline,
			Permission: "role:ops",
			RunID:      "run-2003",
			Basis:      "current network runbook",
			UpdatedAt:  now,
		},
		{
			ID:         "idx-account-v1",
			Name:       "账号知识索引 v1",
			Topic:      "account",
			Version:    "1.2",
			Status:     catalog.StatusOnline,
			Permission: "role:support",
			RunID:      "run-3001",
			Basis:      "account lifecycle corpus",
			UpdatedAt:  now,
		},
	}
}

// Keywords 是主题到问题关键词的本地映射。
func Keywords() map[string][]string {
	return map[string][]string{
		"billing": {"账单", "计费", "发票", "扣费", "billing", "invoice"},
		"network": {"网络", "断网", "延迟", "丢包", "network", "latency"},
		"account": {"账号", "登录", "权限", "注销", "account", "login"},
	}
}

// Docs 返回本地 mock 文档，部分文档在双索引中重复出现以验证跨索引互证。
func Docs() []recall.Doc {
	return []recall.Doc{
		{
			DocID:     "doc-bill-cycle",
			Title:     "账单周期与扣费规则",
			IndexID:   "idx-billing-v2",
			Keywords:  []string{"账单", "扣费", "计费", "billing"},
			BaseScore: 0.55,
		},
		{
			DocID:     "doc-bill-cycle",
			Title:     "账单周期与扣费规则（旧版）",
			IndexID:   "idx-billing-v1",
			Keywords:  []string{"账单", "扣费", "billing"},
			BaseScore: 0.5,
		},
		{
			DocID:     "doc-invoice",
			Title:     "发票开具流程",
			IndexID:   "idx-billing-v2",
			Keywords:  []string{"发票", "账单", "invoice"},
			BaseScore: 0.52,
		},
		{
			DocID:     "doc-invoice",
			Title:     "发票开具流程（旧版）",
			IndexID:   "idx-billing-v1",
			Keywords:  []string{"发票", "invoice"},
			BaseScore: 0.45,
		},
		{
			DocID:     "doc-latency",
			Title:     "网络延迟排查手册",
			IndexID:   "idx-network-v3",
			Keywords:  []string{"网络", "延迟", "丢包", "latency"},
			BaseScore: 0.6,
		},
		{
			DocID:     "doc-login",
			Title:     "账号登录失败处理",
			IndexID:   "idx-account-v1",
			Keywords:  []string{"账号", "登录", "login", "权限"},
			BaseScore: 0.58,
		},
	}
}

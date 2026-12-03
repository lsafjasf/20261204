// Package mockdata 构造本地 mock 的知识版本与替换关系数据，不依赖任何外部服务。
package mockdata

import (
	"time"

	"github.com/example/knowledge-retrieval/internal/knowledge"
)

func utcDate(year, month, day int) time.Time {
	return time.Date(year, time.Month(month), day, 0, 0, 0, 0, time.UTC)
}

func frag(id, versionID, title, content string, tags ...string) *knowledge.Fragment {
	return &knowledge.Fragment{
		ID:        id,
		VersionID: versionID,
		Title:     title,
		Content:   content,
		Tags:      tags,
	}
}

// SeedVersions 返回初始 mock 版本：报销制度 v1/v2 构成替换链，安全制度只有单版本。
func SeedVersions() []*knowledge.Version {
	v1Expire := utcDate(2025, 7, 1)
	v2Expire := utcDate(2026, 1, 1)

	return []*knowledge.Version{
		{
			ID:            "policy-reimburse-v1",
			DocumentID:    "doc-reimburse",
			DocumentTitle: "差旅报销制度",
			EffectiveFrom: utcDate(2025, 1, 1),
			ExpiredAt:     &v1Expire,
			Replaces:      "",
			Fragments: []*knowledge.Fragment{
				frag("frag-rb11", "policy-reimburse-v1", "住宿标准",
					"v1：一线城市住宿标准每晚 400 元，凭发票报销。", "住宿", "酒店", "报销"),
				frag("frag-rb12", "policy-reimburse-v1", "交通补贴",
					"v1：市内交通按每日 50 元包干补贴。", "交通", "补贴", "报销"),
			},
		},
		{
			ID:            "policy-reimburse-v2",
			DocumentID:    "doc-reimburse",
			DocumentTitle: "差旅报销制度",
			EffectiveFrom: utcDate(2025, 7, 1),
			ExpiredAt:     &v2Expire,
			Replaces:      "policy-reimburse-v1",
			Fragments: []*knowledge.Fragment{
				frag("frag-rb21", "policy-reimburse-v2", "住宿标准",
					"v2：一线城市住宿标准上调至每晚 500 元，需水单与发票齐全。", "住宿", "酒店", "报销"),
				frag("frag-rb22", "policy-reimburse-v2", "交通补贴",
					"v2：市内交通取消包干，改为网约车凭票实报实销，上限每日 80 元。", "交通", "补贴", "报销"),
			},
		},
		{
			ID:            "policy-security-v1",
			DocumentID:    "doc-security",
			DocumentTitle: "信息安全制度",
			EffectiveFrom: utcDate(2025, 3, 1),
			ExpiredAt:     nil,
			Replaces:      "",
			Fragments: []*knowledge.Fragment{
				frag("frag-sc11", "policy-security-v1", "密码策略",
					"密码长度不少于 12 位，每 90 天强制更换，禁止复用最近 5 次密码。", "密码", "安全", "账号"),
				frag("frag-sc12", "policy-security-v1", "数据分级",
					"客户数据属于机密级，外发须经数据安全委员会审批并留痕。", "数据", "分级", "安全"),
			},
		},
	}
}

// ReimburseV3 模拟新版本到达：替换 v2，自 2026-01-01 生效，无失效期。
func ReimburseV3() *knowledge.Version {
	return &knowledge.Version{
		ID:            "policy-reimburse-v3",
		DocumentID:    "doc-reimburse",
		DocumentTitle: "差旅报销制度",
		EffectiveFrom: utcDate(2026, 1, 1),
		ExpiredAt:     nil,
		Replaces:      "policy-reimburse-v2",
		Fragments: []*knowledge.Fragment{
			frag("frag-rb31", "policy-reimburse-v3", "住宿标准",
				"v3：一线城市住宿标准上调至每晚 600 元，连锁协议酒店免发票直接结算。", "住宿", "酒店", "报销"),
			frag("frag-rb32", "policy-reimburse-v3", "交通补贴",
				"v3：市内交通恢复包干，每日 60 元直接随差旅补助发放。", "交通", "补贴", "报销"),
		},
	}
}

package judge

import (
	"testing"

	"factcheck/internal/model"
)

func TestMockUncoveredShortCircuit(t *testing.T) {
	j := &MockJudge{Rules: DefaultRules()}
	dec := j.Judge("任何主张", nil)
	if dec.Verdict != model.VerdictUncovered || dec.Source != "mock" {
		t.Fatalf("无对齐片段应判未覆盖，实际 %+v", dec)
	}
}

func TestMockRefutedRequiresClaimKeyword(t *testing.T) {
	j := &MockJudge{Rules: DefaultRules()}
	snippets := []model.Snippet{{ID: "S2", Text: "os 包没有移除，只是新增 os.Root"}}

	refuted := j.Judge("os 包已被移除", snippets)
	if refuted.Verdict != model.VerdictRefuted {
		t.Fatalf("包含“移除”的主张应被反驳，实际 %s", refuted.Verdict)
	}

	supported := j.Judge("os.Root 提供受限目录访问", snippets)
	if supported.Verdict != model.VerdictSupported {
		t.Fatalf("无关主张不应触发反驳规则，实际 %s", supported.Verdict)
	}
}

func TestMockPartialForGenerationalGC(t *testing.T) {
	j := &MockJudge{Rules: DefaultRules()}
	snippets := []model.Snippet{{ID: "S3", Text: "分代 GC 仍是实验性能力，默认关闭"}}
	dec := j.Judge("GC 已经默认启用完整的分代回收", snippets)
	if dec.Verdict != model.VerdictPartial {
		t.Fatalf("实验性/默认关闭的证据应判部分支持，实际 %s", dec.Verdict)
	}
}

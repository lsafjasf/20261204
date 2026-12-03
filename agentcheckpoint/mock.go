package checkpoint

import (
	"errors"
	"time"
)

// ErrMockFailure 模拟本地 mock 服务失败。
var ErrMockFailure = errors.New("local mock service failure")

// EvidenceProvider 抽象“下一步证据”来源；生产实现可替换为真实服务。
type EvidenceProvider interface {
	NextStepEvidence(cp Checkpoint) ([]Evidence, error)
}

// Summarizer 抽象检查点摘要来源；生产实现可替换为真实服务。
type Summarizer interface {
	Summarize(cp Checkpoint, evidence []Evidence) (Summary, error)
}

// LocalMock 是纯本地的 mock 实现，不发起任何网络请求。
type LocalMock struct {
	FailEvidence bool
	FailSummary  bool
	Now          func() time.Time
}

func (m LocalMock) now() time.Time {
	if m.Now != nil {
		return m.Now()
	}
	return time.Now()
}

// NextStepEvidence 为只读步骤保留下一步所需证据：
// 选取最后一个只读步骤，并关联其工具结果。
func (m LocalMock) NextStepEvidence(cp Checkpoint) ([]Evidence, error) {
	if m.FailEvidence {
		return nil, ErrMockFailure
	}

	resultByStep := make(map[string]ToolResult, len(cp.ToolResults))
	for _, result := range cp.ToolResults {
		resultByStep[result.StepID] = result
	}

	var evidence []Evidence
	for i := len(cp.Steps) - 1; i >= 0; i-- {
		step := cp.Steps[i]
		if !step.ReadOnly {
			continue
		}
		evidence = append(evidence, Evidence{
			StepID: step.ID,
			Source: "step:" + step.Kind,
			Detail: "input=" + step.Input,
		})
		if result, ok := resultByStep[step.ID]; ok {
			evidence = append(evidence, Evidence{
				StepID: step.ID,
				Source: "tool_result:" + step.Tool,
				Detail: "output=" + result.Output,
			})
		}
		break
	}
	return evidence, nil
}

// Summarize 生成检查点的统计摘要。
func (m LocalMock) Summarize(cp Checkpoint, evidence []Evidence) (Summary, error) {
	if m.FailSummary {
		return Summary{}, ErrMockFailure
	}

	readOnly := 0
	for _, step := range cp.Steps {
		if step.ReadOnly {
			readOnly++
		}
	}
	return Summary{
		CheckpointID:  cp.ID,
		StepCount:     len(cp.Steps),
		ResultCount:   len(cp.ToolResults),
		TodoCount:     len(cp.Todos),
		ReadOnlyCount: readOnly,
		EvidenceCount: len(evidence),
		Notes:         "summary produced by local mock",
		GeneratedAt:   m.now(),
	}, nil
}

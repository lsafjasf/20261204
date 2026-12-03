package recovery

import (
	"sort"
	"time"
)

// Service 组合诊断、留档与执行能力。
type Service struct {
	store     *Store
	diagnoses map[string]Diagnosis // 诊断快照，供确认时校验（内存态，只读生成）
}

// NewService 创建服务。
func NewService(store *Store) *Service {
	return &Service{store: store, diagnoses: map[string]Diagnosis{}}
}

// Diagnose 生成只读诊断：基于错误、历史修复方案与受影响请求，
// 不执行任何恢复动作。验证过的方案优先推荐。
func (s *Service) Diagnose(ev ErrorEvent) Diagnosis {
	verified := s.store.VerifiedActions(ev.Code)
	affected := MockAffectedRequests(ev)

	var steps []RecoveryStep
	for _, h := range MockHistoryFixes(ev.Code) {
		st := RecoveryStep{
			ID:         NewID("step"),
			Action:     h.Action,
			Title:      h.Title,
			Detail:     h.Detail,
			Risk:       h.Risk,
			Regression: MockRegressionCheck(ev.Code, h.Action),
		}
		if verified[h.Action] {
			st.Verified = true
			st.Source = "history-verified"
			st.Recommended = true
		} else {
			st.Source = "history-unverified"
		}
		steps = append(steps, st)
	}
	if len(steps) == 0 {
		// 无历史方案时的启发式兜底步骤。
		steps = append(steps,
			RecoveryStep{ID: NewID("step"), Action: ActionRetry, Title: "重试调用", Detail: "以指数退避重试一次。", Risk: "low", Source: "heuristic", Regression: "unknown"},
			RecoveryStep{ID: NewID("step"), Action: ActionDegrade, Title: "降级兜底", Detail: "切换到备用模型或静态兜底结果。", Risk: "medium", Source: "heuristic", Regression: "unknown"},
			RecoveryStep{ID: NewID("step"), Action: ActionRollback, Title: "回滚版本", Detail: "回滚到上一可用配置/版本。", Risk: "high", Source: "heuristic", Regression: "unknown"},
		)
	}

	// 排序：验证过的优先，其次回归判断 pass，再次低风险。
	rank := func(st RecoveryStep) int {
		score := 0
		if st.Verified {
			score += 100
		}
		switch st.Regression {
		case "pass":
			score += 10
		case "warn":
			score -= 10
		}
		switch st.Risk {
		case "low":
			score += 5
		case "high":
			score -= 5
		}
		return score
	}
	sort.SliceStable(steps, func(i, j int) bool { return rank(steps[i]) > rank(steps[j]) })
	if len(steps) > 0 && !steps[0].Recommended {
		steps[0].Recommended = true
	}

	d := Diagnosis{
		ID:               NewID("diag"),
		Error:            ev,
		AffectedRequests: affected,
		Steps:            steps,
		CreatedAt:        time.Now(),
	}
	s.diagnoses[d.ID] = d
	return d
}

// GetDiagnosis 读取已生成的诊断快照。
func (s *Service) GetDiagnosis(id string) (Diagnosis, bool) {
	d, ok := s.diagnoses[id]
	return d, ok
}

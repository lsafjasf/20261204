// Package router 是路由层：当多个智能体能力重叠时，
// 依据任务类型匹配、权限、成本与健康度选择执行者。
package router

import (
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/lsafjasf/20261204/internal/model"
	"github.com/lsafjasf/20261204/mock"
)

const (
	// MinHealth 是可被路由选中的最低健康分；低于该值视为不健康并排除。
	MinHealth = 0.40

	defaultCapWeight    = 0.40
	defaultPermWeight   = 0.25
	defaultCostWeight   = 0.15
	defaultHealthWeight = 0.20
)

// Router 持有 mock 样本注册表与评分权重。
type Router struct {
	reg     *mock.Registry
	weights model.ScoreWeights
}

// New 创建使用默认权重的路由层。
func New(reg *mock.Registry) *Router {
	return &Router{
		reg: reg,
		weights: model.ScoreWeights{
			Capability: defaultCapWeight,
			Permission: defaultPermWeight,
			Cost:       defaultCostWeight,
			Health:     defaultHealthWeight,
		},
	}
}

// WithWeights 覆盖评分权重（权重无需归一化，评分会按权重和归一）。
func (r *Router) WithWeights(w model.ScoreWeights) *Router {
	r.weights = w
	return r
}

// Weights 返回当前权重。
func (r *Router) Weights() model.ScoreWeights { return r.weights }

// Route 为任务选择执行者。exclude 中的代理（例如切换前的现任执行者）不参与候选。
func (r *Router) Route(task model.Task, exclude map[string]bool) *model.RoutingDecision {
	required := normalizePermissions(task.RequiredPermissions)
	if len(required) == 0 {
		if catalog, ok := r.reg.TaskType(task.Type); ok {
			required = normalizePermissions(catalog.RequiredPermissions)
		}
	}

	decision := &model.RoutingDecision{
		TaskID:     task.ID,
		TaskType:   task.Type,
		Weights:    r.weights,
		MockSource: r.reg.Snapshot().Source,
	}

	type evaluated struct {
		score model.CandidateScore
		cost  float64
	}
	items := make([]evaluated, 0, len(r.reg.Agents()))

	for _, agent := range r.reg.Agents() {
		cs := model.CandidateScore{
			AgentID:     agent.ID,
			AgentName:   agent.Name,
			Health:      agent.HealthScore,
			HealthScore: clamp01(agent.HealthScore),
		}
		if exclude != nil && exclude[agent.ID] {
			cs.Eligible = false
			cs.IneligibleReason = "已排除（切换来源/现任执行者）"
			items = append(items, evaluated{score: cs})
			continue
		}

		sample, hasSample := r.reg.Sample(agent.ID, task.Type)
		if !hasSample {
			cs.IneligibleReason = "无该任务类型的本地 mock 能力样本"
			items = append(items, evaluated{score: cs})
			continue
		}
		cs.SampleCount = sample.SampleCount
		cs.SuccessRate = sample.SuccessRate
		cs.AvgLatencyMS = sample.AvgLatencyMS
		cs.CostPerRun = sample.CostPerRun
		cs.CapabilityScore = clamp01(sample.SuccessRate)

		missing := missingPermissions(agent.Permissions, required)
		cs.PermissionScore = permissionCoverage(agent.Permissions, required)
		if len(missing) > 0 {
			cs.IneligibleReason = "缺少权限: " + strings.Join(missing, ", ")
			items = append(items, evaluated{score: cs})
			continue
		}
		if agent.HealthScore < MinHealth || agent.Status == "unhealthy" {
			cs.IneligibleReason = "健康度低于阈值 " + formatFloat(MinHealth)
			items = append(items, evaluated{score: cs})
			continue
		}
		if task.MaxCost > 0 && sample.CostPerRun > task.MaxCost+1e-9 {
			cs.IneligibleReason = "单次成本 " + formatFloat(sample.CostPerRun) + " 超过预算 " + formatFloat(task.MaxCost)
			items = append(items, evaluated{score: cs, cost: sample.CostPerRun})
			continue
		}
		cs.Eligible = true
		items = append(items, evaluated{score: cs, cost: sample.CostPerRun})
	}

	// 成本维度：候选中最低成本得满分，其余按 min/cost 折算。
	minCost := math.Inf(1)
	for i := range items {
		if items[i].score.Eligible && items[i].cost > 0 && items[i].cost < minCost {
			minCost = items[i].cost
		}
	}
	weightSum := r.weights.Capability + r.weights.Permission + r.weights.Cost + r.weights.Health
	if weightSum <= 0 {
		weightSum = 1
	}

	bestID := ""
	bestTotal := -1.0
	for i := range items {
		cs := &items[i].score
		if cs.Eligible {
			if math.IsInf(minCost, 1) || cs.CostPerRun <= 0 {
				cs.CostScore = 1
			} else {
				cs.CostScore = clamp01(minCost / cs.CostPerRun)
			}
			cs.TotalScore = round4((r.weights.Capability*cs.CapabilityScore +
				r.weights.Permission*cs.PermissionScore +
				r.weights.Cost*cs.CostScore +
				r.weights.Health*cs.HealthScore) / weightSum * 100)
			if cs.TotalScore > bestTotal || (cs.TotalScore == bestTotal && cs.AgentID < bestID) {
				bestTotal = cs.TotalScore
				bestID = cs.AgentID
			}
		}
		decision.Candidates = append(decision.Candidates, *cs)
	}

	sort.SliceStable(decision.Candidates, func(i, j int) bool {
		a, b := decision.Candidates[i], decision.Candidates[j]
		if a.Eligible != b.Eligible {
			return a.Eligible
		}
		if a.TotalScore != b.TotalScore {
			return a.TotalScore > b.TotalScore
		}
		return a.AgentID < b.AgentID
	})
	decision.SelectedAgentID = bestID
	return decision
}

func normalizePermissions(in []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(in))
	for _, p := range in {
		p = strings.TrimSpace(p)
		if p == "" || seen[p] {
			continue
		}
		seen[p] = true
		out = append(out, p)
	}
	sort.Strings(out)
	return out
}

func missingPermissions(have, required []string) []string {
	owned := map[string]bool{}
	for _, p := range have {
		owned[p] = true
	}
	var missing []string
	for _, p := range required {
		if !owned[p] {
			missing = append(missing, p)
		}
	}
	return missing
}

func permissionCoverage(have, required []string) float64 {
	if len(required) == 0 {
		return 1
	}
	missing := missingPermissions(have, required)
	return clamp01(float64(len(required)-len(missing)) / float64(len(required)))
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func round4(v float64) float64 { return math.Round(v*10000) / 10000 }

func formatFloat(v float64) string {
	return strconv.FormatFloat(v, 'f', -1, 64)
}

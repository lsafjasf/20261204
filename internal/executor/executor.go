// Package executor 编排智能体对工具的调用：
// 先协商能力，再按 Schema 校验参数与返回，不兼容时停止执行。
package executor

import (
	"errors"
	"fmt"
	"time"

	"toolregistry/internal/negotiate"
	"toolregistry/internal/plan"
	"toolregistry/internal/registry"
)

// ErrIncompatible 表示能力协商失败，执行被停止。
var ErrIncompatible = errors.New("工具不兼容，停止执行")

// Invoker 是真正执行工具的函数，参数已通过 ParamSchema 校验，
// 返回值会再按 ResultSchema 校验。
type Invoker func(params map[string]any) (any, error)

type Executor struct {
	prober   negotiate.Prober
	plans    *plan.Store
	invokers map[string]Invoker
	now      func() time.Time
}

func New(prober negotiate.Prober, plans *plan.Store) *Executor {
	return &Executor{
		prober:   prober,
		plans:    plans,
		invokers: make(map[string]Invoker),
		now:      time.Now,
	}
}

// OnInvoke 注册工具的实际执行函数。
func (e *Executor) OnInvoke(tool string, fn Invoker) {
	e.invokers[tool] = fn
}

// Agent 描述发起调用的智能体。
type Agent struct {
	ID      string   `json:"id"`
	Version string   `json:"version"`
	Scopes  []string `json:"scopes"`
}

// Call 编排一次工具调用：协商能力 → 校验参数 → 执行 → 校验返回。
// 协商失败或参数非法时返回错误，不会触发 Invoker。
func (e *Executor) Call(agent Agent, tool string, params map[string]any) (any, error) {
	cap := negotiate.Negotiate(e.prober, negotiate.CapabilityRequest{
		Tool:         tool,
		AgentVersion: agent.Version,
		Scopes:       agent.Scopes,
	})
	if !cap.Compatible {
		return nil, fmt.Errorf("%w: %s", ErrIncompatible, cap.Reason)
	}
	if err := cap.ParamSchema.Validate(params); err != nil {
		return nil, fmt.Errorf("参数不符合 Schema: %w", err)
	}
	invoker, ok := e.invokers[tool]
	if !ok {
		return nil, fmt.Errorf("工具 %q 未注册执行函数", tool)
	}
	result, err := invoker(params)
	if err != nil {
		return nil, fmt.Errorf("工具 %q 执行失败: %w", tool, err)
	}
	if err := cap.ResultSchema.Validate(result); err != nil {
		return nil, fmt.Errorf("返回值不符合 Schema: %w", err)
	}
	return result, nil
}

// CheckPlan 检查旧计划是否仍与当前工具版本兼容；
// 不兼容时生成迁移建议并持久化到 JSON 文件。
func (e *Executor) CheckPlan(p plan.Plan) (bool, error) {
	desc, err := e.prober.Probe(p.Tool)
	if err != nil {
		return false, err
	}
	if registry.Compatible(desc.CompatibleVersions, p.ToolVersion) {
		return true, nil
	}
	m := plan.Migration{
		PlanID:      p.ID,
		Tool:        p.Tool,
		FromVersion: p.ToolVersion,
		ToVersion:   desc.Version,
		Note: fmt.Sprintf("计划使用的 %s %s 已不兼容，建议迁移到 %s（兼容版本: %v）",
			p.Tool, p.ToolVersion, desc.Version, desc.CompatibleVersions),
		CreatedAt: e.now(),
	}
	if err := e.plans.SaveMigration(m); err != nil {
		return false, err
	}
	return false, nil
}

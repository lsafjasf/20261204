package router_test

import (
	"strings"
	"testing"

	"github.com/lsafjasf/20261204/internal/model"
	"github.com/lsafjasf/20261204/internal/router"
	"github.com/lsafjasf/20261204/mock"
)

func newRouter(t *testing.T) *router.Router {
	t.Helper()
	reg, err := mock.Load("")
	if err != nil {
		t.Fatalf("加载嵌入 mock 失败: %v", err)
	}
	return router.New(reg)
}

func candidate(d *model.RoutingDecision, id string) (model.CandidateScore, bool) {
	for _, c := range d.Candidates {
		if c.AgentID == id {
			return c, true
		}
	}
	return model.CandidateScore{}, false
}

// 发票处理在 alpha/beta/delta 能力重叠：delta 因健康度被排除，
// beta 凭高能力分 + 最低成本 + 良好健康度胜出。
func TestRouteInvoiceOverlapPicksBeta(t *testing.T) {
	rt := newRouter(t)
	d := rt.Route(model.Task{ID: "T1", Type: "invoice_processing"}, nil)
	if d.SelectedAgentID != "agent-beta" {
		t.Fatalf("期望选中 agent-beta，实际 %q；明细 %+v", d.SelectedAgentID, d.Candidates)
	}
	beta, _ := candidate(d, "agent-beta")
	alpha, _ := candidate(d, "agent-alpha")
	delta, _ := candidate(d, "agent-delta")
	gamma, _ := candidate(d, "agent-gamma")
	if !beta.Eligible || beta.TotalScore <= alpha.TotalScore {
		t.Fatalf("beta 应合格且总分高于 alpha: beta=%+v alpha=%+v", beta, alpha)
	}
	if delta.Eligible || delta.IneligibleReason == "" {
		t.Fatalf("delta 健康度 0.32 应被排除: %+v", delta)
	}
	if gamma.Eligible {
		t.Fatalf("gamma 无发票能力样本且无 invoice.write，应不合格: %+v", gamma)
	}
}

// 部署任务只有 gamma 同时具备样本与 deploy.prod 权限。
func TestRouteDeployPermissionGate(t *testing.T) {
	rt := newRouter(t)
	d := rt.Route(model.Task{ID: "T2", Type: "deploy_release"}, nil)
	if d.SelectedAgentID != "agent-gamma" {
		t.Fatalf("期望仅 gamma 可承接部署，实际 %q", d.SelectedAgentID)
	}
	alpha, _ := candidate(d, "agent-alpha")
	if alpha.Eligible {
		t.Fatalf("alpha 无发布样本/权限应不合格: %+v", alpha)
	}
}

// customer_reply 上 gamma 有能力样本但缺少 task.write 权限，
// 用于验证「有样本仍被权限门槛拦截」。
func TestRoutePermissionGateWithSample(t *testing.T) {
	rt := newRouter(t)
	d := rt.Route(model.Task{ID: "T2b", Type: "customer_reply"}, nil)
	gamma, ok := candidate(d, "agent-gamma")
	if !ok {
		t.Fatal("候选中应包含 gamma")
	}
	if gamma.Eligible || !strings.Contains(gamma.IneligibleReason, "task.write") {
		t.Fatalf("gamma 缺少 task.write 应被权限排除: %+v", gamma)
	}
	// beta：能力 .92、成本 3（最低）、健康 .88 → 总分 95.4；
	// alpha：能力 .95、成本 6（成本分 .5）、健康 .95 → 总分 89.5；beta 胜出。
	if d.SelectedAgentID != "agent-beta" {
		t.Fatalf("客服回复期望 beta（成本与能力综合最优），实际 %q", d.SelectedAgentID)
	}
}

// 预算门槛：预算 8 时 alpha(12.5) 超预算、delta 健康不达标，beta(7) 胜出。
func TestRouteBudgetGate(t *testing.T) {
	rt := newRouter(t)
	d := rt.Route(model.Task{ID: "T3", Type: "invoice_processing", MaxCost: 8}, nil)
	if d.SelectedAgentID != "agent-beta" {
		t.Fatalf("预算 8 下期望 beta，实际 %q", d.SelectedAgentID)
	}
	alpha, _ := candidate(d, "agent-alpha")
	if alpha.Eligible || !strings.Contains(alpha.IneligibleReason, "预算") {
		t.Fatalf("alpha 成本超预算应被排除: %+v", alpha)
	}

	none := rt.Route(model.Task{ID: "T4", Type: "invoice_processing", MaxCost: 1}, nil)
	if none.SelectedAgentID != "" {
		t.Fatalf("预算过低时应无合格执行者，实际 %q", none.SelectedAgentID)
	}
}

// 排除现任执行者后，发票任务应改选 alpha。
func TestRouteExcludeCurrentAgent(t *testing.T) {
	rt := newRouter(t)
	d := rt.Route(model.Task{ID: "T5", Type: "invoice_processing"}, map[string]bool{"agent-beta": true})
	if d.SelectedAgentID != "agent-alpha" {
		t.Fatalf("排除 beta 后期望 alpha，实际 %q", d.SelectedAgentID)
	}
	beta, _ := candidate(d, "agent-beta")
	if beta.Eligible || !strings.Contains(beta.IneligibleReason, "排除") {
		t.Fatalf("被排除的 beta 应标记原因: %+v", beta)
	}
}

// 权重敏感：能力权重拉满时，代码审查选成功率最高的 gamma；
// 默认权重下成本因素使 alpha 胜出，说明四个维度都真实参与决策。
func TestRouteWeightsChangeWinner(t *testing.T) {
	reg, err := mock.Load("")
	if err != nil {
		t.Fatal(err)
	}
	defaultRT := router.New(reg)
	dDefault := defaultRT.Route(model.Task{ID: "T6", Type: "code_review"}, nil)
	if dDefault.SelectedAgentID != "agent-alpha" {
		t.Fatalf("默认权重下代码审查期望 alpha（成本优势），实际 %q", dDefault.SelectedAgentID)
	}
	expertRT := router.New(reg).WithWeights(model.ScoreWeights{Capability: 1})
	dExpert := expertRT.Route(model.Task{ID: "T7", Type: "code_review"}, nil)
	if dExpert.SelectedAgentID != "agent-gamma" {
		t.Fatalf("能力权重 1 时期望 gamma（成功率 0.99），实际 %q", dExpert.SelectedAgentID)
	}
}

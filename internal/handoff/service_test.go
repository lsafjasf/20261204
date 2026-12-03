package handoff_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lsafjasf/20261204/internal/handoff"
	"github.com/lsafjasf/20261204/internal/lease"
	"github.com/lsafjasf/20261204/internal/model"
	"github.com/lsafjasf/20261204/internal/router"
	"github.com/lsafjasf/20261204/internal/store"
	"github.com/lsafjasf/20261204/mock"
)

const demoSideKey = "billing:invoice:INV-2026-001"

func newService(t *testing.T) (*handoff.Service, *lease.Manager, string) {
	t.Helper()
	reg, err := mock.Load("")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "data", "switch_records.json")
	st, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	lm := lease.NewManager()
	svc := handoff.New(reg, router.New(reg), lm, st, handoff.WithLeaseTTL(time.Hour))
	return svc, lm, path
}

func demoRequest() handoff.Request {
	return handoff.Request{
		Task:        model.Task{ID: "TASK-INV-001", Type: "invoice_processing", Title: "发票处理"},
		FromAgentID: "agent-delta",
		Reason:      model.SwitchReason{Code: handoff.ReasonHealthDegraded, Detail: "delta 健康度 0.32、延迟升高"},
		Context: model.HandoffContext{
			TaskID: "TASK-INV-001", TaskType: "invoice_processing", Phase: "invoice_validation",
			Checkpoint: map[string]any{"validated": 3, "total": 5},
			Variables:  map[string]any{"invoice_id": "INV-2026-001"},
			Notes:      "保留全部未完成状态",
		},
		UnfinishedActions: []model.UnfinishedAction{
			{
				ID: "ACT-INV-01", Title: "开具发票 INV-2026-001", Kind: "side_effect",
				SideEffectKey: demoSideKey, Status: "in_progress", Progress: 0.6,
				Detail: "待写入账单",
			},
			{ID: "ACT-INV-02", Title: "推送开票结果", Kind: "waiting", Status: "pending", Progress: 0},
		},
	}
}

func TestSwitchAutoRoutesToBetaAndSealsReceipt(t *testing.T) {
	svc, lm, path := newService(t)
	result, err := svc.Switch(demoRequest())
	if err != nil {
		t.Fatalf("切换失败: %v", err)
	}
	r := result.Record
	if r.ID == "" || r.Receipt == nil || r.Receipt.ReceiptID == "" {
		t.Fatalf("记录或回执缺失: %+v", r)
	}
	if r.ToAgentID != "agent-beta" {
		t.Fatalf("自动路由应选中 beta，实际 %s", r.ToAgentID)
	}
	if !r.VerifyReceipt() {
		t.Fatal("回执校验和应与记录内容一致")
	}
	if len(r.UnfinishedActions) != 2 {
		t.Fatalf("应保留 2 个未完成动作，实际 %d", len(r.UnfinishedActions))
	}
	for _, a := range r.UnfinishedActions {
		if a.OwnerAgentID != "agent-beta" || a.TransferID != r.ID {
			t.Fatalf("动作归属/交接记录未更新: %+v", a)
		}
	}
	if len(r.SideEffects) != 1 || r.SideEffects[0].Key != demoSideKey {
		t.Fatalf("应只为副作用键生成 1 条租约记录: %+v", r.SideEffects)
	}
	active, ok := lm.Active(demoSideKey)
	if !ok || active.OwnerAgentID != "agent-beta" || active.FencingToken != 1 {
		t.Fatalf("租约应由 beta 持有且栅栏令牌为 1: %+v ok=%v", active, ok)
	}

	// JSON 文件中保留切换原因与未完成动作。
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	for _, want := range []string{handoff.ReasonHealthDegraded, "delta 健康度", "开具发票 INV-2026-001", demoSideKey, r.Receipt.ReceiptID} {
		if !strings.Contains(text, want) {
			t.Errorf("JSON 记录文件缺少 %q", want)
		}
	}
	if got, ok := svc.Store().Get(r.ID); !ok || !got.VerifyReceipt() {
		t.Fatal("存储中应能取回带有效回执的记录")
	}
}

func TestSwitchSideEffectConflictBlocksDoubleOwnership(t *testing.T) {
	svc, lm, _ := newService(t)
	// 第三方 gamma 已持有同一副作用键。
	if _, err := lm.Claim(demoSideKey, "agent-gamma", "external", time.Hour); err != nil {
		t.Fatal(err)
	}
	before := svc.Store().Count()
	_, err := svc.Switch(demoRequest())
	var conflict *handoff.ConflictError
	if !errors.As(err, &conflict) {
		t.Fatalf("期望 handoff.ConflictError，实际 %T: %v", err, err)
	}
	if svc.Store().Count() != before {
		t.Fatal("冲突时不应写入切换记录")
	}
	active, ok := lm.Active(demoSideKey)
	if !ok || active.OwnerAgentID != "agent-gamma" {
		t.Fatalf("冲突后副作用仍应归 gamma: %+v ok=%v", active, ok)
	}
}

func TestSwitchExplicitIneligibleTargetRejected(t *testing.T) {
	svc, _, _ := newService(t)
	req := handoff.Request{
		Task:        model.Task{ID: "T-DEPLOY", Type: "deploy_release"},
		FromAgentID: "agent-gamma",
		ToAgentID:   "agent-alpha", // alpha 无 deploy.prod 且无发布样本
		Reason:      model.SwitchReason{Code: handoff.ReasonManual},
		Context:     model.HandoffContext{TaskID: "T-DEPLOY", TaskType: "deploy_release"},
		UnfinishedActions: []model.UnfinishedAction{
			{ID: "A1", Title: "发布 v1.2.0", SideEffectKey: "deploy:prod:v1.2.0", Status: "in_progress", Progress: 0.2},
		},
	}
	_, err := svc.Switch(req)
	var noExec *handoff.NoExecutorError
	if !errors.As(err, &noExec) {
		t.Fatalf("期望 NoExecutorError，实际 %T: %v", err, err)
	}
}

func TestSwitchValidation(t *testing.T) {
	svc, _, _ := newService(t)
	cases := map[string]handoff.Request{
		"缺任务ID": {Task: model.Task{Type: "code_review"}, FromAgentID: "agent-alpha", UnfinishedActions: []model.UnfinishedAction{{Title: "x"}}},
		"缺来源":   {Task: model.Task{ID: "T", Type: "code_review"}, UnfinishedActions: []model.UnfinishedAction{{Title: "x"}}},
		"无动作":   {Task: model.Task{ID: "T", Type: "code_review"}, FromAgentID: "agent-alpha"},
		"同代理": {
			Task: model.Task{ID: "T", Type: "code_review"}, FromAgentID: "agent-alpha", ToAgentID: "agent-alpha",
			UnfinishedActions: []model.UnfinishedAction{{Title: "x"}},
		},
	}
	for name, req := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := svc.Switch(req)
			var ve *handoff.ValidationError
			if !errors.As(err, &ve) {
				t.Fatalf("期望 ValidationError，实际 %T: %v", err, err)
			}
		})
	}
}

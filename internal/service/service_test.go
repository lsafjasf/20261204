package service_test

import (
	"errors"
	"testing"

	"github.com/lsafjasf/20261204/indexhealth/internal/model"
	"github.com/lsafjasf/20261204/indexhealth/internal/service"
	"github.com/lsafjasf/20261204/indexhealth/internal/testenv"
)

func TestCheckDetectsAllPlantedDiffs(t *testing.T) {
	env := testenv.New(t)
	report, err := env.Svc.Check(env.Ctx())
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if report.OverallOK {
		t.Fatal("seeded scenario must be unhealthy")
	}
	if report.Summary.Open != 8 {
		t.Fatalf("open diffs = %d, want 8 (summary=%+v)", report.Summary.Open, report.Summary)
	}
	wantKinds := map[model.DiffKind]int{
		model.KindDocCount:          1,
		model.KindShardCount:        1,
		model.KindContentHash:       1,
		model.KindPermissionLabel:   2,
		model.KindOrphanSegment:     1,
		model.KindMissingSegment:    1,
		model.KindSegmentMembership: 1,
	}
	got := map[model.DiffKind]int{}
	for _, d := range report.Diffs {
		got[d.Kind]++
		if d.ID == "" {
			t.Errorf("diff %s has no ledger id", d.Key)
		}
	}
	for kind, want := range wantKinds {
		if got[kind] != want {
			t.Errorf("kind %s count = %d, want %d (all=%v)", kind, got[kind], want, got)
		}
	}
	if report.Gate == nil || report.Gate.OK {
		t.Fatalf("gate must fail before repair: %+v", report.Gate)
	}
	for _, item := range report.Gate.Items {
		if item.OK {
			t.Errorf("gate item %s should fail on seeded data", item.Name)
		}
	}
	ledger := env.Svc.LoadLedger()
	if ledger.Summary.Total != 8 || ledger.Summary.Open != 8 {
		t.Fatalf("ledger summary = %+v", ledger.Summary)
	}
}

func TestSwitchRejectedBeforeRepair(t *testing.T) {
	env := testenv.New(t)
	if _, err := env.Svc.Check(env.Ctx()); err != nil {
		t.Fatal(err)
	}
	receipt, err := env.Svc.Switch(env.Ctx())
	if !errors.Is(err, service.ErrGateFailed) {
		t.Fatalf("Switch error = %v, want ErrGateFailed", err)
	}
	if receipt == nil || receipt.Switched {
		t.Fatal("switch receipt must record refusal")
	}
	active, err := env.Svc.Store.LoadActive()
	if err != nil {
		t.Fatal(err)
	}
	if active == nil || active.Validated {
		t.Fatal("active pointer must remain unvalidated after rejected switch")
	}
}

func TestRepairSingleItem(t *testing.T) {
	env := testenv.New(t)
	if _, err := env.Svc.Check(env.Ctx()); err != nil {
		t.Fatal(err)
	}
	out, err := env.Svc.RepairDiff(env.Ctx(), "D-008")
	if err != nil {
		t.Fatalf("RepairDiff D-008: %v", err)
	}
	if !out.Resolved {
		t.Fatalf("D-008 should resolve: %+v", out)
	}
	ledger := env.Svc.LoadLedger()
	open := 0
	for _, d := range ledger.Diffs {
		switch d.ID {
		case "D-008":
			if d.Status != model.DiffFixed {
				t.Fatalf("D-008 status = %s, want fixed", d.Status)
			}
		default:
			if d.Status == model.DiffOpen {
				open++
			}
		}
	}
	if open != 7 {
		t.Fatalf("remaining open = %d, want 7", open)
	}
}

func TestRepairAllValidateAndSwitch(t *testing.T) {
	env := testenv.New(t)
	if _, err := env.Svc.Check(env.Ctx()); err != nil {
		t.Fatal(err)
	}
	out, err := env.Svc.RepairAll(env.Ctx())
	if err != nil {
		t.Fatalf("RepairAll: %v", err)
	}
	if out.Executed != 8 {
		t.Errorf("executed = %d, want 8", out.Executed)
	}
	if out.Resolved != 8 {
		t.Errorf("resolved = %d, want 8; records=%+v", out.Resolved, out.Records)
	}
	report, err := env.Svc.Check(env.Ctx())
	if err != nil {
		t.Fatal(err)
	}
	if !report.OverallOK || report.Summary.Open != 0 {
		t.Fatalf("index should be healthy after repair: overall=%v open=%d diffs=%+v",
			report.OverallOK, report.Summary.Open, report.Diffs)
	}
	gate, err := env.Svc.Validate(env.Ctx())
	if err != nil {
		t.Fatalf("Validate: %v", err)
	}
	if !gate.OK {
		t.Fatalf("gate should pass: %+v", gate.Items)
	}
	receipt, err := env.Svc.Switch(env.Ctx())
	if err != nil {
		t.Fatalf("Switch after repair: %v", err)
	}
	if !receipt.Switched || receipt.Current == nil || !receipt.Current.Validated {
		t.Fatalf("switch should succeed: %+v", receipt)
	}
	active, err := env.Svc.Store.LoadActive()
	if err != nil {
		t.Fatal(err)
	}
	if active == nil || !active.Validated || active.Gate == nil || !active.Gate.OK {
		t.Fatalf("active pointer should be validated with passing gate: %+v", active)
	}
	plan := env.Svc.LoadPlan()
	if plan == nil {
		t.Fatal("rebuild-plan.json should exist")
	}
	for _, step := range plan.Steps {
		if step.Action == "validate_gate" || step.Action == "switch_active" {
			if step.Status != model.DiffFixed {
				t.Errorf("step %s status = %s, want fixed", step.ID, step.Status)
			}
		}
	}
}

func TestApplyPlanExecutesSteps(t *testing.T) {
	env := testenv.New(t)
	if _, err := env.Svc.Plan(env.Ctx()); err != nil {
		t.Fatal(err)
	}
	out, err := env.Svc.ApplyPlan(env.Ctx())
	if err != nil {
		t.Fatalf("ApplyPlan: %v", err)
	}
	if out.Executed != 8 {
		t.Fatalf("plan should execute 8 item actions, got %d", out.Executed)
	}
	gate, err := env.Svc.Validate(env.Ctx())
	if err != nil {
		t.Fatal(err)
	}
	if !gate.OK {
		t.Fatalf("gate after plan execution should pass: %+v", gate.Items)
	}
}

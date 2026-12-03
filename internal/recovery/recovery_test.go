package recovery

import (
	"path/filepath"
	"testing"
)

func newTestService(t *testing.T) *Service {
	t.Helper()
	store, err := OpenStore(filepath.Join(t.TempDir(), "records.json"))
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	return NewService(store)
}

func TestDiagnoseIsReadOnlyAndSorted(t *testing.T) {
	svc := newTestService(t)
	d := svc.Diagnose(ErrorEvent{Code: "RATE_LIMIT", Model: "gpt-main"})
	if len(d.Steps) == 0 {
		t.Fatal("expected steps")
	}
	if len(d.AffectedRequests) == 0 {
		t.Fatal("expected affected requests from mock")
	}
	// 只读：诊断不应产生任何留档。
	arc := svc.store.Archive()
	if len(arc.Confirmations)+len(arc.Executions)+len(arc.Effects) != 0 {
		t.Fatal("diagnose must be read-only, archive should be empty")
	}
	if !d.Steps[0].Recommended {
		t.Fatal("first step should be recommended")
	}
}

func TestConfirmExecuteAndEffectFlow(t *testing.T) {
	svc := newTestService(t)
	d := svc.Diagnose(ErrorEvent{Code: "TIMEOUT", Model: "gpt-main"})
	step := d.Steps[0]

	conf, exec, err := svc.ConfirmAndExecute(d.ID, step.ID, "tester")
	if err != nil {
		t.Fatalf("ConfirmAndExecute: %v", err)
	}
	if conf.Action != step.Action || exec.ConfirmationID != conf.ID {
		t.Fatal("confirmation/execution linkage broken")
	}

	if _, err := svc.RecordEffect(exec.ID, "resolved", "ok"); err != nil {
		t.Fatalf("RecordEffect: %v", err)
	}

	// 留档应包含确认、执行、效果各一条。
	arc := svc.store.Archive()
	if len(arc.Confirmations) != 1 || len(arc.Executions) != 1 || len(arc.Effects) != 1 {
		t.Fatalf("archive counts = %d/%d/%d, want 1/1/1",
			len(arc.Confirmations), len(arc.Executions), len(arc.Effects))
	}

	// 相同错误再次诊断：验证过的方案应被优先推荐。
	d2 := svc.Diagnose(ErrorEvent{Code: "TIMEOUT", Model: "gpt-main"})
	if !d2.Steps[0].Verified || d2.Steps[0].Action != step.Action {
		t.Fatalf("verified step not prioritized: %+v", d2.Steps[0])
	}
}

func TestConfirmRequiresExistingDiagnosis(t *testing.T) {
	svc := newTestService(t)
	if _, _, err := svc.ConfirmAndExecute("nope", "nope", "tester"); err == nil {
		t.Fatal("expected error for unknown diagnosis")
	}
}

func TestRecordEffectRejectsBadValue(t *testing.T) {
	svc := newTestService(t)
	if _, err := svc.RecordEffect("exec-x", "maybe", ""); err == nil {
		t.Fatal("expected error for invalid effect")
	}
}

func TestArchivePersistsAcrossReopen(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "records.json")
	store, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	svc := NewService(store)
	d := svc.Diagnose(ErrorEvent{Code: "BAD_OUTPUT", Model: "gpt-main"})
	_, exec, err := svc.ConfirmAndExecute(d.ID, d.Steps[0].ID, "tester")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.RecordEffect(exec.ID, "resolved", ""); err != nil {
		t.Fatal(err)
	}

	// 重新打开留档文件，验证过的方案仍然生效。
	store2, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	svc2 := NewService(store2)
	d2 := svc2.Diagnose(ErrorEvent{Code: "BAD_OUTPUT", Model: "gpt-main"})
	if !d2.Steps[0].Verified {
		t.Fatal("verified solution should survive archive reload")
	}
}

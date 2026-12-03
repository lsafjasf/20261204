package control

import (
	"errors"
	"testing"
	"time"

	"takeover/internal/domain"
)

func testService(t *testing.T) *Service {
	t.Helper()
	svc, err := NewService(t.TempDir())
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	base := time.Date(2026, 12, 4, 8, 0, 0, 0, time.UTC)
	clock := base
	svc.WithClock(func() time.Time {
		clock = clock.Add(time.Minute)
		return clock
	})
	return svc
}

var (
	modelActor = domain.Principal{Role: RoleModel, ID: "model-1"}
	humanActor = domain.Principal{Role: RoleHuman, ID: "operator-1"}
)

func createSession(t *testing.T, svc *Service) *domain.Session {
	t.Helper()
	session, err := svc.CreateSession(modelActor)
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	return session
}

func TestCreateSessionSeedsPlanAndApprovals(t *testing.T) {
	svc := testService(t)
	session := createSession(t, svc)

	if session.Control != domain.ControlModel {
		t.Fatalf("initial control = %q, want model", session.Control)
	}
	if session.Objective.Title == "" {
		t.Fatal("objective title should come from mock plan")
	}
	if session.PlanSource == "" {
		t.Fatal("plan source should be recorded")
	}

	approvals := svc.Approvals()
	if len(approvals) != 2 {
		t.Fatalf("seeded approvals = %d, want 2", len(approvals))
	}
	for _, step := range approvals {
		if step.Status != domain.StepPending || step.SessionID != session.ID {
			t.Fatalf("unexpected seeded step: %+v", step)
		}
	}
}

func TestTakeoverHandsOverFullContext(t *testing.T) {
	svc := testService(t)
	session := createSession(t, svc)

	if _, err := svc.RecordAction(modelActor, session.ID, RecordActionInput{
		Name: "build", Status: domain.ActionCompleted,
	}); err != nil {
		t.Fatalf("RecordAction: %v", err)
	}
	if _, err := svc.RecordFailure(modelActor, session.ID, "migration flaky", "retry budget exhausted"); err != nil {
		t.Fatalf("RecordFailure: %v", err)
	}

	ctx, record, err := svc.Takeover(humanActor, session.ID, "operator intervention")
	if err != nil {
		t.Fatalf("Takeover: %v", err)
	}
	if record.Kind != domain.HandoverTakeover || record.At.IsZero() {
		t.Fatalf("bad handover record: %+v", record)
	}
	if ctx.CurrentGoal.Title != session.Objective.Title {
		t.Fatal("context missing current goal")
	}
	if len(ctx.CompletedActions) != 1 {
		t.Fatalf("completed actions = %d, want 1", len(ctx.CompletedActions))
	}
	if len(ctx.FailureReasons) != 1 || ctx.FailureReasons[0].Reason != "migration flaky" {
		t.Fatalf("failure reasons not handed over: %+v", ctx.FailureReasons)
	}
	if len(ctx.PendingApprovals) != 2 {
		t.Fatalf("pending approvals = %d, want 2", len(ctx.PendingApprovals))
	}
	if ctx.TakenOverAt == nil {
		t.Fatal("context must include takeover timestamp")
	}

	got, err := svc.GetSession(session.ID)
	if err != nil {
		t.Fatalf("GetSession: %v", err)
	}
	if got.Control != domain.ControlHuman || got.HeldBy == nil || got.HeldBy.ID != "operator-1" {
		t.Fatalf("control not transferred: %+v", got)
	}
}

func TestSideEffectsBlockedAfterTakeover(t *testing.T) {
	svc := testService(t)
	session := createSession(t, svc)

	if _, _, err := svc.Takeover(humanActor, session.ID, "manual review"); err != nil {
		t.Fatalf("Takeover: %v", err)
	}

	result, err := svc.ExecuteSideEffect(modelActor, session.ID, "delete-table", "dangerous")
	if err != nil {
		t.Fatalf("ExecuteSideEffect returned error: %v", err)
	}
	if result.Allowed {
		t.Fatal("side effect must be blocked while human holds control")
	}
	if result.Blocked == nil || result.Blocked.Reason != "side_effect_blocked" {
		t.Fatalf("blocked attempt must record failure: %+v", result.Blocked)
	}

	if _, err := svc.RecordAction(modelActor, session.ID, RecordActionInput{
		Name: "x", Status: domain.ActionCompleted,
	}); !errors.Is(err, domain.ErrHumanInControl) {
		t.Fatalf("RecordAction err = %v, want ErrHumanInControl", err)
	}

	failures := svc.Failures()
	found := false
	for _, f := range failures {
		if f.Reason == "side_effect_blocked" {
			found = true
		}
	}
	if !found {
		t.Fatal("blocked side effect not persisted to failure collection")
	}
}

func TestReturnRequiresResolvedApprovalsAndRevalidates(t *testing.T) {
	svc := testService(t)
	session := createSession(t, svc)
	if _, _, err := svc.Takeover(humanActor, session.ID, "review"); err != nil {
		t.Fatalf("Takeover: %v", err)
	}

	// First return fails because approvals are still pending.
	report, _, err := svc.ReturnControl(humanActor, session.ID, "attempt with pending steps")
	if !errors.Is(err, domain.ErrRevalidationFailed) {
		t.Fatalf("return err = %v, want ErrRevalidationFailed", err)
	}
	if report.Status != domain.RevalidationFailed {
		t.Fatalf("report status = %q, want failed", report.Status)
	}
	got, _ := svc.GetSession(session.ID)
	if got.Control != domain.ControlHuman {
		t.Fatal("control must remain with human after failed re-validation")
	}

	// Resolve every pending approval.
	for _, step := range svc.Approvals() {
		if step.SessionID != session.ID {
			continue
		}
		if _, err := svc.DecideApproval(humanActor, step.ID, true, "ok"); err != nil {
			t.Fatalf("DecideApproval: %v", err)
		}
	}

	report, _, err = svc.ReturnControl(humanActor, session.ID, "all clear")
	if err != nil {
		t.Fatalf("ReturnControl: %v", err)
	}
	if report.Status != domain.RevalidationPassed {
		t.Fatalf("report status = %q, want passed", report.Status)
	}
	for _, check := range report.Checks {
		if check.Status != domain.CheckPass {
			t.Fatalf("check %q = %q, want pass", check.Name, check.Status)
		}
	}
	got, _ = svc.GetSession(session.ID)
	if got.Control != domain.ControlModel || got.HeldBy != nil {
		t.Fatalf("control not returned to model: %+v", got)
	}

	// After return, model side effects work again.
	result, err := svc.ExecuteSideEffect(modelActor, session.ID, "resume-job", "")
	if err != nil {
		t.Fatalf("ExecuteSideEffect: %v", err)
	}
	if !result.Allowed {
		t.Fatal("side effect should be allowed after control returns to model")
	}
}

func TestPermissionEnforced(t *testing.T) {
	svc := testService(t)
	session := createSession(t, svc)

	// Human cannot create sessions or execute side effects.
	if _, err := svc.CreateSession(humanActor); !errors.Is(err, domain.ErrPermissionDenied) {
		t.Fatalf("human CreateSession err = %v, want permission denied", err)
	}
	if _, err := svc.ExecuteSideEffect(humanActor, session.ID, "x", ""); !errors.Is(err, domain.ErrPermissionDenied) {
		t.Fatalf("human side effect err = %v, want permission denied", err)
	}
	// Model cannot take over.
	if _, _, err := svc.Takeover(modelActor, session.ID, ""); !errors.Is(err, domain.ErrPermissionDenied) {
		t.Fatalf("model Takeover err = %v, want permission denied", err)
	}
}

func TestSearchHandovers(t *testing.T) {
	svc := testService(t)
	session := createSession(t, svc)
	if _, _, err := svc.Takeover(humanActor, session.ID, "deploy hold"); err != nil {
		t.Fatalf("Takeover: %v", err)
	}
	for _, step := range svc.Approvals() {
		if step.SessionID == session.ID {
			_, _ = svc.DecideApproval(humanActor, step.ID, true, "")
		}
	}
	if _, _, err := svc.ReturnControl(humanActor, session.ID, "resume"); err != nil {
		t.Fatalf("ReturnControl: %v", err)
	}

	all, err := svc.SearchHandovers(humanActor, HandoverQuery{})
	if err != nil {
		t.Fatalf("SearchHandovers: %v", err)
	}
	if len(all) != 2 {
		t.Fatalf("handover records = %d, want 2", len(all))
	}
	for _, rec := range all {
		if rec.At.IsZero() {
			t.Fatal("handover record must carry a timestamp")
		}
	}

	takeovers, err := svc.SearchHandovers(humanActor, HandoverQuery{Kind: domain.HandoverTakeover})
	if err != nil {
		t.Fatalf("SearchHandovers kind: %v", err)
	}
	if len(takeovers) != 1 || takeovers[0].Reason != "deploy hold" {
		t.Fatalf("kind filter returned %+v", takeovers)
	}

	text, err := svc.SearchHandovers(humanActor, HandoverQuery{Text: "hold"})
	if err != nil || len(text) != 1 {
		t.Fatalf("text search = %+v, err=%v", text, err)
	}
}

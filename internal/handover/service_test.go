package handover_test

import (
	"errors"
	"testing"
	"time"

	"handover/internal/domain"
	"handover/internal/handover"
	"handover/internal/mockenv"
	"handover/internal/store"
)

func newTestService(t *testing.T) (*handover.Service, *mockenv.Provider) {
	t.Helper()
	provider := mockenv.New().WithClock(func() time.Time {
		return time.Date(2026, 12, 4, 1, 0, 0, 0, time.UTC)
	})
	svc, err := handover.NewService(t.TempDir(),
		handover.WithMock(provider),
		handover.WithClock(func() time.Time { return time.Date(2026, 12, 4, 1, 0, 0, 0, time.UTC) }),
		handover.WithUID("4-0060"),
	)
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	if err := svc.SeedDemoIfEmpty(); err != nil {
		t.Fatalf("SeedDemoIfEmpty: %v", err)
	}
	return svc, provider
}

func demoPackage(t *testing.T, svc *handover.Service) *domain.HandoverPackage {
	t.Helper()
	pkgs := svc.ListPackages()
	if len(pkgs) != 1 {
		t.Fatalf("expected 1 seeded package, got %d", len(pkgs))
	}
	pkg, err := svc.GetPackage(pkgs[0].ID)
	if err != nil {
		t.Fatalf("GetPackage: %v", err)
	}
	return pkg
}

func TestSeedPackagesFiveSectionsAndDecisions(t *testing.T) {
	svc, _ := newTestService(t)
	pkg := demoPackage(t, svc)

	if pkg.Status != domain.PackageSealed {
		t.Fatalf("seed package status = %s, want sealed", pkg.Status)
	}
	if pkg.ContentHash == "" {
		t.Fatal("sealed package must carry a content hash")
	}
	counts := pkg.Bundle.Counts()
	if counts["goals"] != 3 || counts["context"] != 5 || counts["memories"] != 6 ||
		counts["checkpoints"] != 4 || counts["permissions"] != 5 {
		t.Fatalf("bundle counts wrong: %+v", counts)
	}

	allowed, denied := 0, 0
	var deniedIDs []string
	for _, d := range pkg.Decisions {
		if d.Allowed {
			allowed++
		} else {
			denied++
			deniedIDs = append(deniedIDs, d.ItemID)
		}
	}
	if allowed != 19 || denied != 4 {
		t.Fatalf("decisions allowed=%d denied=%d (want 19/4); denied=%v", allowed, denied, deniedIDs)
	}

	report, err := svc.VersionReport(pkg.ID)
	if err != nil {
		t.Fatalf("VersionReport: %v", err)
	}
	if !report.Changed || report.ChangedCount != 5 {
		t.Fatalf("version report changed=%v count=%d, want 5 changed coordinates", report.Changed, report.ChangedCount)
	}
}

func TestSealedSourceSessionIsReadOnly(t *testing.T) {
	svc, _ := newTestService(t)
	pkg := demoPackage(t, svc)

	session, err := svc.GetSession(pkg.SessionID)
	if err != nil {
		t.Fatalf("GetSession: %v", err)
	}
	if session.Status != domain.SessionReadOnly || session.ReadOnlyPackage != pkg.ID {
		t.Fatalf("session not read-only: %+v", session)
	}

	actor := domain.Principal{Role: domain.RoleSource, ID: "sess-demo-source"}
	_, err = svc.AddGoal(actor, pkg.SessionID, domain.Goal{Title: "迟到的目标"})
	if !errors.Is(err, domain.ErrSessionReadOnly) {
		t.Fatalf("AddGoal on readonly session err=%v, want ErrSessionReadOnly", err)
	}
	_, err = svc.AddMemory(actor, pkg.SessionID, domain.Memory{Scope: domain.MemoryTaskFact, Key: "x", Value: "y"})
	if !errors.Is(err, domain.ErrSessionReadOnly) {
		t.Fatalf("AddMemory on readonly session err=%v", err)
	}
	_, err = svc.CreatePackage(actor, pkg.SessionID, handover.CreatePackageRequest{Title: "第二个包"})
	if !errors.Is(err, domain.ErrSessionReadOnly) {
		t.Fatalf("CreatePackage on readonly session err=%v", err)
	}

	audit := svc.ListAudit(pkg.ID)
	blocked := 0
	for _, e := range audit {
		if e.Kind == "readonly_blocked" {
			blocked++
		}
	}
	if blocked < 3 {
		t.Fatalf("expected readonly_blocked audit events, got %d", blocked)
	}
}

func TestConfirmRequiresExplicitAckAndVersionAck(t *testing.T) {
	svc, _ := newTestService(t)
	pkg := demoPackage(t, svc)
	receiver := domain.Principal{Role: domain.RoleReceiver, ID: "recv-1"}

	_, _, err := svc.ConfirmPackage(receiver, pkg.ID, handover.ConfirmRequest{ReceiverID: "recv-1"})
	if !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("confirm without acknowledge err=%v, want ErrInvalidArgument", err)
	}

	_, report, err := svc.ConfirmPackage(receiver, pkg.ID, handover.ConfirmRequest{
		ReceiverID:  "recv-1",
		Acknowledge: true,
	})
	var gate *handover.VersionGateError
	if !errors.As(err, &gate) || !errors.Is(err, domain.ErrVersionReconfirmRequired) {
		t.Fatalf("confirm without version ack err=%v, want VersionGateError", err)
	}
	if report == nil || report.ChangedCount != 5 {
		t.Fatalf("gate error must carry diff report with 5 changes")
	}

	conf, _, err := svc.ConfirmPackage(receiver, pkg.ID, handover.ConfirmRequest{
		ReceiverID:        "recv-1",
		Acknowledge:       true,
		AckVersionChanges: true,
		Note:              "已核对版本差异",
	})
	if err != nil {
		t.Fatalf("confirm with ack: %v", err)
	}
	if !conf.AckVersionChanges || conf.VersionFingerprint == "" {
		t.Fatalf("confirmation not recorded properly: %+v", conf)
	}

	updated, _ := svc.GetPackage(pkg.ID)
	if updated.Status != domain.PackageConfirmed {
		t.Fatalf("package status = %s, want confirmed", updated.Status)
	}
}

func TestRestoreOnlyAllowedDataIntoNewSession(t *testing.T) {
	svc, _ := newTestService(t)
	pkg := demoPackage(t, svc)
	receiver := domain.Principal{Role: domain.RoleReceiver, ID: "recv-ok"}

	if _, _, err := svc.ConfirmPackage(receiver, pkg.ID, handover.ConfirmRequest{
		ReceiverID: "recv-ok", Acknowledge: true, AckVersionChanges: true,
	}); err != nil {
		t.Fatalf("confirm: %v", err)
	}
	report, err := svc.RestorePackage(receiver, pkg.ID, handover.RestoreRequest{ReceiverID: "recv-ok"})
	if err != nil {
		t.Fatalf("restore: %v", err)
	}
	if report.AllowedCount != 19 || report.DeniedCount != 4 || report.TotalItems != 23 {
		t.Fatalf("restore counts = %+v", report)
	}
	if report.ReceiverSessionID == "" {
		t.Fatal("restore must create a receiver session")
	}

	restoredSession, err := svc.GetSession(report.ReceiverSessionID)
	if err != nil {
		t.Fatalf("get receiver session: %v", err)
	}
	if restoredSession.Status != domain.SessionActive || restoredSession.ReceiverOf != pkg.ID {
		t.Fatalf("receiver session wrong: %+v", restoredSession)
	}

	counts := svc.CollectionCounts()
	if counts["goals"] != 3+3 { // 3 source + 3 restored goals
		t.Fatalf("goals count = %d, want 6", counts["goals"])
	}
	if counts["memories"] != 6+4 { // 4 allowed memories restored
		t.Fatalf("memories count = %d, want 10", counts["memories"])
	}
	if counts["checkpoints"] != 4+4 {
		t.Fatalf("checkpoints count = %d, want 8", counts["checkpoints"])
	}
	if counts["contexts"] != 5+4 { // 4 allowed contexts
		t.Fatalf("contexts count = %d, want 9", counts["contexts"])
	}
	if counts["permissions"] != 5+4 { // 4 manifest entries, credential excluded
		t.Fatalf("permissions count = %d, want 9", counts["permissions"])
	}

	// Restored permission records are non-authoritative manifests.
	var perms []domain.PermissionEntry
	if err := svc.Store().Load(store.ColPermissions, &perms); err != nil {
		t.Fatalf("load permissions: %v", err)
	}
	manifestCount, credentialLeak := 0, 0
	for _, p := range perms {
		if p.SessionID == report.ReceiverSessionID {
			if !p.ManifestOnly {
				t.Fatalf("restored permission %s must be manifest-only", p.ID)
			}
			manifestCount++
			if p.ContainsCredential || p.CredentialRef != "" {
				credentialLeak++
			}
		}
	}
	if manifestCount != 4 || credentialLeak != 0 {
		t.Fatalf("restored manifests=%d credential leaks=%d, want 4/0", manifestCount, credentialLeak)
	}

	_, err = svc.RestorePackage(receiver, pkg.ID, handover.RestoreRequest{ReceiverID: "recv-ok"})
	if !errors.Is(err, domain.ErrPackageRestored) {
		t.Fatalf("second restore err=%v, want ErrPackageRestored", err)
	}
}

func TestVersionDriftAfterConfirmationBlocksRestore(t *testing.T) {
	svc, provider := newTestService(t)
	pkg := demoPackage(t, svc)
	receiver := domain.Principal{Role: domain.RoleReceiver, ID: "recv-drift"}

	if _, _, err := svc.ConfirmPackage(receiver, pkg.ID, handover.ConfirmRequest{
		ReceiverID: "recv-drift", Acknowledge: true, AckVersionChanges: true,
	}); err != nil {
		t.Fatalf("confirm: %v", err)
	}

	drifted := mockenv.ReceiverProfile()
	drifted.Model.Version = "2.0.0"
	provider.SetReceiver(drifted)

	_, err := svc.RestorePackage(receiver, pkg.ID, handover.RestoreRequest{ReceiverID: "recv-drift"})
	var gate *handover.VersionGateError
	if !errors.As(err, &gate) || !errors.Is(err, domain.ErrVersionDrift) {
		t.Fatalf("restore after drift err=%v, want ErrVersionDrift gate", err)
	}

	if _, _, err := svc.ConfirmPackage(receiver, pkg.ID, handover.ConfirmRequest{
		ReceiverID: "recv-drift", Acknowledge: true, AckVersionChanges: true, Note: "重新核对 2.0.0",
	}); err != nil {
		t.Fatalf("re-confirm after drift: %v", err)
	}
	if _, err := svc.RestorePackage(receiver, pkg.ID, handover.RestoreRequest{ReceiverID: "recv-drift"}); err != nil {
		t.Fatalf("restore after re-confirm: %v", err)
	}
}

func TestReceiverGrantsNarrowRestoreAllowlist(t *testing.T) {
	svc, provider := newTestService(t)
	provider.SetReceiverGrants(nil)
	pkg := demoPackage(t, svc)
	receiver := domain.Principal{Role: domain.RoleReceiver, ID: "recv-narrow"}

	if _, _, err := svc.ConfirmPackage(receiver, pkg.ID, handover.ConfirmRequest{
		ReceiverID: "recv-narrow", Acknowledge: true, AckVersionChanges: true,
	}); err != nil {
		t.Fatalf("confirm: %v", err)
	}
	report, err := svc.RestorePackage(receiver, pkg.ID, handover.RestoreRequest{ReceiverID: "recv-narrow"})
	if err != nil {
		t.Fatalf("restore: %v", err)
	}
	// Only the three open goals and the two open context items (runbook/debug)
	// survive an empty grant set; every scope/credential item is denied.
	if report.AllowedCount != 5 || report.DeniedCount != 18 {
		t.Fatalf("narrow grants counts allowed=%d denied=%d, want 5/18", report.AllowedCount, report.DeniedCount)
	}
}

func TestFreshSessionPackageLifecycle(t *testing.T) {
	svc, _ := newTestService(t)
	actor := domain.Principal{Role: domain.RoleSource, ID: "src-fresh"}
	session, err := svc.CreateSession(actor, "全新任务会话")
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	if _, err := svc.AddGoal(actor, session.ID, domain.Goal{Title: "新目标", Description: "d"}); err != nil {
		t.Fatalf("AddGoal: %v", err)
	}
	pkg, err := svc.CreatePackage(actor, session.ID, handover.CreatePackageRequest{Title: "新交接包"})
	if err != nil {
		t.Fatalf("CreatePackage: %v", err)
	}
	if pkg.Status != domain.PackageDraft {
		t.Fatalf("draft status=%s", pkg.Status)
	}
	if _, _, err := svc.SealPackage(actor, pkg.ID); err != nil {
		t.Fatalf("SealPackage: %v", err)
	}
	if _, _, err := svc.ConfirmPackage(domain.Principal{Role: domain.RoleReceiver, ID: "r"}, pkg.ID,
		handover.ConfirmRequest{Acknowledge: true}); err == nil {
		t.Fatal("confirm without version ack should fail because mock reports drift")
	}
}

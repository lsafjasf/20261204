package handover

import (
	"fmt"
	"strings"

	"handover/internal/domain"
	"handover/internal/store"
)

// ConfirmRequest is the receiver's explicit re-confirmation payload.
type ConfirmRequest struct {
	ReceiverID        string `json:"receiverId"`
	Acknowledge       bool   `json:"acknowledge"`
	AckVersionChanges bool   `json:"acknowledgeVersionChanges"`
	Note              string `json:"note"`
}

// RestoreRequest starts the gated restore into a new receiver session.
type RestoreRequest struct {
	ReceiverID string `json:"receiverId"`
}

// VersionGateError carries the fresh diff report so the HTTP layer can render
// the version-difference prompt together with the 409 response.
type VersionGateError struct {
	Err    error
	Report *domain.DiffReport
}

func (e *VersionGateError) Error() string { return e.Err.Error() }
func (e *VersionGateError) Unwrap() error { return e.Err }

// ConfirmPackage records the receiver's explicit re-confirmation. When the
// local mock reports any model/tool version change, the caller must set
// acknowledgeVersionChanges=true; otherwise the call fails with
// ErrVersionReconfirmRequired and the diff report.
func (s *Service) ConfirmPackage(actor domain.Principal, packageID string, req ConfirmRequest) (*domain.Confirmation, *domain.DiffReport, error) {
	if !req.Acknowledge {
		return nil, nil, fmt.Errorf("%w: receiver must set acknowledge=true to re-confirm the handover", domain.ErrInvalidArgument)
	}
	receiverID := strings.TrimSpace(req.ReceiverID)
	if receiverID == "" {
		receiverID = actor.ID
	}

	s.store.Lock()
	defer s.store.Unlock()

	pkg, err := s.findPackageLocked(packageID)
	if err != nil {
		return nil, nil, err
	}
	switch pkg.Status {
	case domain.PackageDraft:
		return nil, nil, fmt.Errorf("%w: package %s is still a draft", domain.ErrPackageNotSealed, packageID)
	case domain.PackageRestored:
		return nil, nil, fmt.Errorf("%w: package %s", domain.ErrPackageRestored, packageID)
	}

	report := s.mock.Diff(pkg.VersionBaseline)
	if report.Changed && !req.AckVersionChanges {
		s.appendAuditLocked("confirm_blocked_version", "接收方未确认版本差异，确认被拦截", &actor, pkg.ID, pkg.SessionID,
			map[string]any{"changedCount": report.ChangedCount})
		_ = s.persistLocked()
		return nil, &report, &VersionGateError{Err: domain.ErrVersionReconfirmRequired, Report: &report}
	}

	now := s.now()
	confirmation := domain.Confirmation{
		ID:                     domain.NewID("conf"),
		PackageID:              pkg.ID,
		ReceiverID:             receiverID,
		Actor:                  actor,
		Acknowledge:            true,
		AckVersionChanges:      req.AckVersionChanges || !report.Changed,
		VersionFingerprint:     report.Fingerprint,
		ChangedCoordinateCount: report.ChangedCount,
		Note:                   strings.TrimSpace(req.Note),
		ConfirmedAt:            now,
	}
	s.confirmations = append(s.confirmations, confirmation)
	pkg.Status = domain.PackageConfirmed
	pkg.ConfirmationID = confirmation.ID

	s.appendAuditLocked("confirm", "接收方已重新确认交接", &actor, pkg.ID, pkg.SessionID, map[string]any{
		"receiverId":             receiverID,
		"ackVersionChanges":      confirmation.AckVersionChanges,
		"changedCoordinateCount": report.ChangedCount,
		"versionFingerprint":     report.Fingerprint,
	})
	if err := s.persistLocked(); err != nil {
		return nil, nil, err
	}
	return &confirmation, &report, nil
}

// RestorePackage re-checks the version fingerprint against the latest
// confirmation, re-evaluates the allowlist with the receiver's mock grants,
// and materializes only allowed records into a new receiver session.
func (s *Service) RestorePackage(actor domain.Principal, packageID string, req RestoreRequest) (*domain.RestoreReport, error) {
	receiverID := strings.TrimSpace(req.ReceiverID)
	if receiverID == "" {
		receiverID = actor.ID
	}

	s.store.Lock()
	defer s.store.Unlock()

	pkg, err := s.findPackageLocked(packageID)
	if err != nil {
		return nil, err
	}
	switch pkg.Status {
	case domain.PackageDraft:
		return nil, fmt.Errorf("%w: package %s", domain.ErrPackageNotSealed, packageID)
	case domain.PackageSealed:
		return nil, fmt.Errorf("%w: package %s", domain.ErrConfirmationRequired, packageID)
	case domain.PackageRestored:
		return nil, fmt.Errorf("%w: package %s", domain.ErrPackageRestored, packageID)
	}

	var confirmation *domain.Confirmation
	for i := range s.confirmations {
		c := &s.confirmations[i]
		if c.PackageID == pkg.ID {
			confirmation = c
		}
	}
	if confirmation == nil {
		return nil, fmt.Errorf("%w: package %s has no confirmation record", domain.ErrConfirmationRequired, packageID)
	}

	report := s.mock.Diff(pkg.VersionBaseline)
	if report.Fingerprint != confirmation.VersionFingerprint {
		s.appendAuditLocked("restore_blocked_drift", "确认后版本环境再次变化，恢复被拦截", &actor, pkg.ID, pkg.SessionID,
			map[string]any{"confirmedFingerprint": confirmation.VersionFingerprint, "currentFingerprint": report.Fingerprint})
		_ = s.persistLocked()
		return nil, &VersionGateError{Err: domain.ErrVersionDrift, Report: &report}
	}

	grants := s.mock.Grants()
	now := s.now()
	decisions := buildRestoreDecisions(pkg, grants, now)

	receiver := domain.Session{
		ID:             domain.NewID("sess-recv"),
		Title:          "接收会话 · " + pkg.Title,
		UID:            s.uid,
		Status:         domain.SessionActive,
		Model:          report.Target.Model.Name + "@" + report.Target.Model.Version,
		HarnessVersion: coordinateVersion(report.Target.Tools, "codex-cli"),
		CreatedAt:      now,
		UpdatedAt:      now,
		ReceiverOf:     pkg.ID,
	}
	s.sessions = append(s.sessions, receiver)

	refs := []domain.RestoredRef{}
	deniedIDs := []string{}
	allowed := map[string]domain.RestoreDecision{}
	for _, d := range decisions {
		if d.Allowed {
			allowed[d.ItemKind+":"+d.ItemID] = d
		} else {
			deniedIDs = append(deniedIDs, d.ItemID)
		}
	}

	goalCount := s.copyGoalsLocked(pkg, allowed, receiver.ID, now)
	ctxCount := s.copyContextLocked(pkg, allowed, receiver.ID, now)
	memCount := s.copyMemoriesLocked(pkg, allowed, receiver.ID, now)
	cpCount := s.copyCheckpointsLocked(pkg, allowed, receiver.ID, now)
	permCount := s.copyPermissionsLocked(pkg, allowed, receiver.ID, now)

	refs = append(refs,
		domain.RestoredRef{Collection: store.ColGoals, File: "goals.json", Count: goalCount},
		domain.RestoredRef{Collection: store.ColContext, File: "contexts.json", Count: ctxCount},
		domain.RestoredRef{Collection: store.ColMemories, File: "memories.json", Count: memCount},
		domain.RestoredRef{Collection: store.ColCheckpoints, File: "checkpoints.json", Count: cpCount},
		domain.RestoredRef{Collection: store.ColPermissions, File: "permissions.json", Count: permCount},
	)

	allowedCount := len(decisions) - len(deniedIDs)
	restore := domain.RestoreReport{
		ID:                  domain.NewID("rest"),
		PackageID:           pkg.ID,
		ReceiverSessionID:   receiver.ID,
		ReceiverID:          receiverID,
		ConfirmedAt:         confirmation.ConfirmedAt,
		RestoredAt:          now,
		VersionFingerprint:  report.Fingerprint,
		TotalItems:          len(decisions),
		AllowedCount:        allowedCount,
		DeniedCount:         len(deniedIDs),
		Decisions:           decisions,
		RestoredCollections: refs,
		DeniedItemIDs:       deniedIDs,
		Message: fmt.Sprintf("已向新会话 %s 恢复 %d/%d 项允许数据；%d 项因授权/策略被隔离，未进入新会话。",
			receiver.ID, allowedCount, len(decisions), len(deniedIDs)),
	}
	s.restores = append(s.restores, restore)
	pkg.Status = domain.PackageRestored
	pkg.RestoredAt = &now
	pkg.RestoreID = restore.ID

	s.appendAuditLocked("restore", "接收方恢复完成（仅允许数据）", &actor, pkg.ID, pkg.SessionID, map[string]any{
		"receiverSessionId": receiver.ID,
		"receiverId":        receiverID,
		"allowed":           allowedCount,
		"denied":            len(deniedIDs),
		"restoredFiles":     refs,
	})
	if err := s.persistLocked(); err != nil {
		return nil, err
	}
	return &restore, nil
}

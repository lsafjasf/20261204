package handover

import (
	"fmt"
	"strings"
	"time"

	"handover/internal/domain"
	"handover/internal/mockenv"
)

// CreatePackageRequest assembles a draft package from one source session.
type CreatePackageRequest struct {
	Title string `json:"title"`
	Note  string `json:"note"`
}

// CreatePackage bundles the session's goal, context, memories, checkpoints and
// permission snapshot into a draft package and evaluates the restore
// allowlist against the local-mock receiver grants. The source stays writable
// until the package is sealed.
func (s *Service) CreatePackage(actor domain.Principal, sessionID string, req CreatePackageRequest) (*domain.HandoverPackage, error) {
	title := strings.TrimSpace(req.Title)
	if title == "" {
		title = "跨会话交接包 " + sessionID
	}
	s.store.Lock()
	defer s.store.Unlock()

	session, err := s.findSessionLocked(sessionID)
	if err != nil {
		return nil, err
	}
	if session.Status == domain.SessionReadOnly {
		s.appendAuditLocked("readonly_blocked", "只读会话拒绝创建新交接包", &actor, session.ReadOnlyPackage, sessionID, map[string]any{"mutation": "create_package"})
		_ = s.persistLocked()
		return nil, fmt.Errorf("%w: session %s is sealed by %s", domain.ErrSessionReadOnly, sessionID, session.ReadOnlyPackage)
	}
	pkg, err := s.assemblePackageLocked(session, title, strings.TrimSpace(req.Note), s.now())
	if err != nil {
		return nil, err
	}
	s.appendAuditLocked("package.created", "组装交接包草稿 "+pkg.ID, &actor, pkg.ID, sessionID,
		map[string]any{"title": title, "items": len(pkg.Decisions)})
	if err := s.persistLocked(); err != nil {
		return nil, err
	}
	return pkg, nil
}

// assemblePackageLocked builds the package aggregate; caller holds the lock.
func (s *Service) assemblePackageLocked(session *domain.Session, title, note string, now time.Time) (*domain.HandoverPackage, error) {
	grants := s.mock.Grants()

	bundle := domain.HandoverBundle{
		Goals:       []domain.Goal{},
		Context:     []domain.ContextItem{},
		Memories:    []domain.Memory{},
		Checkpoints: []domain.Checkpoint{},
	}
	for _, g := range s.goals {
		if g.SessionID == session.ID {
			bundle.Goals = append(bundle.Goals, g)
		}
	}
	for _, c := range s.contexts {
		if c.SessionID == session.ID {
			bundle.Context = append(bundle.Context, c)
		}
	}
	for _, m := range s.memories {
		if m.SessionID == session.ID {
			bundle.Memories = append(bundle.Memories, m)
		}
	}
	for _, cp := range s.checkpoints {
		if cp.SessionID == session.ID {
			bundle.Checkpoints = append(bundle.Checkpoints, cp)
		}
	}
	var entries []domain.PermissionEntry
	for _, p := range s.permissions {
		if p.SessionID == session.ID {
			entries = append(entries, p)
		}
	}
	bundle.PermissionSnapshot = domain.PermissionSnapshot{
		TakenAt:      now,
		SourceID:     session.ID,
		Entries:      entries,
		Fingerprint:  domain.ContentHash(entries),
		MockProvider: mockenv.MockSource,
	}

	decisions := make([]domain.RestoreDecision, 0, len(bundle.Goals)+len(bundle.Context)+len(bundle.Memories)+len(bundle.Checkpoints)+len(entries))
	for _, g := range bundle.Goals {
		decisions = append(decisions, evaluateDecision("goal", g.ID, g.Title, g.Policy, grants, false, now))
	}
	for _, c := range bundle.Context {
		decisions = append(decisions, evaluateDecision("context", c.ID, c.Key, c.Policy, grants, false, now))
	}
	for _, m := range bundle.Memories {
		decisions = append(decisions, evaluateDecision("memory", m.ID, string(m.Scope)+"/"+m.Key, m.Policy, grants, false, now))
	}
	for _, cp := range bundle.Checkpoints {
		decisions = append(decisions, evaluateDecision("checkpoint", cp.ID, cp.Title, cp.Policy, grants, false, now))
	}
	for _, p := range entries {
		decisions = append(decisions, evaluatePermissionEntry(p, grants, now))
	}

	seq := 1
	for _, p := range s.packages {
		if p.SessionID == session.ID && p.Seq >= seq {
			seq = p.Seq + 1
		}
	}
	pkg := domain.HandoverPackage{
		ID:              domain.NewID("pkg"),
		SessionID:       session.ID,
		Seq:             seq,
		Title:           title,
		Status:          domain.PackageDraft,
		CreatedAt:       now,
		Bundle:          bundle,
		Decisions:       decisions,
		VersionBaseline: s.mock.Source(),
		Note:            note,
	}
	s.packages = append(s.packages, pkg)
	return &pkg, nil
}

// SealPackage freezes a draft package, computes its content hash and flips the
// source session into read-only state.
func (s *Service) SealPackage(actor domain.Principal, packageID string) (*domain.HandoverPackage, *domain.DiffReport, error) {
	s.store.Lock()
	defer s.store.Unlock()

	pkg, err := s.findPackageLocked(packageID)
	if err != nil {
		return nil, nil, err
	}
	if pkg.Status != domain.PackageDraft {
		return nil, nil, fmt.Errorf("%w: package %s is %s", domain.ErrInvalidArgument, packageID, pkg.Status)
	}
	session, err := s.findSessionLocked(pkg.SessionID)
	if err != nil {
		return nil, nil, err
	}

	now := s.now()
	report := s.mock.Diff(pkg.VersionBaseline)
	pkg.Status = domain.PackageSealed
	pkg.SealedAt = &now
	pkg.SealedBy = &actor
	pkg.VersionFingerprint = report.Fingerprint
	pkg.ContentHash = domain.ContentHash(map[string]any{
		"bundle":    pkg.Bundle,
		"decisions": pkg.Decisions,
		"baseline":  pkg.VersionBaseline,
	})

	session.Status = domain.SessionReadOnly
	session.ReadOnlyAt = &now
	session.ReadOnlyPackage = pkg.ID
	session.ReadOnlyReason = "交接包已封存并交付接收方，旧会话进入只读状态"
	session.UpdatedAt = now

	s.appendAuditLocked("package.sealed", "交接包已封存，旧会话只读", &actor, pkg.ID, session.ID, map[string]any{
		"contentHash":        pkg.ContentHash,
		"itemCount":          len(pkg.Decisions),
		"versionChanged":     report.ChangedCount,
		"versionFingerprint": report.Fingerprint,
	})
	s.appendAuditLocked("session.readonly", "源会话进入只读状态", &actor, pkg.ID, session.ID, map[string]any{
		"reason": session.ReadOnlyReason,
	})
	if err := s.persistLocked(); err != nil {
		return nil, nil, err
	}
	return pkg, &report, nil
}

// VersionReport computes the fresh model/tool diff against the package
// baseline using the local mock provider.
func (s *Service) VersionReport(packageID string) (*domain.DiffReport, error) {
	s.store.RLock()
	pkg, err := s.findPackageLocked(packageID)
	s.store.RUnlock()
	if err != nil {
		return nil, err
	}
	report := s.mock.Diff(pkg.VersionBaseline)
	return &report, nil
}

// LatestConfirmation returns the most recent confirmation for a package.
func (s *Service) LatestConfirmation(packageID string) *domain.Confirmation {
	s.store.RLock()
	defer s.store.RUnlock()
	var latest *domain.Confirmation
	for i := range s.confirmations {
		c := &s.confirmations[i]
		if c.PackageID == packageID && (latest == nil || c.ConfirmedAt.After(latest.ConfirmedAt)) {
			latest = c
		}
	}
	return latest
}

// LatestRestore returns the restore report for a package, if any.
func (s *Service) LatestRestore(packageID string) *domain.RestoreReport {
	s.store.RLock()
	defer s.store.RUnlock()
	for i := range s.restores {
		if s.restores[i].PackageID == packageID {
			return &s.restores[i]
		}
	}
	return nil
}

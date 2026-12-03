package handover

import (
	"time"

	"handover/internal/domain"
)

// buildRestoreDecisions re-evaluates every bundled item against the receiver's
// current mock grants. The sealed package decisions remain as the assembly
// preview; the restore report carries these final verdicts.
func buildRestoreDecisions(pkg *domain.HandoverPackage, grants []string, now time.Time) []domain.RestoreDecision {
	b := pkg.Bundle
	decisions := make([]domain.RestoreDecision, 0, len(pkg.Decisions))
	for _, g := range b.Goals {
		decisions = append(decisions, evaluateDecision("goal", g.ID, g.Title, g.Policy, grants, false, now))
	}
	for _, c := range b.Context {
		decisions = append(decisions, evaluateDecision("context", c.ID, c.Key, c.Policy, grants, false, now))
	}
	for _, m := range b.Memories {
		decisions = append(decisions, evaluateDecision("memory", m.ID, string(m.Scope)+"/"+m.Key, m.Policy, grants, false, now))
	}
	for _, cp := range b.Checkpoints {
		decisions = append(decisions, evaluateDecision("checkpoint", cp.ID, cp.Title, cp.Policy, grants, false, now))
	}
	for _, p := range b.PermissionSnapshot.Entries {
		decisions = append(decisions, evaluatePermissionEntry(p, grants, now))
	}
	return decisions
}

func (s *Service) copyGoalsLocked(pkg *domain.HandoverPackage, allowed map[string]domain.RestoreDecision, receiverID string, now time.Time) int {
	count := 0
	for _, g := range pkg.Bundle.Goals {
		if _, ok := allowed["goal:"+g.ID]; !ok {
			continue
		}
		cp := g
		cp.ID = domain.NewID("goal")
		cp.SessionID = receiverID
		cp.OriginID = g.ID
		cp.RestoredPkg = pkg.ID
		cp.CreatedAt = now
		cp.UpdatedAt = now
		s.goals = append(s.goals, cp)
		count++
	}
	return count
}

func (s *Service) copyContextLocked(pkg *domain.HandoverPackage, allowed map[string]domain.RestoreDecision, receiverID string, now time.Time) int {
	count := 0
	for _, c := range pkg.Bundle.Context {
		if _, ok := allowed["context:"+c.ID]; !ok {
			continue
		}
		cp := c
		cp.ID = domain.NewID("ctx")
		cp.SessionID = receiverID
		cp.OriginID = c.ID
		cp.CreatedAt = now
		cp.UpdatedAt = now
		s.contexts = append(s.contexts, cp)
		count++
	}
	return count
}

func (s *Service) copyMemoriesLocked(pkg *domain.HandoverPackage, allowed map[string]domain.RestoreDecision, receiverID string, now time.Time) int {
	count := 0
	for _, m := range pkg.Bundle.Memories {
		if _, ok := allowed["memory:"+m.ID]; !ok {
			continue
		}
		cp := m
		cp.ID = domain.NewID("mem")
		cp.SessionID = receiverID
		cp.OriginID = m.ID
		cp.CreatedAt = now
		cp.UpdatedAt = now
		s.memories = append(s.memories, cp)
		count++
	}
	return count
}

func (s *Service) copyCheckpointsLocked(pkg *domain.HandoverPackage, allowed map[string]domain.RestoreDecision, receiverID string, now time.Time) int {
	count := 0
	for i, cp := range pkg.Bundle.Checkpoints {
		if _, ok := allowed["checkpoint:"+cp.ID]; !ok {
			continue
		}
		restored := cp
		restored.ID = domain.NewID("cp")
		restored.SessionID = receiverID
		restored.OriginID = cp.ID
		restored.Seq = i + 1
		restored.CreatedAt = now
		s.checkpoints = append(s.checkpoints, restored)
		count++
	}
	return count
}

// copyPermissionsLocked restores allowed snapshot entries as non-authoritative
// manifest records. It never creates live grants for the receiver.
func (s *Service) copyPermissionsLocked(pkg *domain.HandoverPackage, allowed map[string]domain.RestoreDecision, receiverID string, now time.Time) int {
	count := 0
	for _, p := range pkg.Bundle.PermissionSnapshot.Entries {
		if _, ok := allowed["permission:"+p.ID]; !ok {
			continue
		}
		manifest := p
		manifest.ID = domain.NewID("perm")
		manifest.SessionID = receiverID
		manifest.OriginID = p.ID
		manifest.ManifestOnly = true
		manifest.CreatedAt = now
		s.permissions = append(s.permissions, manifest)
		count++
	}
	return count
}

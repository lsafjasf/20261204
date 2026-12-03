package control

import (
	"strings"
	"time"

	"takeover/internal/domain"
)

// HandoverQuery filters the searchable handover audit log. Empty fields
// are ignored. Text matches against session id, actor id/role, reason and
// kind. Every record carries its takeover/return timestamp.
type HandoverQuery struct {
	SessionID string
	Kind      domain.HandoverKind
	ActorID   string
	Text      string
	From      time.Time
	To        time.Time
	Limit     int
}

// SearchHandovers returns handover records matching the query, newest
// first, and always including the takeover timestamp of each record.
func (s *Service) SearchHandovers(actor domain.Principal, q HandoverQuery) ([]domain.HandoverRecord, error) {
	if err := require(s.perms, actor, PermHandoverSearch); err != nil {
		return nil, err
	}
	s.store.RLock()
	defer s.store.RUnlock()

	text := strings.ToLower(strings.TrimSpace(q.Text))
	var matches []domain.HandoverRecord
	for i := len(s.handovers) - 1; i >= 0; i-- {
		rec := s.handovers[i]
		if q.SessionID != "" && rec.SessionID != q.SessionID {
			continue
		}
		if q.Kind != "" && rec.Kind != q.Kind {
			continue
		}
		if q.ActorID != "" && rec.Actor.ID != q.ActorID {
			continue
		}
		if !q.From.IsZero() && rec.At.Before(q.From) {
			continue
		}
		if !q.To.IsZero() && rec.At.After(q.To) {
			continue
		}
		if text != "" && !handoverMatchesText(rec, text) {
			continue
		}
		matches = append(matches, rec)
		if q.Limit > 0 && len(matches) >= q.Limit {
			break
		}
	}
	return matches, nil
}

func handoverMatchesText(rec domain.HandoverRecord, text string) bool {
	hay := strings.Join([]string{
		rec.SessionID,
		string(rec.Kind),
		rec.Actor.ID,
		rec.Actor.Role,
		rec.Reason,
	}, " ")
	return strings.Contains(strings.ToLower(hay), text)
}

// ListSessions returns every session, newest first.
func (s *Service) ListSessions() ([]domain.Session, error) {
	s.store.RLock()
	defer s.store.RUnlock()
	out := make([]domain.Session, 0, len(s.sessions))
	for i := len(s.sessions) - 1; i >= 0; i-- {
		out = append(out, s.sessions[i])
	}
	return out, nil
}

// Actions returns the persisted action collection (JSON-backed).
func (s *Service) Actions() []domain.Action {
	s.store.RLock()
	defer s.store.RUnlock()
	out := make([]domain.Action, len(s.actions))
	copy(out, s.actions)
	return out
}

// Failures returns the persisted failure-reason collection.
func (s *Service) Failures() []domain.Failure {
	s.store.RLock()
	defer s.store.RUnlock()
	out := make([]domain.Failure, len(s.failures))
	copy(out, s.failures)
	return out
}

// Approvals returns the persisted approval-step collection.
func (s *Service) Approvals() []domain.ApprovalStep {
	s.store.RLock()
	defer s.store.RUnlock()
	out := make([]domain.ApprovalStep, len(s.approvals))
	copy(out, s.approvals)
	return out
}

package handover

import (
	"fmt"
	"strings"

	"handover/internal/domain"
)

// CreateSession opens a new active source session.
func (s *Service) CreateSession(actor domain.Principal, title string) (*domain.Session, error) {
	title = strings.TrimSpace(title)
	if title == "" {
		return nil, fmt.Errorf("%w: session title is required", domain.ErrInvalidArgument)
	}
	s.store.Lock()
	defer s.store.Unlock()

	now := s.now()
	profile := s.mock.Source()
	session := domain.Session{
		ID:             domain.NewID("sess"),
		Title:          title,
		UID:            s.uid,
		Status:         domain.SessionActive,
		Model:          profile.Model.Name + "@" + profile.Model.Version,
		HarnessVersion: coordinateVersion(profile.Tools, "codex-cli"),
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	s.sessions = append(s.sessions, session)
	s.appendAuditLocked("session.created", "创建源会话 "+session.ID, &actor, "", session.ID, map[string]any{"title": title})
	if err := s.persistLocked(); err != nil {
		return nil, err
	}
	return &session, nil
}

func coordinateVersion(coords []domain.VersionCoordinate, name string) string {
	for _, c := range coords {
		if c.Name == name {
			return c.Version
		}
	}
	return ""
}

// ensureWritableLocked rejects mutations against a sealed/read-only session.
func (s *Service) ensureWritableLocked(session *domain.Session) error {
	if session.Status == domain.SessionReadOnly {
		return fmt.Errorf("%w: session %s was sealed by package %s at %s",
			domain.ErrSessionReadOnly, session.ID, session.ReadOnlyPackage,
			sessionReadOnlyAt(session))
	}
	return nil
}

func sessionReadOnlyAt(s *domain.Session) string {
	if s.ReadOnlyAt != nil {
		return s.ReadOnlyAt.Format("2006-01-02 15:04:05 UTC")
	}
	return "unknown"
}

// BlockReadOnlyAttempt records a rejected mutation so the diagnostic trail
// shows every attempted write after handover. It returns the sentinel error.
func (s *Service) BlockReadOnlyAttempt(actor domain.Principal, sessionID, kind string) error {
	s.store.Lock()
	defer s.store.Unlock()
	session, err := s.findSessionLocked(sessionID)
	if err != nil {
		return err
	}
	s.appendAuditLocked("readonly_blocked", fmt.Sprintf("只读会话拒绝 %s 写入", kind), &actor, session.ReadOnlyPackage, sessionID,
		map[string]any{"mutation": kind})
	_ = s.persistLocked()
	return fmt.Errorf("%w: session %s is read-only (package %s)", domain.ErrSessionReadOnly, sessionID, session.ReadOnlyPackage)
}

// AddGoal appends a goal to an active source session.
func (s *Service) AddGoal(actor domain.Principal, sessionID string, goal domain.Goal) (*domain.Goal, error) {
	if strings.TrimSpace(goal.Title) == "" {
		return nil, fmt.Errorf("%w: goal.title is required", domain.ErrInvalidArgument)
	}
	s.store.Lock()
	defer s.store.Unlock()
	session, err := s.findSessionLocked(sessionID)
	if err != nil {
		return nil, err
	}
	if err := s.ensureWritableLocked(session); err != nil {
		s.appendAuditLocked("readonly_blocked", "只读会话拒绝新增目标", &actor, session.ReadOnlyPackage, sessionID, map[string]any{"mutation": "add_goal"})
		_ = s.persistLocked()
		return nil, err
	}
	now := s.now()
	if goal.ID == "" {
		goal.ID = domain.NewID("goal")
	}
	goal.SessionID = sessionID
	if goal.Status == "" {
		goal.Status = "open"
	}
	if goal.Policy.Mode == "" {
		goal.Policy.Mode = "allow"
	}
	goal.CreatedAt = now
	goal.UpdatedAt = now
	s.goals = append(s.goals, goal)
	session.UpdatedAt = now
	if err := s.persistLocked(); err != nil {
		return nil, err
	}
	return &goal, nil
}

// AddContext appends a context item.
func (s *Service) AddContext(actor domain.Principal, sessionID string, item domain.ContextItem) (*domain.ContextItem, error) {
	if strings.TrimSpace(item.Key) == "" || strings.TrimSpace(item.Summary) == "" {
		return nil, fmt.Errorf("%w: context.key and context.summary are required", domain.ErrInvalidArgument)
	}
	s.store.Lock()
	defer s.store.Unlock()
	session, err := s.findSessionLocked(sessionID)
	if err != nil {
		return nil, err
	}
	if err := s.ensureWritableLocked(session); err != nil {
		s.appendAuditLocked("readonly_blocked", "只读会话拒绝新增上下文", &actor, session.ReadOnlyPackage, sessionID, map[string]any{"mutation": "add_context"})
		_ = s.persistLocked()
		return nil, err
	}
	now := s.now()
	if item.ID == "" {
		item.ID = domain.NewID("ctx")
	}
	item.SessionID = sessionID
	if item.Policy.Mode == "" {
		item.Policy.Mode = "allow"
	}
	item.CreatedAt = now
	item.UpdatedAt = now
	s.contexts = append(s.contexts, item)
	session.UpdatedAt = now
	if err := s.persistLocked(); err != nil {
		return nil, err
	}
	return &item, nil
}

// AddMemory appends a memory record.
func (s *Service) AddMemory(actor domain.Principal, sessionID string, mem domain.Memory) (*domain.Memory, error) {
	if strings.TrimSpace(mem.Key) == "" || strings.TrimSpace(mem.Value) == "" {
		return nil, fmt.Errorf("%w: memory.key and memory.value are required", domain.ErrInvalidArgument)
	}
	switch mem.Scope {
	case domain.MemoryPreference, domain.MemoryTaskFact, domain.MemoryTempContext:
	default:
		return nil, fmt.Errorf("%w: memory.scope must be preference, task_fact or temp_context", domain.ErrInvalidArgument)
	}
	s.store.Lock()
	defer s.store.Unlock()
	session, err := s.findSessionLocked(sessionID)
	if err != nil {
		return nil, err
	}
	if err := s.ensureWritableLocked(session); err != nil {
		s.appendAuditLocked("readonly_blocked", "只读会话拒绝新增记忆", &actor, session.ReadOnlyPackage, sessionID, map[string]any{"mutation": "add_memory"})
		_ = s.persistLocked()
		return nil, err
	}
	now := s.now()
	if mem.ID == "" {
		mem.ID = domain.NewID("mem")
	}
	mem.SessionID = sessionID
	if mem.Policy.Mode == "" {
		mem.Policy.Mode = "allow"
	}
	mem.CreatedAt = now
	mem.UpdatedAt = now
	s.memories = append(s.memories, mem)
	session.UpdatedAt = now
	if err := s.persistLocked(); err != nil {
		return nil, err
	}
	return &mem, nil
}

// AddCheckpoint appends a numbered checkpoint (Seq auto-assigned when zero).
func (s *Service) AddCheckpoint(actor domain.Principal, sessionID string, cp domain.Checkpoint) (*domain.Checkpoint, error) {
	if strings.TrimSpace(cp.Title) == "" || strings.TrimSpace(cp.Summary) == "" {
		return nil, fmt.Errorf("%w: checkpoint.title and checkpoint.summary are required", domain.ErrInvalidArgument)
	}
	s.store.Lock()
	defer s.store.Unlock()
	session, err := s.findSessionLocked(sessionID)
	if err != nil {
		return nil, err
	}
	if err := s.ensureWritableLocked(session); err != nil {
		s.appendAuditLocked("readonly_blocked", "只读会话拒绝新增检查点", &actor, session.ReadOnlyPackage, sessionID, map[string]any{"mutation": "add_checkpoint"})
		_ = s.persistLocked()
		return nil, err
	}
	now := s.now()
	if cp.ID == "" {
		cp.ID = domain.NewID("cp")
	}
	cp.SessionID = sessionID
	if cp.Seq <= 0 {
		cp.Seq = len(s.checkpoints) + 1
		for _, existing := range s.checkpoints {
			if existing.SessionID == sessionID && existing.Seq >= cp.Seq {
				cp.Seq = existing.Seq + 1
			}
		}
	}
	if cp.Policy.Mode == "" {
		cp.Policy.Mode = "allow"
	}
	cp.CreatedAt = now
	s.checkpoints = append(s.checkpoints, cp)
	session.UpdatedAt = now
	if err := s.persistLocked(); err != nil {
		return nil, err
	}
	return &cp, nil
}

// AddPermission appends a permission entry to the source snapshot catalog.
func (s *Service) AddPermission(actor domain.Principal, sessionID string, entry domain.PermissionEntry) (*domain.PermissionEntry, error) {
	if strings.TrimSpace(entry.Action) == "" || strings.TrimSpace(entry.Resource) == "" {
		return nil, fmt.Errorf("%w: permission.action and permission.resource are required", domain.ErrInvalidArgument)
	}
	s.store.Lock()
	defer s.store.Unlock()
	session, err := s.findSessionLocked(sessionID)
	if err != nil {
		return nil, err
	}
	if err := s.ensureWritableLocked(session); err != nil {
		s.appendAuditLocked("readonly_blocked", "只读会话拒绝新增权限条目", &actor, session.ReadOnlyPackage, sessionID, map[string]any{"mutation": "add_permission"})
		_ = s.persistLocked()
		return nil, err
	}
	now := s.now()
	if entry.ID == "" {
		entry.ID = domain.NewID("perm")
	}
	entry.SessionID = sessionID
	if entry.Effect == "" {
		entry.Effect = "allow"
	}
	if entry.Policy.Mode == "" {
		entry.Policy.Mode = "allow"
	}
	entry.CreatedAt = now
	s.permissions = append(s.permissions, entry)
	session.UpdatedAt = now
	if err := s.persistLocked(); err != nil {
		return nil, err
	}
	return &entry, nil
}

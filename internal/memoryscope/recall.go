package memoryscope

import (
	"context"
	"sort"
	"time"
)

// RecallQuery 描述一次召回请求。
type RecallQuery struct {
	CallerProject string
	// TargetProject 非空且与 CallerProject 不同时，表示显式发起跨项目召回，
	// 此时必须持有有效授权；为空时只召回调用方本项目的记忆。
	TargetProject string
	Scopes        []Scope // 为空表示三种作用域都召回
	Key           string  // 为空表示不过滤 key
}

func (q RecallQuery) scopeAllowed(scope Scope) bool {
	if len(q.Scopes) == 0 {
		return true
	}
	for _, allowed := range q.Scopes {
		if allowed == scope {
			return true
		}
	}
	return false
}

// findGrant 查找 source -> target 在当前时刻仍有效的授权。
func findGrant(grants []Grant, sourceProject, targetProject string, now time.Time) (Grant, bool) {
	for _, g := range grants {
		if g.SourceProject == sourceProject &&
			g.TargetProject == targetProject &&
			g.ActiveAt(now) {
			return g, true
		}
	}
	return Grant{}, false
}

// Recall 召回在当前时刻可用的记忆。
// 同项目记忆可直接召回；跨项目记忆必须存在 source->caller 的有效授权，
// 否则返回 ErrGrantRequired。已过期或已撤销的记忆永远不会被召回，
// 因此不可能继续影响回答。
func (s *Service) Recall(ctx context.Context, q RecallQuery) ([]Memory, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.recallLocked(ctx, q)
}

// recallLocked 执行实际召回，调用方必须已经持有 s.mu。
func (s *Service) recallLocked(ctx context.Context, q RecallQuery) ([]Memory, error) {
	now := s.clock.Now()
	memories, err := s.store.LoadMemories(ctx)
	if err != nil {
		return nil, err
	}
	grants, err := s.store.LoadGrants(ctx)
	if err != nil {
		return nil, err
	}

	out := make([]Memory, 0, len(memories))
	for _, mem := range memories {
		if !mem.UsableAt(now) {
			continue
		}
		if !q.scopeAllowed(mem.Scope) {
			continue
		}
		if q.Key != "" && mem.Key != q.Key {
			continue
		}
		if mem.ProjectID != q.CallerProject {
			// 非显式跨项目查询：其他项目的记忆直接过滤，不产生授权错误。
			if q.TargetProject == "" || q.TargetProject == q.CallerProject {
				continue
			}
			if mem.ProjectID != q.TargetProject {
				continue
			}
			if _, ok := findGrant(grants, mem.ProjectID, q.CallerProject, now); !ok {
				return nil, ErrGrantRequired
			}
		}
		out = append(out, mem)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

// GrantAccess 为 sourceProject -> targetProject 创建显式跨项目授权。
// ttl 为零表示使用默认 24 小时；授权持久化到 JSON 文件。
func (s *Service) GrantAccess(ctx context.Context, sourceProject, targetProject, reason string, ttl time.Duration) (Grant, error) {
	if sourceProject == "" || targetProject == "" {
		return Grant{}, ErrMissingField
	}
	if ttl == 0 {
		ttl = 24 * time.Hour
	}
	if ttl < 0 {
		return Grant{}, ErrTTLNonPositive
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	now := s.clock.Now()
	grants, err := s.store.LoadGrants(ctx)
	if err != nil {
		return Grant{}, err
	}
	grant := Grant{
		ID:            newID("grant"),
		SourceProject: sourceProject,
		TargetProject: targetProject,
		GrantedAt:     now,
		ExpiresAt:     now.Add(ttl),
		Reason:        reason,
	}
	grants = append(grants, grant)
	if err := s.store.SaveGrants(ctx, grants); err != nil {
		return Grant{}, err
	}
	return grant, nil
}

// RevokeGrant 撤销一条跨项目授权，撤销后该授权立即不能再用于召回。
func (s *Service) RevokeGrant(ctx context.Context, grantID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	grants, err := s.store.LoadGrants(ctx)
	if err != nil {
		return err
	}
	for i := range grants {
		if grants[i].ID == grantID {
			grants[i].Revoked = true
			return s.store.SaveGrants(ctx, grants)
		}
	}
	return ErrNotFound
}

// RevokeMemory 撤销一条错误记忆（例如入库后才发现内容有误）。
// 撤销后该记忆立即从召回与回答中消失，撤销原因留痕。
func (s *Service) RevokeMemory(ctx context.Context, memoryID, reason string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	memories, err := s.store.LoadMemories(ctx)
	if err != nil {
		return err
	}
	for i := range memories {
		if memories[i].ID == memoryID {
			memories[i].Revoked = true
			memories[i].RevokeReason = reason
			return s.store.SaveMemories(ctx, memories)
		}
	}
	return ErrNotFound
}

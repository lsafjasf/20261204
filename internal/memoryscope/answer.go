package memoryscope

import (
	"context"
	"strings"
)

// Answer 是一次基于可用记忆生成的回答快照。
type Answer struct {
	CallerProject string   `json:"caller_project"`
	Prompt        string   `json:"prompt"`
	Content       string   `json:"content"`
	UsedMemoryIDs []string `json:"used_memory_ids"`
}

// BuildAnswer 基于当前仍可用的记忆组装回答，并为每条实际使用的记忆
// 写入一条使用记录。过期或已撤销的记忆在 Recall 阶段已被剔除，
// 因此不会出现在回答中，也不会产生使用记录。
func (s *Service) BuildAnswer(ctx context.Context, q RecallQuery, prompt string) (Answer, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	used, err := s.recallLocked(ctx, q)
	if err != nil {
		return Answer{}, err
	}
	now := s.clock.Now()
	grants, err := s.store.LoadGrants(ctx)
	if err != nil {
		return Answer{}, err
	}
	records, err := s.store.LoadUsage(ctx)
	if err != nil {
		return Answer{}, err
	}

	ids := make([]string, 0, len(used))
	var b strings.Builder
	b.WriteString("问题：")
	b.WriteString(prompt)
	b.WriteString("\n依据的可用记忆：\n")
	for _, mem := range used {
		cross := mem.ProjectID != q.CallerProject
		record := UsageRecord{
			ID:            newID("use"),
			MemoryID:      mem.ID,
			Scope:         mem.Scope,
			OwnerProject:  mem.ProjectID,
			CallerProject: q.CallerProject,
			CrossProject:  cross,
			UsedAt:        now,
			Context:       prompt,
		}
		if cross {
			if grant, ok := findGrant(grants, mem.ProjectID, q.CallerProject, now); ok {
				record.GrantID = grant.ID
			}
		}
		records = append(records, record)
		ids = append(ids, mem.ID)
		b.WriteString("- [")
		b.WriteString(string(mem.Scope))
		b.WriteString("] ")
		b.WriteString(mem.Key)
		b.WriteString(" = ")
		b.WriteString(mem.Value)
		if cross {
			b.WriteString("（来自 ")
			b.WriteString(mem.ProjectID)
			b.WriteString("，已授权）")
		}
		b.WriteByte('\n')
	}
	if len(used) == 0 {
		b.WriteString("- （无可用记忆，未使用任何过期或已撤销数据）\n")
	}

	if err := s.store.SaveUsage(ctx, records); err != nil {
		return Answer{}, err
	}
	return Answer{
		CallerProject: q.CallerProject,
		Prompt:        prompt,
		Content:       b.String(),
		UsedMemoryIDs: ids,
	}, nil
}

// UsageHistory 返回全部使用记录，供面板与审计排查。
func (s *Service) UsageHistory(ctx context.Context) ([]UsageRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.store.LoadUsage(ctx)
}

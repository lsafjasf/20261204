package memoryscope

import (
	"context"
	"time"
)

// MemoryItem 是面板上一条记忆的展示视图，附带当前可用性状态。
type MemoryItem struct {
	Memory Memory `json:"memory"`
	State  string `json:"state"` // active | expired | revoked
}

// PanelSnapshot 是记忆面板的只读快照。
type PanelSnapshot struct {
	GeneratedAt time.Time     `json:"generated_at"`
	Items       []MemoryItem  `json:"items"`
	Grants      []Grant       `json:"grants"`
	Usage       []UsageRecord `json:"usage_records"`
	Counts      PanelCounts   `json:"counts"`
}

// PanelCounts 汇总各状态条目数量，便于面板快速展示。
type PanelCounts struct {
	Total   int `json:"total"`
	Active  int `json:"active"`
	Expired int `json:"expired"`
	Revoked int `json:"revoked"`
}

// PanelReader 是记忆面板依赖的接口。面板通过接口读取数据，
// 不直接访问 JSON 文件，存储实现可以被替换或 mock。
type PanelReader interface {
	ReadPanel(ctx context.Context) (PanelSnapshot, error)
}

// ReadPanel 实现 PanelReader，汇总记忆状态、授权与使用记录。
func (s *Service) ReadPanel(ctx context.Context) (PanelSnapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := s.clock.Now()
	memories, err := s.store.LoadMemories(ctx)
	if err != nil {
		return PanelSnapshot{}, err
	}
	grants, err := s.store.LoadGrants(ctx)
	if err != nil {
		return PanelSnapshot{}, err
	}
	records, err := s.store.LoadUsage(ctx)
	if err != nil {
		return PanelSnapshot{}, err
	}

	snapshot := PanelSnapshot{
		GeneratedAt: now,
		Items:       make([]MemoryItem, 0, len(memories)),
		Grants:      grants,
		Usage:       records,
	}
	for _, mem := range memories {
		state := "active"
		switch {
		case mem.Revoked:
			state = "revoked"
			snapshot.Counts.Revoked++
		case mem.ExpiredAt(now):
			state = "expired"
			snapshot.Counts.Expired++
		default:
			snapshot.Counts.Active++
		}
		snapshot.Items = append(snapshot.Items, MemoryItem{Memory: mem, State: state})
	}
	snapshot.Counts.Total = len(memories)
	return snapshot, nil
}

// 编译期保证 Service 实现面板读取接口。
var _ PanelReader = (*Service)(nil)

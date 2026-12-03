package catalog

import (
	"slices"
	"sync"
	"time"
)

// Status 表示索引的在线状态，下线索引会在选择阶段被排除。
type Status string

const (
	StatusOnline  Status = "online"
	StatusOffline Status = "offline"
)

// Index 是一路知识索引的元数据快照。
// RunID 为运行编号，Permission 为访问权限，Basis 记录该索引被选用的依据。
type Index struct {
	ID         string    `json:"id"`
	Name       string    `json:"name"`
	Topic      string    `json:"topic"`
	Version    string    `json:"version"`
	Status     Status    `json:"status"`
	Permission string    `json:"permission"`
	RunID      string    `json:"runID"`
	Basis      string    `json:"basis"`
	UpdatedAt  time.Time `json:"updatedAt"`
}

// Catalog 并发安全地保存全部知识索引。
type Catalog struct {
	mu      sync.RWMutex
	indexes []Index
}

func New(indexes []Index) *Catalog {
	return &Catalog{indexes: slices.Clone(indexes)}
}

// All 返回全部索引的副本快照。
func (c *Catalog) All() []Index {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return slices.Clone(c.indexes)
}

// Topics 返回去重后的全部主题。
func (c *Catalog) Topics() []string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	seen := map[string]struct{}{}
	var topics []string
	for _, idx := range c.indexes {
		if _, ok := seen[idx.Topic]; ok {
			continue
		}
		seen[idx.Topic] = struct{}{}
		topics = append(topics, idx.Topic)
	}
	slices.Sort(topics)
	return topics
}

// Find 按 ID 查找索引。
func (c *Catalog) Find(id string) (Index, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	for _, idx := range c.indexes {
		if idx.ID == id {
			return idx, true
		}
	}
	return Index{}, false
}

// SetStatus 切换索引在线状态，返回更新后的快照。
func (c *Catalog) SetStatus(id string, status Status) (Index, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for i := range c.indexes {
		if c.indexes[i].ID == id {
			c.indexes[i].Status = status
			return c.indexes[i], true
		}
	}
	return Index{}, false
}

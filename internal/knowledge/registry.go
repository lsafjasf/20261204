package knowledge

import (
	"sync"
	"time"
)

// AnswerRegistry 保存全部答案（含已过期答案），保证旧引用与快照仍可核对。
type AnswerRegistry struct {
	mu      sync.RWMutex
	answers map[string]*Answer
}

func NewAnswerRegistry() *AnswerRegistry {
	return &AnswerRegistry{answers: map[string]*Answer{}}
}

// Put 注册或覆盖答案。
func (r *AnswerRegistry) Put(a *Answer) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.answers[a.ID] = a
}

// Get 读取答案（不区分状态）。
func (r *AnswerRegistry) Get(id string) (*Answer, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	a, ok := r.answers[id]
	return a, ok
}

// ActiveByQueryAt 返回同一查询文本、同一查询时点仍有效的答案缓存。
// 查询时点是缓存键的一部分，保证按日期回看不会拿到别的时点的答案。
func (r *AnswerRegistry) ActiveByQueryAt(query string, at time.Time) *Answer {
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, a := range r.answers {
		if a.Query == query && a.Status == AnswerActive && a.QueryAt.Equal(at) {
			return a
		}
	}
	return nil
}

// ExpireSuperseded 仅让引用版本处于新版本替换链上的 active 答案过期。
// 其它文档的答案完全不受影响；已过期答案与 JSON 快照一律保留。
// 返回被过期的答案列表，供调用方追加审计记录。
func (r *AnswerRegistry) ExpireSuperseded(documentID string, affected func(a *Answer) bool, reason string) []*Answer {
	r.mu.Lock()
	defer r.mu.Unlock()
	var changed []*Answer
	for _, a := range r.answers {
		if a.Status != AnswerActive {
			continue
		}
		if a.Evidence != nil && a.Evidence.DocumentID == documentID && affected(a) {
			a.Status = AnswerExpired
			a.ExpiredReason = reason
			changed = append(changed, a)
		}
	}
	return changed
}

// All 返回全部答案快照指针的副本。
func (r *AnswerRegistry) All() []*Answer {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]*Answer, 0, len(r.answers))
	for _, a := range r.answers {
		out = append(out, a)
	}
	return out
}

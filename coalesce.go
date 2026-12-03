package main

import (
	"context"
	"sync"
)

// Key 决定请求是否可合并：提示词、权限、模型版本完全一致才可合并。
type Key struct {
	Prompt       string `json:"prompt"`
	Permissions  string `json:"permissions"`
	ModelVersion string `json:"model_version"`
}

// Result 是模型调用的结果，会广播给合并组内所有等待者。
type Result struct {
	Text string `json:"text"`
}

type outcome struct {
	res Result
	err error
}

type execFunc func(ctx context.Context, key Key) (Result, error)

// call 表示一个进行中的合并组：一次真实的模型调用 + 若干等待者。
type call struct {
	source  string // 合并来源（首个参与者）
	members map[string]chan outcome
	cancel  context.CancelFunc
}

// Coalescer 仅使用标准库实现相同请求的合并与结果广播。
type Coalescer struct {
	mu    sync.Mutex
	calls map[Key]*call
	exec  execFunc
	store *Store
}

func NewCoalescer(exec execFunc, store *Store) *Coalescer {
	return &Coalescer{calls: make(map[Key]*call), exec: exec, store: store}
}

// Join 加入（或发起）一个合并组，返回合并来源与结果通道。
// 返回通道缓冲为 1，调用方一定会收到恰好一个 outcome（除非先调用 Leave）。
func (c *Coalescer) Join(key Key, participantID string) (source string, ch <-chan outcome) {
	c.mu.Lock()
	if existing, ok := c.calls[key]; ok {
		existing.members[participantID] = make(chan outcome, 1)
		ch = existing.members[participantID]
		source = existing.source
		c.mu.Unlock()
		c.store.RecordJoin(key, participantID)
		return source, ch
	}

	// 底层调用不依附任何单个参与者的 context，
	// 因此某个参与者取消不会取消其他人的请求。
	ctx, cancel := context.WithCancel(context.Background())
	grp := &call{
		source:  participantID,
		members: map[string]chan outcome{participantID: make(chan outcome, 1)},
		cancel:  cancel,
	}
	c.calls[key] = grp
	ch = grp.members[participantID]
	c.mu.Unlock()

	c.store.RecordStart(key, participantID)
	go c.run(key, grp, ctx)
	return participantID, ch
}

func (c *Coalescer) run(key Key, grp *call, ctx context.Context) {
	res, err := c.exec(ctx, key)

	c.mu.Lock()
	delete(c.calls, key)
	members := grp.members
	grp.members = map[string]chan outcome{}
	c.mu.Unlock()

	if err != nil {
		c.store.RecordFinish(key, "error: "+err.Error())
	} else {
		c.store.RecordFinish(key, res.Text)
	}
	out := outcome{res: res, err: err}
	for _, ch := range members {
		ch <- out // 缓冲为 1，广播不会阻塞
	}
}

// Leave 移除一个参与者。cancelled 为 true 时记录一次参与者取消。
// 仅当组内不再有任何参与者时，才取消底层模型调用。
func (c *Coalescer) Leave(key Key, participantID string, cancelled bool) {
	c.mu.Lock()
	grp, ok := c.calls[key]
	if !ok {
		c.mu.Unlock()
		return
	}
	if _, member := grp.members[participantID]; !member {
		c.mu.Unlock()
		return
	}
	delete(grp.members, participantID)
	empty := len(grp.members) == 0
	if empty {
		delete(c.calls, key)
		grp.cancel()
	}
	c.mu.Unlock()

	if cancelled {
		c.store.RecordCancel(key, participantID)
	}
}

// WaiterSnapshot 是状态页使用的等待者视图。
type WaiterSnapshot struct {
	ID    string `json:"id"`
	State string `json:"state"`
}

// GroupSnapshot 是状态页使用的合并组视图。
type GroupSnapshot struct {
	Key         Key              `json:"key"`
	MergeSource string           `json:"merge_source"`
	Waiters     []WaiterSnapshot `json:"waiters"`
}

// Snapshot 返回当前所有在途合并组及其等待者。
func (c *Coalescer) Snapshot() []GroupSnapshot {
	c.mu.Lock()
	defer c.mu.Unlock()
	groups := make([]GroupSnapshot, 0, len(c.calls))
	for key, grp := range c.calls {
		gs := GroupSnapshot{Key: key, MergeSource: grp.source}
		for id := range grp.members {
			gs.Waiters = append(gs.Waiters, WaiterSnapshot{ID: id, State: "waiting"})
		}
		groups = append(groups, gs)
	}
	return groups
}
